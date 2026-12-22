// Package rolelink is how the roles of the binary talk when they run in
// processes of their own: one JSON object per line over a local socket.
// The server's side and a role's side both read and write Frames; what
// the operations mean belongs to each role (internal/agent/remote.go,
// internal/engine/remote.go).
package rolelink

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Frame is one message on the wire.
type Frame struct {
	Op string `json:"op"`
	// Turn names the piece of work the message belongs to (a turn of the
	// assistant, a step of a run).
	Turn string          `json:"turn,omitempty"`
	ID   uint64          `json:"id,omitempty"` // a request and its reply
	Body json.RawMessage `json:"body,omitempty"`
	Err  string          `json:"err,omitempty"`
}

// MaxFrame bounds one line: a conversation's history or a step's items
// fit with room.
const MaxFrame = 64 << 20

// Wire reads and writes frames on a connection.
type Wire struct {
	c  io.ReadWriteCloser
	rd *bufio.Reader
	mu sync.Mutex // one writer at a time
	// Gone is closed (by Leave) when the connection has ended.
	Gone chan struct{}
	once sync.Once
}

func NewWire(c io.ReadWriteCloser) *Wire {
	return &Wire{c: c, rd: bufio.NewReaderSize(c, 64<<10), Gone: make(chan struct{})}
}

// Send writes one frame; frames from several goroutines do not mix.
func (w *Wire) Send(f Frame) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if len(b) >= MaxFrame {
		// The other side would end the link on reading it, and with it
		// everything else in flight: this one message fails instead.
		return ErrTooLarge
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err = w.c.Write(append(b, '\n'))
	return err
}

// Read returns the next frame. A line that is not a frame, or one longer
// than MaxFrame, is an error: the link ends instead of guessing.
func (w *Wire) Read() (Frame, error) {
	var f Frame
	var line []byte
	for {
		part, err := w.rd.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > MaxFrame {
			return f, ErrTooLarge
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return f, err
		}
		break
	}
	return f, json.Unmarshal(line, &f)
}

// Close ends the connection.
func (w *Wire) Close() error { return w.c.Close() }

// Leave marks the link as ended, for those waiting on Gone.
func (w *Wire) Leave() { w.once.Do(func() { close(w.Gone) }) }

// ErrTooLarge: a message over MaxFrame, which is not sent.
var ErrTooLarge = errors.New("role link: message too large")

// Body encodes a message's content, for values known to encode (plain
// structs of the link). What users' data may hold goes through Encode.
func Body(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// Encode is Body for content that may not encode (a number JSON has no
// form for, such as NaN) or may be too large to send.
func Encode(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) >= MaxFrame-1024 { // room for the frame around it
		return nil, ErrTooLarge
	}
	return b, nil
}
