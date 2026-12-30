package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/store"
)

func TestSettings(t *testing.T) {
	for _, tt := range []struct {
		cfg settings
		ok  bool
	}{
		{settings{workers: 4, batch: 500, prefetch: 1000}, true},
		{settings{workers: 1, batch: 500, prefetch: 500}, true},
		{settings{workers: 1, batch: 500, prefetch: 499}, false},
		{settings{workers: 1, batch: 500, prefetch: 2001}, false},
		{settings{workers: 0, batch: 500, prefetch: 1000}, false},
	} {
		if err := tt.cfg.check(); (err == nil) != tt.ok {
			t.Errorf("%+v: %v", tt.cfg, err)
		}
	}
}

// A frozen database neither answers nor refuses. Docker kills in 10 s what was asked to stop.
func TestAStopDoesNotWaitForAFrozenDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		frozen := saverFunc(func(ctx context.Context, _ []position.Packet) error {
			<-ctx.Done()
			return ctx.Err()
		})
		ctx, stop := context.WithCancel(t.Context())
		var stopped time.Time
		go func() {
			time.Sleep(12 * time.Second)
			stopped = time.Now()
			stop()
		}()
		over, giveUp := after(ctx, stopGrace)
		defer giveUp()
		err := insist(ctx, over, frozen, []position.Packet{{VehicleID: "v"}})
		if took := time.Since(stopped); err == nil || took != stopGrace {
			t.Errorf("ended %s after the stop with %v, want %s", took, err, stopGrace)
		}
	})
}

func TestATryUnderWayFinishesAfterTheStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		slow := saverFunc(func(ctx context.Context, _ []position.Packet) error {
			stop()
			time.Sleep(3 * time.Second)
			return ctx.Err()
		})
		over, giveUp := after(ctx, stopGrace)
		defer giveUp()
		if err := insist(ctx, over, slow, []position.Packet{{VehicleID: "v"}}); err != nil {
			t.Errorf("the batch was given up: %v", err)
		}
	})
}

func TestTheStartWaitsForTheDatabase(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		db := open(t.Context(), func(context.Context) (*store.Store, error) {
			if time.Since(start) < time.Minute {
				return nil, errors.New("away")
			}
			return &store.Store{}, nil
		})
		if db == nil || time.Since(start) < time.Minute {
			t.Errorf("opened %v after %s", db, time.Since(start))
		}
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		if db := open(ctx, func(context.Context) (*store.Store, error) { return nil, errors.New("away") }); db != nil {
			t.Error("a stop while waiting gave a database")
		}
	})
}

func TestAnAddressThatCannotWorkStopsTheStart(t *testing.T) {
	t.Setenv("MONGO_URI", "mongo:27017")
	if err := run(t.Context()); err == nil {
		t.Error("started with an address that is not one")
	}
}

// It is how the numbers of docs/load/profile.md are taken again, on the port of the metrics.
func TestTheProfileCanBeTaken(t *testing.T) {
	w := httptest.NewRecorder()
	http.DefaultServeMux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug/pprof/allocs", nil))
	if w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Errorf("answered %d with %d bytes", w.Code, w.Body.Len())
	}
}
