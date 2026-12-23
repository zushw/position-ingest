package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
)

type fakeQueue struct {
	err  error
	body []byte
}

func (f *fakeQueue) Publish(_ context.Context, body []byte) error {
	f.body = body
	return f.err
}

func post(q *fakeQueue, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	receive(q)(w, httptest.NewRequest(http.MethodPost, "/v1/positions", strings.NewReader(body)))
	return w
}

func valid() string {
	return fmt.Sprintf(`{"vehicle_id":"v1","received_at":"2001-01-01T00:00:00Z","positions":[{"recorded_at":%q,"lat":1,"lon":2}]}`,
		time.Now().Format(time.RFC3339Nano))
}

func TestAcceptedOnlyWithTheQueue(t *testing.T) {
	q := &fakeQueue{}
	if w := post(q, valid()); w.Code != http.StatusAccepted {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var p position.Packet
	if err := json.Unmarshal(q.body, &p); err != nil {
		t.Fatal(err)
	}
	if time.Since(p.ReceivedAt) > time.Minute {
		t.Errorf("received_at came from the device: %s", p.ReceivedAt)
	}
}

func TestFullQueueAsksToTryLater(t *testing.T) {
	w := post(&fakeQueue{err: queue.ErrRefused}, valid())
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
		t.Errorf("status %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestRefusedDevicesAreNotToldToComeBackTogether(t *testing.T) {
	told := map[int]int{}
	for range 2600 {
		w := post(&fakeQueue{err: queue.ErrRefused}, valid())
		seconds, err := strconv.Atoi(w.Header().Get("Retry-After"))
		if err != nil || seconds < 5 || seconds > 30 {
			t.Fatalf("Retry-After is %q", w.Header().Get("Retry-After"))
		}
		told[seconds]++
	}
	if len(told) != 26 {
		t.Errorf("2600 devices were spread over %d different seconds, want the 26 from 5 to 30", len(told))
	}
	for seconds, devices := range told {
		if devices > 200 { // 100 each if they were spread perfectly
			t.Errorf("%d of 2600 were told to come back in %d s", devices, seconds)
		}
	}
}

func TestBadPacketNeverReachesTheQueue(t *testing.T) {
	now := time.Now().Format(time.RFC3339)
	for name, body := range map[string]string{
		"not json":            "{",
		"no positions":        `{"vehicle_id":"v1"}`,
		"too big":             `{"vehicle_id":"` + strings.Repeat("v", maxBody) + `"}`,
		"no coordinates":      `{"vehicle_id":"v1","positions":[{"recorded_at":"` + now + `"}]}`,
		"misnamed coordinate": `{"vehicle_id":"v1","positions":[{"recorded_at":"` + now + `","lat":1,"longitude":2}]}`,
		"two packets":         valid() + valid(),
		"something after":     valid() + "]]",
		"impossible date":     `{"vehicle_id":"v1","positions":[{"recorded_at":"0000-01-01T00:00:00+23:00","lat":1,"lon":2}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueue{}
			if w := post(q, body); w.Code != http.StatusBadRequest || q.body != nil {
				t.Errorf("status %d, published %q", w.Code, q.body)
			}
		})
	}
}
