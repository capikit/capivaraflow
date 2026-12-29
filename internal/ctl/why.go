package ctl

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
)

// whyAnswer is what the action "why" of a container or a domain answers:
// the path a visitor takes to it, and where it breaks what is behind it.
type whyAnswer struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Works   bool   `json:"works"`
	Summary string `json:"summary"`
	Path    []struct {
		What  string `json:"what"`
		State string `json:"state"`
		Text  string `json:"text"`
	} `json:"path"`
	Reason *struct{ Text string } `json:"reason"`
	Cause  *struct{ Text string } `json:"cause"`
	Solve  *struct{ Text, Command string }
	Lines  []string `json:"lines"`
	// Refused is the last update, when it was undone.
	Refused *struct {
		Version, Back, Now int
		Reason             struct{ Text string }
		Lines              []string
	} `json:"refused"`
}

// follows reports whether a kind has a path to follow.
func follows(kind string) bool { return kind == "container" || kind == "domain" }

func whyOf(ctx context.Context, c *Client, kind, name string) (whyAnswer, error) {
	var w whyAnswer
	err := c.Do(ctx, "POST", c.resourcePath(kind, name, "actions", "why"), map[string]any{}, &w)
	return w, err
}

var stopNames = map[string]string{"domain": "Domain", "https": "HTTPS", "firewall": "Firewall", "port": "Port", "copies": "Copies", "app": "App", "panel": "Panel", "redirect": "Redirect"}

// text is the path, one stop a line, then the reason, the cause and what
// solves it.
func (w whyAnswer) text() string {
	var b strings.Builder
	state := "works"
	if !w.Works {
		state = "NOT WORKING"
		if last := len(w.Path) - 1; last >= 0 {
			state = cmp.Or(map[string]string{"off": "OFF", "starting": "starting"}[w.Path[last].State], state)
		}
	}
	fmt.Fprintf(&b, "%s    %s    %s\n\n", w.Name, state, w.Summary)
	width := 0
	for _, s := range w.Path {
		width = max(width, len([]rune(s.Text)))
	}
	width = min(width, 60)
	for _, s := range w.Path {
		mark := map[string]string{"ok": "ok", "failed": "FAILED", "off": "OFF", "starting": "starting"}[s.State]
		line := fmt.Sprintf("  %-9s  %-*s  %s", stopNames[s.What], width, s.Text, mark)
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	switch {
	case !w.Works:
		b.WriteString("\n" + w.trouble())
	case w.Reason != nil:
		b.WriteString("\nThe new version does not work yet, and the one before goes on answering.\n" + w.trouble())
	}
	if r := w.Refused; r != nil {
		fmt.Fprintf(&b, "\nVersion %d was refused: %s\nVersion %d is back in its place, as version %d", r.Version, r.Reason.Text, r.Back, r.Now)
		if w.Works {
			b.WriteString(", and works")
		}
		b.WriteString(".\n" + wrote(fmt.Sprintf("version %d", r.Version), r.Lines))
	}
	return b.String()
}

// trouble is the end of the text: what is wrong and what to do.
func (w whyAnswer) trouble() string {
	var b strings.Builder
	line := func(label, text string) {
		if text != "" {
			fmt.Fprintf(&b, "%-11s%s\n", label, text)
		}
	}
	if w.Reason != nil {
		line("Reason:", w.Reason.Text)
	}
	if w.Cause != nil {
		line("Cause:", w.Cause.Text)
	}
	if w.Solve != nil {
		if w.Solve.Command != "" {
			line("To solve:", w.Solve.Command)
		} else {
			line("To solve:", w.Solve.Text)
		}
	}
	b.WriteString(wrote("it", w.Lines))
	return b.String()
}

// wrote is what a program said last.
func wrote(who string, lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return "\nThe last lines " + who + " wrote:\n  " + strings.Join(lines, "\n  ") + "\n"
}

// notWorking is the error of a container that was made or changed, and does
// not work as it was asked.
func (w whyAnswer) notWorking() error {
	what := "it was made, and does not work yet"
	switch {
	case w.Works && w.Reason != nil:
		what = "the change does not work yet"
	case w.Works && w.Refused != nil:
		what = "the change was undone, because it did not work"
	}
	return errors.New(what + "\n\n" + strings.TrimRight(w.text(), "\n"))
}
