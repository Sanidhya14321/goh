package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Sanidhya14321/goh/internal/core"
)

// A stream that goes silent ends as an interrupted stream after the idle
// limit, not after a total request timeout; a slow but live stream finishes.
func TestStreamIdleWatchdog(t *testing.T) {
	old := streamIdle
	streamIdle = 300 * time.Millisecond
	defer func() { streamIdle = old }()
	stall := make(chan struct{})
	defer close(stall)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, textFrame("partial"))
		w.(http.Flusher).Flush()
		if r.Header.Get("X-Live") == "" {
			select {
			case <-stall:
			case <-r.Context().Done():
			}
			return
		}
		for i := 0; i < 4; i++ { // 4 × 200ms > idle limit in total, never silent for it
			time.Sleep(200 * time.Millisecond)
			io.WriteString(w, textFrame("."))
			w.(http.Flusher).Flush()
		}
		io.WriteString(w, finish("stop")+"data: [DONE]\n\n")
	}))
	defer s.Close()
	c := New(core.Config{Endpoint: s.URL, Model: "fixture"})
	start := time.Now()
	_, err := c.Complete(context.Background(), nil, nil, nil)
	if !errors.Is(err, ErrInterrupted) || time.Since(start) > 5*time.Second {
		t.Fatalf("stalled stream: %v after %v", err, time.Since(start))
	}
	c.HTTP.Transport = headerTransport{"X-Live", "1"}
	if r, err := c.Complete(context.Background(), nil, nil, nil); err != nil || r.Message.Content != "partial...." {
		t.Fatalf("live stream: %q %v", r.Message.Content, err)
	}
}

type headerTransport struct{ k, v string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set(h.k, h.v)
	return http.DefaultTransport.RoundTrip(r)
}
