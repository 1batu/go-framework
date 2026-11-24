package workflow

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/laravel/go-framework/event"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/internal/telemetry"
	"github.com/laravel/go-framework/internal/values"
	"github.com/laravel/go-framework/queue"
)

const (
	// lease is how long an advance holds its run before another may take
	// it, unless the advance renews it.
	lease = 60 * time.Second
	// heldRetry is how long a wake-up waits before it tries again when
	// another advance holds the run.
	heldRetry = 10 * time.Second
)

// An advanced is how one advance of a run ended.
type advanced struct {
	state advancedState
	// wakeAt is when a waiting run next has something to do, and schedule
	// whether the advance must queue that wake-up, since no earlier one is
	// queued for it.
	wakeAt   time.Time
	schedule bool
	record   RunRecord
	err      error
}

type advancedState int

const (
	advanceHeld advancedState = iota + 1
	advanceEnded
	advanceWaiting
	advanceCompleted
	advanceFailed
	advanceCancelled
)

// Advance advances the run once in this process, as a worker's wake-up
// does, without queueing its next wake-up. Replacements are the outputs of
// steps, as JSON, by name, which the run records in place of running the
// steps. workflowtest uses it to run a workflow in a test. It fails when
// the store does.
func (w *Workflows) Advance(ctx context.Context, id RunID, replacements map[string]string) error {
	_, err := w.advance(ctx, id, replacements)

	return err
}

func (w *Workflows) advance(ctx context.Context, id RunID, replacements map[string]string) (result advanced, err error) {
	claim, err := w.store.Claim(ctx, id, lease)
	if err != nil {
		return advanced{}, err
	}
	switch claim.State {
	case Held:
		return advanced{state: advanceHeld}, nil
	case Ended:
		return advanced{state: advanceEnded}, nil
	}
	record := claim.Run

	// Every advance runs with the context values the run started with.
	ctx = restoreContext(ctx, record.Context)
	if tracer := telemetry.Child(ctx); tracer != nil {
		var span trace.Span
		ctx, span = tracer.Start(ctx, "workflow "+record.Workflow, trace.WithAttributes(
			attribute.String("workflow.run", string(id)),
			attribute.String("workflow.name", record.Workflow),
		))
		defer func() {
			failed := err
			if failed == nil && result.state == advanceFailed {
				failed = result.err
			}
			telemetry.End(span, failed)
		}()
	}

	return w.advanceClaimed(ctx, record, claim.Entries, replacements)
}

func (w *Workflows) advanceClaimed(ctx context.Context, record RunRecord, entries []Entry, replacements map[string]string) (advanced, error) {
	d, ok := w.byName[record.Workflow]
	if !ok {
		return w.fail(ctx, record, nil, fmt.Errorf("the workflow %s isn't one the application knows: add a value of its type to laravel.Options.Workflows", record.Workflow))
	}
	input, err := d.decode(record.Input)
	if err != nil {
		return w.fail(ctx, record, nil, err)
	}

	run := newRun(ctx, w, record, entries, replacements)
	stop := w.renewing(ctx, record.ID)
	output, returned, handled := drive(run, d, input)
	stop()

	run.mu.Lock()
	ending, suspended, wakeAt, attributes := run.ending, run.suspended, run.wakeAt, maps.Clone(run.attributes)
	run.mu.Unlock()
	now := scope.Now(ctx)
	if !maps.Equal(attributes, record.Attributes) && (ending == nil || ending.kind == broken) {
		if err := w.store.SetAttributes(ctx, record.ID, attributes); err != nil {
			_, _ = w.store.Release(ctx, record.ID, Outcome{Status: Waiting, WakeAt: now}, now)
			return advanced{}, err
		}
	}

	switch {
	case ending != nil && ending.kind == storeFailed:
		// Give up the lease, so the queue's retry of this advance can take
		// the run.
		_, _ = w.store.Release(ctx, record.ID, Outcome{Status: Waiting, WakeAt: now}, now)
		return advanced{}, ending.err
	case ending != nil && ending.kind == cancelled:
		return advanced{state: advanceCancelled}, nil
	case ending != nil:
		return w.fail(ctx, record, d, ending.err)
	case suspended:
		released, err := w.store.Release(ctx, record.ID, Outcome{Status: Waiting, WakeAt: wakeAt}, now)
		if err != nil || !released {
			return advanced{state: advanceCancelled}, err
		}
		// A wake-up is already queued when an earlier advance suspended
		// until the same time.
		queued := !record.WakeAt.IsZero() && record.WakeAt.Equal(wakeAt) && record.WakeAt.After(now)

		return advanced{state: advanceWaiting, wakeAt: wakeAt, schedule: !wakeAt.IsZero() && !queued, record: record}, nil
	case !returned:
		return w.fail(ctx, record, d, fmt.Errorf("the Handle of the workflow %s exited without returning, such as with runtime.Goexit", record.Workflow))
	case handled != nil:
		return w.fail(ctx, record, d, handled)
	}

	released, err := w.store.Release(ctx, record.ID, Outcome{Status: Completed, Output: output}, now)
	if err != nil || !released {
		return advanced{state: advanceCancelled}, err
	}
	emit(ctx, RunCompleted{RunID: record.ID, Workflow: record.Workflow})

	return advanced{state: advanceCompleted, record: record}, nil
}

