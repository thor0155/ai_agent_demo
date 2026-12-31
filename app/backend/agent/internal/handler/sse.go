package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	// A comment goes out this often while the model thinks, so that no proxy
	// takes the connection for dead.
	pingEvery = 10 * time.Second
	// Each write moves the connection's deadline to this far ahead; the
	// server's own would end the stream. It must be longer than pingEvery: a
	// deadline that has passed cannot be moved.
	writeTimeout = 30 * time.Second
)

// eventStream writes server-sent events. Nothing is written before the first
// one, so until then the handler can still answer with an error.
//
// A failed write is not reported: it means that the client left, which
// cancels the request's context.
type eventStream struct {
	w    http.ResponseWriter
	rc   *http.ResponseController
	stop chan struct{} // nil until the first event
	wg   sync.WaitGroup
	mu   sync.Mutex // the pings come from their own goroutine
}

func newEventStream(w http.ResponseWriter) *eventStream {
	return &eventStream{w: w, rc: http.NewResponseController(w)}
}

func (s *eventStream) started() bool { return s.stop != nil }

func (s *eventStream) send(event string, data any) {
	b, err := json.Marshal(data)
	if err != nil { // the events are plain structs
		panic(err)
	}
	if !s.started() {
		h := s.w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Accel-Buffering", "no") // nginx passes each event on at once
		s.stop = make(chan struct{})
		s.wg.Go(s.ping)
	}
	s.write(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
}

func (s *eventStream) ping() {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.write(": ping\n\n")
		}
	}
}

func (s *eventStream) write(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.rc.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, _ = s.w.Write([]byte(text))
	_ = s.rc.Flush()
}

// close ends the pings: the writer is not valid after the handler returns.
func (s *eventStream) close() {
	if s.started() {
		close(s.stop)
		s.wg.Wait()
	}
}
