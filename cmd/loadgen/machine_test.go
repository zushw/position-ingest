package main

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestASlowDiskIsSeenAndDated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		start := time.Now()
		pause, disk := watchMachine(ctx, func() error {
			if e := time.Since(start); e > 5*time.Second && e < 6*time.Second {
				time.Sleep(4 * time.Second)
			}
			return nil
		})
		if disk.took != 4*time.Second || disk.at.Sub(start) < 9*time.Second || disk.at.Sub(start) > 10*time.Second {
			t.Errorf("worst disk %s, %s into the run", disk.took, disk.at.Sub(start))
		}
		if pause.took != 0 {
			t.Errorf("the machine did not stop, and it says %s", pause.took)
		}
	})
}
