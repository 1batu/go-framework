package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// An Env reads environment variables: the process's, then those a .env file
// sets, or a fixed set in tests.
//
// A variable that's set to an invalid value doesn't fail where it's read. The
// read returns its fallback and the Env records the problem, so [Env.Err]
// reports every problem at once, at startup:
//
//	env := config.NewEnv(map[string]string{"SESSION_LIFETIME": "60", "APP_DEBUG": "maybe"})
//
//	env.Int("SESSION_LIFETIME", 120) // 60
//	env.Bool("APP_DEBUG", false)     // false
//	env.Err()                        // config: APP_DEBUG is set to "maybe", ...
//
// A variable that is empty, or set to null, (null), empty, or (empty), counts
// as unset.
type Env struct {
	vars   map[string]string
	dotenv map[string]string

	problems []error
	reported map[string]bool
}

// NewEnv returns an Env that holds only vars, for tests.
func NewEnv(vars map[string]string) *Env {
	return &Env{vars: vars}
}

// ReadEnv returns the process's environment along with the variables that the
// .env file in dir sets. Variables already set in the process take precedence
// over .env, and a missing .env is fine. A .env that can't be read or parsed
// sets nothing, and [Env.Err] reports why.
func ReadEnv(dir string) *Env {
	env := &Env{vars: map[string]string{}}

	path := filepath.Join(dir, ".env")
	switch dotenv, err := godotenv.Read(path); {
	case err == nil:
		env.dotenv = dotenv
		for name, value := range dotenv {
			env.vars[name] = value
		}
	case !errors.Is(err, fs.ErrNotExist):
		env.record(".env", fmt.Errorf("config: %s: %w", path, err))
	}

	for _, pair := range os.Environ() {
		if name, value, ok := strings.Cut(pair, "="); ok {
			env.vars[name] = value
		}
	}

	return env
}

// Root returns the application's root directory, which holds its .env file
// and is where Laravel reads it: the directory of the go.mod at or above the
// working directory, so that a process started in a subdirectory of the
// source finds it, or the working directory when there is none, as on a
// server that has only the binary.
func Root() string {
	working, err := os.Getwd()
	if err != nil {
		return "."
	}

	for dir := working; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if dir == filepath.Dir(dir) {
			return working
		}
	}
}

// Export sets the .env file's variables in the process's environment, without
// replacing variables that are already set, so that libraries that read the
// process's environment see them too.
func (e *Env) Export() error {
	for name, value := range e.dotenv {
		if _, set := os.LookupEnv(name); set {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}

	return nil
}

// Lookup returns a variable's value, and whether it is set to one.
func (e *Env) Lookup(name string) (string, bool) {
	value := unquote(strings.TrimSpace(e.vars[name]))
	if isBlank(value) {
		return "", false
	}

	return value, true
}

// String returns a variable's value, or fallback when it isn't set.
func (e *Env) String(name, fallback string) string {
	if value, ok := e.Lookup(name); ok {
		return value
	}

	return fallback
}

// Require returns a variable's value. When the variable isn't set, Require
// returns an empty string and env records the problem so startup reports it.
func (e *Env) Require(name string) string {
	if value, ok := e.Lookup(name); ok {
		return value
	}
	e.record(name, fmt.Errorf("config: %s is required", name))

	return ""
}

// Bool returns a variable as a boolean, or fallback when it isn't set. True
// is true, 1, on, or yes, and false is false, 0, off, or no, in any case.
func (e *Env) Bool(name string, fallback bool) bool {
	return Value(e, name, fallback, parseBool)
}

// Int returns a variable as an integer, or fallback when it isn't set.
func (e *Env) Int(name string, fallback int) int {
	return Value(e, name, fallback, func(value string) (int, error) {
		n, err := strconv.Atoi(value)
		if err != nil {
			return 0, errors.New("isn't a whole number")
		}

		return n, nil
	})
}

// List returns a variable's comma-separated items, trimmed, without empty
// items.
func (e *Env) List(name string) []string {
	value, _ := e.Lookup(name)

	var items []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}

	return items
}

// Value returns a variable as parse reads it, or fallback when the variable
// isn't set. When parse fails, Value returns fallback and env records the
// error, which should complete the sentence "NAME is set to "value", which":
//
//	level := config.Value(env, "COMPRESSION", gzip.DefaultCompression, func(value string) (int, error) {
//		if level, err := strconv.Atoi(value); err == nil && level <= gzip.BestCompression {
//			return level, nil
//		}
//
//		return 0, errors.New("isn't a compression level from 0 to 9")
//	})
func Value[T any](env *Env, name string, fallback T, parse func(string) (T, error)) T {
	raw, ok := env.Lookup(name)
	if !ok {
		return fallback
	}

	value, err := parse(raw)
	if err != nil {
		env.record(name, fmt.Errorf("config: %s is set to %q, which %w", name, raw, err))

		return fallback
	}

	return value
}

// Err returns every problem recorded so far, joined, or nil when there are
// none.
func (e *Env) Err() error {
	return errors.Join(e.problems...)
}

// record keeps the first problem for each variable, since a variable may be
// read more than once.
func (e *Env) record(name string, problem error) {
	if e.reported[name] {
		return
	}
	if e.reported == nil {
		e.reported = map[string]bool{}
	}
	e.reported[name] = true
	e.problems = append(e.problems, problem)
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true", "1", "on", "yes", "(true)":
		return true, nil
	case "false", "0", "off", "no", "(false)":
		return false, nil
	}

	return false, errors.New("isn't true or false")
}

func isBlank(value string) bool {
	switch strings.ToLower(value) {
	case "", "null", "(null)", "empty", "(empty)":
		return true
	}

	return false
}

// unquote removes the quotes that some tools, such as Docker's env files,
// leave around a value.
func unquote(value string) string {
	for _, quote := range []string{`"`, `'`} {
		if len(value) >= 2 && strings.HasPrefix(value, quote) && strings.HasSuffix(value, quote) {
			return value[1 : len(value)-1]
		}
	}

	return value
}
