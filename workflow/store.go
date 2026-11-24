package workflow

import (
	"context"
	"maps"
	"time"
)

// A Store keeps workflow runs: their input, their journal, and the values
// they wait for. Laravel replays runs, retries their steps, encodes their
// values, and dispatches their jobs, so a store only keeps runs. It saves
// inputs, outputs, and resume values as the JSON text it receives.
//
// Each token has a list of the values that resumes gave it, numbered from 1
// in the order they arrived. A run reads the list by number: a wait reads
// value 1, and an inbox reads values 1, 2, 3, and so on. Reading doesn't
// remove a value, so several runs may read one token, and a run that
// crashed after reading a value reads it again.
//
// A store makes three operations atomic. Every other operation is a plain
// write:
//
//   - Of two [Store.Claim] calls for one run, only one gets the lease.
//   - Two [Store.Resume] calls for one token give their values different
//     numbers.
//   - A [Store.Wait] and a [Store.Resume] for one token can't miss each
//     other: either the resume returns the run that waits, or the wait
//     returns the value.
//
// A store reads the time for its leases from the system's clock, so a test
// that moves the application's clock doesn't end a lease. Run
// workflowtest.StoreContract against a store of your own to check that it keeps
// this contract.
type Store interface {
	// Create saves a new run as [Pending], as [NewRecord] builds it. When
	// run.Unique is set and an unfinished run already holds that key, it
	// saves nothing and returns that run's ID. Of two calls with one key,
	// only one may save its run. A run holds its key until it completes,
	// fails, or is cancelled.
	Create(ctx context.Context, run NewRun) (existing RunID, err error)
	// Claim takes the run's lease for lease, marks the run [Running], and
	// returns it with its entries. A lease that has run out counts as given
	// up. Of two calls for one run, only one may claim it.
	Claim(ctx context.Context, id RunID, lease time.Duration) (Claim, error)
	// Record saves an entry, in place of the run's entry of the same kind
	// and name. It reports false when the run isn't [Running], such as
	// after a cancel, and the run then stops before its next step.
	Record(ctx context.Context, id RunID, entry Entry) (bool, error)
	// Wait notes that the run waits for the token's value numbered number,
	// and returns that value when it has arrived. A run that gets its value
	// no longer waits for the token. A run waits for one value of a token
	// at a time, so a later Wait for the same token replaces the number it
	// waits for.
	Wait(ctx context.Context, id RunID, token string, number int) (value string, ok bool, err error)
	// StopWaiting notes that the run no longer waits for token, because its
	// wait timed out.
	StopWaiting(ctx context.Context, id RunID, token string) error
	// Resume adds value to the end of the token's list, numbered one past
	// the last, and returns the runs that wait for that number, which the
	// value answers. A run that an earlier value answered isn't returned
	// again, so a second resume reports [ResumeKept]. A wait's number is
	// always past the values that had arrived when it began. The
	// store keeps the value while a run that has waited for the token
	// remembers the token, and otherwise until PruneResumes deletes it.
	Resume(ctx context.Context, token, value string) ([]RunID, error)
	// Waiting returns the runs that wait for a value of token now, in the
	// order of their IDs.
	Waiting(ctx context.Context, token string) ([]RunID, error)
	// SetAttributes replaces the run's attributes.
	SetAttributes(ctx context.Context, id RunID, attributes map[string]string) error
	// Renew extends the run's lease to lease from now, while an advance is
	// still running. It reports false when the run isn't [Running].
	Renew(ctx context.Context, id RunID, lease time.Duration) (bool, error)
	// Release saves how an advance ended at now, as [RunRecord.End] applies
	// it, and gives up the lease. A run that ends no longer waits, and gives
	// up its unique key. A failed run remembers the tokens it waited for,
	// so a retry continues reading where it stopped, and a completed run
	// forgets them. The store deletes the values of each token that no
	// other run remembers. A run with Purge set loses its data when it
	// completes or fails, its entries lose their outputs and errors, and it
	// forgets its tokens even when it failed, since it can't be retried.
	// Release reports false, and saves nothing, when the run isn't
	// [Running].
	Release(ctx context.Context, id RunID, outcome Outcome, now time.Time) (bool, error)
	// Find returns the run with the ID, and false when no run has it.
	Find(ctx context.Context, id RunID) (RunRecord, bool, error)
	// Entries returns the run's entries, in the order the run first reached
	// them.
	Entries(ctx context.Context, id RunID) ([]Entry, error)
	// List returns the runs that filter selects, newest first.
	List(ctx context.Context, filter Filter) ([]RunRecord, error)
	// Cancel marks an unfinished run [Cancelled] with the reason, finished
	// at now, as [RunRecord.Cancel] applies it, and gives up its unique key.
	// The run forgets its tokens, and loses its data when Purge is set. It
	// reports false when the run doesn't exist or has ended.
	Cancel(ctx context.Context, id RunID, reason string, now time.Time) (bool, error)
	// Retry marks a failed run [Pending] again, due at now, without its
	// error and without its failed entries. It reports false when the run
	// hasn't failed or has lost its data.
	Retry(ctx context.Context, id RunID, now time.Time) (bool, error)
	// Overdue returns the runs that should have advanced by now and
	// haven't: pending and waiting runs whose WakeAt has passed, waiting
	// runs whose wait a resume has answered, and running runs whose lease
	// has run out.
	Overdue(ctx context.Context, now time.Time) ([]RunRecord, error)
	// Prune deletes the runs that finished before before, with their
	// entries, forgets the tokens they waited for, and returns how many
	// runs it deleted.
	Prune(ctx context.Context, before time.Time) (int64, error)
	// PruneResumes deletes the values that arrived before before for tokens
	// that no run remembers, and returns how many it deleted.
	PruneResumes(ctx context.Context, before time.Time) (int64, error)
}

