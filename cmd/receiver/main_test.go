package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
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
		"valid, and too big":  valid() + strings.Repeat(" ", maxBody),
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

// Creating the history is the processor's: a receiver that did it would wait for the database before taking a packet.
func TestTheReceiverStartsWithoutADatabase(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	t.Setenv("ADDR", address)
	t.Setenv("MONGO_URI", "mongodb://127.0.0.1:1")
	t.Setenv("AMQP_URL", "amqp://127.0.0.1:1/")
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- run(ctx) }()
	defer func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	}()
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(50 * time.Millisecond) {
		if res, err := http.Get("http://" + address + "/healthz"); err == nil {
			_ = res.Body.Close()
			return
		}
	}
	t.Error("not receiving 5 s after the start")
}

func TestTheAnswersAreCounted(t *testing.T) {
	post(&fakeQueue{}, valid())
	if status, body := get(t, nil, "/metrics"); status != http.StatusOK || !strings.Contains(body, `receiver_packets_total{answer="Accepted"}`) {
		t.Errorf("%d, and no count of what was accepted", status)
	}
}
