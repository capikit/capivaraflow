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
}

// follows reports whether a kind has a path to follow.
func follows(kind string) bool { return kind == "container" || kind == "domain" }

func whyOf(ctx context.Context, c *Client, kind, name string) (whyAnswer, error) {
	var w whyAnswer
	err := c.Do(ctx, "POST", c.resourcePath(kind, name, "actions", "why"), map[string]any{}, &w)
	return w, err
}

var stopNames = map[string]string{"domain": "Domain", "https": "HTTPS", "firewall": "Firewall", "port": "Port", "copies": "Copies", "app": "App", "panel": "Panel"}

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
	if w.Works {
		return b.String()
	}
	b.WriteString("\n" + w.trouble())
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
	if len(w.Lines) > 0 {
		b.WriteString("\nThe last lines it wrote:\n")
		for _, l := range w.Lines {
			b.WriteString("  " + l + "\n")
		}
	}
	return b.String()
}

// notWorking is the error of a container that was made and does not work.
func (w whyAnswer) notWorking() error {
	return errors.New("it was made, and does not work yet\n\n" + strings.TrimRight(w.text(), "\n"))
}
