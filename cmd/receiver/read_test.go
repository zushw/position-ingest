package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zushw/position-ingest/internal/brokertest"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/store"
)

func get(t *testing.T, db history, path string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	routes(&fakeQueue{}, db).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w.Code, strings.TrimSpace(w.Body.String())
}

// saved is a database of the test's own with the positions of one vehicle.
func saved(t *testing.T, vehicle string, at ...time.Time) *store.Store {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	db, err := store.Open(context.Background(), uri, fmt.Sprintf("test_%d", time.Now().UnixNano()), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		db.Close()
	})
	var packets []position.Packet
	for i, at := range at {
		packets = append(packets, position.Packet{VehicleID: vehicle, Positions: []position.Position{{RecordedAt: at, Lat: float64(i), Lon: -46.5}}})
	}
	if err := db.Save(context.Background(), packets); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestReadsAVehicle(t *testing.T) {
	at := time.Date(2026, 12, 23, 12, 0, 0, 500e6, time.UTC)
	db := saved(t, "truck 7", at, at.Add(time.Minute))
	for _, tt := range []struct {
		path   string
		status int
		body   string
	}{
		{"/v1/vehicles/truck%207/position", 200, `{"vehicle_id":"truck 7","recorded_at":"2026-12-23T12:01:00.5Z","lat":1,"lon":-46.5}`},
		{"/v1/vehicles/truck%207/positions?from=2026-12-23T12:00:00Z&to=2026-12-23T13:00:00Z", 200,
			`{"vehicle_id":"truck 7","positions":[{"recorded_at":"2026-12-23T12:00:00.5Z","lat":0,"lon":-46.5},{"recorded_at":"2026-12-23T12:01:00.5Z","lat":1,"lon":-46.5}]}`},
		// The same hour in another zone.
		{"/v1/vehicles/truck%207/positions?from=2026-12-23T09:01:00-03:00&to=2026-12-23T10:00:00-03:00", 200,
			`{"vehicle_id":"truck 7","positions":[{"recorded_at":"2026-12-23T12:01:00.5Z","lat":1,"lon":-46.5}]}`},
		// A start before the year 0 in UTC, which JSON could not write back: the answer begins at what is stored.
		{"/v1/vehicles/truck%207/positions?from=0000-01-01T00:00:00%2B23:00&to=2026-12-23T12:00:30Z", 200,
			`{"vehicle_id":"truck 7","positions":[{"recorded_at":"2026-12-23T12:00:00.5Z","lat":0,"lon":-46.5}]}`},
		{"/v1/vehicles/nobody/position", 404, "no position of this vehicle"},
		{"/v1/vehicles/nobody/positions?from=2026-12-23T12:00:00Z&to=2026-12-23T13:00:00Z", 200, `{"vehicle_id":"nobody","positions":[]}`},
		// Nothing can be dated far ahead of now, so there is nothing to look through there.
		{"/v1/vehicles/truck%207/positions?from=2200-01-01T00:00:00Z&to=9999-01-01T00:00:00Z", 200, `{"vehicle_id":"truck 7","positions":[]}`},
	} {
		if status, body := get(t, db, tt.path); status != tt.status || body != tt.body {
			t.Errorf("%s\n%d %s\nwant %d %s", tt.path, status, body, tt.status, tt.body)
		}
	}
}

func TestABadPeriodIsRefused(t *testing.T) {
	const at = "2026-12-23T12:00:00Z"
	for _, query := range []string{
		"", "from=" + at, "to=" + at, "from=yesterday&to=" + at, "from=" + at + "&to=1766491200",
		"from=" + at + "&to=" + at, "from=2026-12-23T13:00:00Z&to=" + at,
	} {
		if status, body := get(t, nil, "/v1/vehicles/v1/positions?"+query); status != http.StatusBadRequest {
			t.Errorf("%q: %d %s", query, status, body)
		}
	}
}

type asked struct {
	history
	limit   int
	lookFor time.Duration
	next    time.Time
}

func (a *asked) Between(_ context.Context, _ string, _, _ time.Time, limit int, lookFor time.Duration) ([]position.Position, time.Time, error) {
	a.limit, a.lookFor = limit, lookFor
	return nil, a.next, nil
}

