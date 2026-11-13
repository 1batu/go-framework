package queue

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"time"
)

// A JobID identifies one dispatch of a job, across its runs. It is a
// version 7 UUID, so IDs sort in the order the jobs were dispatched.
type JobID string

// A BatchID identifies a [Batch].
type BatchID string

// NewID returns a version 7 UUID, as job and batch IDs are: 48 bits of
// Unix milliseconds, then random bits, with the version and variant set.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixMilli())<<16|binary.BigEndian.Uint64(b[:8])&0xffff)
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80

	h := hex.EncodeToString(b[:])

	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Options are a job's retry, timeout, and routing settings. A job type
// gives them with a JobOptions method:
//
//	func (ProcessPodcast) JobOptions() queue.Options {
//		return queue.Options{Queue: "podcasts", Tries: 3, Backoff: []time.Duration{10 * time.Second, time.Minute}}
//	}
//
// A job's options are part of its type, so changing them also changes the
// jobs already on the queue.
type Options struct {
	// Queue is the queue the job joins, unless its dispatch names another.
	// Empty means the connection's queue.
	Queue string
	// Tries is how many times the job may run, releases included. Zero
	// means 1.
	Tries int
	// Backoff is how long to wait before each retry. Each retry takes the
	// next wait, and the last one repeats. Empty means no wait.
	Backoff []time.Duration
	// Timeout is how long one run may take, middleware included. Zero
	// means 60 seconds.
	Timeout time.Duration
	// RetryFor is how long after its dispatch the job may keep running
	// again. It replaces Tries.
	RetryFor time.Duration
	// MaxErrors is how many runs may fail, apart from Tries. Zero means no
	// limit besides Tries. The worker counts errors in the cache.
	MaxErrors int
	// DebounceFor makes each dispatch wait this long before it may run, and
	// removes it without running it when a later dispatch with the same
	// debounce ID is waiting. See [Queue.Dispatch].
	DebounceFor time.Duration
	// MaxWait runs a debounced dispatch without waiting once the oldest
	// waiting dispatch is this old.
	MaxWait time.Duration
	// DeleteWhenMissingModels deletes the job without running it when the
	// row of a field tagged queue:"model" is gone, in place of failing it
	// for good with a [*MissingModelsError]. Its chain ends there, and its
	// batch counts it as skipped.
	DeleteWhenMissingModels bool
}

const (
	defaultTimeout = 60 * time.Second
	payloadVersion = 1
)

// tries is how many runs the options allow.
func (o Options) tries() int {
	return max(o.Tries, 1)
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}

	return defaultTimeout
}

// backoff returns the wait before the run after attempt.
func (o Options) backoff(attempt int) time.Duration {
	if len(o.Backoff) == 0 {
		return 0
	}

	return o.Backoff[min(max(attempt-1, 0), len(o.Backoff)-1)]
}

// A Middleware wraps code around a job's Handle, such as a rate limit. It
// calls next to run the rest of the job, and may return [Release],
// [Delete], or [Fail] in place of running it:
//
//	func MailRateLimit(app *laravel.App) queue.Middleware {
//		return func(ctx context.Context, next func(ctx context.Context) error) error {
//			_, err := rate.Attempt(ctx, app.Cache(), "mail", rate.PerSecond(14))
//			if tooMany, ok := errors.AsType[*rate.TooManyAttempts](err); ok {
//				return queue.Release(tooMany.RetryAfter)
//			}
//			if err != nil {
//				return err
//			}
//
//			return next(ctx)
//		}
//	}
//
// A job lists its middleware in a method Middleware(app *laravel.App)
// []queue.Middleware, which receives the application as Handle does. They
// run in that order, the first outermost.
type Middleware func(ctx context.Context, next func(ctx context.Context) error) error

// A definition is a job or callback type that the queue may store: how to
// find it by name, and how to call its methods.
type definition struct {
	name    string
	typ     reflect.Type
	options Options

	handle     reflect.Value // func(ctx, app) error, a method expression
	failed     reflect.Value // func(ctx, app, error) error
	then       reflect.Value // func(ctx, app, *Batch) error
	catch      reflect.Value // func(ctx, app, *Batch, error) error
	finally    reflect.Value // func(ctx, app, *Batch) error
	middleware reflect.Value // func(app) []Middleware
	debounceID func(job any) string
	// models are the job's fields tagged queue:"model", or nil.
	models *jobModels
}

var (
	contextType    = reflect.TypeFor[context.Context]()
	middlewareType = reflect.TypeFor[[]Middleware]()
	errorType      = reflect.TypeFor[error]()
	batchType      = reflect.TypeFor[*Batch]()
)

