package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zushw/position-ingest/internal/brokertest"
	"github.com/zushw/position-ingest/internal/store"
)

// started runs a whole receiver with no broker to be found, and a database of this test only, reached through something
// that can take it away, even before the start. saveDirectly is the value of SAVE_DIRECTLY, and "" leaves it unset.
func started(t *testing.T, saveDirectly string, before ...func(*brokertest.Proxy)) (target string, database *brokertest.Proxy, stored func(vehicle string) bool) {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	db, err := store.Connect(uri, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Drop(context.Background())
		db.Close()
	})
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	database = brokertest.NewProxy(t, uri)
	for _, do := range before {
		do(database)
	}
	t.Setenv("ADDR", address)
	t.Setenv("MONGO_URI", database.URL)
	t.Setenv("MONGO_DATABASE", name)
	t.Setenv("AMQP_URL", "amqp://127.0.0.1:1/")
	t.Setenv("SAVE_DIRECTLY", saveDirectly)
	if saveDirectly == "" {
		_ = os.Unsetenv("SAVE_DIRECTLY") // Setenv above puts back what there was
	}
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- run(ctx) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if res, err := http.Get("http://" + address + "/healthz"); err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("not receiving 5 s after the start")
		}
	}
	return "http://" + address + "/v1/positions", database, func(vehicle string) bool {
		t.Helper()
		_, there, err := db.Last(context.Background(), vehicle)
		if err != nil {
			t.Fatal(err)
		}
		return there
	}
}

// send posts a packet of the vehicle, and gives 0 when there was no answer before ctx ended.
func send(ctx context.Context, target, vehicle string) int {
	body := fmt.Sprintf(`{"vehicle_id":%q,"positions":[{"recorded_at":%q,"lat":1,"lon":2}]}`, vehicle, time.Now().Format(time.RFC3339Nano))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return 0
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func taken(t *testing.T, target, vehicle string) {
	t.Helper()
	start, got := time.Now(), 0
	for got = send(t.Context(), target, vehicle); got != http.StatusAccepted; got = send(t.Context(), target, vehicle) {
		if time.Since(start) > 15*time.Second {
			t.Fatalf("no 202 after 15 s, the last answer was %d", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestSavingDirectlyAnswersOnlyAfterTheDatabaseHasIt(t *testing.T) {
	target, database, stored := started(t, "true")
	taken(t, target, "first")

	database.Pause()
	answer := make(chan int, 1)
	go func() { answer <- send(t.Context(), target, "held") }()
	select {
	case got := <-answer:
		t.Fatalf("answered %d before the database had the position", got)
	case <-time.After(time.Second):
	}
	database.Resume()
	if got := <-answer; got != http.StatusAccepted || !stored("held") {
		t.Errorf("answer %d, stored %v", got, stored("held"))
	}
}

func TestSavingDirectlyRefusesWhileTheDatabaseIsAway(t *testing.T) {
	target, database, stored := started(t, "true")
	taken(t, target, "first")
	refused := func(vehicle string, within time.Duration) {
		t.Helper()
		start := time.Now()
		if got := send(t.Context(), target, vehicle); got != http.StatusServiceUnavailable {
			t.Errorf("answer %d with the database frozen", got)
		}
		if took := time.Since(start); took > within {
			t.Errorf("refused after %s, want under %s", took, within)
		}
	}

	database.Pause()
	// Several at once, in the same group or in groups that wait for one another: all are answered in time.
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() { refused(fmt.Sprintf("waiting-%d", i), 5*time.Second) })
	}
	wg.Wait()
	for range 3 {
		refused("late", 500*time.Millisecond)
	}
	database.Resume()
	taken(t, target, "after")
	if !stored("after") {
		t.Error("confirmed and not stored")
	}
}

// Under load there are more packets than the groups being saved. Those that wait are refused as soon as one save fails,
// and not tried, one group after the other, against a database that does not take them.
func TestWhatWaitsIsRefusedWhenASaveFails(t *testing.T) {
	target, database, _ := started(t, "true")
	taken(t, target, "first")
	database.Pause()
	defer database.Resume()
	var wg sync.WaitGroup
	for range directWorkers { // one group for each, so that none is free
		wg.Go(func() { send(t.Context(), target, "saving") })
		time.Sleep(2 * directWait)
	}
	time.Sleep(2 * time.Second)
	start := time.Now()
	got := send(t.Context(), target, "waiting")
	// The first save fails saveLimit after it began, which was two seconds before this one was sent.
	if took := time.Since(start); got != http.StatusServiceUnavailable || took > saveLimit-time.Second {
		t.Errorf("answer %d after %s, want 503 when the first save fails", got, took)
	}
	wg.Wait()
}

// A database that is stopped closes its connections, where a frozen one keeps them open.
func TestSavingDirectlyRefusesWhenTheDatabaseClosesItsConnections(t *testing.T) {
	target, database, stored := started(t, "true")
	taken(t, target, "first")
	database.Cut()
	refused := func(vehicle string, within time.Duration) {
		t.Helper()
		start := time.Now()
		got := send(t.Context(), target, vehicle)
		if took := time.Since(start); got != http.StatusServiceUnavailable || took > within {
			t.Errorf("answer %d after %s, want 503 under %s", got, took, within)
		}
	}
	refused("first-away", 5*time.Second)
	refused("late", 500*time.Millisecond)
	database.Restore()
	taken(t, target, "after")
	if !stored("after") {
		t.Error("confirmed and not stored")
	}
}

func TestSavingDirectlyStartsWithoutTheDatabase(t *testing.T) {
	target, database, stored := started(t, "true", (*brokertest.Proxy).Cut)
	start := time.Now()
	if got := send(t.Context(), target, "early"); got != http.StatusServiceUnavailable || time.Since(start) > 500*time.Millisecond {
		t.Errorf("answer %d after %s without a database, want 503 at once", got, time.Since(start))
	}
	database.Restore()
	taken(t, target, "after")
	if !stored("after") {
		t.Error("confirmed and not stored")
	}
}

// A device that gives up leaves its packet in a group. Whoever saves that group must not wait for someone to hear.
func TestADeviceThatGoesAwayHoldsNothingBack(t *testing.T) {
	target, database, _ := started(t, "true")
	taken(t, target, "first")

	database.Pause()
	var wg sync.WaitGroup
	for range 8 { // twice the groups that are saved at once, each in a group of its own
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			send(ctx, target, "gone")
		})
		time.Sleep(70 * time.Millisecond)
	}
	wg.Wait()
	time.Sleep(200 * time.Millisecond)
	database.Resume()
	for i := range 8 {
		taken(t, target, fmt.Sprintf("after-%d", i))
	}
}

func TestSavingDirectlyIsOffUnlessAsked(t *testing.T) {
	target, _, stored := started(t, "")
	// There is no broker: what goes through the queue is refused, and what is saved directly would be taken.
	for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(50 * time.Millisecond) {
		if got := send(t.Context(), target, "queued"); got != http.StatusServiceUnavailable {
			t.Fatalf("answer %d with no broker", got)
		}
	}
	if stored("queued") {
		t.Error("saved without the queue")
	}
}
