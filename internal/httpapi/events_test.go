package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/carlos-sarmiento/git-view/internal/operations"
)

func TestBrokerSubscriberCountTracksLiveSSEClients(t *testing.T) {
	broker := NewBroker()
	server := httptest.NewServer(broker)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if broker.SubscriberCount() != 1 {
		t.Fatalf("subscriber count=%d, want 1", broker.SubscriberCount())
	}
	cancel()
	_ = response.Body.Close()
	deadline := time.Now().Add(time.Second)
	for broker.SubscriberCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if broker.SubscriberCount() != 0 {
		t.Fatalf("subscriber count after disconnect=%d", broker.SubscriberCount())
	}
}

func TestBrokerSubscriberOverflowRequiresResyncBeforeNormalDelivery(t *testing.T) {
	broker := NewBroker()
	id, events, replay, complete := broker.subscribeWithBuffer(0, 1)
	defer broker.unsubscribe(id)
	if !complete || len(replay) != 0 {
		t.Fatalf("initial replay=%+v complete=%v", replay, complete)
	}

	broker.Publish("scan", "", nil)
	broker.Publish("repository", "repo", nil)
	broker.Publish("operation", "repo", nil)

	select {
	case event := <-events:
		if event.Type != "resync" || event.ID != "event_3" {
			t.Fatalf("first event after overflow = %+v, want event_3 resync", event)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive a resync boundary")
	}

	broker.Publish("scan", "", nil)
	select {
	case event := <-events:
		if event.Type != "scan" || event.ID != "event_4" {
			t.Fatalf("event after resync = %+v, want event_4 scan", event)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not resume normal ordered delivery")
	}
}

func TestOperationGapIsForwardedAsSSEResync(t *testing.T) {
	server := &Server{Events: NewBroker()}
	id, events, _, _ := server.Events.subscribeWithBuffer(0, 1)
	defer server.Events.unsubscribe(id)

	server.forwardOperationEvent(operations.Event{Type: operations.EventResync})
	select {
	case event := <-events:
		if event.Type != "resync" {
			t.Fatalf("forwarded event = %+v, want resync", event)
		}
	case <-time.After(time.Second):
		t.Fatal("operation gap was not forwarded to SSE")
	}
}
