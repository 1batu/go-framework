package process

import (
	"strings"
	"time"
)

// A Command is a process as the application ran it, with its options, for
// fakes and their assertions.
type Command struct {
	// Program is the program, such as git. It's empty for a shell command.
	Program string
	// Args are the arguments after the program, exactly as given.
	Args []string
	// Script is the command line of a shell command, run with
	// [Runner.Shell] or [Runner.StartShell], and empty otherwise.
	Script string
	// Dir is the working directory, resolved against the application's
	// base path.
	Dir string
	// Timeout is how long the process may run. Zero means no limit.
	Timeout time.Duration
	// IdleTimeout is how long the process may go without writing output.
	// Zero means no limit.
	IdleTimeout time.Duration
	// Env holds the variables set with [Runner.Env], not inherited ones.
	Env map[string]string
	// UnsetEnv are the inherited variables removed with [Runner.UnsetEnv].
	UnsetEnv []string
	// InheritEnv reports whether the process inherits the application's
	// environment.
	InheritEnv bool
	// Input is what the process receives on standard input.
	Input string
}

// String returns the command line: the program and its arguments quoted
// for a shell, such as ls -la 'my files', or a shell command's script as
// written. Fake patterns and assertions match against it.
func (c *Command) String() string {
	if c.Script != "" {
		return c.Script
	}

	words := make([]string, 0, 1+len(c.Args))
	for _, word := range append([]string{c.Program}, c.Args...) {
		words = append(words, quote(word))
	}

	return strings.Join(words, " ")
}

// quote returns word quoted for a POSIX shell when it holds anything
// beyond letters, digits, and @%+=:,./-_.
func quote(word string) string {
	if word == "" {
		return "''"
	}
	if !strings.ContainsFunc(word, unsafe) {
		return word
	}

	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

func unsafe(r rune) bool {
	return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%+=:,./-_", r))
}
