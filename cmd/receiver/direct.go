package main

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/zushw/position-ingest/internal/batch"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/retry"
	"github.com/zushw/position-ingest/internal/store"
)

const (
	// As the processor groups when nothing is said (WORKERS, BATCH_SIZE and BATCH_WAIT in cmd/processor/main.go).
	directWorkers = 4
	directBatch   = 500
	directWait    = 50 * time.Millisecond

	// saveLimit ends before the time of the request does, so that a group that was not saved is told by whoever tried,
	// and those who come next are already being refused.
	saveLimit = confirmTimeout - 500*time.Millisecond
)

// direct saves packets in the database itself, with no queue in between, to measure what the queue costs
// (SAVE_DIRECTLY). While the database does not save it refuses, as link does without a broker.
type direct struct {
	in   chan waiting
	away atomic.Bool
}

// waiting is a packet whose device waits to hear whether it was saved.
type waiting struct {
	packet position.Packet
	saved  chan error // with one place, so that answering a device that gave up holds nobody
}

func newDirect() *direct {
	d := &direct{in: make(chan waiting)}
	d.away.Store(true) // until the database is there
	return d
}

func (d *direct) Publish(ctx context.Context, body []byte) error {
	if d.away.Load() {
		return queue.ErrAway
	}
	p, err := position.Decode(body)
	if err != nil {
		return err
	}
	w := waiting{p, make(chan error, 1)}
	select {
	case d.in <- w:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-w.saved:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// keep saves what comes until ctx ends. The groups are never closed: a request that arrives after that finds nobody,
// and its own time ends it.
func (d *direct) keep(ctx context.Context, uri, database string) {
	var db *store.Store
	err := retry.Do(ctx, func(ctx context.Context) (err error) {
		ctx, cancel := context.WithTimeout(ctx, saveLimit)
		defer cancel()
		db, err = store.Open(ctx, uri, database, true)
		return err
	}, noDatabase)
	if err != nil {
		return
	}
	defer db.Close()
	d.away.Store(false)
	for range directWorkers {
		go func() {
			_ = batch.Run(d.in, directBatch, directWait, func(group []waiting) error {
				d.save(ctx, db, group)
				return nil
			})
		}()
	}
	<-ctx.Done()
}

// save writes one group and tells all its devices the same. After a failure the group is tried until it is saved, which
// is how we know that the database takes writes again. Its devices were refused and will send it again: saving it twice
// changes nothing.
func (d *direct) save(ctx context.Context, db *store.Store, group []waiting) {
	packets := make([]position.Packet, len(group))
	for i, w := range group {
		packets[i] = w.packet
	}
	write := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, saveLimit)
		defer cancel()
		return db.Save(ctx, packets)
	}
	err := error(queue.ErrAway)
	if !d.away.Load() {
		if err = write(ctx); err != nil && d.away.CompareAndSwap(false, true) {
			go func() {
				if retry.Do(ctx, write, noDatabase) == nil {
					d.away.Store(false)
					log.Print("the database saves again")
				}
			}()
		}
	}
	for _, w := range group {
		w.saved <- err
	}
}

func noDatabase(err error, pause time.Duration) {
	log.Printf("no database, next try in %s: %.300s", pause.Round(time.Millisecond), err)
}