// An answer has at most 10,000 positions, and says from what time to go on when it is not the whole period.
func TestAPartOfAPeriodSaysWhereToGoOn(t *testing.T) {
	db := &asked{next: time.Date(2026, 12, 23, 12, 30, 0, 1e6, time.UTC)}
	status, body := get(t, db, "/v1/vehicles/v1/positions?from=2026-12-23T12:00:00Z&to=2026-12-23T13:00:00Z")
	var answer struct {
		NextFrom  time.Time         `json:"next_from"`
		Positions []json.RawMessage `json:"positions"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil || status != 200 || !answer.NextFrom.Equal(db.next) || answer.Positions == nil {
		t.Errorf("%d %s (%v)", status, body, err)
	}
	if db.limit != 10_000 {
		t.Errorf("asked for %d positions", db.limit)
	}
	if db.lookFor != time.Second {
		t.Errorf("looks through a long period for %s", db.lookFor)
	}
}

type broken struct{ history }

func (broken) Last(context.Context, string) (position.Position, bool, error) {
	return position.Position{}, false, errors.New("mongo at 10.0.0.1 said no")
}

func (broken) Between(context.Context, string, time.Time, time.Time, int, time.Duration) ([]position.Position, time.Time, error) {
	return nil, time.Time{}, errors.New("mongo at 10.0.0.1 said no")
}

// With the database away or frozen, a read is told so in 2 seconds, and packets go on being accepted: also by a
// receiver that started without it.
func TestWithoutADatabaseReadsAreRefusedAndPacketsAccepted(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	address, q := newQueue(t)
	const period = "positions?from=2026-12-23T12:00:00Z&to=2026-12-23T13:00:00Z"
	if status, body := get(t, broken{}, "/v1/vehicles/v1/position"); status != 503 || strings.Contains(body, "10.0.0.1") {
		t.Errorf("%d %s", status, body)
	}
	for name, take := range map[string]func(*brokertest.Proxy){"stopped": (*brokertest.Proxy).Cut, "frozen": (*brokertest.Proxy).Freeze} {
		for _, when := range []string{"before the start", "after the start"} {
			t.Run(name+" "+when, func(t *testing.T) {
				proxy := brokertest.NewProxy(t, uri)
				if when == "before the start" {
					take(proxy)
				}
				db, err := store.Connect(proxy.URL, "test_away")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(db.Close)
				base := start(t, address, q, db)
				if when == "after the start" {
					if status, body := call(t, http.MethodGet, base+"/v1/vehicles/v1/position", ""); status != 404 {
						t.Fatalf("with the database: %d %s", status, body)
					}
					take(proxy)
				}
				for _, path := range []string{"position", period} {
					began := time.Now()
					status, body := call(t, http.MethodGet, base+"/v1/vehicles/v1/"+path, "")
					if took := time.Since(began); status != 503 || took > 2*time.Second {
						t.Errorf("%s: %d %s after %s", path, status, body, took)
					}
				}
				if status, body := call(t, http.MethodPost, base+"/v1/positions", valid()); status != http.StatusAccepted {
					t.Errorf("a packet: %d %s", status, body)
				}
			})
		}
	}
}

// start runs a receiver until the test ends, and returns its address once it takes packets.
func start(t *testing.T, amqpURL string, q queue.Queue, db history) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listener, amqpURL, q, 2, db) }()
	t.Cleanup(func() {
		stop()
		if err := <-served; err != nil {
			t.Error(err)
		}
	})
	base := "http://" + listener.Addr().String()
	for range 100 {
		if status, _ := call(t, http.MethodPost, base+"/v1/positions", valid()); status == http.StatusAccepted {
			return base
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the receiver never accepted a packet")
	return ""
}

func call(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(got)
}

// full has for every read an answer of some 200 KB, and counts them. Linux keeps a smaller one by itself, and nobody would be
// stuck; to write 32 larger ones takes a busy computer longer than answerTimeout.
type full struct {
	history
	asked atomic.Int32
}

func (f *full) Between(context.Context, string, time.Time, time.Time, int, time.Duration) ([]position.Position, time.Time, error) {
	f.asked.Add(1)
	return make([]position.Position, 2_500), time.Time{}, nil
}

// smallBuffers makes a reader that takes nothing hold the server up at once, whatever the system would keep for it.
type smallBuffers struct{ net.Listener }

func (l smallBuffers) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetWriteBuffer(4096)
	}
	return conn, err
}

// Each answer under way is held in memory, so there is a number of them, and a reader that does not take its own gives
// its place back.
func TestReadersThatDoNotTakeTheirAnswerGiveTheirPlaceBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows takes a whole answer that nobody reads, so none is ever stuck, and the services do not run there")
	}
	db := &full{}
	server := httptest.NewUnstartedServer(routes(&fakeQueue{}, db))
	server.Listener = smallBuffers{server.Listener}
	server.Start()
	t.Cleanup(server.Close)
	const path = "/v1/vehicles/v1/positions?from=2026-12-23T12:00:00Z&to=2026-12-23T13:00:00Z"
	for range 32 {
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.(*net.TCPConn).SetReadBuffer(4096)
		if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: x\r\n\r\n", path); err != nil {
			t.Fatal(err)
		}
	}
	const slow = 30 * time.Second // a busy computer; without what is tested neither wait would ever end well
	for start := time.Now(); db.asked.Load() < 32; time.Sleep(time.Millisecond) {
		if time.Since(start) > slow {
			t.Fatalf("%d reads under way, want 32", db.asked.Load())
		}
	}
	if status, _ := call(t, http.MethodGet, server.URL+path, ""); status != http.StatusServiceUnavailable {
		t.Errorf("one read more than there is place for got %d, want 503", status)
	}
	if status, body := call(t, http.MethodPost, server.URL+"/v1/positions", valid()); status != http.StatusAccepted {
		t.Errorf("a packet: %d %s", status, body)
	}
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		status, _ := call(t, http.MethodGet, server.URL+path, "")
		if status == http.StatusOK {
			return
		}
		if time.Since(start) > slow {
			t.Fatalf("a read still gets %d after %s, want 200", status, slow)
		}
	}
}
