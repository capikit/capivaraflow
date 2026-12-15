package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"capivaraflow/internal/update"
)

// updateProgress prints what an update is doing: one line per step, and for
// the download a bar redrawn in place on a terminal, or a line every 25%
// where the output is kept (a pipe, the journal of the update service).
type updateProgress struct {
	w       io.Writer
	live    bool // a terminal: the download line is redrawn in place
	open    bool // a step line waits for its "done"
	started time.Time
	drawn   time.Time
	quarter int64
}

func newUpdateProgress() *updateProgress {
	return &updateProgress{w: os.Stdout, live: term.IsTerminal(int(os.Stdout.Fd()))}
}

// step starts a line that done (or the next step) finishes.
func (p *updateProgress) step(format string, a ...any) {
	p.done()
	fmt.Fprintf(p.w, format+"...", a...)
	if !p.live {
		fmt.Fprintln(p.w)
		return
	}
	p.open = true
}

// done closes the line of the step that was running.
func (p *updateProgress) done() {
	if p.open {
		fmt.Fprintln(p.w, " done")
		p.open = false
	}
}

// fail ends the line of a step that did not work, before its error is printed.
func (p *updateProgress) fail() {
	if p.open {
		fmt.Fprintln(p.w, " failed")
		p.open = false
	}
}

func (p *updateProgress) on(s update.Step) {
	switch s.Name {
	case update.StepChecksums:
		p.step("Reading the release's checksums")
	case update.StepDownload:
		p.download(s)
	case update.StepVerify:
		p.endDownload()
		p.step("Checking the SHA-256")
	case update.StepTry:
		p.step("Trying the new binary")
	case update.StepReplace:
		p.step("Putting it in place (the old one is kept as .previous)")
	}
}

func (p *updateProgress) download(s update.Step) {
	if s.Done == 0 {
		p.done()
		size := ""
		if s.Total > 0 {
			size = " (" + megabytes(s.Total) + ")"
		}
		fmt.Fprintf(p.w, "Downloading %s%s\n", s.File, size)
		p.started, p.drawn, p.quarter = time.Now(), time.Time{}, 0
		return
	}
	last := s.Total > 0 && s.Done >= s.Total
	if !p.live {
		if s.Total > 0 && s.Done*4/s.Total > p.quarter {
			p.quarter = s.Done * 4 / s.Total
			fmt.Fprintf(p.w, "  %d%% (%s of %s)\n", p.quarter*25, megabytes(s.Done), megabytes(s.Total))
		}
		return
	}
	if !last && time.Since(p.drawn) < 100*time.Millisecond {
		return
	}
	p.drawn = time.Now()
	speed := ""
	if el := time.Since(p.started).Seconds(); el > 0.5 {
		speed = "  " + megabytes(int64(float64(s.Done)/el)) + "/s"
	}
	if s.Total <= 0 {
		fmt.Fprintf(p.w, "\r  %s%s\033[K", megabytes(s.Done), speed)
		return
	}
	const width = 30
	fill := int(s.Done * width / s.Total)
	fmt.Fprintf(p.w, "\r  [%s%s] %3d%%  %s of %s%s\033[K", strings.Repeat("#", fill), strings.Repeat("-", width-fill),
		s.Done*100/s.Total, megabytes(s.Done), megabytes(s.Total), speed)
}

func (p *updateProgress) endDownload() {
	if p.live && !p.drawn.IsZero() {
		fmt.Fprintln(p.w)
		p.drawn = time.Time{}
	}
}

func megabytes(n int64) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}
