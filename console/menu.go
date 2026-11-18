package console

import (
	"context"
	"io"
	"os"
	"strings"
	"unicode"

	"golang.org/x/term"

	"github.com/laravel/go-framework/internal/terminal"
)

// interrupted is Ctrl+C pressed while a menu has the terminal, which then
// sends no signal.
var interrupted = &ExitError{Code: 130}

// maxMenuRows is how many choices a menu shows at once.
const maxMenuRows = 10

// A picker is the state of a menu that's answered on a terminal in raw
// mode.
type picker struct {
	choices           []string
	multi, searchable bool
	// picked says which choices a multiple-choice menu has picked.
	picked []bool
	// search is what's typed to filter a searchable menu, and visible the
	// indexes of the choices that match it.
	search  []rune
	visible []int
	// at is the highlighted choice's place in visible.
	at int
	// invalid is why the last answer submitted wasn't accepted.
	invalid string
	// rows is how many rows the last draw took, to redraw over them.
	rows int
}

// menu shows the choices under the question, with the choice at
// highlighted, and returns the indexes of the choices picked with the arrow
// keys, the space bar for a multiple-choice menu, and Enter.
func (c *Console) menu(ctx context.Context, file *os.File, p *prompt, choices []string, multi bool, at int, picked []bool) ([]int, error) {
	fd := int(file.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer term.Restore(fd, state)

	m := &picker{choices: choices, multi: multi, searchable: p.searchable, picked: picked}
	m.filter()
	m.at = max(at, 0)
	c.drawMenu(m, p)
	for {
		read, err := readKey(ctx, file)
		switch {
		case ctx.Err() != nil:
			c.finishMenu(m, p, "")
			return nil, ctx.Err()
		case err != nil:
			return nil, err
		}

		for _, key := range splitKeys(read) {
			if key == "\x03" {
				c.finishMenu(m, p, "")
				return nil, interrupted
			}
			if indexes, done := m.press(key, p); done {
				names := make([]string, len(indexes))
				for i, index := range indexes {
					names[i] = choices[index]
				}
				c.finishMenu(m, p, strings.Join(names, ", "))

				return indexes, nil
			}
		}
		c.drawMenu(m, p)
	}
}

// press handles one key, and reports the choices picked once they're
// accepted.
func (m *picker) press(key string, p *prompt) ([]int, bool) {
	move := func(by int) {
		if len(m.visible) > 0 {
			m.at = (m.at + by + len(m.visible)) % len(m.visible)
		}
	}

	switch key {
	case "\x1b[A":
		move(-1)
	case "\x1b[B", "\t":
		move(1)
	case " ":
		if !m.multi {
			m.typed(key)
		} else if len(m.visible) > 0 {
			m.picked[m.visible[m.at]] = !m.picked[m.visible[m.at]]
			m.invalid = ""
		}
	case "\r", "\n":
		if !m.multi {
			if len(m.visible) == 0 {
				return nil, false
			}

			return []int{m.visible[m.at]}, true
		}
		var indexes []int
		var names []string
		for i, picked := range m.picked {
			if picked {
				indexes, names = append(indexes, i), append(names, m.choices[i])
			}
		}
		if err := checkPicked(names, p.required, p.checks); err != nil {
			m.invalid = err.Error()
			return nil, false
		}

		return indexes, true
	case "\x7f", "\b":
		if m.searchable && len(m.search) > 0 {
			m.search = m.search[:len(m.search)-1]
			m.filter()
		}
	case "\x15":
		m.search = m.search[:0]
		m.filter()
	default:
		m.typed(key)
	}

	return nil, false
}

// typed handles printable keys: they filter a searchable menu, and k and j
// move through another.
func (m *picker) typed(key string) {
	switch {
	case m.searchable:
		if r := []rune(key); len(r) > 0 && unicode.IsPrint(r[0]) {
			m.search = append(m.search, r...)
			m.filter()
		}
	case key == "k" && len(m.visible) > 0:
		m.at = (m.at + len(m.visible) - 1) % len(m.visible)
	case key == "j" && len(m.visible) > 0:
		m.at = (m.at + 1) % len(m.visible)
	}
}

// filter finds the choices that contain what's typed, ignoring case.
func (m *picker) filter() {
	search := strings.ToLower(string(m.search))
	m.visible, m.at = m.visible[:0], 0
	for i, choice := range m.choices {
		if strings.Contains(strings.ToLower(choice), search) {
			m.visible = append(m.visible, i)
		}
	}
}

// drawMenu draws the question, the search, and the choices around the
// highlighted one.
func (c *Console) drawMenu(m *picker, p *prompt) {
	colors := c.colors.stderr
	accent := func(text string) string { return terminal.Accent.Paint(text, colors) }
	muted := func(text string) string { return terminal.Muted.Paint(text, colors) }

	lines := []string{accent("›") + " " + p.question}
	if m.searchable {
		lines[0] += " " + string(m.search)
	}
	column := visibleWidth(lines[0])
	if m.searchable && len(m.search) == 0 && p.placeholder != "" {
		lines[0] += muted(p.placeholder)
	}
	if p.hint != "" {
		lines = append(lines, muted("  "+p.hint))
	}
	if m.invalid != "" {
		lines = append(lines, terminal.Warning.Paint("  "+m.invalid, colors))
	}
	if len(m.visible) == 0 {
		lines = append(lines, muted("  No matches."))
	}

	first := max(0, m.at-maxMenuRows+1)
	for i, index := range m.visible[first:min(len(m.visible), first+maxMenuRows)] {
		marker := map[bool]string{true: "●", false: "○"}[i+first == m.at]
		if m.multi {
			marker = map[bool]string{true: "◼", false: "◻"}[m.picked[index]]
		}
		if i+first == m.at {
			lines = append(lines, "  "+accent(marker)+" "+accent(m.choices[index]))
		} else {
			lines = append(lines, "  "+muted(marker)+" "+m.choices[index])
		}
	}
	if m.multi {
		lines = append(lines, muted("  Press Space to pick, then Enter to submit."))
	}

	m.rows = c.redraw(m.rows, lines, 0, column)
}

// finishMenu replaces the menu with the question and what was picked.
func (c *Console) finishMenu(m *picker, p *prompt, answer string) {
	var b strings.Builder
	clearRows(&b, m.rows)
	b.WriteString(terminal.Accent.Paint("›", c.colors.stderr) + " " + p.question + " " + answer + "\r\n\r\n")
	io.WriteString(c.stderr, b.String())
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
