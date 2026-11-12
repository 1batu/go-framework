package console

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/laravel/go-framework/internal/terminal"
)

// An Option changes a prompt: its default, or the answers it accepts.
type Option func(*prompt)

// Default is the answer a prompt takes when someone presses Enter, or when
// nobody can answer, as with -n.
func Default(answer string) Option {
	return func(p *prompt) { p.fallback = &answer }
}

// Required rejects an empty answer.
func Required() Option {
	return func(p *prompt) { p.required = true }
}

// Validate checks each answer. An error's message is shown, and the
// question is asked again.
func Validate(check func(answer string) error) Option {
	return func(p *prompt) { p.checks = append(p.checks, check) }
}

// Suggest offers suggestions as the person types: the ones that start
// with what they've typed, ignoring case. Tab takes the highlighted
// suggestion, and the arrow keys move between them. Suggestions don't
// restrict the answer, so add [Validate] when it must be one of them.
func Suggest(suggestions ...string) Option {
	return SuggestFunc(func(input string) []string {
		var matches []string
		for _, suggestion := range suggestions {
			if strings.HasPrefix(strings.ToLower(suggestion), strings.ToLower(input)) {
				matches = append(matches, suggestion)
			}
		}

		return matches
	})
}

// SuggestFunc offers the suggestions that suggest returns for what the
// person has typed so far, as [Suggest] does. It runs on every key, so keep
// it fast.
func SuggestFunc(suggest func(input string) []string) Option {
	return func(p *prompt) { p.suggest = suggest }
}

// Multiline accepts an answer of several lines. On a terminal, Enter starts
// a new line, then Escape shows the answer and Enter submits it. Elsewhere,
// the answer ends at an empty line.
func Multiline() Option {
	return func(p *prompt) { p.multiline = true }
}

// prompt is one question and the answers it accepts.
type prompt struct {
	question string
	// hint follows the question, such as [y/N].
	hint     string
	fallback *string
	required bool
	checks   []func(answer string) error
	// parse turns an answer into its value, such as yes for y. Nil keeps
	// the answer as it is.
	parse func(answer string) (string, error)
	// secret hides what's typed.
	secret bool
	// suggest returns the suggestions for what's typed so far, or is nil.
	suggest func(input string) []string
	// multiline accepts an answer of several lines.
	multiline bool
}

// notAccepted is the message shown for an answer that a prompt doesn't
// accept, before it asks again.
type notAccepted string

func (n notAccepted) Error() string { return string(n) }

// An answerer answers prompts in place of a person, as laraveltest's
// scripted answers do.
type answerer interface {
	Answer(question string) (string, error)
}

// Ask asks a question and returns the answer, without the spaces around
// it:
//
//	name, err := c.Ask(ctx, "What is the user's name?", console.Required())
//
// When nobody can answer, Ask returns the [Default], or an error when the
// prompt has none. When ctx ends first, such as on Ctrl+C, Ask returns
// ctx's error.
func (c *Console) Ask(ctx context.Context, question string, options ...Option) (string, error) {
	p := newPrompt(question, options)
	if p.fallback != nil && *p.fallback != "" {
		p.hint = "[" + *p.fallback + "]"
	}

	return c.ask(ctx, p)
}

// Secret asks for an answer that isn't shown as it's typed, such as a
// password.
func (c *Console) Secret(ctx context.Context, question string, options ...Option) (string, error) {
	p := newPrompt(question, options)
	p.secret = true

	return c.ask(ctx, p)
}

// Confirm asks a yes or no question and returns the answer. An empty
// answer, or nobody to answer, is fallback.
func (c *Console) Confirm(ctx context.Context, question string, fallback bool) (bool, error) {
	p := newPrompt(question, nil)
	p.hint, p.fallback = "[y/N]", new("no")
	if fallback {
		p.hint, p.fallback = "[Y/n]", new("yes")
	}
	p.parse = func(answer string) (string, error) {
		switch strings.ToLower(answer) {
		case "y", "yes":
			return "yes", nil
		case "n", "no":
			return "no", nil
		}

		return "", notAccepted("Answer yes or no.")
	}

	answer, err := c.ask(ctx, p)

	return answer == "yes", err
}

