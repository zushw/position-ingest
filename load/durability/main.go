// Command durability writes to MongoDB without stopping until somebody kills it, waits for it to come back, and looks
// for every document it had confirmed. It asks for the same guarantee as internal/store, or for the majority to
// show the difference, and uses nothing else of the system: what is missing here was lost by the database.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

const (
	writers = 4
	batch   = 50
	writing = 8 * time.Second // the script kills the database long before
)

func main() {
	uri := flag.String("mongo", "mongodb://localhost:27017", "the database that will be killed")
	majority := flag.Bool("majority", false, "ask for the majority of the servers, besides the disk")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	concern := writeconcern.Journaled()
	if *majority {
		concern.W = writeconcern.WCMajority
	}
	// Without the driver's own second try: with it, a database that comes back soon enough may never be missed, and nobody
	// would stop writing.
	client, err := mongo.Connect(options.Client().ApplyURI(*uri).SetWriteConcern(concern).
		SetRetryWrites(false))
	if err != nil {
		log.Fatal(err)
	}
	documents := client.Database("durability").Collection(fmt.Sprintf("run%d", time.Now().UnixNano()))
	if _, err := documents.InsertOne(ctx, bson.D{{Key: "_id", Value: -1}}); err != nil {
		log.Fatal(err)
	}
	fmt.Println("writing") // the script kills the database some time after this line

	var gone atomic.Bool // the first writer to miss the database stops them all
	start := time.Now()
	var mu sync.Mutex
	var confirmed []int
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for n := 0; !gone.Load() && time.Since(start) < writing; n++ {
				ids, docs := make([]int, batch), make([]bson.D, batch)
				for i := range docs {
					ids[i] = w*100_000_000 + n*batch + i
					docs[i] = bson.D{{Key: "_id", Value: ids[i]}}
				}
				try, cancel := context.WithTimeout(ctx, 3*time.Second)
				_, err := documents.InsertMany(try, docs, options.InsertMany().SetOrdered(false))
				cancel()
				if err != nil {
					gone.Store(true) // this batch was not confirmed
					return
				}
				mu.Lock()
				confirmed = append(confirmed, ids...)
				mu.Unlock()
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
	wg.Wait()

	for client.Ping(ctx, nil) != nil {
		if ctx.Err() != nil {
			log.Fatal("the database did not come back in time")
		}
		time.Sleep(200 * time.Millisecond)
	}
	var stored []struct {
		ID int `bson:"_id"`
	}
	cursor, err := documents.Find(ctx, bson.D{})
	if err == nil {
		err = cursor.All(ctx, &stored)
	}
	if err != nil {
		log.Fatal(err)
	}
	there := make(map[int]bool, len(stored))
	for _, d := range stored {
		there[d.ID] = true
	}
	lost := 0
	for _, id := range confirmed {
		if !there[id] {
			lost++
		}
	}
	fmt.Printf("confirmed %d lost %d\n", len(confirmed), lost)
}
