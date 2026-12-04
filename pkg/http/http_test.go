package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPerformSSERequestReturnsWhenWatchStreamIsIdle(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	status, headers, err := performSSERequest(req, true, func([]byte) {}, 100*time.Millisecond)
	if !errors.Is(err, errSSEWatchIdle) {
		t.Fatalf("expected stream idle error, got %v", err)
	}
	if status != http.StatusOK || headers.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("lost response status or headers on timeout: %d, %v", status, headers)
	}
}

func TestPerformSSERequestKeepsWatchStreamOpenWhileReceivingData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for range 8 {
			fmt.Fprint(w, "event: message\ndata: {\"type\":\"ping\"}\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	gotData := make(chan struct{}, 1)
	status, _, err := performSSERequest(req, true, func([]byte) {
		select {
		case gotData <- struct{}{}:
		default:
		}
	}, 250*time.Millisecond)
	if status != http.StatusOK || !errors.Is(err, io.EOF) {
		t.Fatalf("expected a normal end of stream, got %d, %v", status, err)
	}
	select {
	case <-gotData:
	case <-ctx.Done():
		t.Fatal("stream bytes were not delivered to the handler")
	}
}
