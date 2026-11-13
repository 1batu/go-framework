package laraveltest_test

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/laraveltest"
)

// createUser asks for a user's details, as a command that creates one would.
type createUser struct {
	admin bool
}

func (*createUser) Name() string        { return "user:create" }
func (*createUser) Description() string { return "Create a user" }

func (u *createUser) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&u.admin, "admin", false, "Make the user an administrator")
}

func (u *createUser) Run(ctx context.Context, app *laravel.App, c *console.Console) error {
	name, err := c.Ask(ctx, "What is the user's name?", console.Required())
	if err != nil {
		return err
	}
	confirmed, err := c.Confirm(ctx, "Create the user?", true)
	if err != nil {
		return err
	}
	if !confirmed {
		c.Warn("Cancelled.")

		return console.Exit(3)
	}

	c.Linef("%s (admin: %t) in %s", name, u.admin, config.From(ctx).App.Env)
	c.Success("User created.")

	return nil
}

func commandClient(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t, laravel.Options{Commands: []laravel.Command{&createUser{}}})
}

func TestACommandRunsWithScriptedAnswers(t *testing.T) {
	client := commandClient(t)

	client.Command("user:create --admin",
		laraveltest.Answer("What is the user's name?", "Taylor"),
		laraveltest.Answer("Create the user?", "yes"),
	).
		AssertSuccessful().
		AssertOutputContains("Taylor (admin: true) in testing").
		AssertErrorOutputContains("User created.")

	client.Command("user:create",
		laraveltest.Answer("What is the user's name?", "Taylor"),
		laraveltest.Answer("Create the user?", "n"),
	).
		AssertExitCode(3).
		AssertErrorOutputContains("Cancelled.")
}

func TestACommandWithoutAnswersTakesThePromptsDefaults(t *testing.T) {
	result := commandClient(t).Command("user:create")

	result.AssertFailed().AssertExitCode(1)
	if result.Err == nil || !strings.Contains(result.Err.Error(), "What is the user's name?") {
		t.Errorf("user:create returned %v, want the prompt without a default to fail", result.Err)
	}
}

func TestAMistakeOnTheCommandLineExitsWithStatus2(t *testing.T) {
	commandClient(t).Command("user:create --admn").AssertExitCode(2)
	commandClient(t).CommandArgs([]string{"user:create", "--admin=maybe"}).AssertExitCode(2)
}

// recording is a test that records its failures instead of failing.
type recording struct {
	testing.TB
	failures []string
}

func (r *recording) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestAnswersThatDontMatchTheQuestionsFailTheTest(t *testing.T) {
	for _, test := range []struct {
		name    string
		answers []laraveltest.CommandOption
		want    string
	}{
		{
			"another question",
			[]laraveltest.CommandOption{laraveltest.Answer("Create the user?", "yes")},
			`the command asked "What is the user's name?", but the test's next answer is to "Create the user?"`,
		},
		{
			"an answer left over",
			[]laraveltest.CommandOption{
				laraveltest.Answer("What is the user's name?", "Taylor"),
				laraveltest.Answer("Create the user?", "yes"),
				laraveltest.Answer("Send a welcome email?", "yes"),
			},
			`the command didn't ask "Send a welcome email?"`,
		},
		{
			"too few answers",
			[]laraveltest.CommandOption{laraveltest.Answer("What is the user's name?", "Taylor")},
			`the command asked "Create the user?", which the test doesn't answer`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := &recording{TB: t}
			client := laraveltest.New(recorder, laravel.Options{Commands: []laravel.Command{&createUser{}}})

			client.Command("user:create", test.answers...)

			if !strings.Contains(strings.Join(recorder.failures, "\n"), test.want) {
				t.Errorf("the test recorded %q, want a failure containing %q", recorder.failures, test.want)
			}
		})
	}
}

func TestCommandSplitsTheLineAsAShellWould(t *testing.T) {
	commandClient(t).Command(`user:create --admin`,
		laraveltest.Answer("What is the user's name?", "Taylor Otwell"),
		laraveltest.Answer("Create the user?", "y"),
	).AssertOutputContains("Taylor Otwell (admin: true)")

	commandClient(t).Command(`help "user:create"`).AssertSuccessful().AssertOutputContains("Make the user an administrator")
}
