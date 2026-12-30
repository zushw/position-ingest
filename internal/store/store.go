// Package store is the only place that knows MongoDB.
package store

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"

	"github.com/zushw/position-ingest/internal/position"
)

const (
	duplicateKey    = 11000
	namespaceExists = 48
)

// identity is what makes a position unique: its vehicle and its device's time, cut in two around the vehicle. The
// history is stored in this order, so what arrives now stays together, and within a minute so does each vehicle
// (ADR 1.3.0001). Field names are short because MongoDB stores them again in every document.
type identity struct {
	Minute  time.Time `bson:"m"`
	Vehicle string    `bson:"v"`
	Milli   int32     `bson:"s"` // inside the minute
}

func identityOf(vehicle string, t time.Time) identity {
	minute := t.Truncate(time.Minute) // rounds down, also before 1970
	return identity{minute.UTC(), vehicle, int32(t.Sub(minute) / time.Millisecond)}
}

func (id identity) recordedAt() time.Time {
	return id.Minute.Add(time.Duration(id.Milli) * time.Millisecond).UTC()
}

// record is a position in the history.
type record struct {
	ID  identity `bson:"_id"`
	Lat float64  `bson:"lat"`
	Lon float64  `bson:"lon"`
}

// reading is the last position of a vehicle, or a candidate for it.
type reading struct {
	Vehicle    string    `bson:"v"`
	RecordedAt time.Time `bson:"t"`
	Lat        float64   `bson:"lat"`
	Lon        float64   `bson:"lon"`
}

type Store struct {
	client       *mongo.Client
	history      *mongo.Collection
	last         *mongo.Collection
	lastPosition bool
}

// maxRecords is how many records go in one command: 500 packets of the largest. MongoDB takes 100,000, but if they are all
// there already the list of refusals does not fit in its answer, and the save fails however many times it is tried.
const maxRecords = 50_000

// minutesAtOnce is how much of a period one request to the database looks through.
const minutesAtOnce = 240

// CheckURI refuses an address that could never work, which insisting would only hide.
func CheckURI(uri string) error {
	if err := options.Client().ApplyURI(uri).Validate(); err != nil {
		return fmt.Errorf("address of the database: %w", err)
	}
	return nil
}

// Connect makes no request, so it works with the database away. Save writes only the history.
func Connect(uri, database string) (*Store, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri).
		// Only the disk is asked for, and not how many servers: a MongoDB that runs alone does not wait for the disk when it is
		// asked for a majority. In a replica set the majority is what it adds by itself.
		SetWriteConcern(writeconcern.Journaled()))
	if err != nil {
		return nil, err
	}
	db := client.Database(database)
	return &Store{client: client, history: db.Collection("positions"), last: db.Collection("last_positions")}, nil
}

// Open connects and makes sure the history is there, kept in the order of the identity of its positions, with no
// other index. With lastPosition false, Save writes only the history.
func Open(ctx context.Context, uri, database string, lastPosition bool) (*Store, error) {
	s, err := Connect(uri, database)
	if err != nil {
		return nil, err
	}
	s.lastPosition = lastPosition
	// Creating it again in the same shape is not an error.
	err = s.history.Database().CreateCollection(ctx, s.history.Name(), options.CreateCollection().
		SetClusteredIndex(bson.D{{Key: "key", Value: bson.D{{Key: "_id", Value: 1}}}, {Key: "unique", Value: true}}))
	if err != nil {
		s.Close()
		var server mongo.ServerError
		if errors.As(err, &server) && server.HasErrorCode(namespaceExists) {
			return nil, fmt.Errorf("the history of database %q has another shape, as one from before ADR 1.3.0001, and was not touched: "+
				"start with an empty database, or delete that one yourself: %w", database, err)
		}
		return nil, fmt.Errorf("create the history: %w", err)
	}
	return s, nil
}

// Drop deletes the whole database. Only tests call it, each on a database of its own.
func (s *Store) Drop(ctx context.Context) error { return s.history.Database().Drop(ctx) }

// closeTimeout bounds the goodbye.
const closeTimeout = time.Second

