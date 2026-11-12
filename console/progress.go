package console

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/laravel/go-framework/internal/terminal"
)

// A Progress shows how far along a command's work is, as a bar that fills
// as the work advances, or as a spinner while work of unknown length runs.
// [Console.Progress] and [Console.Spinner] start one, and Finish, Cancel,
// or Fail ends it with a message.
//
// On a terminal, the display redraws in place on standard error. Elsewhere,
// such as in a log file or a test, it shows only the message it ends with.
// Messages the command writes while it runs, such as [Console.Warn], appear
// above it.
type Progress struct {
	c *Console
	// total is how much work there is, or -1 for a spinner.
	total int

	mu      sync.Mutex
	done    int
	message string
	frame   int
	drawn   time.Time
	ended   bool
	// stop ends a spinner's animation, and stopped closes once it has.
	stop, stopped chan struct{}
}

// progressWidth is the bar's width, in cells.
const progressWidth = 24

// progressFrames are the spinner's frames, which advance with each redraw.
var progressFrames = []string{"◒", "◐", "◓", "◑"}

// Progress starts a progress bar for total units of work, labeled with
// message. Advance it as each unit is done, and end it once the work is:
//
//	bar := c.Progress(len(drafts), "Deleting drafts...")
//	for _, draft := range drafts {
//		if err := model.Delete(ctx, app.DB(), &draft); err != nil {
//			bar.Fail("Couldn't delete the drafts.")
//			return err
//		}
//		bar.Advance(1)
//	}
//	bar.Finish("Drafts deleted.")
//
// Show one display at a time.
func (c *Console) Progress(total int, message string) *Progress {
	return c.startProgress(max(total, 0), message)
}

// Spinner starts a spinner for work whose length isn't known, labeled with
// message, and animates it until it ends. End it with Finish, Cancel, or
// Fail, or use [Spin], which ends it for you.
func (c *Console) Spinner(message string) *Progress {
	return c.startProgress(-1, message)
}

// Spin shows a spinner labeled with message while work runs, and returns
// work's result. The spinner finishes with message, or fails with it when
// work returns an error:
//
//	users, err := console.Spin(c, "Loading users...", func() ([]models.User, error) {
//		return model.Query[models.User](app.DB()).Get(ctx)
//	})
func Spin[T any](c *Console, message string, work func() (T, error)) (T, error) {
	spinner := c.Spinner(message)
	value, err := work()
	if err != nil {
		spinner.Fail(message)

		return value, err
	}
	spinner.Finish(message)

	return value, nil
}

func (c *Console) startProgress(total int, message string) *Progress {
	p := &Progress{c: c, total: total, message: message}
	if !c.animates() {
		return p
	}

	c.progress.Store(p)
	p.mu.Lock()
	p.draw()
	p.mu.Unlock()
	if total < 0 {
		p.stop, p.stopped = make(chan struct{}), make(chan struct{})
		go p.spin()
	}

	return p
}

// animates reports whether displays redraw in place: on a terminal, unless
// the command is quiet.
func (c *Console) animates() bool {
	return c.marks && c.Verbosity != Quiet
}

func (p *Progress) spin() {
	defer close(p.stopped)

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-ticker.C:
			p.mu.Lock()
			p.draw()
			p.mu.Unlock()
		}
	}
}

// Advance records n more units of work done. It's safe to call from
// several goroutines at once.
func (p *Progress) Advance(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done += n
	// A redraw for every unit would flood the terminal in a fast loop.
	if p.c.animates() && !p.ended && (p.done >= p.total || time.Since(p.drawn) >= 50*time.Millisecond) {
		p.draw()
	}
}

// Message changes the display's label, such as to name the item at hand.
func (p *Progress) Message(message string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.message = message
	if p.c.animates() && !p.ended {
		p.draw()
	}
}

// Finish ends the display with a message that the work is done, marked
// with ◆, as [Console.Success] writes it.
func (p *Progress) Finish(message string) { p.end(p.c.Success, message) }

// Cancel ends the display with a message that the work stopped early,
// marked with ▲, as [Console.Warn] writes it.
func (p *Progress) Cancel(message string) { p.end(p.c.Warn, message) }

// Fail ends the display with a message that the work failed, marked with
// ■, as [Console.Error] writes it. To fail the command, return an error
// from it too.
func (p *Progress) Fail(message string) { p.end(p.c.Error, message) }

// end stops the display and writes message in its place. Only the first
// end writes.
func (p *Progress) end(write func(message string), message string) {
	p.mu.Lock()
	if p.ended {
		p.mu.Unlock()
		return
	}
	p.ended = true
	p.mu.Unlock()

	if p.stop != nil {
		close(p.stop)
		<-p.stopped
	}
	if p.c.progress.CompareAndSwap(p, nil) {
		io.WriteString(p.c.stderr, "\r\x1b[2K")
	}
	write(message)
}

// draw replaces the display's line. The caller holds p.mu.
func (p *Progress) draw() {
	colors := p.c.colors.stderr
	frame := progressFrames[p.frame%len(progressFrames)]
	p.frame++
	p.drawn = time.Now()

	line := terminal.Accent.Paint(frame, colors) + " " + strings.ReplaceAll(p.message, "\n", " ")
	if p.total >= 0 {
		filled := progressWidth
		if p.total > 0 {
			filled = min(p.done, p.total) * progressWidth / p.total
		}
		line += "  " + terminal.Accent.Paint(strings.Repeat("━", filled), colors) +
			terminal.Muted.Paint(strings.Repeat("━", progressWidth-filled), colors) +
			"  " + strconv.Itoa(p.done) + "/" + strconv.Itoa(p.total)
	}

	fmt.Fprintf(p.c.stderr, "\r\x1b[2K%s", line)
}

// above writes with the active display, if any, cleared first and redrawn
// after, so the output appears above it.
func (c *Console) above(write func()) {
	p := c.progress.Load()
	if p == nil {
		write()
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	io.WriteString(c.stderr, "\r\x1b[2K")
	write()
	if !p.ended {
		p.draw()
	}
}
