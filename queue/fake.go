package queue

import "time"

// A Recorder records dispatched jobs and batches in place of pushing them,
// such as queuetest's fake. A job it doesn't record dispatches as usual.
type Recorder interface {
	// Records reports whether the recorder takes the job.
	Records(job any) bool
	// Record records a job that would have been pushed.
	Record(job Pushed)
	// RecordBatch records a batch that would have been dispatched. Its jobs
	// don't run.
	RecordBatch(batch Batched)
}

// Fake makes r record the jobs it selects, and every batch, in place of
// pushing them, from now on. It reports false, and changes nothing, when
// the queue has a fake already. queuetest.New calls it.
func (q *Queue) Fake(r Recorder) bool {
	return q.shared.fake.Set(r)
}

// Pushed is a job that a [Recorder] recorded.
type Pushed struct {
	ID JobID
	// Job is the job as a worker would read it back from the queue.
	Job any
	// Connection is the connection the dispatch named, though the job
	// wasn't pushed there.
	Connection string
	Queue      string
	Delay      time.Duration
	// Chain holds the jobs chained after this one, in order. A batch in the
	// chain is a [Batched].
	Chain []any
	// Batch is the batch the job belongs to.
	Batch BatchID
}

// Batched is a batch that a [Recorder] recorded.
type Batched struct {
	ID   BatchID
	Name string
	// Jobs holds the batch's jobs as a worker would read them back. A
	// chain in the batch is a []any of its jobs.
	Jobs                 []any
	Then, Catch, Finally []any
	AllowFailures        bool
	Connection, Queue    string
}

// recorded hands the job to the fake, and reports whether the fake took
// it.
func (q *Queue) recorded(p *payload, value any, connection, queue string, delay time.Duration) bool {
	fake, ok := q.shared.fake.Get()
	if !ok || !fake.Records(value) {
		return false
	}
	job, err := q.readBack(p.Job, p.Data, value)
	if err != nil {
		panic(err)
	}
	fake.Record(Pushed{
		ID:         p.ID,
		Job:        job,
		Connection: connection,
		Queue:      queue,
		Delay:      delay,
		Chain:      q.readBackChain(p.Chain.Jobs),
		Batch:      p.Batch,
	})

	return true
}

func (q *Queue) readBackChain(links []link) []any {
	jobs := make([]any, 0, len(links))
	for _, l := range links {
		if l.Batch != nil {
			jobs = append(jobs, q.batched(l.Batch))
			continue
		}
		job, err := q.readBack(l.Job.Job, l.Job.Data, l.Job.value)
		if err != nil {
			panic(err)
		}
		jobs = append(jobs, job)
	}

	return jobs
}

func (q *Queue) batched(spec *batchSpec) Batched {
	values := func(callbacks []encoded) []any {
		out := make([]any, len(callbacks))
		for i, c := range callbacks {
			out[i] = c.value
		}

		return out
	}
	b := Batched{
		ID:            spec.ID,
		Name:          spec.Name,
		Then:          values(spec.Options.Then),
		Catch:         values(spec.Options.Catch),
		Finally:       values(spec.Options.Finally),
		AllowFailures: spec.Options.AllowFailures,
		Connection:    spec.Connection,
		Queue:         spec.Queue,
	}
	for _, member := range spec.Jobs {
		jobs := q.readBackChain(member.Jobs)
		if len(jobs) == 1 {
			b.Jobs = append(b.Jobs, jobs[0])
		} else {
			b.Jobs = append(b.Jobs, jobs)
		}
	}

	return b
}

// An UnknownJobError is a stored job whose name no job type has, such as a
// job whose type was renamed after it was queued. It fails for good.
type UnknownJobError struct {
	Job string
}

func (e *UnknownJobError) Error() string {
	return "queue: no job type is named " + e.Job + ": list it in laravel.Options.Jobs, or give the renamed type a JobName method that returns its old name"
}
