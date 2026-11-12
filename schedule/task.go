package schedule

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// What a task runs.
type kind int

const (
	runFunc kind = iota
	runCommand
	runProgram
	runShell
	runJob
)

// A Task is one scheduled function, command, program, shell command, or
// job. [Schedule]'s methods return one, and its methods set when and how it
// runs, and return the task, so they chain:
//
//	s.Command("emails:send").Weekdays().At("08:00").WithoutOverlapping()
//
// A task runs every minute unless a frequency says otherwise. A task that
// can't run, such as one with a time that isn't a time, stops the
// application from starting.
type Task struct {
	kind kind
	// name is the task's name in schedule:list, events, and the log: the
	// name it was given, or else its command line or job type.
	name    string
	named   bool
	command string
	args    []string
	run     func(ctx context.Context) error
	job     any

	fields   [5]string
	timezone string
	location *time.Location
	repeat   time.Duration

	sequential   bool
	onOneRunner  bool
	overlapFor   time.Duration
	environments []string
	windows      []window
	when, skip   []func(ctx context.Context) (bool, error)

	before []func(ctx context.Context) error
	after  []hook

	output       string
	appendOutput bool

	// invalid is the first mistake in the task's definition.
	invalid string
}

type hook struct {
	on  func(succeeded bool) bool
	run func(ctx context.Context, result Result) error
}

func newTask(kind kind, name string) *Task {
	return &Task{kind: kind, name: name, fields: [5]string{"*", "*", "*", "*", "*"}, location: time.UTC}
}

func (t *Task) fail(format string, args ...any) *Task {
	if t.invalid == "" {
		t.invalid = fmt.Sprintf(format, args...)
	}

	return t
}

// Name names the task for schedule:list, events, and the log, in place of
// its command line or job type.
func (t *Task) Name(name string) *Task {
	t.name, t.named = name, true

	return t
}

// Timezone reads the task's times in the named time zone, such as
// America/Chicago, rather than UTC. A day with a change of daylight saving
// time may run a task twice or skip it, so prefer UTC for tasks that run in
// the small hours.
func (t *Task) Timezone(name string) *Task {
	location, err := time.LoadLocation(name)
	if err != nil {
		return t.fail("the time zone %q isn't one this system knows: %v", name, err)
	}
	t.timezone, t.location = name, location

	return t
}

// Sequential makes the tasks scheduled after this one wait for it, and its
// hooks, to finish before they start. It doesn't wait for the tasks
// scheduled before it.
func (t *Task) Sequential() *Task {
	t.sequential = true

	return t
}

// OnOneRunner runs the task, and its repeats within the minute, on only one
// of the servers that run the scheduler each minute. The first to reach the
// task takes a lock in the application's cache for the minute, and the
// others skip it, so every server must share a cache store, such as the
// database store. It doesn't stop a run from overlapping the next minute's:
// add [Task.WithoutOverlapping] for that.
//
// Servers tell tasks apart by their name, schedule, and command line, so a
// function or job type scheduled more than once with different values
// needs a name of its own for each task.
func (t *Task) OnOneRunner() *Task {
	t.onOneRunner = true

	return t
}

// WithoutOverlapping skips a run while the task's previous run is still in
// progress. The run holds a lock in the application's cache, which expires
// after 24 hours in case a crash leaves it behind, and which
// schedule:clear-cache releases.
func (t *Task) WithoutOverlapping() *Task {
	return t.WithoutOverlappingFor(24 * time.Hour)
}

// WithoutOverlappingFor skips a run while the previous one is in progress,
// as [Task.WithoutOverlapping] does, with a lock that expires after d. Pick
// a d longer than the task's longest run: once the lock expires, another
// run may start.
func (t *Task) WithoutOverlappingFor(d time.Duration) *Task {
	if d <= 0 {
		return t.fail("the overlap lock needs a lifetime longer than zero, but it was given %s", d)
	}
	t.overlapFor = d

	return t
}

// Environments runs the task only in these environments, as APP_ENV names
// them, such as "staging" and "production".
func (t *Task) Environments(environments ...string) *Task {
	t.environments = environments

	return t
}

// Between runs the task only from start to end, such as "08:00" and
// "17:00", both included. The window may cross midnight, such as "23:00"
// to "04:00".
func (t *Task) Between(start, end string) *Task {
	return t.window(start, end, true)
}

// UnlessBetween skips the task from start to end, both included, as
// [Task.Between] reads them.
func (t *Task) UnlessBetween(start, end string) *Task {
	return t.window(start, end, false)
}

func (t *Task) window(start, end string, inside bool) *Task {
	from, err := parseTime(start)
	if err != nil {
		return t.fail("%v", err)
	}
	to, err := parseTime(end)
	if err != nil {
		return t.fail("%v", err)
	}
	t.windows = append(t.windows, window{from, to, inside})

	return t
}

// When runs the task only when check reports true. Every When check must
// pass, and an error fails the task.
func (t *Task) When(check func(ctx context.Context) (bool, error)) *Task {
	t.when = append(t.when, check)

	return t
}

// Skip skips the task when check reports true. Skip checks run after the
// When checks, and an error fails the task.
func (t *Task) Skip(check func(ctx context.Context) (bool, error)) *Task {
	t.skip = append(t.skip, check)

	return t
}

