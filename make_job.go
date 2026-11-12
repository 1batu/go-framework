package laravel

import (
	"context"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/str"
)

// jobsDir is where make:job writes jobs, relative to the application's base
// path.
const jobsDir = "jobs"

type makeJobCommand struct{}

func (*makeJobCommand) Name() string        { return "make:job" }
func (*makeJobCommand) Description() string { return "Create a queued job" }

func (*makeJobCommand) Arguments() []Argument {
	return []Argument{{
		Name:        "NAME",
		Description: "The job's type, such as ProcessPodcast",
		Required:    true,
	}}
}

func (*makeJobCommand) Run(_ context.Context, app *App, c *console.Console) error {
	return app.makeJob(c, c.Args[0])
}

// makeJob writes a job to the jobs directory and adds it to the All list in
// its jobs.go.
func (a *App) makeJob(c *console.Console, name string) error {
	typeName := str.UpperFirst(strings.TrimSpace(name))
	if strings.ContainsAny(typeName, "-_ ") {
		typeName = str.Studly(typeName)
	}
	if !regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`).MatchString(typeName) || token.IsKeyword(typeName) {
		return fmt.Errorf("job name `%s` needs to start with a letter and have only letters, digits, dashes, and underscores", name)
	}

	file := str.Snake(typeName)
	if strings.HasSuffix(file, "_test") {
		return fmt.Errorf("job name `%s` can't end in `test`, since Go builds a file whose name ends in `_test.go` only for tests", name)
	}

	dir := filepath.Join(a.Config().App.BasePath, jobsDir)
	display := func(file string) string { return filepath.ToSlash(filepath.Join(jobsDir, file)) }
	_, statErr := os.Stat(filepath.Join(dir, "jobs.go"))
	newList := errors.Is(statErr, fs.ErrNotExist)
	list, err := addToAll(filepath.Join(dir, "jobs.go"), display("jobs.go"), typeName+"{},", jobsFile)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, file+".go")
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("a job already exists in `%s`", display(file+".go"))
	}
	if err != nil {
		return err
	}
	_, err = out.Write(jobStub(list.pkg, typeName))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if err := os.WriteFile(list.path, list.contents, 0o644); err != nil {
		return err
	}

	c.Success("Job created at `" + display(file+".go") + "`.")
	if newList {
		c.Info("Register your jobs with `Jobs: jobs.All` in `bootstrap/app.go`.")
	}

	return nil
}

// jobsFile is a new jobs.go, with %s for its first entry.
const jobsFile = `// Package jobs holds the application's queued jobs.
package jobs

// All are the application's job types. The queue runs only the types it
// lists.
var All = []any{
	%s
}
`

// jobStub returns a new job's source.
func jobStub(pkg, typeName string) []byte {
	source := fmt.Sprintf(`package %s

import (
	"context"

	laravel "github.com/laravel/go-framework"
)

type %[2]s struct {
}

func (j %[2]s) Handle(ctx context.Context, app *laravel.App) error {
	return nil
}
`, pkg, typeName)

	formatted, err := format.Source([]byte(source))
	if err != nil {
		panic("laravel: the job stub doesn't parse: " + err.Error())
	}

	return formatted
}
