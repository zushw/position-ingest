package main

import (
	"cmp"
	"context"
	"iter"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zushw/position-ingest/internal/store"
)

// key identifies a position of a run, as the database does: the vehicle and the millisecond.
type key struct {
	vehicle int
	milli   int64
}

func compareKeys(a, b key) int {
	return cmp.Or(cmp.Compare(a.vehicle, b.vehicle), cmp.Compare(a.milli, b.milli))
}

func (p plan) keys(i int) []key {
	keys := make([]key, p.per)
	for k := range keys {
		keys[k] = key{i % p.vehicles, p.recordedAt(i, k).UnixMilli()}
	}
	return keys
}

// stored lists what the database has of this run, in the order of compareKeys.
func (p plan) stored(ctx context.Context, db *store.Store) iter.Seq2[key, error] {
	return func(yield func(key, error) bool) {
		for id, err := range db.Identities(ctx, p.run) {
			k := key{milli: id.RecordedAt.UnixMilli()}
			if err == nil {
				k.vehicle, err = strconv.Atoi(strings.TrimPrefix(id.Vehicle, p.run))
			}
			if !yield(k, err) || err != nil {
				return
			}
		}
	}
}

// missing counts the confirmed positions that are not stored. It compares one by one: a position that was refused
// and saved anyway would hide, in the totals, one that was confirmed and lost.
func missing(confirmed []key, stored iter.Seq2[key, error]) (int, error) {
	slices.SortFunc(confirmed, compareKeys)
	next, stop := iter.Pull2(stored)
	defer stop()
	lost := 0
	have, err, more := next()
	for _, want := range confirmed {
		for more && err == nil && compareKeys(have, want) < 0 {
			have, err, more = next()
		}
		if err != nil {
			return 0, err
		}
		if !more || have != want {
			lost++
		}
	}
	return lost, nil
}

// waitUntilSaved returns when the database has as many positions as were confirmed, or stops getting more. It asks
// the database and not the processor, whose counters start again when it does.
func waitUntilSaved(ctx context.Context, db *store.Store, run string, want int) (time.Duration, error) {
	const patience = 15 * time.Second
	start := time.Now()
	last, grewAt := int64(-1), start
	for {
		n, err := db.CountPrefix(ctx, run)
		if err != nil || n >= int64(want) {
			return time.Since(start), err
		}
		if n > last {
			last, grewAt = n, time.Now()
		}
		if time.Since(grewAt) > patience {
			log.Printf("nothing new was saved for %s", patience)
			return time.Since(start), nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}
