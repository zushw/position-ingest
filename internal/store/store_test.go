package store

import (
	"context"
	"errors"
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
	"go.mongodb.org/mongo-driver/v2/mongo"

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

// The command and its answer both have a largest size, and here the names of the vehicles are the longest there are. Saved
// again, every record is refused as a duplicate, which is what "already saved" looks like.
func TestASaveLargerThanOneCommand(t *testing.T) {
	s := open(t)
	const each, vehicles = position.MaxPerPacket, 2*maxRecords/position.MaxPerPacket + 1
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	packets := make([]position.Packet, vehicles)
	for v := range packets {
		packets[v].VehicleID = fmt.Sprintf("%064d", v)
		for i := range each {
			packets[v].Positions = append(packets[v].Positions, position.Position{RecordedAt: start.Add(time.Duration(i) * time.Second)})
		}
	}
	for range 2 {
		if err := s.Save(t.Context(), packets); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Count(t.Context(), start, start.Add(time.Hour)); err != nil || n != each*vehicles {
			t.Fatalf("%d stored, want %d (%v)", n, each*vehicles, err)
		}
	}
}

// Only a duplicate is a position that is there already. The queue forgets what Save says it saved.
func TestARecordTheDatabaseRefusesIsAnError(t *testing.T) {
	s := open(t)
	now := time.Now()
	stored, refused, good := packetAt("stored", now), packetAt("refused", now), packetAt("good", now)
	refused.Positions[0].Lat = 80
	if err := s.Save(t.Context(), []position.Packet{stored}); err != nil {
		t.Fatal(err)
	}
	if err := s.history.Database().RunCommand(t.Context(), bson.D{{Key: "collMod", Value: s.history.Name()},
		{Key: "validator", Value: bson.D{{Key: "lat", Value: bson.D{{Key: "$lt", Value: 70}}}}}}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), []position.Packet{stored, refused, good}); err == nil {
		t.Error("a save that left a position out said nothing")
	}
	// The one after it is saved all the same: one bad record must not hold the others back.
	if n, err := s.Count(t.Context(), now.Add(-time.Second), now.Add(time.Second)); err != nil || n != 2 {
		t.Errorf("%d stored, want 2 (%v)", n, err)
	}
}