// Close says goodbye to the database, without waiting for one that does not answer.
func (s *Store) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	_ = s.client.Disconnect(ctx)
}

// Ready says whether the database answers.
func (s *Store) Ready(ctx context.Context) error { return s.client.Ping(ctx, readpref.Primary()) }

// Save writes the packets. Saving the same ones again, or in another order, ends in the same state:
// that is what lets the queue deliver twice and several workers run at once.
func (s *Store) Save(ctx context.Context, packets []position.Packet) error {
	var docs []record
	newest := make(map[string]reading, len(packets))
	for _, p := range packets {
		for _, pos := range p.Positions {
			r := reading{p.VehicleID, pos.RecordedAt, pos.Lat, pos.Lon}
			docs = append(docs, record{identityOf(r.Vehicle, r.RecordedAt), r.Lat, r.Lon})
			if n, ok := newest[r.Vehicle]; !ok || r.RecordedAt.After(n.RecordedAt) {
				newest[r.Vehicle] = r
			}
		}
	}
	if len(docs) == 0 {
		return nil
	}
	for part := range slices.Chunk(docs, maxRecords) {
		if _, err := duplicates(s.insert(ctx, part)); err != nil { // a duplicate is a position we already have
			return fmt.Errorf("save history: %w", err)
		}
	}
	if !s.lastPosition {
		return nil
	}
	return s.saveLast(ctx, newest)
}

// insert is InsertMany without what it returns: the identity of each record, which the driver reads back from what it has just
// written, asking for 4 KB each time. That was half of the memory the processor threw away (docs/load/profile.md). When
// the driver no longer does it (https://github.com/mongodb/mongo-go-driver/pull/2765), its own function can come back.
//
// InsertMany also tries once more after an election or a lost connection, in a replica set. This does not: Save fails, and the queue
// delivers the batch again.
func (s *Store) insert(ctx context.Context, docs []record) error {
	return s.history.Database().RunCommand(ctx, bson.D{
		{Key: "insert", Value: s.history.Name()},
		{Key: "documents", Value: docs},
		// So one repeated position does not stop the ones after it.
		{Key: "ordered", Value: false},
		// What Connect asks of every write does not reach a command.
		{Key: "writeConcern", Value: bson.D{{Key: "j", Value: true}}},
	}).Err()
}

func (s *Store) saveLast(ctx context.Context, newest map[string]reading) error {
	readings := make([]reading, 0, len(newest))
	for _, r := range newest {
		readings = append(readings, r)
	}
	// Matches only an older position. When nothing matches, the upsert tries to insert, and the vehicle's _id
	// refuses it if there is one stored already.
	_, err := s.last.BulkWrite(ctx, lastWrites(readings, true), options.BulkWrite().SetOrdered(false))
	refused, err := duplicates(err)
	if err != nil {
		return fmt.Errorf("save last positions: %w", err)
	}
	if len(refused) == 0 {
		return nil
	}
	// Refused means there is a stored position, not that it is the newer one: another worker may have inserted
	// an older one after we looked. It exists now, so a plain update settles which stays.
	again := make([]reading, len(refused))
	for i, index := range refused {
		again[i] = readings[index]
	}
	if _, err := s.last.BulkWrite(ctx, lastWrites(again, false), options.BulkWrite().SetOrdered(false)); err != nil {
		return fmt.Errorf("save last positions again: %w", err)
	}
	return nil
}

func lastWrites(readings []reading, upsert bool) []mongo.WriteModel {
	writes := make([]mongo.WriteModel, len(readings))
	for i, r := range readings {
		writes[i] = mongo.NewUpdateOneModel().
			SetFilter(bson.D{{Key: "_id", Value: r.Vehicle}, {Key: "t", Value: bson.D{{Key: "$lt", Value: r.RecordedAt}}}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: "t", Value: r.RecordedAt}, {Key: "lat", Value: r.Lat}, {Key: "lon", Value: r.Lon}}}}).
			SetUpsert(upsert)
	}
	return writes
}