// Before runs a function before the task. Its error fails the task, which
// then doesn't run.
func (t *Task) Before(run func(ctx context.Context) error) *Task {
	t.before = append(t.before, run)

	return t
}

// After runs a function once the task has run, whether it succeeded or
// failed. Hooks run in the order they were added, and one's error doesn't
// stop the next.
func (t *Task) After(run func(ctx context.Context, result Result) error) *Task {
	t.after = append(t.after, hook{func(bool) bool { return true }, run})

	return t
}

// OnSuccess runs a function once the task has succeeded, as [Task.After]
// does.
func (t *Task) OnSuccess(run func(ctx context.Context, result Result) error) *Task {
	t.after = append(t.after, hook{func(succeeded bool) bool { return succeeded }, run})

	return t
}

// OnFailure runs a function once the task has failed, as [Task.After]
// does.
func (t *Task) OnFailure(run func(ctx context.Context, result Result) error) *Task {
	t.after = append(t.after, hook{func(succeeded bool) bool { return !succeeded }, run})

	return t
}

// SendOutputTo writes what a command, program, or shell command prints to
// the file at path, replacing what the file held. A relative path starts at
// the application's base path, and the file's directory must exist. The
// scheduler otherwise discards the output.
func (t *Task) SendOutputTo(path string) *Task {
	t.output, t.appendOutput = path, false

	return t
}

// AppendOutputTo adds what a command, program, or shell command prints to
// the end of the file at path, as [Task.SendOutputTo] does.
func (t *Task) AppendOutputTo(path string) *Task {
	t.output, t.appendOutput = path, true

	return t
}

// check returns the first reason the task can't run.
func (t *Task) check(commands []string) error {
	problem := t.invalid
	switch {
	case problem != "":
	case t.kind == runFunc && t.name == "":
		problem = "a function needs a name"
	case (t.kind == runFunc || t.kind == runJob) && t.output != "":
		problem = "only commands, programs, and shell commands have output to send to a file: log from a function or job instead"
	case t.kind == runCommand && strings.HasPrefix(t.command, "schedule:"):
		problem = "the scheduler's commands can't be scheduled"
	case t.kind == runCommand && !contains(commands, t.command):
		problem = fmt.Sprintf("the application has no command named %s", t.command)
	}
	if problem == "" {
		if _, err := parseExpression(t.expression()); err != nil {
			problem = err.Error()
		}
	}
	if problem != "" {
		return fmt.Errorf("schedule: the task %s: %s", t.name, problem)
	}

	return nil
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}

	return false
}

func (t *Task) expression() string {
	return strings.Join(t.fields[:], " ")
}

// parsed returns the task's expression, which check has parsed before.
func (t *Task) parsed() expression {
	e, _ := parseExpression(t.expression())

	return e
}

// due reports whether the task runs in the minute that starts at minute.
func (t *Task) due(minute time.Time, environment string) bool {
	if len(t.environments) > 0 && !contains(t.environments, environment) {
		return false
	}

	return t.parsed().matches(minute.In(t.location))
}

// next returns when the task runs next after now, counting its repeats in
// the current minute.
func (t *Task) next(now time.Time) (time.Time, bool) {
	e := t.parsed()
	if t.repeat > 0 && e.matches(now.In(t.location)) {
		if next := now.Truncate(t.repeat).Add(t.repeat); next.Before(now.Truncate(time.Minute).Add(time.Minute)) {
			return next.In(t.location), true
		}
	}

	return e.next(now, t.location)
}

// lockName is the name of the task's locks, which every server must work
// out the same way for the same task.
func (t *Task) lockName() string {
	hash := sha256.New()
	write := func(value string) {
		binary.Write(hash, binary.BigEndian, uint64(len(value)))
		hash.Write([]byte(value))
	}
	write(t.expression())
	write(t.timezone)
	write(t.repeat.String())
	write(t.name)
	write(fmt.Sprint(t.kind))
	write(t.command)
	for _, arg := range t.args {
		write(arg)
	}

	return "framework/schedule-" + hex.EncodeToString(hash.Sum(nil))
}

func (t *Task) info() TaskInfo {
	return TaskInfo{
		Name: t.name, Command: t.command, Args: t.args, Expression: t.expression(), Timezone: t.location.String(),
		Repeat: t.repeat, Environments: t.environments, OnOneRunner: t.onOneRunner,
	}
}

// A window is a span of the day that Between or UnlessBetween names.
type window struct {
	start, end int
	inside     bool
}

// admits reports whether the minute, in the task's location, is one the
// window lets the task run in.
func (w window) admits(minute time.Time) bool {
	at := minute.Hour()*60 + minute.Minute()
	within := w.start <= at && at <= w.end
	if w.start > w.end {
		within = at >= w.start || at <= w.end
	}

	return within == w.inside
}

// parseTime returns a time of day such as 13:00 as minutes after midnight.
func parseTime(text string) (int, error) {
	at, err := time.Parse("15:04", text)
	if err != nil {
		return 0, fmt.Errorf("the time %q isn't a time of day such as 13:00", text)
	}

	return at.Hour()*60 + at.Minute(), nil
}
