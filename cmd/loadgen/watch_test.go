package main

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCaughtUp(t *testing.T) {
	start := time.Unix(1000, 0)
	at := func(waiting ...int) (samples []sample) {
		for i, w := range waiting {
			samples = append(samples, sample{start.Add(time.Duration(i) * time.Second), w})
		}
		return
	}
	// low before the peak is not catching up
	if peak, back := caughtUp(at(0, 0, 500, 900, 400, 90, 0), 100); peak.waiting != 900 || !back.Equal(start.Add(5*time.Second)) {
		t.Errorf("peak %d, back at %s", peak.waiting, back)
	}
	// one low reading in the middle of a backlog is not catching up either
	if peak, back := caughtUp(at(0, 900, 10, 800, 400, 90, 0), 100); peak.waiting != 900 || !back.Equal(start.Add(5*time.Second)) {
		t.Errorf("peak %d, back at %s", peak.waiting, back)
	}
	if peak, back := caughtUp(at(0, 500, 900, 400), 100); peak.waiting != 900 || !back.IsZero() {
		t.Errorf("peak %d, back at %s, and it never was", peak.waiting, back)
	}
	if peak, _ := caughtUp(nil, 100); peak.waiting != 0 {
		t.Errorf("peak %d out of nothing", peak.waiting)
	}
}

func TestRefusedBetween(t *testing.T) {
	p := plan{packetRate: 1, start: time.Unix(1000, 0)}
	first, last := refusedBetween(p, []result{{1, 0, 202}, {5, time.Second, 503}, {3, 0, 0}, {9, 0, 202}})
	if !first.Equal(p.due(3)) || !last.Equal(p.due(6)) {
		t.Errorf("refused from %s to %s", first, last)
	}
	if first, _ := refusedBetween(p, []result{{1, 0, 202}}); !first.IsZero() {
		t.Errorf("nothing was refused, and it says %s", first)
	}
}

func TestWhatTheQueueLineSays(t *testing.T) {
	at := time.Unix(1000, 0)
	for want, samples := range map[string][]sample{
		"never seen":               nil,
		"besides what the workers": {{at, 20}},
		"had not caught up":        {{at, 20}, {at, 900}},
		"again at":                 {{at, 900}, {at, 20}},
	} {
		if got := describeQueue(samples, 100); !strings.Contains(got, want) {
			t.Errorf("%q does not say %q", got, want)
		}
	}
}

// Forward and back again: at the end nothing shows, and what was measured in between is wrong all the same.
func TestAJumpThatWasUndoneIsStillSaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		start := time.Now()
		worst := worstJump(ctx, func() (time.Duration, time.Duration) {
			elapsed := time.Since(start)
			if elapsed > 3*time.Second && elapsed < 6*time.Second {
				return elapsed, elapsed + 2*time.Second
			}
			return elapsed, elapsed
		})
		if worst != 2*time.Second {
			t.Errorf("worst jump %s, want 2s", worst)
		}
	})
}