// duplicates returns which writes were refused because the document was already there. Any other failure comes
// back as the error.
func duplicates(err error) ([]int, error) {
	var failed []mongo.WriteError
	var bulk mongo.BulkWriteException // of the last positions
	var command mongo.WriteException  // of the history
	switch {
	case errors.As(err, &bulk) && bulk.WriteConcernError == nil:
		for _, e := range bulk.WriteErrors {
			failed = append(failed, e.WriteError)
		}
	case errors.As(err, &command) && command.WriteConcernError == nil:
		failed = command.WriteErrors
	default:
		return nil, err
	}
	refused := make([]int, len(failed))
	for i, e := range failed {
		if e.Code != duplicateKey {
			return nil, err
		}
		refused[i] = e.Index
	}
	return refused, nil
}

// Last returns the newest position of a vehicle, or false when there is none.
func (s *Store) Last(ctx context.Context, vehicle string) (position.Position, bool, error) {
	var r reading
	err := s.last.FindOne(ctx, bson.D{{Key: "_id", Value: vehicle}}).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return position.Position{}, false, nil
	}
	return position.Position{RecordedAt: r.RecordedAt.UTC(), Lat: r.Lat, Lon: r.Lon}, err == nil, err
}

// ofPeriod asks for the positions of a vehicle from from (included) to to (excluded), both in whole milliseconds:
// one range of identities for each minute. A list of identities, or one range from the first minute to the last,
// would be read as one scan of every vehicle in between (MongoDB 9.0).
func ofPeriod(vehicle string, from, to time.Time) bson.D {
	var ranges bson.A
	for minute := from.Truncate(time.Minute).UTC(); minute.Before(to); minute = minute.Add(time.Minute) {
		first, end := identity{minute, vehicle, 0}, identity{minute, vehicle, int32(time.Minute / time.Millisecond)}
		if from.After(minute) {
			first = identityOf(vehicle, from)
		}
		if to.Before(minute.Add(time.Minute)) {
			end = identityOf(vehicle, to)
		}
		ranges = append(ranges, bson.D{{Key: "_id", Value: bson.D{{Key: "$gte", Value: first}, {Key: "$lt", Value: end}}}})
	}
	return bson.D{{Key: "$or", Value: ranges}}
}

// Between returns the positions of a vehicle from from (included) to to (excluded), oldest first and at most limit of
// them. It goes through the period in pieces, and stops at limit, or when it has been looking for longer than lookFor, or
// when its time ends with a part looked through: then next is where to go on from, every position before it having been
// returned. Else next is zero. A period of more than one piece begins no earlier than the oldest position stored.
func (s *Store) Between(ctx context.Context, vehicle string, from, to time.Time, limit int, lookFor time.Duration) (found []position.Position, next time.Time, err error) {
	from, to = upToMillisecond(from), upToMillisecond(to)
	if pieceEnd(from).Before(to) {
		oldest, ok, err := s.oldestMinute(ctx)
		if err != nil || !ok {
			return nil, time.Time{}, err
		}
		if oldest.After(from) {
			from = oldest
		}
	}
	return inPieces(from, to, limit, lookFor, func(from, to time.Time, n int) ([]position.Position, error) {
		return s.oldest(ctx, ofPeriod(vehicle, from, to), n)
	})
}

// oldestMinute is the minute of the oldest position of any vehicle. The history is kept in the order of the minute, so it
// is the first record there is.
func (s *Store) oldestMinute(ctx context.Context) (minute time.Time, ok bool, err error) {
	var r record
	err = s.history.FindOne(ctx, bson.D{}, options.FindOne().SetSort(bson.D{{Key: "$natural", Value: 1}})).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return time.Time{}, false, nil
	}
	return r.ID.Minute.UTC(), err == nil, err
}

// pieceEnd is where the piece that begins at from ends.
func pieceEnd(from time.Time) time.Time {
	return from.Truncate(time.Minute).Add(minutesAtOnce * time.Minute)
}

