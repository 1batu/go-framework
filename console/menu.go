package console

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/laravel/go-framework/internal/terminal"
)

// interrupted is Ctrl+C pressed while a menu has the terminal, which then
// sends no signal.
var interrupted = &ExitError{Code: 130}

// menu shows the choices under the question, with the one at at selected,
// and returns the one picked with the arrow keys and Enter.
func (c *Console) menu(ctx context.Context, file *os.File, question string, choices []string, at int) (string, error) {
	fd := int(file.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)

	accent := func(text string) string { return terminal.Accent.Paint(text, c.colors.stderr) }
	draw := func(first bool) {
		var b strings.Builder
		if !first {
			fmt.Fprintf(&b, "\x1b[%dA", len(choices)+1)
		}
		// The terminal is raw, so each line returns the cursor itself.
		fmt.Fprintf(&b, "\r\x1b[J%s %s\r\n", accent("›"), question)
		for i, choice := range choices {
			if i == at {
				fmt.Fprintf(&b, "  %s %s\r\n", accent("●"), accent(choice))
			} else {
				fmt.Fprintf(&b, "  %s %s\r\n", terminal.Muted.Paint("○", c.colors.stderr), choice)
			}
		}
		io.WriteString(c.stderr, b.String())
	}
	// done replaces the menu with the question and what was picked.
	done := func(picked string) {
		fmt.Fprintf(c.stderr, "\x1b[%dA\r\x1b[J%s %s %s\r\n\r\n", len(choices)+1, accent("›"), question, picked)
	}

	draw(true)
	for {
		key, err := readKey(ctx, file)
		switch {
		case ctx.Err() != nil:
			done("")
			return "", ctx.Err()
		case err != nil:
			return "", err
		}

		switch key {
		case "\x1b[A", "k":
			at = (at + len(choices) - 1) % len(choices)
		case "\x1b[B", "j", "\t":
			at = (at + 1) % len(choices)
		case "\r", "\n":
			done(choices[at])
			return choices[at], nil
		case "\x03":
			done("")
			return "", interrupted
		default:
			continue
		}
		draw(false)
	}
}

// readKey reads the next key pressed, such as \x1b[A for the up arrow, or
// returns early when ctx ends.
func readKey(ctx context.Context, file *os.File) (string, error) {
	type read struct {
		key string
		err error
	}
	keys := make(chan read, 1)
	go func() {
		buf := make([]byte, 8)
		n, err := file.Read(buf)
		keys <- read{string(buf[:n]), err}
	}()

	select {
	case r := <-keys:
		return r.key, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
