package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zushw/position-ingest/internal/position"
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
		err := save(ctx, over, frozen, []position.Packet{{VehicleID: "v"}})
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
		if err := save(ctx, over, slow, []position.Packet{{VehicleID: "v"}}); err != nil {
			t.Errorf("the batch was given up: %v", err)
		}
	})
}
