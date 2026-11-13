package process

import (
	"context"
	"io"
	"time"
)

// application returns a runner that runs with the runner of the application
// that each run's ctx carries.
func application() *Runner {
	return &Runner{app: true}
}

// Run runs a program with these arguments with the runner of the
// application that ctx carries, as [Runner.Run] does:
//
//	res, err := process.Run(r, "git", "log", "-1", "--format=%h")
//
// It panics when ctx doesn't carry the application.
func Run(ctx context.Context, program string, args ...string) (*Result, error) {
	return application().Run(ctx, program, args...)
}

// Shell runs a command line with the system's shell, with the runner of the
// application that ctx carries, as [Runner.Shell] does.
func Shell(ctx context.Context, script string) (*Result, error) {
	return application().Shell(ctx, script)
}

// Start starts a program with these arguments with the runner of the
// application that ctx carries, as [Runner.Start] does.
func Start(ctx context.Context, program string, args ...string) (*Running, error) {
	return application().Start(ctx, program, args...)
}

// StartShell starts a command line with the system's shell, with the runner
// of the application that ctx carries, as [Runner.StartShell] does.
func StartShell(ctx context.Context, script string) (*Running, error) {
	return application().StartShell(ctx, script)
}

// Dir starts a runner of the application's with [Runner.Dir].
func Dir(dir string) *Runner {
	return application().Dir(dir)
}

// Timeout starts a runner of the application's with [Runner.Timeout].
func Timeout(timeout time.Duration) *Runner {
	return application().Timeout(timeout)
}

// IdleTimeout starts a runner of the application's with
// [Runner.IdleTimeout].
func IdleTimeout(timeout time.Duration) *Runner {
	return application().IdleTimeout(timeout)
}

// Env starts a runner of the application's with [Runner.Env].
func Env(name, value string) *Runner {
	return application().Env(name, value)
}

// UnsetEnv starts a runner of the application's with [Runner.UnsetEnv].
func UnsetEnv(name string) *Runner {
	return application().UnsetEnv(name)
}

// WithoutInheritingEnv starts a runner of the application's with
// [Runner.WithoutInheritingEnv].
func WithoutInheritingEnv() *Runner {
	return application().WithoutInheritingEnv()
}

// Input starts a runner of the application's with [Runner.Input].
func Input(input string) *Runner {
	return application().Input(input)
}

// Stdout starts a runner of the application's with [Runner.Stdout].
func Stdout(w io.Writer) *Runner {
	return application().Stdout(w)
}

// Stderr starts a runner of the application's with [Runner.Stderr].
func Stderr(w io.Writer) *Runner {
	return application().Stderr(w)
}

// Quietly starts a runner of the application's with [Runner.Quietly].
func Quietly() *Runner {
	return application().Quietly()
}

// EnsureSuccessful starts a runner of the application's with
// [Runner.EnsureSuccessful].
func EnsureSuccessful() *Runner {
	return application().EnsureSuccessful()
}
