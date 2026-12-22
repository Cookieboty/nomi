package gwstore

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type trackingRequestBody struct {
	*strings.Reader
	once   sync.Once
	closed chan struct{}
}

func (b *trackingRequestBody) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

func TestRoundTripInMemory_UnaryJSON(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:9999/v1/test", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := roundTripInMemory(h, req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("content-type = %q, want application/json", got)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("body = %q", string(body))
	}
}

func TestRoundTripInMemory_SSEStreamingAndCancel(t *testing.T) {
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		f := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: first\n\n")
		f.Flush()
		<-release
		_, _ = io.WriteString(w, "data: second\n\n")
		f.Flush()
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:9999/v1/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := roundTripInMemory(h, req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	rd := bufio.NewReader(resp.Body)
	line, err := rd.ReadString('\n')
	if err != nil {
		t.Fatalf("read first chunk failed: %v", err)
	}
	if line != "data: first\n" {
		t.Fatalf("first line = %q", line)
	}
	// Release second chunk and verify streaming continues.
	close(release)
	_, _ = rd.ReadString('\n') // blank line
	line2, err := rd.ReadString('\n')
	if err != nil {
		t.Fatalf("read second chunk failed: %v", err)
	}
	if line2 != "data: second\n" {
		t.Fatalf("second line = %q", line2)
	}

	// Verify context cancellation aborts blocked stream.
	blockCtx, blockCancel := context.WithCancel(context.Background())
	blockHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	})
	breq, _ := http.NewRequestWithContext(blockCtx, http.MethodGet, "http://127.0.0.1:9999/v1/block", nil)
	bresp, err := roundTripInMemory(blockHandler, breq)
	if err != nil {
		t.Fatal(err)
	}
	defer bresp.Body.Close()

	go func() {
		time.Sleep(20 * time.Millisecond)
		blockCancel()
	}()
	_, err = io.ReadAll(bresp.Body)
	if err == nil {
		t.Fatal("expected error after context cancel")
	}
}

func TestRoundTripInMemory_CloseCancelsHandler(t *testing.T) {
	body := &trackingRequestBody{Reader: strings.NewReader("{}"), closed: make(chan struct{})}
	handlerDone := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
		close(handlerDone)
	})
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:9999/v1/close", body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := roundTripInMemory(h, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handlerDone:
	case <-time.After(time.Second):
		t.Fatal("closing response did not cancel handler")
	}
	select {
	case <-body.closed:
	case <-time.After(time.Second):
		t.Fatal("closing response did not close request body")
	}
}
