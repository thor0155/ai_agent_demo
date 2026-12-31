package handler

import (
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// conn is a response whose connection has a write deadline.
type conn struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (c *conn) SetWriteDeadline(t time.Time) error {
	c.deadline = t
	return nil
}

// While the model thinks, the pings alone keep the stream from being cut off.
func TestPingsWhileTheModelThinks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &conn{ResponseRecorder: httptest.NewRecorder()}
		s := newEventStream(w)
		s.send("start", struct{}{})
		time.Sleep(time.Second) // look a second after each ping, not at the same time
		for range 10 {          // longer than one deadline
			time.Sleep(pingEvery)
			s.mu.Lock()
			left := time.Until(w.deadline)
			s.mu.Unlock()
			assert.Equal(t, writeTimeout-time.Second, left, "each ping moves the deadline")
		}
		s.close()
		sent := w.Body.String()
		time.Sleep(2 * pingEvery)
		assert.Equal(t, sent, w.Body.String(), "nothing is written after close")
		assert.Contains(t, sent, "event: start\ndata: {}\n\n: ping\n\n: ping\n\n")
	})
	assert.Less(t, pingEvery, writeTimeout, "a deadline that has passed cannot be moved")
}
