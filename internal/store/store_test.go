package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/zushw/position-ingest/internal/position"
)

func open(t *testing.T) *Store {
	t.Helper()
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, uri, fmt.Sprintf("test_%d", time.Now().UnixNano()), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.history.Database().Drop(ctx)
		_ = s.Close(ctx)
	})
	return s
}

// Every position is sent twice, shuffled, by several workers at once. The end must be the same as if
// each had arrived once and in order.
func TestSaveDoesNotDependOnOrderOrRepetition(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	const vehicles, each = 20, 50
	base := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	var packets []position.Packet
	for v := range vehicles {
		for i := range each {
			p := position.Packet{VehicleID: fmt.Sprintf("v%02d", v), Positions: []position.Position{
				{RecordedAt: base.Add(time.Duration(i) * time.Second), Lat: float64(i), Lon: float64(v)},
			}}
			packets = append(packets, p, p)
		}
	}
	rand.Shuffle(len(packets), func(i, j int) { packets[i], packets[j] = packets[j], packets[i] })

	var wg sync.WaitGroup
	const size = 40
	for start := 0; start < len(packets); start += size {
		wg.Go(func() {
			if err := s.Save(ctx, packets[start:min(start+size, len(packets))]); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	if n, err := s.CountPrefix(ctx, "v"); err != nil || n != vehicles*each {
		t.Errorf("history has %d positions (%v), want %d", n, err, vehicles*each)
	}
	for v := range vehicles {
		got, ok, err := s.Last(ctx, fmt.Sprintf("v%02d", v))
		want := position.Position{RecordedAt: base.Add((each - 1) * time.Second), Lat: each - 1, Lon: float64(v)}
		if err != nil || !ok || got != want {
			t.Errorf("last position of v%02d = %+v (%v, %v), want %+v", v, got, ok, err, want)
		}
	}
}
