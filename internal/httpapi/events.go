package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// sseHistoryLimit bounds the per-broker replay buffer. Reconnecting clients that
// present a Last-Event-ID within this window receive the missed events; anything
// older triggers a resync sentinel instructing the client to refetch.
const sseHistoryLimit = 256

// sseWriteTimeout bounds a single SSE write/flush so a stalled reader cannot pin
// the handler goroutine indefinitely.
const sseWriteTimeout = 10 * time.Second

type Event struct {
	ID           string    `json:"id"`
	Type         string    `json:"type"`
	At           time.Time `json:"at"`
	RepositoryID string    `json:"repositoryId,omitempty"`
	Payload      any       `json:"payload,omitempty"`
}

type Broker struct {
	mu          sync.RWMutex
	subscribers map[uint64]chan Event
	history     []Event
	nextID      atomic.Uint64
	nextEvent   atomic.Uint64
}

func NewBroker() *Broker { return &Broker{subscribers: make(map[uint64]chan Event)} }

func (b *Broker) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subscribers)
}

func (b *Broker) Publish(kind, repositoryID string, payload any) {
	event := Event{
		ID: fmt.Sprintf("event_%d", b.nextEvent.Add(1)), Type: kind,
		At: time.Now().UTC(), RepositoryID: repositoryID, Payload: payload,
	}
	b.mu.Lock()
	b.history = append(b.history, event)
	if len(b.history) > sseHistoryLimit {
		b.history = append([]Event(nil), b.history[len(b.history)-sseHistoryLimit:]...)
	}
	for _, subscriber := range b.subscribers {
		select {
		case subscriber <- event:
		default:
			replaceWithSSEResync(subscriber, event)
		}
	}
	b.mu.Unlock()
}

// subscribe registers a live channel and, atomically with respect to Publish,
// snapshots any events the client missed since lastEventID. complete reports
// whether the replay slice covers the full gap; when false the caller must emit
// a resync sentinel because older events have already been evicted.
func (b *Broker) subscribe(lastEventID uint64) (uint64, chan Event, []Event, bool) {
	return b.subscribeWithBuffer(lastEventID, 64)
}

func (b *Broker) subscribeWithBuffer(lastEventID uint64, buffer int) (uint64, chan Event, []Event, bool) {
	if buffer <= 0 {
		buffer = 1
	}
	channel := make(chan Event, buffer)
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextID.Add(1)
	b.subscribers[id] = channel
	replay, complete := b.replaySince(lastEventID)
	return id, channel, replay, complete
}

// replaceWithSSEResync collapses a full live backlog to one explicit gap
// boundary. Reusing the triggering event ID means a reconnect begins after the
// state boundary the client was instructed to rebuild.
func replaceWithSSEResync(subscriber chan Event, event Event) {
	for {
		select {
		case <-subscriber:
		default:
			subscriber <- Event{ID: event.ID, Type: "resync", At: time.Now().UTC()}
			return
		}
	}
}

func (b *Broker) unsubscribe(id uint64) {
	b.mu.Lock()
	delete(b.subscribers, id)
	b.mu.Unlock()
}

// replaySince returns the retained events newer than lastEventID. The caller
// must hold b.mu. complete is false when events between lastEventID and the
// oldest retained event have already been evicted (an unrecoverable gap).
func (b *Broker) replaySince(lastEventID uint64) ([]Event, bool) {
	latest := b.nextEvent.Load()
	if lastEventID == 0 || lastEventID >= latest {
		return nil, true
	}
	if len(b.history) == 0 {
		return nil, false
	}
	complete := eventNumber(b.history[0].ID) <= lastEventID+1
	var replay []Event
	for _, event := range b.history {
		if eventNumber(event.ID) > lastEventID {
			replay = append(replay, event)
		}
	}
	return replay, complete
}

func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	controller := http.NewResponseController(w)
	if _, ok := w.(http.Flusher); !ok {
		http.Error(w, "streaming is unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	lastEventID := eventNumber(r.Header.Get("Last-Event-ID"))
	id, channel, replay, complete := b.subscribe(lastEventID)
	defer b.unsubscribe(id)

	if err := writeSSE(controller, w, ": gitviewer event stream\n\n"); err != nil {
		return
	}
	if !complete {
		if err := writeEvent(controller, w, Event{
			ID: fmt.Sprintf("event_%d", b.nextEvent.Load()), Type: "resync", At: time.Now().UTC(),
		}); err != nil {
			return
		}
	} else {
		for _, event := range replay {
			if err := writeEvent(controller, w, event); err != nil {
				return
			}
		}
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if err := writeSSE(controller, w, ": heartbeat\n\n"); err != nil {
				return
			}
		case event, ok := <-channel:
			if !ok {
				return
			}
			if err := writeEvent(controller, w, event); err != nil {
				return
			}
		}
	}
}

func writeEvent(controller *http.ResponseController, w io.Writer, event Event) error {
	data, err := json.Marshal(event)
	if err != nil {
		return nil
	}
	return writeSSE(controller, w, fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", event.ID, event.Type, data))
}

// writeSSE bounds a single frame with a write deadline and flushes it. A failure
// (including a stalled reader hitting the deadline) is reported so the caller can
// treat it as a disconnect and return.
func writeSSE(controller *http.ResponseController, w io.Writer, payload string) error {
	_ = controller.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	if _, err := io.WriteString(w, payload); err != nil {
		return err
	}
	return controller.Flush()
}

// eventNumber extracts the monotonic counter from an "event_N" identifier,
// returning 0 for absent or malformed values (a fresh subscription).
func eventNumber(id string) uint64 {
	id = strings.TrimSpace(id)
	if id == "" {
		return 0
	}
	if suffix, ok := strings.CutPrefix(id, "event_"); ok {
		id = suffix
	}
	number, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return 0
	}
	return number
}
