package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zushw/position-ingest/internal/store"
)

// The vehicles are the same in every run, as real ones are.
func vehicleName(vehicle int) string { return fmt.Sprintf("v%06d", vehicle) }

// vehicle says whose packet i is. Every vehicle sends once in each turn, and they do not send in the order of their
// names, which would put each batch side by side in the database: the step between one and the next is large, and has
// no divisor in common with the number of vehicles, so that it passes by all of them.
func (p plan) vehicle(i int) int {
	stride := int(float64(p.vehicles) * 0.618)
	for greatestCommonDivisor(stride, p.vehicles) != 1 {
		stride++
	}
	return i % p.vehicles * stride % p.vehicles
}

func greatestCommonDivisor(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// key identifies a position that was sent, as the database does: the vehicle and the millisecond.
type key struct {
	milli     int64
	vehicle   int32
	confirmed bool
}

// compareKeys is the order of the history: minute, then vehicle, then time.
func compareKeys(a, b key) int {
	const minute = int64(time.Minute / time.Millisecond)
	return cmp.Or(cmp.Compare(a.milli/minute, b.milli/minute), cmp.Compare(a.vehicle, b.vehicle), cmp.Compare(a.milli, b.milli))
}

func (p plan) keys(i int) []key {
	keys := make([]key, p.per)
	for k := range keys {
		keys[k] = key{milli: p.recordedAt(i, k).UnixMilli(), vehicle: int32(p.vehicle(i))}
	}
	return keys
}

// storedKeys lists what the database has in the time of this run.
func storedKeys(ctx context.Context, db *store.Store, from, to time.Time) iter.Seq2[key, error] {
	return func(yield func(key, error) bool) {
		for id, err := range db.Identities(ctx, from, to) {
			k := key{milli: id.RecordedAt.UnixMilli()}
			if err == nil {
				var vehicle int
				vehicle, err = strconv.Atoi(strings.TrimPrefix(id.Vehicle, "v"))
				k.vehicle = int32(vehicle)
			}
			if !yield(k, err) || err != nil {
				return
			}
		}
	}
}

// compare counts the confirmed positions that are not stored, and the stored ones that this run did not send. It goes
// one by one: a position that was refused and saved anyway would hide, in the totals, one that was confirmed and lost.
// Both sides are walked once, so stored has to come in the order of compareKeys.
func compare(sent []key, stored iter.Seq2[key, error]) (lost, others int, err error) {
	slices.SortFunc(sent, compareKeys)
	next := 0
	passed := func() { // the position at next was not found
		if sent[next].confirmed {
			lost++
		}
		next++
	}
	var before key
	for have, err := range stored {
		if err != nil {
			return 0, 0, err
		}
		if compareKeys(have, before) < 0 {
			return 0, 0, errors.New("the database did not give the positions in the order in which it keeps them")
		}
		before = have
		for next < len(sent) && compareKeys(sent[next], have) < 0 {
			passed()
		}
		if next < len(sent) && compareKeys(sent[next], have) == 0 {
			next++
		} else {
			others++
		}
	}
	for next < len(sent) {
		passed()
	}
	return lost, others, nil
}

// compareForGood calls a position lost only when nothing more is being saved. A position that was saved and whose answer never
// came, as when the receiver dies, counts for waitUntilSaved in the place of a confirmed one that is still in the queue.
func compareForGood(compare func() (lost, others int, err error), untilNothingNew func() error) (lost, others int, err error) {
	lost, others, err = compare()
	if err != nil || lost == 0 {
		return lost, others, err
	}
	if err := untilNothingNew(); err != nil {
		return 0, 0, err
	}
	return compare()
}

// waitUntilSaved returns when the database has as many positions as were confirmed, or stops getting more. It asks
// the database and not the processor, whose counters start again when it does.
func waitUntilSaved(ctx context.Context, db *store.Store, from, to time.Time, want int) (time.Duration, error) {
	const patience = 15 * time.Second
	start := time.Now()
	last, grewAt := int64(-1), start
	for {
		n, err := db.Count(ctx, from, to)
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
