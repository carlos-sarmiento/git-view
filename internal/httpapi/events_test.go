package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