// What is not known to be saved has to come back as an error, or the queue forgets it.
func TestOnlyDuplicatesAreForgiven(t *testing.T) {
	duplicate, other := mongo.WriteError{Index: 3, Code: duplicateKey}, mongo.WriteError{Index: 4, Code: 121}
	notOnTheDisk := &mongo.WriteConcernError{Code: 64}
	bulk := func(errs ...mongo.WriteError) (all []mongo.BulkWriteError) {
		for _, e := range errs {
			all = append(all, mongo.BulkWriteError{WriteError: e})
		}
		return all
	}
	for name, tt := range map[string]struct {
		err      error
		forgiven bool
	}{
		"nothing went wrong":                      {nil, true},
		"history: a duplicate":                    {mongo.WriteException{WriteErrors: mongo.WriteErrors{duplicate}}, true},
		"history: another among duplicates":       {mongo.WriteException{WriteErrors: mongo.WriteErrors{duplicate, other}}, false},
		"history: not on the disk":                {mongo.WriteException{WriteConcernError: notOnTheDisk}, false},
		"history: a duplicate, not on the disk":   {mongo.WriteException{WriteErrors: mongo.WriteErrors{duplicate}, WriteConcernError: notOnTheDisk}, false},
		"last position: a duplicate":              {mongo.BulkWriteException{WriteErrors: bulk(duplicate)}, true},
		"last position: another among duplicates": {mongo.BulkWriteException{WriteErrors: bulk(duplicate, other)}, false},
		"last position: not on the disk":          {mongo.BulkWriteException{WriteConcernError: notOnTheDisk}, false},
		"the command was refused":                 {mongo.CommandError{Code: 64}, false},
		"the time ended":                          {context.DeadlineExceeded, false},
	} {
		if _, err := duplicates(tt.err); (err == nil) != tt.forgiven {
			t.Errorf("%s: %v", name, err)
		}
	}
	if refused, _ := duplicates(mongo.WriteException{WriteErrors: mongo.WriteErrors{duplicate}}); !slices.Equal(refused, []int{3}) {
		t.Errorf("refused %v, want the third", refused)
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
// Each of the two writes of a save is seen alone: after both, the one that waits would cover for the one that does not.
func TestConfirmedMeansOnTheDisk(t *testing.T) {
	s := open(t)
	s.lastPosition = false
	syncs := func() int64 {
		t.Helper()
		status, err := s.client.Database("admin").RunCommand(t.Context(), bson.D{{Key: "serverStatus", Value: 1}}).Raw()
		if err != nil {
			t.Fatal(err)
		}
		return status.Lookup("wiredTiger", "log", "log sync operations").AsInt64()
	}
	for name, write := range map[string]func(reading) error{
		"the history": func(r reading) error {
			return s.Save(t.Context(), []position.Packet{{VehicleID: r.Vehicle, Positions: []position.Position{{RecordedAt: r.RecordedAt}}}})
		},
		"the last position": func(r reading) error { return s.saveLast(t.Context(), map[string]reading{r.Vehicle: r}) },
	} {
		t.Run(name, func(t *testing.T) {
			const workers = 8
			var saved atomic.Int64
			before := syncs()
			var wg sync.WaitGroup
			for w := range workers {
				wg.Go(func() {
					for start := time.Now(); time.Since(start) < time.Second; {
						n := saved.Add(1)
						if err := write(reading{Vehicle: fmt.Sprintf("w%d-%d", w, n), RecordedAt: time.Now().Truncate(time.Millisecond)}); err != nil {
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
		})
	}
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

	returned, examined := 0, 0
	for _, sent := range sentBy(t, s, func() {
		found, _, err := s.Between(ctx, "mine", start, start.Add(time.Hour), 10_000, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		returned = len(found)
	}) {
		examined += sent.Examined
	}
	const mine, minutes = int(time.Hour / every), 60
	t.Logf("returned %d, examined %d", returned, examined)
	// Each range may look at the one record that tells it to stop.
	if returned != mine || examined > mine+minutes {
		t.Errorf("returned %d and examined %d, want %d and at most %d", returned, examined, mine, mine+minutes)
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
	if !strings.Contains(err.Error(), "empty database") || strings.Contains(err.Error(), "MONGO_DATABASE") {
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

// drive saves one position of a vehicle at each moment, and one of another vehicle beside it.
func drive(t *testing.T, s *Store, vehicle string, at ...time.Time) {
	t.Helper()
	var packets []position.Packet
	for _, at := range at {
		packets = append(packets, packetAt(vehicle, at), packetAt(vehicle+"x", at))
	}
	if err := s.Save(context.Background(), packets); err != nil {
		t.Fatal(err)
	}
}

func times(found []position.Position) []time.Time {
	var at []time.Time
	for _, p := range found {
		at = append(at, p.RecordedAt)
	}
	return at
}

func TestAPeriodIsReadInOrderFromItsStartToBeforeItsEnd(t *testing.T) {
	s := open(t)
	from := time.Date(2026, 12, 23, 12, 0, 30, 0, time.UTC)
	to := from.Add(10 * time.Minute)
	inside := []time.Time{from, from.Add(time.Millisecond), from.Add(90 * time.Second), from.Add(5 * time.Minute), to.Add(-time.Millisecond)}
	drive(t, s, "v1", to, inside[3], inside[1], from.Add(-time.Millisecond), inside[4], inside[0], inside[2])

	// A start finer than a millisecond leaves out what is before it.
	for _, tt := range []struct {
		from, to time.Time
		want     []time.Time
	}{
		{from, to, inside},
		{from.Add(time.Microsecond), to, inside[1:]},
		{from, to.Add(time.Microsecond), append(slices.Clone(inside), to)},
		{from.Add(2 * time.Second), from.Add(3 * time.Second), nil},
	} {
		found, next, err := s.Between(context.Background(), "v1", tt.from, tt.to, 100, time.Minute)
		if err != nil || !next.IsZero() || !slices.Equal(times(found), tt.want) {
			t.Errorf("from %s to %s: %v, next %s (%v), want %v", tt.from, tt.to, times(found), next, err, tt.want)
		}
	}
}

// What does not fit in one answer is read by asking again from where it says, and nothing comes twice or is left out,
// also when the cut is in a later piece of the period than the first.
func TestALongPeriodIsGivenInParts(t *testing.T) {
	s := open(t)
	from := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	var all []time.Time
	for i := range 50 {
		all = append(all, from.Add(time.Duration(i)*37*time.Minute+time.Duration(i)*time.Millisecond))
	}
	drive(t, s, "v1", all...)
	to := from.Add(48 * time.Hour)
	for _, limit := range []int{1, 7, 49, 50, 51} {
		var got []time.Time
		asked := 0
		for next := from; !next.IsZero() && asked <= len(all); asked++ {
			found, after, err := s.Between(context.Background(), "v1", next, to, limit, time.Minute)
			if err != nil || len(found) > limit {
				t.Fatalf("limit %d: %d positions (%v)", limit, len(found), err)
			}
			got = append(got, times(found)...)
			next = after
		}
		if !slices.Equal(got, all) || asked != (len(all)+limit-1)/limit {
			t.Errorf("limit %d: %d positions in %d answers", limit, len(got), asked)
		}
	}
}

// A period with years of nothing in it is not looked through in one request: the answer says how far it went, and
// does not say that there is nothing when it only stopped looking.
func TestAReadStopsLookingAndSaysHowFarItWent(t *testing.T) {
	s := open(t)
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	late := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	drive(t, s, "v1", late)
	drive(t, s, "old", from) // or the read would begin at late, with nothing to look through
	found, next, err := s.Between(context.Background(), "v1", from, late.Add(time.Hour), 100, 0)
	if err != nil || len(found) != 0 || !next.After(from) || next.After(late) {
		t.Errorf("%d positions, next %s (%v), want none and a time between the two", len(found), next, err)
	}
}

// sent is what the database did for one request, as its own record says: the request as it came, options included.
type sent struct {
	Op       string `bson:"op"` // a getmore carries no filter of its own
	Examined int    `bson:"docsExamined"`
	Command  struct {
		Filter bson.M `bson:"filter"`
	} `bson:"command"`
}

func sentBy(t *testing.T, s *Store, do func()) []sent {
	t.Helper()
	ctx := context.Background()
	db := s.history.Database()
	level := func(n int) {
		if err := db.RunCommand(ctx, bson.D{{Key: "profile", Value: n}}).Err(); err != nil {
			t.Fatal(err)
		}
	}
	level(2)
	do()
	level(0)
	cursor, err := db.Collection("system.profile").Find(ctx, bson.D{{Key: "ns", Value: db.Name() + ".positions"}, {Key: "op", Value: bson.D{{Key: "$in", Value: bson.A{"query", "getmore"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	var all []sent
	if err := cursor.All(ctx, &all); err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("the database recorded no request")
	}
	return all
}

func TestALongPeriodBeginsAtTheOldestPositionStored(t *testing.T) {
	s := open(t)
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	var all []time.Time
	for i := range 300 {
		all = append(all, at.Add(time.Duration(i)*time.Second))
	}
	drive(t, s, "v1", all...)
	var found []position.Position
	var next time.Time
	requests := sentBy(t, s, func() {
		var err error
		found, next, err = s.Between(context.Background(), "v1", time.Date(-1, 12, 31, 1, 0, 0, 0, time.UTC), at.Add(time.Hour), 1000, 0)
		if err != nil {
			t.Fatal(err)
		}
	})
	if len(found) != len(all) || !next.IsZero() {
		t.Errorf("%d positions, next %s, want all %d at once", len(found), next, len(all))
	}
	for _, r := range requests {
		if r.Op == "query" && len(r.Command.Filter) == 0 && r.Examined > 1 {
			t.Errorf("looking for the oldest position examined %d records", r.Examined)
		}
	}
}

// The database gives the positions as it keeps them. What says which are the oldest is their time.
func TestTheOldestAreTakenWhateverTheOrderTheyComeIn(t *testing.T) {
	s := open(t)
	minute := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	drive(t, s, "a", minute.Add(50*time.Second))
	drive(t, s, "b", minute.Add(10*time.Second))
	found, err := s.oldest(context.Background(), inTime(minute, minute.Add(time.Minute)), 2)
	want := []time.Time{minute.Add(10 * time.Second), minute.Add(10 * time.Second)}
	if err != nil || !slices.Equal(times(found), want) {
		t.Errorf("%v (%v), want %v", times(found), err, want)
	}
}

// Running out of time after a part was looked through answers with that part. Any other failure is a failure.
func TestWhatWasFoundIsKeptWhenTheTimeEnds(t *testing.T) {
	from := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	one := []position.Position{{RecordedAt: from}}
	for _, tt := range []struct {
		failsAt int
		with    error
		kept    bool
	}{
		{2, fmt.Errorf("read: %w", context.DeadlineExceeded), true},
		{1, fmt.Errorf("read: %w", context.DeadlineExceeded), false},
		{2, errors.New("not authorised"), false},
	} {
		asked := 0
		found, next, err := inPieces(from, from.Add(48*time.Hour), 100, time.Minute, func(_, _ time.Time, _ int) ([]position.Position, error) {
			if asked++; asked == tt.failsAt {
				return nil, tt.with
			}
			return slices.Clone(one), nil
		})
		if tt.kept && (err != nil || len(found) != 1 || !next.Equal(from.Add(minutesAtOnce*time.Minute))) {
			t.Errorf("%+v: %d positions, next %s (%v), want the first piece", tt, len(found), next, err)
		}
		if !tt.kept && (err == nil || found != nil) {
			t.Errorf("%+v: %d positions (%v), want the failure", tt, len(found), err)
		}
	}
}

// The one case in which the order counts: a vehicle in two places in the same millisecond. The first to arrive stays, in both places
// that keep it.
func TestOfTwoPlacesInTheSameMomentTheFirstStays(t *testing.T) {
	s := open(t)
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for vehicle, lats := range map[string][]float64{"north first": {10, -10}, "south first": {-10, 10}} {
		for _, lat := range lats {
			p := packetAt(vehicle, at)
			p.Positions[0].Lat = lat
			if err := s.Save(t.Context(), []position.Packet{p}); err != nil {
				t.Fatal(err)
			}
		}
		last, _, err := s.Last(t.Context(), vehicle)
		if err != nil || last.Lat != lats[0] {
			t.Errorf("%s: the last position is at %v (%v)", vehicle, last.Lat, err)
		}
		found, _, err := s.Between(t.Context(), vehicle, at, at.Add(time.Second), 10, time.Minute)
		if err != nil || len(found) != 1 || found[0].Lat != lats[0] {
			t.Errorf("%s: the history has %v (%v)", vehicle, found, err)
		}
	}
}