// Choice asks for one of the choices and returns it. On a terminal, the
// choices are a menu to pick from with the arrow keys. Elsewhere, the
// answer is a choice or its number in the list.
func (c *Console) Choice(ctx context.Context, question string, choices []string, options ...Option) (string, error) {
	p := newPrompt(question, options)
	if p.fallback != nil && !slices.Contains(choices, *p.fallback) {
		return "", fmt.Errorf("console: the default %q of the prompt %q isn't one of its choices", *p.fallback, question)
	}

	if file, ok := c.Input.(*os.File); ok && c.marks {
		at := 0
		if p.fallback != nil {
			at = slices.Index(choices, *p.fallback)
		}

		return c.menu(ctx, file, question, choices, at)
	}

	p.parse = func(answer string) (string, error) {
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(choices) {
			return choices[n-1], nil
		}
		if slices.Contains(choices, answer) {
			return answer, nil
		}

		return "", notAccepted("Choose one of the options, by its name or its number.")
	}
	if p.fallback != nil {
		p.hint = "[" + *p.fallback + "]"
	}
	if c.Input != nil {
		for i, choice := range choices {
			fmt.Fprintf(c.stderr, "  %s %s\n", terminal.Muted.Paint(strconv.Itoa(i+1)+")", c.colors.stderr), choice)
		}
	}

	return c.ask(ctx, p)
}

func newPrompt(question string, options []Option) *prompt {
	p := &prompt{question: question}
	for _, option := range options {
		option(p)
	}

	return p
}

// check returns an answer's value, or the message to show when the prompt
// doesn't accept it.
func (p *prompt) check(answer string) (string, error) {
	if answer == "" && p.fallback != nil {
		return *p.fallback, nil
	}
	if answer == "" && p.required {
		return "", notAccepted("An answer is required.")
	}
	if p.parse != nil {
		value, err := p.parse(answer)
		if err != nil {
			return "", err
		}
		answer = value
	}
	for _, check := range p.checks {
		if err := check(answer); err != nil {
			return "", err
		}
	}

	return answer, nil
}

// ask asks until the answer is one the prompt accepts.
func (c *Console) ask(ctx context.Context, p *prompt) (string, error) {
	switch input := c.Input.(type) {
	case nil:
		if p.fallback == nil {
			return "", fmt.Errorf("the prompt `%s` needs an answer, but nobody can give one: pass the value as an option, or give the prompt a default", p.question)
		}

		return *p.fallback, nil
	case answerer:
		answer, err := input.Answer(p.question)
		if err != nil {
			return "", err
		}
		value, err := p.check(strings.TrimSpace(answer))
		if err != nil {
			return "", fmt.Errorf("the answer %q to `%s` isn't accepted: %w", answer, p.question, err)
		}

		return value, nil
	}

	if file, ok := c.Input.(*os.File); ok && c.marks && (p.suggest != nil || p.multiline) && !p.secret {
		return c.edit(ctx, file, p)
	}

	question := p.question
	if p.hint != "" {
		question += " " + terminal.Muted.Paint(p.hint, c.colors.stderr)
	}
	if c.marks {
		question = terminal.Accent.Paint("›", c.colors.stderr) + " " + question
	}

	for {
		io.WriteString(c.stderr, question+" ")
		line, err := c.readLine(ctx, p.secret)
		for p.multiline && err == nil && strings.TrimSpace(line) != "" {
			var next string
			if next, err = c.readLine(ctx, false); strings.TrimSpace(next) != "" {
				line += next
			} else {
				break
			}
		}
		switch {
		case ctx.Err() != nil:
			io.WriteString(c.stderr, "\n")
			return "", ctx.Err()
		case err != nil && !errors.Is(err, io.EOF):
			return "", err
		}
		if p.secret || errors.Is(err, io.EOF) {
			// The terminal didn't echo the Enter key.
			io.WriteString(c.stderr, "\n")
		}

		value, invalid := p.check(strings.TrimSpace(line))
		if invalid == nil {
			io.WriteString(c.stderr, "\n")
			return value, nil
		}
		if err != nil {
			return "", fmt.Errorf("the prompt `%s` needs an answer: %w", p.question, invalid)
		}
		io.WriteString(c.stderr, terminal.Warning.Paint("  "+invalid.Error(), c.colors.stderr)+"\n")
	}
}

// readLine reads a line of Input, or returns early when ctx ends. The read
// then stays blocked, so the command should return. A secret line isn't
// shown as it's typed on a terminal.
func (c *Console) readLine(ctx context.Context, secret bool) (string, error) {
	type read struct {
		line string
		err  error
	}
	lines := make(chan read, 1)

	file, isFile := c.Input.(*os.File)
	if secret && isFile && term.IsTerminal(int(file.Fd())) {
		fd := int(file.Fd())
		state, err := term.GetState(fd)
		if err != nil {
			return "", err
		}
		// ReadPassword turns echo back on when it returns, which it
		// doesn't when ctx ends first.
		defer func() {
			if ctx.Err() != nil {
				term.Restore(fd, state)
			}
		}()
		go func() {
			line, err := term.ReadPassword(fd)
			lines <- read{string(line), err}
		}()
	} else {
		if c.lines == nil {
			c.lines = bufio.NewReader(c.Input)
		}
		go func() {
			line, err := c.lines.ReadString('\n')
			lines <- read{line, err}
		}()
	}

	select {
	case r := <-lines:
		return r.line, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
