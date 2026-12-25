// Command fill gives each vehicle of the load generator a past: positions in the database, as if they had been
// sending for a while. The numbers of a database that is empty are not those of one that has been in use.
//
//	docker compose run --rm fill
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/store"
)

func main() {
	uri := flag.String("mongo", "mongodb://localhost:27017", "database")
	database := flag.String("database", "positions", "name of the database")
	vehicles := flag.Int("vehicles", 50000, "vehicles, with the names the load generator uses")
	each := flag.Int("each", 1000, "positions of each vehicle")
	every := flag.Duration("every", 5*time.Second, "between two positions of a vehicle")
	ago := flag.Duration("ago", 5*time.Minute, "how long ago the past ends, so that a load does not share its time")
	writers := flag.Int("writers", 4, "batches saved at the same time")
	batch := flag.Int("batch", 5000, "positions in a batch")
	limit := flag.Duration("limit", time.Hour, "give up after")
	flag.Parse()
	if *vehicles < 1 || *each < 1 || *every < time.Millisecond || *writers < 1 || *batch < 1 {
		log.Fatal("vehicles, each, writers and batch must be at least 1, and every at least 1 ms")
	}
	ctx, cancel := context.WithTimeout(context.Background(), *limit)
	defer cancel()
	p := newPast(*vehicles, *each, *every, time.Now().Add(-*ago))
	if err := fill(ctx, *uri, *database, p, *writers, *batch); err != nil {
		log.Fatal(err)
	}
}

func fill(ctx context.Context, uri, database string, p past, writers, batch int) error {
	// The last position of each vehicle is written only with its newest, which saves one write for each of the others.
	history, err := store.Open(ctx, uri, database, false)
	if err != nil {
		return err
	}
	defer history.Close()
	newest, err := store.Open(ctx, uri, database, true)
	if err != nil {
		return err
	}
	defer newest.Close()

	// A second fill over the same time would be a second past.
	end := p.start.Add(time.Duration(p.each) * p.every)
	there, err := history.Count(ctx, p.start, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return err
	}
	if there > 0 {
		return fmt.Errorf("the database already has %d positions dated %s or later: nothing was written", there, p.start.UTC().Format(time.RFC3339))
	}

	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	type job struct {
		db      *store.Store
		packets []position.Packet
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			for j := range jobs {
				if err := j.db.Save(ctx, j.packets); err != nil {
					stop(err)
				}
			}
		})
	}
	said := time.Now()
	for r := 0; r < p.each && ctx.Err() == nil; r++ {
		db := history
		if r == p.each-1 {
			db = newest
		}
		packets := p.round(r)
		for from := 0; from < len(packets) && ctx.Err() == nil; from += batch {
			jobs <- job{db, packets[from:min(from+batch, len(packets))]}
		}
		if time.Since(said) > 30*time.Second {
			said = time.Now()
			log.Printf("%d of %d rounds", r+1, p.each)
		}
	}
	close(jobs)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}

	n, err := history.Count(ctx, p.start, end)
	if err != nil {
		return err
	}
	fmt.Printf("filled    %d positions of %d vehicles, from %s to %s\n",
		n, len(p.phase), p.start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))
	if want := int64(len(p.phase)) * int64(p.each); n != want {
		return fmt.Errorf("%d positions counted, want %d", n, want)
	}
	return nil
}

// past is what each vehicle did: one position at each step, from a moment of its own inside the step.
type past struct {
	start time.Time
	every time.Duration
	each  int
	phase []time.Duration // of each vehicle
}

func newPast(vehicles, each int, every time.Duration, end time.Time) past {
	p := past{start: end.Truncate(time.Millisecond).Add(-time.Duration(each) * every), every: every, each: each, phase: make([]time.Duration, vehicles)}
	for v := range p.phase {
		p.phase[v] = rand.N(every).Truncate(time.Millisecond)
	}
	return p
}

// round is one position of every vehicle, in an order of chance, as they would arrive.
func (p past) round(r int) []position.Packet {
	packets := make([]position.Packet, len(p.phase))
	for i, v := range rand.Perm(len(p.phase)) {
		packets[i] = position.Packet{
			VehicleID: fmt.Sprintf("v%06d", v), // as cmd/loadgen names them
			Positions: []position.Position{{
				RecordedAt: p.start.Add(time.Duration(r)*p.every + p.phase[v]),
				Lat:        -23.5 + rand.Float64()/10, Lon: -46.6 + rand.Float64()/10,
			}},
		}
	}
	return packets
}
