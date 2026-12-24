// Package store is the only place that knows MongoDB.
package store

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"

	"github.com/zushw/position-ingest/internal/position"
)

const duplicateKey = 11000

// Field names are short because MongoDB stores them again in every document.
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

// CheckURI refuses an address that could never work, which insisting would only hide.
func CheckURI(uri string) error {
	if err := options.Client().ApplyURI(uri).Validate(); err != nil {
		return fmt.Errorf("address of the database: %w", err)
	}
	return nil
}

// Open connects and makes sure the index exists. With lastPosition false, Save writes only the history.
func Open(ctx context.Context, uri, database string, lastPosition bool) (*Store, error) {
	// The disk is asked for in words. Without them the majority waits for the disk or only for the memory, by a setting of
	// the replica set (writeConcernMajorityJournalDefault) that nothing here would notice.
	onDisk := true
	client, err := mongo.Connect(options.Client().ApplyURI(uri).
		SetWriteConcern(&writeconcern.WriteConcern{W: writeconcern.WCMajority, Journal: &onDisk}))
	if err != nil {
		return nil, err
	}
	if err := mustBeSet(ctx, client); err != nil {
		(&Store{client: client}).Close()
		return nil, err
	}
	db := client.Database(database)
	s := &Store{client: client, history: db.Collection("positions"), last: db.Collection("last_positions"), lastPosition: lastPosition}
	_, err = s.history.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "v", Value: 1}, {Key: "t", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		(&Store{client: client}).Close()
		return nil, fmt.Errorf("create index: %w", err)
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

// mustBeSet refuses a MongoDB that runs alone. Asked for the majority, even with the disk in words, MongoDB starts the sync of its journal and does not
// wait for it: the waiting is left to the replication (write_concern.cpp, waitForWriteConcern). A lone database has no
// replication, so it confirms before the write is on the disk, and we would tell the queue to forget what may be lost.
func mustBeSet(ctx context.Context, client *mongo.Client) error {
	var hello struct {
		SetName string `bson:"setName"`
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "hello", Value: 1}}).Decode(&hello); err != nil {
		return fmt.Errorf("ask the database what it is: %w", err)
	}
	if hello.SetName == "" {
		return errors.New("the database is not in a replica set, and alone it may lose what it confirmed")
	}
	return nil
}

// Ready says whether the database answers.
func (s *Store) Ready(ctx context.Context) error { return s.client.Ping(ctx, readpref.Primary()) }

// Save writes the packets. Saving the same ones again, or in another order, ends in the same state:
// that is what lets the queue deliver twice and several workers run at once.
func (s *Store) Save(ctx context.Context, packets []position.Packet) error {
	var docs []reading
	newest := make(map[string]reading, len(packets))
	for _, p := range packets {
		for _, pos := range p.Positions {
			r := reading{p.VehicleID, pos.RecordedAt, pos.Lat, pos.Lon}
			docs = append(docs, r)
			if n, ok := newest[r.Vehicle]; !ok || r.RecordedAt.After(n.RecordedAt) {
				newest[r.Vehicle] = r
			}
		}
	}
	if len(docs) == 0 {
		return nil
	}
	// Unordered, so one repeated position does not stop the ones after it.
	_, err := s.history.InsertMany(ctx, docs, options.InsertMany().SetOrdered(false))
	if _, err := duplicates(err); err != nil { // a duplicate is a position we already have
		return fmt.Errorf("save history: %w", err)
	}
	if !s.lastPosition {
		return nil
	}
	return s.saveLast(ctx, newest)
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
	var bulk mongo.BulkWriteException
	if !errors.As(err, &bulk) || bulk.WriteConcernError != nil {
		return nil, err
	}
	refused := make([]int, len(bulk.WriteErrors))
	for i, e := range bulk.WriteErrors {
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

// CountPrefix counts the positions of every vehicle whose id starts with prefix.
func (s *Store) CountPrefix(ctx context.Context, prefix string) (int64, error) {
	return s.history.CountDocuments(ctx, withPrefix(prefix))
}

// Identity is what makes a position unique.
type Identity struct {
	Vehicle    string    `bson:"v"`
	RecordedAt time.Time `bson:"t"`
}

// Identities lists the positions of every vehicle whose id starts with prefix, by vehicle and then by time. It
// reads only the index.
func (s *Store) Identities(ctx context.Context, prefix string) iter.Seq2[Identity, error] {
	return func(yield func(Identity, error) bool) {
		cursor, err := s.history.Find(ctx, withPrefix(prefix), options.Find().
			SetProjection(bson.D{{Key: "_id", Value: 0}, {Key: "v", Value: 1}, {Key: "t", Value: 1}}).
			SetSort(bson.D{{Key: "v", Value: 1}, {Key: "t", Value: 1}}))
		if err != nil {
			yield(Identity{}, err)
			return
		}
		defer cursor.Close(ctx)
		for cursor.Next(ctx) {
			var id Identity
			if err := cursor.Decode(&id); !yield(id, err) || err != nil {
				return
			}
		}
		if err := cursor.Err(); err != nil {
			yield(Identity{}, err)
		}
	}
}

func withPrefix(prefix string) bson.D {
	return bson.D{{Key: "v", Value: bson.D{{Key: "$gte", Value: prefix}, {Key: "$lt", Value: prefix + "\uffff"}}}}
}
