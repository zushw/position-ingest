package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// worst is the longest something took, and when it ended.
type worst struct {
	took time.Duration
	at   time.Time
}

func (w *worst) note(took time.Duration, at time.Time) {
	if took > w.took {
		*w = worst{took, at}
	}
}

func (w worst) String() string {
	return fmt.Sprintf("%s, at %s", w.took.Round(time.Millisecond), w.at.Format(clock))
}

// watchMachine measures, until ctx ends, what is not of the system: how late a short sleep wakes up, which is the whole
// machine standing still, and how long the disk takes to confirm a small write. Without it, refusals that come from
// outside look like ours, and leave nothing to tell them apart.
func watchMachine(ctx context.Context, sync func() error) (pause, disk worst) {
	const nap = 100 * time.Millisecond
	for ctx.Err() == nil {
		start := time.Now()
		time.Sleep(nap)
		woke := time.Now()
		pause.note(woke.Sub(start)-nap, woke)
		if err := sync(); err == nil {
			disk.note(time.Since(woke), time.Now())
		}
	}
	return pause, disk
}

// syncTemp writes a little to a file of its own and waits for the disk.
func syncTemp() (sync func() error, clean func()) {
	f, err := os.CreateTemp("", "loadgen")
	if err != nil {
		return func() error { return err }, func() {}
	}
	return func() error {
			if _, err := f.WriteAt([]byte("x"), 0); err != nil {
				return err
			}
			return f.Sync()
		}, func() {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
}

// peakMemory is the most this process has held, as Linux counts it. It is false elsewhere.
func peakMemory() (bytes int, ok bool) {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(status)) {
		if rest, found := strings.CutPrefix(line, "VmHWM:"); found {
			kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(rest), " kB"))
			return kb << 10, err == nil
		}
	}
	return 0, false
}
