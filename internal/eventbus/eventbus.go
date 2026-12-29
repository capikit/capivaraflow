// Package eventbus is an in-memory publish/subscribe hub used to stream live
// updates (agent output, graph patches, execution progress) to SSE clients.
package eventbus

import (
	"sync"
	"time"
)

// Event is a message published on a topic.
type Event struct {
	Topic string    `json:"-"`
	Type  string    `json:"type"`
	Data  any       `json:"data"`
	At    time.Time `json:"at"`
}

// Bus fans events out to subscribers. Slow subscribers drop events rather
// than block publishers.
type Bus struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

// New creates a bus.
func New() *Bus { return &Bus{subs: map[string]map[chan Event]struct{}{}} }

// Publish sends an event to every subscriber of topic.
func (b *Bus) Publish(topic, typ string, data any) {
	ev := Event{Topic: topic, Type: typ, Data: data, At: time.Now().UTC()}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[topic] {
		select {
		case ch <- ev:
		default: // drop for slow consumers
		}
	}
}

// Subscribe returns a channel of events for topic and a cancel function.
func (b *Bus) Subscribe(topic string) (<-chan Event, func()) {
	ch := make(chan Event, 256)
	b.mu.Lock()
	if b.subs[topic] == nil {
		b.subs[topic] = map[chan Event]struct{}{}
	}
	b.subs[topic][ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs[topic], ch)
			if len(b.subs[topic]) == 0 {
				delete(b.subs, topic)
			}
			b.mu.Unlock()
			close(ch)
		})
	}
}

// ServerTopic is for what every open screen should know, whatever it shows
// (the steps that exist changed). It carries no data of any workspace.
const ServerTopic = "server"

// WorkflowTopic is the topic for everything about one workflow.
func WorkflowTopic(id string) string { return "wf:" + id }

// ConversationTopic is the topic of an assistant conversation that belongs
// to no workflow (the workspace assistant, opened from any screen).
func ConversationTopic(id string) string { return "conv:" + id }

// WorkspaceTopic is the topic of what happens anywhere in a workspace: the
// runs of all its workflows, as they are queued, begin, wait and end.
func WorkspaceTopic(id string) string { return "ws:" + id }
