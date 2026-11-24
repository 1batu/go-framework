package workflow

// RunCompleted is dispatched when a workflow's Handle returns successfully.
// Listeners receive the context values the run started with.
type RunCompleted struct {
	RunID    RunID
	Workflow string
}

// RunFailed is dispatched after a run fails for good and the workflow's
// Failed method has run. The failure is also reported to the application's
// error reporting.
type RunFailed struct {
	RunID    RunID
	Workflow string
	Err      error
}

// RunCancelled is dispatched when [Cancel] or workflow:cancel cancels a run.
type RunCancelled struct {
	RunID    RunID
	Workflow string
	// Reason is why the run was cancelled, or empty.
	Reason string
}