// define reads a job's methods. A job has Handle(ctx, app) error, and may
// have Failed, Middleware, DebounceID, JobOptions, and JobName. A callback
// has one or more of Then, Catch, and Finally.
func define(job any, appType reflect.Type) (*definition, error) {
	if job == nil {
		return nil, errors.New("a job is nil: list a value of each job type, such as jobs.ProcessPodcast{}")
	}
	typ := reflect.TypeOf(job)
	d := &definition{typ: typ, name: defaultName(typ)}
	if named, ok := job.(interface{ JobName() string }); ok {
		d.name = named.JobName()
	}
	if with, ok := job.(interface{ JobOptions() Options }); ok {
		d.options = with.JobOptions()
	}
	if _, ok := job.(interface{ DebounceID() string }); ok {
		d.debounceID = func(job any) string { return job.(interface{ DebounceID() string }).DebounceID() }
	}

	var errs []error
	method := func(name string, params ...reflect.Type) reflect.Value {
		m, ok := typ.MethodByName(name)
		if !ok {
			return reflect.Value{}
		}
		want := append([]reflect.Type{typ, contextType, appType}, params...)
		ft := m.Func.Type()
		matches := ft.NumIn() == len(want) && ft.NumOut() == 1 && ft.Out(0) == errorType
		for i := 0; matches && i < len(want); i++ {
			matches = ft.In(i) == want[i]
		}
		if !matches {
			errs = append(errs, fmt.Errorf("the method %s.%s has the wrong signature: it takes (ctx context.Context, app %s%s) and returns an error", typ, name, appType, paramList(params)))
			return reflect.Value{}
		}

		return m.Func
	}
	if m, ok := typ.MethodByName("Middleware"); ok {
		ft := m.Func.Type()
		if ft.NumIn() != 2 || ft.In(1) != appType || ft.NumOut() != 1 || ft.Out(0) != middlewareType {
			errs = append(errs, fmt.Errorf("the method %s.Middleware has the wrong signature: it takes (app %s) and returns []queue.Middleware", typ, appType))
		} else {
			d.middleware = m.Func
		}
	}
	d.handle = method("Handle")
	d.failed = method("Failed", errorType)
	d.then = method("Then", batchType)
	d.catch = method("Catch", batchType, errorType)
	d.finally = method("Finally", batchType)
	elem := typ
	if typ.Kind() == reflect.Pointer {
		elem = typ.Elem()
	}
	models, err := modelsOf(elem)
	if err != nil {
		errs = append(errs, err)
	}
	d.models = models

	switch {
	case len(errs) > 0:
	case d.name == "":
		errs = append(errs, fmt.Errorf("the job %s has an empty JobName", typ))
	case !d.handle.IsValid() && !d.then.IsValid() && !d.catch.IsValid() && !d.finally.IsValid():
		errs = append(errs, fmt.Errorf("%s isn't a job or a callback: give it a method Handle(ctx context.Context, app %s) error", typ, appType))
	case d.handle.IsValid() && (d.then.IsValid() || d.catch.IsValid() || d.finally.IsValid()):
		errs = append(errs, fmt.Errorf("%s is a job and a callback: give its Then, Catch, or Finally to a type of its own", typ))
	}
	if d.options.DebounceFor > 0 && d.options.MaxWait > 0 && d.options.MaxWait < d.options.DebounceFor {
		errs = append(errs, fmt.Errorf("the job %s waits at most %s, less than it debounces for", typ, d.options.MaxWait))
	}

	return d, errors.Join(errs...)
}

func paramList(params []reflect.Type) string {
	names := map[reflect.Type]string{errorType: "err error", batchType: "batch *queue.Batch"}
	list := ""
	for _, p := range params {
		list += ", " + names[p]
	}

	return list
}

// defaultName is the job's type with its package path, such as
// app/jobs.ProcessPodcast.
func defaultName(typ reflect.Type) string {
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.PkgPath() == "" {
		return typ.String()
	}

	return typ.PkgPath() + "." + typ.Name()
}

// marshal encodes the job as the queue stores it, with each model field
// holding its model's key.
func (d *definition) marshal(job any) ([]byte, error) {
	v := reflect.Indirect(reflect.ValueOf(job))
	if d.models == nil || !v.IsValid() {
		return json.Marshal(job)
	}
	stored, err := d.models.store(d.name, v)
	if err != nil {
		return nil, err
	}

	return json.Marshal(stored.Interface())
}

// read decodes a job of the definition's type, as the value its type
// points to, from its stored data. A job with model fields returns the
// stored value that holds their keys too, and its model fields are empty.
func (d *definition) read(data []byte) (job, stored reflect.Value, err error) {
	elem := d.typ
	if d.typ.Kind() == reflect.Pointer {
		elem = d.typ.Elem()
	}
	if d.models != nil {
		job, stored, err = d.models.read(data, elem)
	} else {
		ptr := reflect.New(elem)
		err = json.Unmarshal(data, ptr.Interface())
		job = ptr.Elem()
	}
	if err != nil {
		return job, stored, &UndecodableError{Job: d.name, Err: err}
	}

	return job, stored, nil
}

// value returns job, which read decoded, as a value of the definition's
// type.
func (d *definition) value(job reflect.Value) any {
	if d.typ.Kind() == reflect.Pointer {
		return job.Addr().Interface()
	}

	return job.Interface()
}

// call calls one of the definition's methods with the job, ctx, the app,
// and args, and returns its error. A panic becomes a [PanicError].
func call(method reflect.Value, job any, ctx context.Context, app reflect.Value, args ...reflect.Value) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = newPanicError(recovered)
		}
	}()

	in := append([]reflect.Value{reflect.ValueOf(job), reflect.ValueOf(ctx), app}, args...)
	if out := method.Call(in)[0]; !out.IsNil() {
		return out.Interface().(error)
	}

	return nil
}

// An UndecodableError is a job whose stored data doesn't decode as its
// type, such as after a field changed type. Retrying can't help, so the job
// fails for good.
type UndecodableError struct {
	Job string
	Err error
}

func (e *UndecodableError) Error() string {
	return fmt.Sprintf("queue: the job %s couldn't be read back: %v", e.Job, e.Err)
}

func (e *UndecodableError) Unwrap() error { return e.Err }
