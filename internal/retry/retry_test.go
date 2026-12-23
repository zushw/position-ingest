package retry

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

var errAway = errors.New("away")

func TestSixtySecondsAwayTakeFewTries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		tries := 0
		var pauses []time.Duration
		err := Do(t.Context(), func(context.Context) error {
			tries++
			if time.Since(start) < time.Minute {
				return errAway
			}
			return nil
		}, func(_ error, pause time.Duration) { pauses = append(pauses, pause) })
		if err != nil {
			t.Fatal(err)
		}
		// 60 s of pauses between 2.5 s and 5 s, and the short ones before them.
		if tries < 12 || tries > 32 {
			t.Errorf("%d tries in 60 s", tries)
		}
		if back := time.Since(start) - time.Minute; back > 5*time.Second {
			t.Errorf("noticed the return after %s", back)
		}
		limit := 100 * time.Millisecond
		for i, pause := range pauses {
			if pause < limit/2 || pause > limit {
				t.Errorf("pause %d was %s, want between %s and %s", i, pause, limit/2, limit)
			}
			limit = min(2*limit, 5*time.Second)
		}
	})
}

func TestTheEndInterruptsThePause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		start := time.Now()
		err := Do(ctx, func(context.Context) error { return errAway }, func(error, time.Duration) {})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 20*time.Second {
			t.Errorf("ended with %v after %s", err, time.Since(start))
		}
	})
}

func TestTriesOnceEvenAfterTheEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	tries := 0
	if err := Do(ctx, func(context.Context) error { tries++; return nil }, nil); err != nil || tries != 1 {
		t.Errorf("%d tries, %v", tries, err)
	}
}

func TestWhatWorkedForLongStartsFromTheShortestPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		var last time.Duration
		_ = Do(t.Context(), func(context.Context) error {
			calls++
			switch calls {
			case 12:
				return nil
			case 11:
				time.Sleep(time.Hour)
			}
			return errAway
		}, func(_ error, pause time.Duration) { last = pause })
		if last > 100*time.Millisecond {
			t.Errorf("paused %s after an hour of work", last)
		}
	})
}