// drive calls the workflow's Handle in a goroutine of its own, so an
// operation that suspends the run can end it, and waits for it and for the
// tasks it started. It returns Handle's output as JSON, whether Handle
// returned, and its error.
func drive(run *Run, d *definition, input reflect.Value) (output string, returned bool, err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if p := recover(); p != nil {
				err, returned = fmt.Errorf("the workflow panicked: %v", p), true
			}
		}()

		results := d.handle.Call([]reflect.Value{input, reflect.ValueOf(run)})
		if failed := results[len(results)-1]; !failed.IsNil() {
			err = failed.Interface().(error)
		}
		output = "null"
		if d.output && err == nil {
			encoded, encodeErr := json.Marshal(results[0].Interface())
			if encodeErr != nil {
				err = fmt.Errorf("the workflow %s returned a value that doesn't encode as JSON: %w", d.name, encodeErr)
			}
			output = string(encoded)
		}
		returned = true
	}()
	<-done
	run.tasks.Wait()

	return output, returned, err
}

// renewing renews the run's lease until stop is called.
func (w *Workflows) renewing(ctx context.Context, id RunID) (stop func()) {
	done := make(chan struct{})
	ticker := time.NewTicker(lease / 3)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if _, err := w.store.Renew(ctx, id, lease); err != nil {
					report(ctx, fmt.Errorf("workflow: the lease of the run %s couldn't be renewed: %w", id, err))
				}
			}
		}
	}()

	return func() { close(done) }
}

// fail fails the run for good, then runs the workflow's Failed method and
// dispatches [RunFailed]. A nil d is a run whose workflow can't be read.
func (w *Workflows) fail(ctx context.Context, record RunRecord, d *definition, err error) (advanced, error) {
	released, releaseErr := w.store.Release(ctx, record.ID, Outcome{Status: Failed, Error: err.Error()}, scope.Now(ctx))
	if releaseErr != nil || !released {
		return advanced{state: advanceCancelled}, releaseErr
	}

	report(ctx, err)
	if d != nil && d.failed.IsValid() {
		if failedErr := d.callFailed(ctx, record.Input, err); failedErr != nil {
			report(ctx, failedErr)
		}
	}
	emit(ctx, RunFailed{RunID: record.ID, Workflow: record.Workflow, Err: err})

	return advanced{state: advanceFailed, record: record, err: err}, nil
}

// decode returns the workflow value that input holds.
func (d *definition) decode(input string) (reflect.Value, error) {
	value := reflect.New(d.typ)
	if err := json.Unmarshal([]byte(input), value.Interface()); err != nil {
		return reflect.Value{}, fmt.Errorf("the input of the workflow %s doesn't decode as %s: %w", d.name, d.typ, err)
	}

	return value.Elem(), nil
}

// callFailed calls the workflow's Failed method, and returns its error,
// counting a panic as one.
func (d *definition) callFailed(ctx context.Context, input string, cause error) (err error) {
	value, err := d.decode(input)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the Failed method of the workflow %s panicked: %v", d.name, p)
		}
	}()
	results := d.failed.Call([]reflect.Value{value, reflect.ValueOf(ctx), reflect.ValueOf(&cause).Elem()})
	if !results[0].IsNil() {
		return results[0].Interface().(error)
	}

	return nil
}

// Cancel cancels the run, as [Cancel] does.
func (w *Workflows) Cancel(ctx context.Context, id RunID, reason string) (bool, error) {
	cancelled, err := w.store.Cancel(ctx, id, reason, scope.Now(ctx))
	if err != nil || !cancelled {
		return false, err
	}
	record, _, err := w.store.Find(ctx, id)
	if err != nil {
		return true, err
	}
	emit(ctx, RunCancelled{RunID: id, Workflow: record.Workflow, Reason: reason})

	return true, nil
}