// inPieces reads a period one piece after the other. read returns the n oldest positions of a piece.
func inPieces(from, to time.Time, limit int, lookFor time.Duration, read func(from, to time.Time, n int) ([]position.Position, error)) (found []position.Position, next time.Time, err error) {
	for start, pieces := time.Now(), 0; from.Before(to); pieces++ {
		end := pieceEnd(from)
		if end.After(to) {
			end = to
		}
		piece, err := read(from, end, limit-len(found)+1) // one more says that there is more
		if err != nil {
			if pieces > 0 && mongo.IsTimeout(err) {
				return found, from.UTC(), nil
			}
			return nil, time.Time{}, err
		}
		found = append(found, piece...)
		if len(found) > limit {
			return found[:limit], found[limit].RecordedAt, nil
		}
		from = end
		if from.Before(to) && time.Since(start) >= lookFor {
			return found, from.UTC(), nil
		}
	}
	return found, time.Time{}, nil
}

// upToMillisecond is the first moment the database can hold that is not before t.
func upToMillisecond(t time.Time) time.Time {
	if cut := t.Truncate(time.Millisecond); cut.Before(t) {
		return cut.Add(time.Millisecond)
	}
	return t
}

// oldest returns the n oldest positions the filter finds. They are put in order here, because asked for an order the
// database would read the whole history. What is not among the n is thrown away as it comes, so that the memory taken
// does not grow with what there is.
func (s *Store) oldest(ctx context.Context, filter bson.D, n int) ([]position.Position, error) {
	cursor, err := s.history.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var found []position.Position
	keep := func() {
		slices.SortFunc(found, func(a, b position.Position) int { return a.RecordedAt.Compare(b.RecordedAt) })
		found = found[:min(n, len(found))]
	}
	for cursor.Next(ctx) {
		var r record
		if err := cursor.Decode(&r); err != nil {
			return nil, err
		}
		found = append(found, position.Position{RecordedAt: r.ID.recordedAt(), Lat: r.Lat, Lon: r.Lon})
		if len(found) >= 2*n {
			keep()
		}
	}
	keep()
	return found, cursor.Err()
}

// inTime asks for the positions of every vehicle from from to to, both included. The history is in the order of the
// minute, so only those minutes are read, and the two ends are cut to the millisecond among what was read.
func inTime(from, to time.Time) bson.D {
	first, last := identityOf("", from), identityOf("", to)
	minutes := func(at time.Time) bson.D { return bson.D{{Key: "m", Value: at}} }
	side := func(other string, minute time.Time, inside string, milli int32) bson.D {
		return bson.D{{Key: "$or", Value: bson.A{
			bson.D{{Key: "_id.m", Value: bson.D{{Key: other, Value: minute}}}},
			bson.D{{Key: "_id.s", Value: bson.D{{Key: inside, Value: milli}}}},
		}}}
	}
	return bson.D{
		{Key: "_id", Value: bson.D{{Key: "$gte", Value: minutes(first.Minute)}, {Key: "$lt", Value: minutes(last.Minute.Add(time.Minute))}}},
		{Key: "$and", Value: bson.A{side("$gt", first.Minute, "$gte", first.Milli), side("$lt", last.Minute, "$lte", last.Milli)}},
	}
}

// Count counts the positions of every vehicle from from to to, both included.
func (s *Store) Count(ctx context.Context, from, to time.Time) (int64, error) {
	return s.history.CountDocuments(ctx, inTime(from, to))
}

// Identity is what makes a position unique.
type Identity struct {
	Vehicle    string
	RecordedAt time.Time
}

// Identities lists the positions of every vehicle from from to to, both included, in the order of the history: by
// minute, then vehicle, then time. The database is not asked for that order, which would make it read everything.
func (s *Store) Identities(ctx context.Context, from, to time.Time) iter.Seq2[Identity, error] {
	return func(yield func(Identity, error) bool) {
		cursor, err := s.history.Find(ctx, inTime(from, to), options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			yield(Identity{}, err)
			return
		}
		defer cursor.Close(ctx)
		for cursor.Next(ctx) {
			var r record
			err := cursor.Decode(&r)
			if !yield(Identity{r.ID.Vehicle, r.ID.recordedAt()}, err) || err != nil {
				return
			}
		}
		if err := cursor.Err(); err != nil {
			yield(Identity{}, err)
		}
	}
}
