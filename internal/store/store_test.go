package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/zushw/position-ingest/internal/brokertest"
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
		s.Close()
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

// The first two positions of a new vehicle reach two workers at the same time. Neither finds a stored one, both
// insert, and the loser is refused as a duplicate: if the loser is the newer, it has to be written all the same.
func TestTheNewerOfTwoFirstPositionsWins(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	older := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	newer := older.Add(time.Second)

	const rounds, vehicles = 100, 200
	stale := 0
	for round := range rounds {
		var wg sync.WaitGroup
		for _, at := range []time.Time{older, newer} {
			packets := make([]position.Packet, vehicles)
			for v := range packets {
				packets[v] = position.Packet{VehicleID: fmt.Sprintf("r%03d-%03d", round, v), Positions: []position.Position{{RecordedAt: at}}}
			}
			wg.Go(func() {
				if err := s.Save(ctx, packets); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		n, err := s.last.CountDocuments(ctx, bson.D{{Key: "t", Value: older}})
		if err != nil {
			t.Fatal(err)
		}
		stale = int(n)
	}
	if stale > 0 {
		t.Errorf("%d of %d vehicles were left with the older position", stale, rounds*vehicles)
	}
}

func TestCloseDoesNotWaitForAFrozenDatabase(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	proxy := brokertest.NewProxy(t, uri)
	s, err := Open(t.Context(), proxy.URL, fmt.Sprintf("test_%d", time.Now().UnixNano()), true)
	if err != nil {
		t.Fatal(err)
	}
	proxy.Freeze()
	closed := make(chan struct{})
	go func() {
		s.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(closeTimeout + 2*time.Second):
		t.Fatal("still closing")
	}
}

// Each worker waits for one confirmation before it asks for the next, so one sync of the disk can confirm at most one
// write of each. More than that, and somebody was told "saved" before it was on the disk.
//
// It is what happens to a MongoDB that runs alone and is asked for the majority: it starts the sync and leaves the
// waiting to the replication, which it does not have. Nothing shows until it dies at the wrong moment.
//
// It also happens to a set whose writeConcernMajorityJournalDefault is off, unless the disk is asked for in words.
func TestConfirmedMeansOnTheDisk(t *testing.T) {
	s := open(t)
	t.Run("as a set comes", func(t *testing.T) { confirmsOnDisk(t, s) })
	t.Run("in a set that does not wait by itself", func(t *testing.T) {
		waitByItself(t, s, false)
		t.Cleanup(func() { waitByItself(t, s, true) })
		confirmsOnDisk(t, s)
	})
}

// waitByItself says whether the set waits for the disk when a majority is asked for and the disk is not mentioned.
func waitByItself(t *testing.T, s *Store, wait bool) {
	t.Helper()
	ctx := context.WithoutCancel(t.Context()) // the setting goes back even after the case ends
	admin := s.client.Database("admin")
	var now struct {
		Config bson.M `bson:"config"`
	}
	if err := admin.RunCommand(ctx, bson.D{{Key: "replSetGetConfig", Value: 1}}).Decode(&now); err != nil {
		t.Fatal(err)
	}
	now.Config["version"] = now.Config["version"].(int32) + 1
	now.Config["writeConcernMajorityJournalDefault"] = wait
	if err := admin.RunCommand(ctx, bson.D{{Key: "replSetReconfig", Value: now.Config}}).Err(); err != nil {
		t.Fatal(err)
	}
}

func confirmsOnDisk(t *testing.T, s *Store) {
	t.Helper()
	syncs := func() int64 {
		t.Helper()
		status, err := s.client.Database("admin").RunCommand(t.Context(), bson.D{{Key: "serverStatus", Value: 1}}).Raw()
		if err != nil {
			t.Fatal(err)
		}
		return status.Lookup("wiredTiger", "log", "log sync operations").AsInt64()
	}
	const workers = 8
	var saved atomic.Int64
	before := syncs()
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for start := time.Now(); time.Since(start) < time.Second; {
				n := saved.Add(1)
				p := position.Packet{VehicleID: fmt.Sprintf("w%d-%d", w, n), Positions: []position.Position{{RecordedAt: time.Now().Truncate(time.Millisecond)}}}
				if err := s.Save(t.Context(), []position.Packet{p}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	done := syncs() - before + 1 // one may have been under way
	if saved.Load() > workers*done {
		t.Errorf("%d saves confirmed by %d syncs of the disk, for %d workers that wait: not all of them waited", saved.Load(), done, workers)
	}
	t.Logf("%d saves, %d syncs", saved.Load(), done)
}
