// Package console writes the commands' output: status messages with their
// markers, help, and listings, colored when the stream is a terminal that
// shows colors.
package console

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// Colors are the colors a stream can show.
type Colors int

const (
	// Plain is uncolored output: a stream that isn't a terminal, NO_COLOR,
	// or TERM=dumb.
	Plain Colors = iota
	// ANSI is the 16 ANSI colors.
	ANSI
	// Indexed is the xterm 256 colors.
	Indexed
	// RGB is 24-bit color.
	RGB
)

// Detect returns the colors w shows.
func Detect(w io.Writer) Colors {
	if !isTerminal(w) || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return Plain
	}

	switch term := os.Getenv("TERM"); {
	case os.Getenv("COLORTERM") == "truecolor" || os.Getenv("COLORTERM") == "24bit":
		return RGB
	case strings.Contains(term, "256color"):
		return Indexed
	default:
		return ANSI
	}
}

func isTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()

	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// A Tone is a role in console output, each with one Tailwind shade. Laravel
// for Rust's console uses the same shades.
type Tone int

const (
	// Info is neutral status, such as ● messages and 3xx statuses.
	Info Tone = iota
	// Success is completed work, such as ◆ messages and 2xx statuses.
	Success
	// Warning is warnings and 4xx statuses.
	Warning
	// Error is failures and 5xx statuses.
	Error
	// Accent is what the reader acts on: command names, options, and HTTP
	// methods.
	Accent
	// Muted is supporting detail: headers, placeholders, and durations.
	Muted
)

// shades are each tone's Tailwind shade, the nearest xterm 256 color, and
// the nearest of the 16 ANSI colors.
var shades = [...]struct {
	rgb     [3]uint8
	indexed uint8
	ansi    uint8
}{
	Info:    {[3]uint8{0x51, 0xa2, 0xff}, 75, 4},  // blue-400
	Success: {[3]uint8{0x00, 0xd4, 0x92}, 42, 2},  // emerald-400
	Warning: {[3]uint8{0xff, 0xb9, 0x00}, 214, 3}, // amber-400
	Error:   {[3]uint8{0xff, 0x63, 0x7e}, 204, 1}, // rose-400
	Accent:  {[3]uint8{0x74, 0xd4, 0xff}, 117, 6}, // sky-300
	Muted:   {[3]uint8{0x71, 0x71, 0x7b}, 243, 8}, // zinc-500
}

// Paint returns text in the tone, or text unchanged for plain output.
func (t Tone) Paint(text string, colors Colors) string {
	shade := shades[t]

	var code string
	switch colors {
	case Plain:
		return text
	case ANSI:
		code = fmt.Sprint(30 + shade.ansi)
		if shade.ansi >= 8 {
			code = fmt.Sprint(90 + shade.ansi - 8)
		}
	case Indexed:
		code = fmt.Sprintf("38;5;%d", shade.indexed)
	case RGB:
		code = fmt.Sprintf("38;2;%d;%d;%d", shade.rgb[0], shade.rgb[1], shade.rgb[2])
	}

	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// Bold returns text in bold, for headings, or unchanged for plain output.
func Bold(text string, colors Colors) string {
	if colors == Plain {
		return text
	}

	return "\x1b[1m" + text + "\x1b[0m"
}

// Elapsed formats how long something took, as 12.3ms or 1.25s.
func Elapsed(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000)
	}

	return fmt.Sprintf("%.2fs", d.Seconds())
}

// Output is a command's two streams. Results go to stdout, and status
// messages go to stderr, so piping a command's results leaves its messages
// on the terminal.
type Output struct {
	stdout, stderr io.Writer
	// Stdout and Stderr are the colors each stream shows.
	Stdout, Stderr Colors
	// Input is where prompts read their answers. Nil means nobody can
	// answer, so prompts take their default.
	Input io.Reader
	input *bufio.Reader
	// marks says whether stderr shows message markers. A terminal shows them
	// under NO_COLOR too, uncolored.
	marks bool
}

// New returns the output that writes to stdout and stderr.
func New(stdout, stderr io.Writer) *Output {
	return &Output{
		stdout: stdout,
		stderr: stderr,
		Stdout: Detect(stdout),
		Stderr: Detect(stderr),
		marks:  isTerminal(stderr) && os.Getenv("TERM") != "dumb",
	}
}

// Line writes text and a newline to stdout.
func (o *Output) Line(text string) error {
	_, err := io.WriteString(o.stdout, text+"\n")

	return err
}

// Info writes a neutral status message to stderr, marked with ●.
func (o *Output) Info(message string) { o.message("●", Info, message) }

// Success writes that an operation completed to stderr, marked with ◆.
func (o *Output) Success(message string) { o.message("◆", Success, message) }

// Step writes that a step is under way to stderr, marked with ◇.
func (o *Output) Step(message string) { o.message("◇", Success, message) }

