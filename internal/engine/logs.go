package engine

import (
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// Limits keep a chatty node from filling the database.
const (
	maxLogLines   = 1000
	maxLogLineLen = 4000
)

// logBuffer collects what one node run logs; nodes may log from goroutines.
type logBuffer struct {
	mu      sync.Mutex
	l       []domain.LogLine
	dropped int
}

func (b *logBuffer) add(msg string) {
	if b == nil {
		return
	}
	if len(msg) > maxLogLineLen {
		msg = msg[:maxLogLineLen] + "…"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.l) >= maxLogLines {
		b.dropped++
		return
	}
	b.l = append(b.l, domain.LogLine{Time: time.Now().UTC(), Message: msg})
}

func (b *logBuffer) lines() []domain.LogLine {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := append([]domain.LogLine(nil), b.l...)
	if b.dropped > 0 {
		out = append(out, domain.LogLine{Time: time.Now().UTC(), Message: "… more lines were not kept"})
	}
	return out
}
