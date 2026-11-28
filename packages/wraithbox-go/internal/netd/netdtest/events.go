package netdtest

import (
	"log/slog"
	"sync"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
)

// Event is one event an Events fake took.
type Event struct {
	Decision netd.Decision
	Rule     netd.Rule
	Count    uint64
}

// Events is a netd.Events that keeps every event in order. It is safe
// for concurrent use.
type Events struct {
	// Hook, when not nil, is called with each event after it is kept and
	// before Event returns, so a test sees what the caller did before
	// and after it raised the event. Set it before the first event.
	Hook func(Event)

	mu   sync.Mutex
	list []Event
}

// Event keeps one event (netd.Events).
func (e *Events) Event(d netd.Decision, rule netd.Rule, count uint64, _ []slog.Attr) {
	ev := Event{Decision: d, Rule: rule, Count: count}
	e.mu.Lock()
	e.list = append(e.list, ev)
	e.mu.Unlock()
	if e.Hook != nil {
		e.Hook(ev)
	}
}

// List returns the events so far, in order.
func (e *Events) List() []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Event(nil), e.list...)
}

// Count returns how many events of rule were taken.
func (e *Events) Count(rule netd.Rule) uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var n uint64
	for _, ev := range e.list {
		if ev.Rule == rule {
			n++
		}
	}
	return n
}

// WaitCount waits up to a second for an event of rule, and returns how
// many were taken.
func (e *Events) WaitCount(rule netd.Rule) uint64 {
	deadline := time.Now().Add(time.Second)
	for e.Count(rule) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	return e.Count(rule)
}