// A NewRun is a run to save, which [Store.Create] receives.
type NewRun struct {
	// ID is the run's ID.
	ID RunID
	// Workflow is the workflow's registered name.
	Workflow string
	// Input is the workflow struct, as JSON.
	Input string
	// Context is the context values the run started with, as JSON, which
	// every advance restores.
	Context string
	// Connection is the queue connection the run's jobs use.
	Connection string
	// Queue is the queue the run's jobs join.
	Queue string
	// CreatedAt is when the run started.
	CreatedAt time.Time
	// WakeAt is when the run may first advance.
	WakeAt time.Time
	// Attributes are the labels the run started with.
	Attributes map[string]string
	// Unique is a key that no other unfinished run may hold, or empty.
	Unique string
	// Purge deletes the run's data when it finishes.
	Purge bool
}

// A RunRecord is a run as a store keeps it, without its entries.
type RunRecord struct {
	ID         RunID
	Workflow   string
	Input      string
	Context    string
	Connection string
	Queue      string
	Status     Status
	// Output is what the workflow returned, as JSON, once the run has
	// completed, or empty.
	Output string
	// Error is the error the run failed with, or the reason it was
	// cancelled, or empty.
	Error string
	// WakeAt is when the run next has something to do, or the zero time
	// when only a resume moves it on.
	WakeAt     time.Time
	CreatedAt  time.Time
	FinishedAt time.Time
	Attributes map[string]string
	// Purge deletes the run's data when it finishes. Once a run with Purge
	// set has finished, its input, context, output, and error are gone, and
	// so are its entries' outputs and errors.
	Purge bool
}

// PurgedInput is what a purged run's input reads as.
const PurgedInput = "null"

// purgedContext is what a purged run's context reads as.
const purgedContext = "{}"

// NewRecord returns the pending record that [Store.Create] saves for run.
func NewRecord(run NewRun) RunRecord {
	return RunRecord{
		ID:         run.ID,
		Workflow:   run.Workflow,
		Input:      run.Input,
		Context:    run.Context,
		Connection: run.Connection,
		Queue:      run.Queue,
		Status:     Pending,
		WakeAt:     run.WakeAt,
		CreatedAt:  run.CreatedAt,
		Attributes: maps.Clone(run.Attributes),
		Purge:      run.Purge,
	}
}

// End applies how an advance ended at now, as [Store.Release] saves it. A
// run that finishes with Purge set loses its data.
func (r *RunRecord) End(outcome Outcome, now time.Time) {
	switch outcome.Status {
	case Completed:
		r.Status, r.Output, r.WakeAt, r.FinishedAt = Completed, outcome.Output, time.Time{}, now
	case Failed:
		r.Status, r.Error, r.WakeAt, r.FinishedAt = Failed, outcome.Error, time.Time{}, now
	default:
		r.Status, r.WakeAt = Waiting, outcome.WakeAt
	}
	if r.Purge && r.Status.Ended() {
		r.forgetData()
	}
}

