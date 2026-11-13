package process

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// outputLimit is how much of each output an error's message holds, from
// its end.
const outputLimit = 2000

// A Result is what a finished process wrote, and how it exited.
type Result struct {
	// Command is the command line that ran, as [Command.String] returns it.
	Command string
	// ExitCode is the exit code, or -1 when the process was killed by a
	// signal or timed out.
	ExitCode int
	// Output is standard output. It's empty for a [Runner.Quietly] process.
	Output string
	// ErrorOutput is standard error. It's empty for a [Runner.Quietly]
	// process.
	ErrorOutput string
}

// Successful reports whether the process exited with code 0.
func (r *Result) Successful() bool {
	return r.ExitCode == 0
}

// Failed reports whether the process exited with another code, or was
// killed.
func (r *Result) Failed() bool {
	return !r.Successful()
}

// EnsureSuccessful returns an [*ExitError] unless the process succeeded.
func (r *Result) EnsureSuccessful() error {
	if r.Failed() {
		return &ExitError{Result: r}
	}

	return nil
}

// An ExitError is the error of a process that failed, from
// [Result.EnsureSuccessful] or a runner set to [Runner.EnsureSuccessful].
// Its message names the command and its exit code, followed by the end of
// its output.
type ExitError struct {
	Result *Result
}

func (e *ExitError) Error() string {
	if e.Result.ExitCode < 0 {
		return fmt.Sprintf("process: `%s` was killed by a signal", e.Result.Command) + describe(e.Result)
	}

	return fmt.Sprintf("process: `%s` failed with exit code %d", e.Result.Command, e.Result.ExitCode) + describe(e.Result)
}

// A TimeoutError is the error of a process that ran past its
// [Runner.Timeout] or [Runner.IdleTimeout] and was killed. Its message
// names the command and the limit, followed by the end of its output.
type TimeoutError struct {
	// Result holds what the process wrote before it was killed. Its
	// ExitCode is -1.
	Result *Result
	// Timeout is the limit that the process ran past.
	Timeout time.Duration
	// Idle reports whether the process went too long without output,
	// rather than running too long.
	Idle bool
}

func (e *TimeoutError) Error() string {
	if e.Idle {
		return fmt.Sprintf("process: `%s` wrote no output for %s and was killed", e.Result.Command, e.Timeout) + describe(e.Result)
	}

	return fmt.Sprintf("process: `%s` ran past its timeout of %s and was killed", e.Result.Command, e.Timeout) + describe(e.Result)
}

// A StartError is the error of a process that couldn't start, such as a
// program that isn't installed. It wraps the error from os/exec, so
// errors.Is(err, exec.ErrNotFound) reports a missing program.
type StartError struct {
	// Command is the command line, as [Command.String] returns it.
	Command string
	// Dir is the directory the process was to start in.
	Dir string
	// Err is why it couldn't start.
	Err error
}

func (e *StartError) Error() string {
	return fmt.Sprintf("process: can't start `%s` in %s: %v", e.Command, e.Dir, e.Err)
}

func (e *StartError) Unwrap() error {
	return e.Err
}

// describe returns the end of a result's output and error output, for an
// error's message.
func describe(result *Result) string {
	var b strings.Builder
	for _, output := range []struct{ title, text string }{{"Output", result.Output}, {"Error output", result.ErrorOutput}} {
		text := strings.TrimRight(output.text, " \t\r\n")
		if text == "" {
			continue
		}
		if len(text) > outputLimit {
			start := len(text) - outputLimit
			for start < len(text) && !utf8.RuneStart(text[start]) {
				start++
			}
			text = "…" + text[start:]
		}
		fmt.Fprintf(&b, "\n\n%s:\n%s", output.title, text)
	}

	return b.String()
}
