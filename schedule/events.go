package schedule

import "time"

// TaskInfo describes a scheduled task, as events and hooks report it.
type TaskInfo struct {
	// Name is the name the task was given, or else its command line or
	// its job's type.
	Name string
	// Command is the command's name, the program, or the shell command
	// line. It is empty for a function or a job.
	Command string
	// Args are the arguments after the command or the program.
	Args []string
	// Expression is the task's five-field cron expression.
	Expression string
	// Timezone is the time zone the expression is read in, such as UTC.
	Timezone string
	// Repeat is how often the task repeats within each minute it runs in,
	// or 0 for a task that runs once.
	Repeat time.Duration
	// Environments are the only environments the task runs in. None means
	// every environment.
	Environments []string
	// OnOneRunner reports whether only one server runs the task each
	// minute.
	OnOneRunner bool
}

// Result is how a run of a task ended, which the task's After, OnSuccess,
// and OnFailure hooks receive.
type Result struct {
	// Task is the task that ran.
	Task TaskInfo
	// ExitCode is the status a command or program exited with, and 0 for
	// a function or job that succeeded. It is -1 when a signal ended the
	// process, or a function or job failed.
	ExitCode int
	// Err is why the task failed, or nil. A command or program that exits
	// with a status other than 0 fails. In [TaskFinished], it is also a
	// hook's error.
	Err error
	// Duration is how long the Before hooks and the task took.
	Duration time.Duration
	// Output is the path of the file that the task's output went to, with
	// a relative path joined to the application's base path, or "".
	Output string
}

// Succeeded reports whether the task ran without an error.
func (r Result) Succeeded() bool {
	return r.Err == nil
}

// TaskStarting is dispatched just before a task's Before hooks and the task
// run.
type TaskStarting struct {
	Task TaskInfo
}

// TaskFinished is dispatched once a task and its hooks have run, whether or
// not the task succeeded.
type TaskFinished struct {
	Result Result
}

// TaskSkipped is dispatched when a task that is due doesn't run, because a
// When or Skip check, another server's [Task.OnOneRunner] lock, or an
// earlier run's [Task.WithoutOverlapping] lock stopped it.
type TaskSkipped struct {
	Task TaskInfo
}

// TaskFailed is dispatched when a task, one of its checks or hooks, or one
// of its locks fails. A task that fails dispatches [TaskFinished] first.
type TaskFailed struct {
	Result Result
}