// Warn writes a warning to stderr, marked with ▲.
func (o *Output) Warn(message string) { o.message("▲", Warning, message) }

// Error writes a failure to stderr, marked with ■.
func (o *Output) Error(message string) { o.message("■", Error, message) }

// message writes a status message. On a terminal, the marker comes first
// and the message's later lines are indented under its first.
func (o *Output) message(marker string, tone Tone, message string) {
	if o.marks {
		message = marked(tone.Paint(marker, o.Stderr), message)
	}

	io.WriteString(o.stderr, message+"\n")
}

// Confirm asks a yes or no question on stderr and returns the answer it
// reads from Input. An empty answer, or no Input, is the default. An answer
// is followed by a blank line, which separates it from what comes next.
// When ctx ends first, such as on Ctrl+C, Confirm returns ctx's error.
func (o *Output) Confirm(ctx context.Context, question string, fallback bool) (bool, error) {
	if o.Input == nil {
		return fallback, nil
	}
	if o.input == nil {
		o.input = bufio.NewReader(o.Input)
	}

	choices := "[y/N]"
	if fallback {
		choices = "[Y/n]"
	}
	prompt := question + " " + Muted.Paint(choices, o.Stderr) + " "
	if o.marks {
		prompt = Accent.Paint("›", o.Stderr) + " " + prompt
	}

	for {
		io.WriteString(o.stderr, prompt)
		line, err := o.readLine(ctx)
		if ctx.Err() != nil {
			io.WriteString(o.stderr, "\n")
			return false, ctx.Err()
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		switch {
		case err != nil && !errors.Is(err, io.EOF):
			return false, err
		case answer == "" && err != nil:
			io.WriteString(o.stderr, "\n\n")
			return fallback, nil
		case answer == "":
			io.WriteString(o.stderr, "\n")
			return fallback, nil
		case answer == "y" || answer == "yes":
			io.WriteString(o.stderr, "\n")
			return true, nil
		case answer == "n" || answer == "no":
			io.WriteString(o.stderr, "\n")
			return false, nil
		}
		if err != nil {
			io.WriteString(o.stderr, "\n\n")
			return fallback, nil
		}
		io.WriteString(o.stderr, Warning.Paint("  Answer yes or no.", o.Stderr)+"\n")
	}
}

// readLine reads a line of Input, or returns early when ctx ends. The read
// then stays blocked, so nothing may read Input again.
func (o *Output) readLine(ctx context.Context) (string, error) {
	type read struct {
		line string
		err  error
	}
	lines := make(chan read, 1)
	go func() {
		line, err := o.input.ReadString('\n')
		lines <- read{line, err}
	}()

	select {
	case r := <-lines:
		return r.line, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// TerminalInput returns f when it is a terminal that someone can answer
// prompts on, and nil otherwise, such as when a deploy script pipes it.
func TerminalInput(f *os.File) io.Reader {
	if !isTerminal(f) || os.Getenv("TERM") == "dumb" {
		return nil
	}
	// The null device is a character device too, as a terminal is.
	if info, err := f.Stat(); err == nil {
		if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(info, null) {
			return nil
		}
	}

	return f
}

func marked(marker, message string) string {
	lines := strings.Split(message, "\n")

	var b strings.Builder
	b.WriteString(marker)
	if lines[0] != "" {
		b.WriteString(" " + lines[0])
	}
	for _, line := range lines[1:] {
		b.WriteString("\n")
		if line != "" {
			b.WriteString("  " + line)
		}
	}

	return b.String()
}

// A Column is one column of a listing: its header, and the tone of its
// cells.
type Column struct {
	Header string
	Tone   Tone
}

// Default is the tone of cells in the terminal's default foreground.
const Default Tone = -1

// Listing writes rows to stdout as aligned columns two spaces apart, under
// muted headers. Each row has a cell for each column.
func (o *Output) Listing(columns []Column, rows [][]string) error {
	headers := make([]string, len(columns))
	widths := make([]int, len(columns))
	for i, column := range columns {
		headers[i] = column.Header
		widths[i] = utf8.RuneCountInString(column.Header)
	}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}

	var b strings.Builder
	write := func(cells []string, tone func(column int) Tone) {
		var line strings.Builder
		for i, cell := range cells {
			if i > 0 {
				line.WriteString(strings.Repeat(" ", widths[i-1]-utf8.RuneCountInString(cells[i-1])+2))
			}
			if t := tone(i); t != Default && cell != "" {
				cell = t.Paint(cell, o.Stdout)
			}
			line.WriteString(cell)
		}
		b.WriteString(strings.TrimRight(line.String(), " ") + "\n")
	}

	write(headers, func(int) Tone { return Muted })
	for _, row := range rows {
		write(row, func(column int) Tone { return columns[column].Tone })
	}

	_, err := io.WriteString(o.stdout, b.String())

	return err
}
