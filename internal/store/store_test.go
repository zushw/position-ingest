package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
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

	if n, err := s.Count(ctx, base, base.Add(each*time.Second)); err != nil || n != vehicles*each {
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
func TestConfirmedMeansOnTheDisk(t *testing.T) {
	s := open(t)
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

// The identity is the device's time cut in two around the vehicle, in the order in which the history is stored.
func TestTheIdentityIsTheMinuteTheVehicleAndTheMomentInside(t *testing.T) {
	minute := time.Date(2026, 12, 23, 12, 34, 0, 0, time.UTC)
	india := time.FixedZone("", 5*3600+30*60)
	for _, tt := range []struct {
		at     time.Time
		minute time.Time
		milli  int32
	}{
		{minute, minute, 0},
		{minute.Add(time.Minute - time.Millisecond), minute, 59999},
		{minute.Add(-time.Millisecond), minute.Add(-time.Minute), 59999},
		{minute.Add(1234 * time.Millisecond).In(india), minute, 1234},
		{time.Date(1969, 12, 31, 23, 59, 59, 999e6, time.UTC), time.Date(1969, 12, 31, 23, 59, 0, 0, time.UTC), 59999},
	} {
		got := identityOf("v1", tt.at)
		if got != (identity{tt.minute, "v1", tt.milli}) || !got.recordedAt().Equal(tt.at) {
			t.Errorf("identity of %s = %+v", tt.at, got)
		}
	}
	raw, err := bson.Marshal(identityOf("v1", minute))
	if err != nil {
		t.Fatal(err)
	}
	fields, err := bson.Raw(raw).Elements()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range fields {
		names = append(names, f.Key())
	}
	if !slices.Equal(names, []string{"m", "v", "s"}) || bson.Raw(raw).Lookup("s").Type != bson.TypeInt32 {
		t.Errorf("stored as %s", bson.Raw(raw))
	}
}

// packetAt is one position of a vehicle.
func packetAt(vehicle string, at time.Time) position.Packet {
	return position.Packet{VehicleID: vehicle, Positions: []position.Position{{RecordedAt: at, Lat: 1, Lon: 2}}}
}

// A read passes only by the positions of its own vehicle, however many the others have in the same minutes. Given
// as a list of identities, or without bounds for each minute, MongoDB would read from the first to the last.
func TestAReadOfAnHourDoesNotLookAtOtherVehicles(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	const others, every = 200, 5 * time.Second
	var packets []position.Packet
	for at := start.Add(-time.Minute); at.Before(start.Add(61 * time.Minute)); at = at.Add(every) {
		packets = append(packets, packetAt("mine", at))
		for v := range others {
			packets = append(packets, packetAt(fmt.Sprintf("v%03d", v), at))
		}
	}
	if err := s.Save(ctx, packets); err != nil {
		t.Fatal(err)
	}

	var plan struct {
		Stats struct {
			Returned int `bson:"nReturned"`
			Examined int `bson:"totalDocsExamined"`
		} `bson:"executionStats"`
	}
	err := s.history.Database().RunCommand(ctx, bson.D{
		{Key: "explain", Value: bson.D{{Key: "find", Value: "positions"}, {Key: "filter", Value: ofPeriod("mine", start, start.Add(time.Hour))}}},
		{Key: "verbosity", Value: "executionStats"},
	}).Decode(&plan)
	if err != nil {
		t.Fatal(err)
	}
	const mine, minutes = int(time.Hour / every), 60
	t.Logf("returned %d, examined %d", plan.Stats.Returned, plan.Stats.Examined)
	// Each range may look at the one record that tells it to stop.
	if plan.Stats.Returned != mine || plan.Stats.Examined > mine+minutes {
		t.Errorf("returned %d and examined %d, want %d and at most %d", plan.Stats.Returned, plan.Stats.Examined, mine, mine+minutes)
	}
}

// A history that is not kept in the order of its identity is neither used nor touched.
func TestADatabaseOfAnotherShapeIsRefusedAndLeftAsItIs(t *testing.T) {
	uri := os.Getenv("TEST_MONGO_URI")
	if uri == "" {
		t.Skip("TEST_MONGO_URI is not set")
	}
	ctx := context.Background()
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	old, err := Connect(uri, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = old.Drop(ctx)
		old.Close()
	})
	if _, err := old.history.InsertOne(ctx, bson.D{{Key: "v", Value: "v1"}}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, uri, name, true)
	if err == nil {
		s.Close()
		t.Fatal("opened it")
	}
	if !strings.Contains(err.Error(), "MONGO_DATABASE") {
		t.Errorf("the message does not say what to do: %v", err)
	}
	if n, err := old.history.CountDocuments(ctx, bson.D{}); err != nil || n != 1 {
		t.Errorf("%d documents left (%v), want the one there was", n, err)
	}
}

// Nothing stands beside the history: every other structure would have to be written for every position.
func TestTheHistoryHasNoOtherIndex(t *testing.T) {
	s := open(t)
	specs, err := s.history.Indexes().ListSpecifications(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 1 || specs[0].Name != "_id_" {
		t.Errorf("%d indexes, want only the one that is the history", len(specs))
	}
}

// The check of a load looks at the time of its run and at nothing else, however much the database has.
func TestCountAndIdentitiesLookOnlyAtTheTimeAsked(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	from := time.Date(2026, 12, 23, 12, 0, 30, 0, time.UTC)
	to := from.Add(time.Minute)
	var packets []position.Packet
	for _, at := range []time.Time{from.Add(-time.Hour), from.Add(-time.Millisecond), from, from.Add(40 * time.Second), to, to.Add(time.Millisecond), to.Add(time.Hour)} {
		packets = append(packets, packetAt("b", at), packetAt("a", at))
	}
	if err := s.Save(ctx, packets); err != nil {
		t.Fatal(err)
	}
	// In the order of the history: minute, vehicle, moment. 12:00 has one instant asked for, and 12:01 two.
	want := []Identity{{"a", from}, {"b", from}, {"a", from.Add(40 * time.Second)}, {"a", to}, {"b", from.Add(40 * time.Second)}, {"b", to}}
	var got []Identity
	for id, err := range s.Identities(ctx, from, to) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, id)
	}
	if !slices.Equal(got, want) {
		t.Errorf("identities\n%v\nwant\n%v", got, want)
	}
	if n, err := s.Count(ctx, from, to); err != nil || n != int64(len(want)) {
		t.Errorf("counted %d (%v), want %d", n, err, len(want))
	}
	examined := examinedBy(t, s, inTime(from, to))
	if examined > len(want)+5 { // the two minutes, and not the hour before and after
		t.Errorf("examined %d records for %d in the time asked", examined, len(want))
	}
}

// examinedBy runs the query and says how many records of the history it looked at.
func examinedBy(t *testing.T, s *Store, filter bson.D) int {
	t.Helper()
	var plan struct {
		Stats struct {
			Examined int `bson:"totalDocsExamined"`
		} `bson:"executionStats"`
	}
	err := s.history.Database().RunCommand(context.Background(), bson.D{
		{Key: "explain", Value: bson.D{{Key: "find", Value: "positions"}, {Key: "filter", Value: filter}}},
		{Key: "verbosity", Value: "executionStats"},
	}).Decode(&plan)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Stats.Examined
}
