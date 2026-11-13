# Processes

- [Introduction](#introduction)
- [Running processes](#running-processes)
    - [Failed processes](#failed-processes)
    - [Shell commands](#shell-commands)
- [Process options](#process-options)
    - [Working directory](#working-directory)
    - [Timeouts](#timeouts)
    - [Environment variables](#environment-variables)
    - [Input](#input)
- [Reading output while a process runs](#process-output)
- [Starting processes](#starting-processes)
    - [Waiting for output](#waiting-for-output)
    - [Signals and stopping](#signals-and-stopping)
- [Concurrent processes](#concurrent-processes)
- [Logging](#logging)
- [Testing](#testing)
    - [Faking results](#faking-results)
    - [Faking failures](#faking-failures)
    - [Preventing stray processes](#preventing-stray-processes)
    - [Available assertions](#available-assertions)

<a name="introduction"></a>
## Introduction

Sometimes your application needs another program to do part of its work, such as `ffmpeg` to make a thumbnail of an uploaded video, or `git` to pull the latest code during a deploy. Laravel's `process` package runs the program and gives you its output and exit code. It stops a program that runs too long, and it stops the program when the request that started it goes away. In your tests, you may fake processes instead of running them.

The package is built on `os/exec`. Each process runs with the application's runner, which the context you run it with carries: a handler passes `r`, and a job, listener, or command passes the `ctx` it received. That's how your tests' [fakes](#testing) answer every process.

<a name="running-processes"></a>
## Running processes

To run a program and wait for it to finish, call `process.Run` with the context, the program, and its arguments. The program receives each argument exactly as you wrote it, with no shell in between. This handler shows the commit that the server is running:

```go
package deploys

import (
	"github.com/laravel/go-framework/process"
	"github.com/laravel/go-framework/web"
)

func Show(r *web.Request) *web.Response {
	res, err := process.Run(r, "git", "log", "-1", "--format=%h %s")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(res.Output)
}
```

A `*process.Result` describes what happened:

| Field or method | What it holds |
| --- | --- |
| `Command` | The command line, such as `git log -1 '--format=%h %s'` |
| `ExitCode` | The exit code, or `-1` when the process was killed |
| `Output` | Standard output |
| `ErrorOutput` | Standard error |
| `Successful()` | Whether the exit code is `0` |
| `Failed()` | Whether the process exited with another code, or was killed |
| `EnsureSuccessful()` | A `*process.ExitError` unless the process succeeded |

`Output` and `ErrorOutput` are strings, which hold binary data as well as text, so a program that writes an image works too. Convert the output with `[]byte(res.Output)` to save it.

<a name="failed-processes"></a>
### Failed processes

A non-zero exit code is a result, not an error. `grep` exits with `1` when nothing matches, for example, and your code may treat that as an answer. When a failure should stop your code, start with `EnsureSuccessful`. `Run` then returns a `*process.ExitError` when the process doesn't exit with `0`. This command pulls the latest code:

```go
package commands

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/process"
)

// Deploy pulls the latest code.
type Deploy struct{}

func (*Deploy) Name() string        { return "deploy" }
func (*Deploy) Description() string { return "Pull the latest code" }

func (*Deploy) Run(ctx context.Context, app *laravel.App, c *console.Console) error {
	_, err := process.EnsureSuccessful().Run(ctx, "git", "pull")

	return err
}
```

You may also call `res.EnsureSuccessful()` on a result you already have. The error's message names the command and its exit code, followed by the end of its output, so your logs show why the process failed:

```text
process: `git pull` failed with exit code 1

Error output:
fatal: not a git repository (or any of the parent directories): .git
```

These are the errors `Run` returns:

| Error | When |
| --- | --- |
| `*process.StartError` | The program couldn't start, such as when it isn't installed. It wraps the error from `os/exec`, so `errors.Is(err, exec.ErrNotFound)` reports a missing program |
| `*process.ExitError` | The process failed, with `EnsureSuccessful`. Its `Result` field holds the result |
| `*process.TimeoutError` | The process ran past its [timeout](#timeouts) and was killed |
| An error that wraps the context's error | The context ended first, such as when the client disconnected, and the process was killed. `errors.Is(err, context.Canceled)` reports it |

To handle particular failures, match the error with `errors.As`:

```go
res, err := process.EnsureSuccessful().Run(r, "convert", path, "thumbnail.png")

var failed *process.ExitError
switch {
case errors.Is(err, exec.ErrNotFound):
	return web.Text("ImageMagick isn't installed.").WithStatus(http.StatusServiceUnavailable)
case errors.As(err, &failed) && failed.Result.ExitCode == 1:
	return web.Text("That image can't be converted.").WithStatus(http.StatusUnprocessableEntity)
case err != nil:
	return web.Fail(err)
}
```

<a name="shell-commands"></a>
### Shell commands

When you need pipes, redirects, or globs, `Shell` runs a command line with the system's shell, `sh -c` on Unix and `cmd /C` on Windows:

```go
res, err := process.Shell(r, "cat storage/logs/*.log | grep -c ERROR")
```

> [!WARNING]
> Never build a shell command from user input. `Shell(ctx, "convert "+name+" thumbnail.png")` lets a crafted file name run commands of its own. Pass user input to `Run` as an argument instead, where it stays one argument whatever it contains.

<a name="process-options"></a>
## Process options

To change how a process runs, chain options before you call `Run`. Each option returns a new runner and leaves the one you called it on as it is, so a runner with options for one script is a template you may keep and run again:

```go
importer := process.Dir("scripts").
	Timeout(2*time.Minute).
	Env("IMPORT_PATH", "storage/imports")

users, err := importer.Run(ctx, "bash", "import.sh", "users")
posts, err := importer.Run(ctx, "bash", "import.sh", "posts")
```

<a name="working-directory"></a>
### Working directory

Processes start in your application's [base path](configuration.md). `Dir` sets another directory, relative to the base path unless you give an absolute path.

<a name="timeouts"></a>
### Timeouts

Laravel kills a process that runs longer than 60 seconds, and `Run` returns a `*process.TimeoutError`. You may change the limit with `Timeout`, or remove it with `Timeout(0)`. `IdleTimeout` kills a process that goes too long without writing any output, which catches a script stuck waiting on a network call even when you allow it to run for a long time:

```go
res, err := process.Timeout(10*time.Minute).
	IdleTimeout(30*time.Second).
	Run(ctx, "bash", "import.sh")
```

The error's `Result` holds what the process wrote before it was killed, and its `Idle` field tells you which limit it hit.

<a name="environment-variables"></a>
### Environment variables

Processes inherit your application's environment, including the values from your `.env` file. `Env` sets a variable, and `UnsetEnv` removes an inherited one:

```go
res, err := process.Env("IMPORT_PATH", "storage/imports").
	Env("BATCH_SIZE", "500").
	UnsetEnv("AWS_SECRET_ACCESS_KEY").
	Run(ctx, "bash", "import.sh")
```

When you run a program you don't fully trust, keep secrets such as `APP_KEY` away from it. `WithoutInheritingEnv` gives the process only the variables you set. Most programs need a `PATH` to find the programs they call, so set that too:

```go
res, err := process.WithoutInheritingEnv().
	Env("NODE_ENV", "production").
	Env("PATH", "/usr/local/bin:/usr/bin:/bin").
	Run(ctx, "node", "render.js")
```

<a name="input"></a>
### Input

`Input` writes to the process's standard input, then closes it. Without `Input`, standard input is empty, so a program that reads it gets no input rather than waiting for some:

```go
res, err := process.Input("Taylor\nAbigail\n").Run(r, "wc", "-l")
```

<a name="process-output"></a>
## Reading output while a process runs

A long build or import may take minutes, and you may want to show its progress as it goes, such as in a [console command](console.md). Give `Stdout` and `Stderr` a writer, and the runner writes the process's output to it as the process writes it. This command shows a build's output in the terminal:

```go
func (*Build) Run(ctx context.Context, app *laravel.App, c *console.Console) error {
	_, err := process.Stdout(c.Stdout()).
		Stderr(c.Stderr()).
		Timeout(10*time.Minute).
		EnsureSuccessful().
		Run(ctx, "npm", "run", "build")

	return err
}
```

The writer may be any `io.Writer`, such as a file. When you give the same writer to both, the runner writes to it from one goroutine at a time. A write that fails doesn't stop the process, and `Run` returns the error once the process finishes.

When a process writes more output than you want to keep in memory, such as a database dump that you write to a file, `Quietly` leaves it out of the result. The writers still receive all of it:

```go
dump, err := os.Create(config.From(ctx).App.StoragePath("backups", "database.sql"))
if err != nil {
	return err
}
defer dump.Close()

_, err = process.Stdout(dump).Quietly().Timeout(0).EnsureSuccessful().Run(ctx, "pg_dump", "forge")
```

<a name="starting-processes"></a>
## Starting processes

`Run` waits for the process to finish. When your code has other work to do in the meantime, `Start` starts the process and returns a `*process.Running` right away. Call `Wait` when you need the result:

```go
importing, err := process.Timeout(0).Start(ctx, "bash", "import.sh")
if err != nil {
	return err
}

// Do other work while the import runs...

res, err := importing.Wait()
```

The process stops when the context you give `Start` ends, so a process that a handler starts stops when the request ends. `PID` returns the operating system's process ID. `Done` returns a channel that's closed once the process has finished, which you may use in a `select`. `StartShell` starts a [shell command](#shell-commands).

<a name="waiting-for-output"></a>
### Waiting for output

Some programs keep running once they're ready, such as a server. `WaitUntil` passes each chunk of output to your function until it returns `true`, such as for the chunk where the server says it's listening. It returns `true` when a chunk matches, or `false` when the output ends first, which means the program exited before it was ready, or when the context ends:

```go
server, err := process.Timeout(0).Start(ctx, "node", "bootstrap/ssr/app.js")
if err != nil {
	return err
}

ready, cancel := context.WithTimeout(ctx, 10*time.Second)
defer cancel()

if !server.WaitUntil(ready, func(chunk string) bool { return strings.Contains(chunk, "Listening") }) {
	_, err := server.Stop(time.Second)
	return errors.Join(errors.New("the SSR server didn't start"), err)
}
```

`WaitUntil` sees the output from the moment the process started, so a server that says it's listening before you call `WaitUntil` still matches. A chunk is whatever the process wrote at once. It may hold part of a line or several lines, so match on short text, because text split across two chunks doesn't match.

<a name="signals-and-stopping"></a>
### Signals and stopping

To stop a process gracefully, call `Stop` with a grace period. On Unix, `Stop` sends the process `SIGTERM` so it can clean up, and kills it if it's still running when the grace period ends. On Windows, it kills the process at once. Like `Wait`, `Stop` returns the result:

```go
res, err := server.Stop(10 * time.Second)
```

On Unix, `Signal` sends any signal to the process:

```go
err := server.Signal(syscall.SIGUSR2)
```

On Unix, each process leads its own process group. Signals, stopping, timeouts, and the end of the context reach the whole group, so they also stop the programs the process started, such as the programs a shell command runs. Programs that the process leaves running in the background after it exits on its own keep running.

<a name="concurrent-processes"></a>
## Concurrent processes

To run several processes at once and wait for all of them, run each in its own goroutine. The runner is safe to use from several goroutines:

```go
var users, posts *process.Result
var usersErr, postsErr error
var imports sync.WaitGroup
imports.Go(func() {
	users, usersErr = process.EnsureSuccessful().Run(ctx, "bash", "import-users.sh")
})
imports.Go(func() {
	posts, postsErr = process.EnsureSuccessful().Run(ctx, "bash", "import-posts.sh")
})
imports.Wait()

if err := errors.Join(usersErr, postsErr); err != nil {
	return err
}
```

To stop the others when one fails, run them with a context you cancel, and cancel it when a process returns an error.

<a name="logging"></a>
## Logging

Each process logs a `debug` line once it finishes, with its program, `exit_code`, and `duration_ms`. To see these lines, set `LOG_LEVEL=debug`. The line leaves out the arguments, where passwords and tokens often appear.

<a name="testing"></a>
## Testing

A test shouldn't depend on `ffmpeg` being installed or change your Git checkout. `processtest.New` returns a fake that records your application's processes instead of running them, and you give it to `tests.New`. By default, every process gets an empty, successful result:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/processtest"

	"app/tests"
)

func TestImportingRunsTheScript(t *testing.T) {
	processes := processtest.New(t)
	client := tests.New(t, processes)

	client.Post("/imports", nil).AssertOK()

	processes.AssertRan("bash import.sh")
}
```

Each application has its own fake, so tests that run in parallel never share one. The fake also answers processes that your test runs itself with `client.Context()`, such as by calling a job's `Handle` or a function of your own.

> [!NOTE]
> The [scheduler](scheduling.md) runs its `Exec` and `Shell` tasks without the `process` package, so a process fake doesn't cover them.

<a name="faking-results"></a>
### Faking results

To fake the commands that match a pattern, pass the pattern to `Respond`, where `*` matches anything. A pattern matches the whole command line, such as `git status` for `Run(ctx, "git", "status")`, and the first matching pattern answers. A `processtest.Result` is the result to give, `processtest.NewSequence` gives results in turn for successive runs, and `processtest.AnswerFunc` receives the command and returns an answer:

```go
processes := processtest.New(t).
	Respond("git rev-parse *", processtest.Result{Output: "a1b2c3\n"}).
	Respond("bash import.sh", processtest.Result{Output: "Importing...\n", ErrorOutput: "No such file\n", ExitCode: 1}).
	Respond("ls *", processtest.NewSequence(processtest.Result{Output: "first\n"}, processtest.Result{Output: "second\n"})).
	Respond("wc -l", processtest.AnswerFunc(func(cmd *process.Command) processtest.Answer {
		return processtest.Result{Output: fmt.Sprintf("%d\n", strings.Count(cmd.Input, "\n"))}
	}))
```

A faked failure behaves like a real one: the result's `Failed()` is `true`, and `EnsureSuccessful` returns a `*process.ExitError`. Once a sequence runs out, the next run fails with `process.ErrNotFaked`, unless you give it an answer for `WhenEmpty`. Faked output reaches the `Stdout` and `Stderr` writers and `WaitUntil` one line at a time, so your tests see the same chunks every time.

<a name="faking-failures"></a>
### Faking failures

To test a process that fails to run, use `processtest.TimedOut` or `processtest.FailedToStart`. `TimedOut` makes the run fail with a `*process.TimeoutError` whose result holds the output you give it. `FailedToStart` makes it fail with a `*process.StartError` that wraps the error you give it, such as `exec.ErrNotFound` for a program that isn't installed:

```go
processes := processtest.New(t).
	Respond("ffmpeg *", processtest.TimedOut(processtest.Result{Output: "frame=120\n"})).
	Respond("convert *", processtest.FailedToStart(exec.ErrNotFound)).
	Respond("rsync *", processtest.NewSequence(processtest.TimedOut(processtest.Result{}), processtest.Result{}))
```

A sequence, as with `rsync` above, lets you test code that retries.

<a name="preventing-stray-processes"></a>
### Preventing stray processes

A process that no pattern matches gets an empty, successful result. To make sure your test fakes every process it expects, call `PreventStrayProcesses`. A process that no pattern matches then fails with `process.ErrNotFaked`, in an error that names its command:

```go
processes := processtest.New(t).
	Respond("git *", processtest.Result{}).
	PreventStrayProcesses()
```

<a name="available-assertions"></a>
### Available assertions

These assertions match exact command lines:

```go
processes.AssertRan("git pull")
processes.AssertRanTimes("git pull", 1)
processes.AssertNotRan("git push")
processes.AssertRanInOrder("git pull", "bash import.sh")
processes.AssertNothingRan()
```

`AssertRanWhere` takes a function that receives each `*process.Command`, and passes when the function returns `true` for one of them. A command has the process's `Program`, `Args`, `Script` for a shell command, `Dir`, `Timeout`, `IdleTimeout`, the `Env` variables you set, and `Input`. Its `String` method returns the command line:

```go
processes.AssertRanWhere(func(cmd *process.Command) bool {
	return cmd.String() == "bash import.sh" && cmd.Timeout == 5*time.Minute
})
```

A command line quotes an argument that contains spaces, as in `convert 'my photo.png' thumbnail.png`. To check arguments exactly as your code passed them, compare `Program` and `Args`:

```go
processes.AssertRanWhere(func(cmd *process.Command) bool {
	return cmd.Program == "convert" && slices.Equal(cmd.Args, []string{"my photo.png", "thumbnail.png"})
})
```

For other checks, `Ran()` returns every command that ran, in order.