// Retry continues a failed run from the step that failed, keeping the steps
// it recorded before, and queues its next advance. It reports false when
// the run doesn't exist, hasn't failed, or lost its data.
func (w *Workflows) Retry(ctx context.Context, id RunID) (bool, error) {
	record, found, err := w.store.Find(ctx, id)
	if err != nil || !found {
		return false, err
	}
	retried, err := w.store.Retry(ctx, id, scope.Now(ctx))
	if err != nil || !retried {
		return false, err
	}

	return true, w.schedule(ctx, id, record.Connection, record.Queue, time.Time{})
}

// Recover queues an advance of each run whose sleep, timeout, retry, or
// resume is due without a wake-up, such as after a worker crashed or a
// queue was cleared, and returns how many it queued.
func (w *Workflows) Recover(ctx context.Context) (int, error) {
	overdue, err := w.store.Overdue(ctx, scope.Now(ctx))
	if err != nil {
		return 0, err
	}
	for _, run := range overdue {
		if err := w.schedule(ctx, run.ID, run.Connection, run.Queue, time.Time{}); err != nil {
			return 0, err
		}
	}

	return len(overdue), nil
}

// schedule queues an advance of the run, at at, or straight away when at
// has passed. A connection that runs jobs as they're dispatched can't delay
// one, so a later advance waits for a test or workflow:recover.
func (w *Workflows) schedule(ctx context.Context, id RunID, connection, queueName string, at time.Time) error {
	now := scope.Now(ctx)
	due := at.After(now)
	if due && w.inline(connection) {
		return nil
	}
	q := queue.From(ctx).Connection(connection).OnQueue(queueName)
	if due {
		q = q.Delay(at.Sub(now))
	}
	_, err := q.Dispatch(ctx, advanceJob{RunID: id})

	return err
}

// wake advances the run once, as a queued job does, and queues its next
// wake-up.
func (w *Workflows) wake(ctx context.Context, id RunID) error {
	result, err := w.advance(ctx, id, nil)
	if err != nil {
		return err
	}
	switch result.state {
	case advanceWaiting:
		if result.schedule {
			return w.schedule(ctx, id, result.record.Connection, result.record.Queue, result.wakeAt)
		}
	case advanceHeld:
		record, found, err := w.store.Find(ctx, id)
		if err != nil || !found {
			return err
		}
		return w.schedule(ctx, id, record.Connection, record.Queue, scope.Now(ctx).Add(heldRetry))
	}

	// A failed run reported its failure, and workflow:retry retries it, so
	// the queue doesn't.
	return nil
}

// advanceJob is the queued job that advances a run once.
type advanceJob struct {
	RunID RunID `json:"run_id"`
}

func (advanceJob) JobName() string { return "laravel.workflow.advance" }

func (advanceJob) JobOptions() queue.Options {
	// A step may run as long as its own timeout allows, and the lease
	// keeps other advances out.
	return queue.Options{Tries: 10, Timeout: time.Hour, Backoff: []time.Duration{time.Second, 10 * time.Second, time.Minute}}
}

func (j advanceJob) Handle(ctx context.Context) error {
	return from(ctx, "the workflow advance job").wake(ctx, j.RunID)
}

// encodeContext returns the context values a run starts with, as its store
// keeps them.
func encodeContext(ctx context.Context) (string, error) {
	logged, hidden, err := values.Encode(ctx)
	if err != nil {
		return "", fmt.Errorf("workflow: the run couldn't carry its context: %w", err)
	}
	encoded, err := json.Marshal(struct {
		Logged jsontext.Value `json:"logged,omitempty"`
		Hidden jsontext.Value `json:"hidden,omitempty"`
	}{logged, hidden})

	return string(encoded), err
}

// restoreContext returns ctx with the context values a run started with in
// place of its own.
func restoreContext(ctx context.Context, encoded string) context.Context {
	var stored struct {
		Logged jsontext.Value `json:"logged"`
		Hidden jsontext.Value `json:"hidden"`
	}
	if err := json.Unmarshal([]byte(encoded), &stored); err != nil {
		return ctx
	}
	restored, err := values.Restore(ctx, stored.Logged, stored.Hidden)
	if err != nil {
		report(ctx, fmt.Errorf("workflow: the run's context values couldn't be read: %w", err))
		return ctx
	}

	return restored
}

// emit dispatches a workflow event, and reports a listener's error.
func emit(ctx context.Context, e any) {
	defer func() {
		if p := recover(); p != nil {
			report(ctx, fmt.Errorf("workflow: a listener of %T panicked: %v", e, p))
		}
	}()
	if err := event.Dispatch(ctx, e); err != nil {
		report(ctx, err)
	}
}

// report reports err to the application that ctx carries.
func report(ctx context.Context, err error) {
	if app, ok := scope.Find[interface{ Report(context.Context, error) }](ctx); ok {
		app.Report(ctx, err)
	}
}