// Cancel marks the run [Cancelled] at now with the reason, as
// [Store.Cancel] saves it. A run with Purge set loses its data but keeps
// the reason.
func (r *RunRecord) Cancel(reason string, now time.Time) {
	r.Status, r.WakeAt, r.FinishedAt = Cancelled, time.Time{}, now
	if r.Purge {
		r.forgetData()
	}
	r.Error = reason
}

func (r *RunRecord) forgetData() {
	r.Input, r.Context, r.Output, r.Error = PurgedInput, purgedContext, "", ""
}

// A Kind is what a journal entry records.
type Kind string

const (
	// KindStep is a step, from [Run.Step], [Run.Do], or [Run.Go].
	KindStep Kind = "step"
	// KindSleep is a sleep, from [Run.Sleep] or [Run.SleepUntil].
	KindSleep Kind = "sleep"
	// KindWait is a wait for a token, from [Run.WaitFor] or
	// [Run.WaitWithin].
	KindWait Kind = "wait"
	// KindInbox is one read of an inbox. Its name is the token and the
	// read's number, as in expenses.7.votes #2.
	KindInbox Kind = "inbox"
)

// An Entry is one line of a run's journal: a step, a sleep, a wait, or an
// inbox read, and how far it has come. A run's entries differ by their kind
// and name.
type Entry struct {
	Kind Kind
	// Name is the step's or sleep's name, the wait's token, or the inbox's
	// token and the read's number.
	Name string
	// Status is [Pending], [Completed], or [Failed]. A pending step is
	// running or will be tried again, a pending sleep hasn't ended, and a
	// pending wait hasn't been resumed.
	Status Status
	// Tries is how many times the step has been tried.
	Tries int
	// Output is what the step returned or the value that resumed the wait,
	// as JSON, or empty. A wait that timed out has none.
	Output string
	// Error is the error from the step's last failed try, or empty.
	Error string
	// WakeAt is when the sleep ends, the wait times out, or the step is
	// tried again, or the zero time.
	WakeAt time.Time
	// StartedAt is when the run first reached the entry.
	StartedAt time.Time
	// FinishedAt is when the entry completed or failed, or the zero time.
	FinishedAt time.Time
}

// A ClaimState is what [Store.Claim] found.
type ClaimState int

const (
	// Claimed means the caller holds the run's lease, and the run is now
	// [Running].
	Claimed ClaimState = iota + 1
	// Held means another caller holds the run's lease.
	Held
	// Ended means the run doesn't exist or has completed, failed, or been
	// cancelled.
	Ended
)

// A Claim is what [Store.Claim] found, with the run and its entries when it
// was claimed.
type Claim struct {
	State   ClaimState
	Run     RunRecord
	Entries []Entry
}

// An Outcome is how an advance of a run ended, which [Store.Release] saves.
type Outcome struct {
	// Status is [Waiting] when the run sleeps, waits for a token, or waits
	// to try a step again; [Completed] when the workflow returned; and
	// [Failed] when it failed.
	Status Status
	// WakeAt is when a waiting run next has something to do, or the zero
	// time when only a resume moves it on.
	WakeAt time.Time
	// Output is what a completed workflow returned, as JSON.
	Output string
	// Error is the error a failed workflow failed with.
	Error string
}

// A Filter selects the runs that [Store.List] returns.
type Filter struct {
	// Status selects runs with this status, or every status when empty.
	Status Status
	// Workflow selects runs of the workflow with this registered name, or
	// of every workflow when empty.
	Workflow string
	// Attributes selects runs with every one of these attributes.
	Attributes map[string]string
	// Limit is the most runs to return. Zero means no limit.
	Limit int
}

// Matches reports whether the run matches the filter's status, workflow,
// and attributes.
func (f Filter) Matches(run RunRecord) bool {
	if f.Status != "" && run.Status != f.Status || f.Workflow != "" && run.Workflow != f.Workflow {
		return false
	}
	for name, value := range f.Attributes {
		if got, ok := run.Attributes[name]; !ok || got != value {
			return false
		}
	}

	return true
}
