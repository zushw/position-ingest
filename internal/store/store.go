// Package store is the only place that knows MongoDB.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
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

// Open connects and makes sure the index exists. With lastPosition false, Save writes only the history.
func Open(ctx context.Context, uri, database string, lastPosition bool) (*Store, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri).
		// Majority waits for the journal on disk, so "saved" survives a crash of the database.
		SetWriteConcern(writeconcern.Majority()))
	if err != nil {
		return nil, err
	}
	db := client.Database(database)
	s := &Store{client: client, history: db.Collection("positions"), last: db.Collection("last_positions"), lastPosition: lastPosition}
	_, err = s.history.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "v", Value: 1}, {Key: "t", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return nil, fmt.Errorf("create index: %w", err)
	}
	return s, nil
}

func (s *Store) Close(ctx context.Context) error { return s.client.Disconnect(ctx) }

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
	if err := ignoreDuplicates(err); err != nil {
		return fmt.Errorf("save history: %w", err)
	}
	if !s.lastPosition {
		return nil
	}
	return s.saveLast(ctx, newest)
}

func (s *Store) saveLast(ctx context.Context, newest map[string]reading) error {
	writes := make([]mongo.WriteModel, 0, len(newest))
	for vehicle, r := range newest {
		// Matches only an older position. When the stored one is newer nothing matches, the upsert tries
		// to insert, and the vehicle's _id refuses it: that refusal is the "keep the newer one" rule.
		writes = append(writes, mongo.NewUpdateOneModel().
			SetFilter(bson.D{{Key: "_id", Value: vehicle}, {Key: "t", Value: bson.D{{Key: "$lt", Value: r.RecordedAt}}}}).
			SetUpdate(bson.D{{Key: "$set", Value: bson.D{{Key: "t", Value: r.RecordedAt}, {Key: "lat", Value: r.Lat}, {Key: "lon", Value: r.Lon}}}}).
			SetUpsert(true))
	}
	_, err := s.last.BulkWrite(ctx, writes, options.BulkWrite().SetOrdered(false))
	if err := ignoreDuplicates(err); err != nil {
		return fmt.Errorf("save last positions: %w", err)
	}
	return nil
}

// ignoreDuplicates drops the error when every write that failed was already there.
func ignoreDuplicates(err error) error {
	var bulk mongo.BulkWriteException
	if !errors.As(err, &bulk) || bulk.WriteConcernError != nil {
		return err
	}
	for _, e := range bulk.WriteErrors {
		if e.Code != duplicateKey {
			return err
		}
	}
	return nil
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
	return s.history.CountDocuments(ctx, bson.D{{Key: "v", Value: bson.D{{Key: "$gte", Value: prefix}, {Key: "$lt", Value: prefix + "\uffff"}}}})
}
