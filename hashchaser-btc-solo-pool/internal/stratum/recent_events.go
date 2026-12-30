package stratum

import (
	"encoding/json"
	"sync"
	"time"
)

const RecentPoolEventLimit = 200

type RecentPoolEvent struct {
	Time    string `json:"time"`
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type recentPoolEvents struct {
	mu     sync.Mutex
	events [RecentPoolEventLimit]RecentPoolEvent
	next   int
	count  int
}

// rememberEvent retains diagnostic events. Routine share events are represented
// by share-health aggregates and would otherwise displace rarer pool events.
func (e *PoolEngine) rememberEvent(ev LiveEvent) {
	if ev.Type == "share" {
		return
	}
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		return
	}
	e.recent.mu.Lock()
	defer e.recent.mu.Unlock()
	e.recent.events[e.recent.next] = RecentPoolEvent{
		Time:    time.Now().UTC().Format(time.RFC3339),
		Type:    ev.Type,
		Payload: json.RawMessage(raw),
	}
	e.recent.next = (e.recent.next + 1) % RecentPoolEventLimit
	if e.recent.count < RecentPoolEventLimit {
		e.recent.count++
	}
}

func (e *PoolEngine) RecentPoolEvents() []RecentPoolEvent {
	e.recent.mu.Lock()
	defer e.recent.mu.Unlock()
	out := make([]RecentPoolEvent, 0, e.recent.count)
	start := (e.recent.next - e.recent.count + RecentPoolEventLimit) % RecentPoolEventLimit
	for i := 0; i < e.recent.count; i++ {
		out = append(out, e.recent.events[(start+i)%RecentPoolEventLimit])
	}
	return out
}
