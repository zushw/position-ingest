package batch

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestFlushesWhenFullAndWhatIsLeftAtTheEnd(t *testing.T) {
	in := make(chan int, 5)
	for i := range 5 {
		in <- i
	}
	close(in)

	var got [][]int
	err := Run(in, 2, time.Hour, func(items []int) error {
		got = append(got, slices.Clone(items))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]int{{0, 1}, {2, 3}, {4}}
	if !slices.EqualFunc(got, want, slices.Equal[[]int]) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestWaitCountsFromTheFirstItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		in := make(chan int)
		start := time.Now()
		var flushedAfter time.Duration
		var size int
		go func() {
			time.Sleep(time.Second) // idle time must not count
			in <- 1
			time.Sleep(30 * time.Millisecond)
			in <- 2 // must not push the deadline
			time.Sleep(time.Second)
			close(in)
		}()
		err := Run(in, 100, 50*time.Millisecond, func(items []int) error {
			flushedAfter, size = time.Since(start), len(items)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := time.Second + 50*time.Millisecond; flushedAfter != want || size != 2 {
			t.Errorf("flushed %d items after %s, want 2 after %s", size, flushedAfter, want)
		}
	})
}

func TestStopsOnTheFirstError(t *testing.T) {
	in := make(chan int, 4)
	for i := range 4 {
		in <- i
	}
	boom := errors.New("boom")
	calls := 0
	err := Run(in, 2, time.Hour, func([]int) error { calls++; return boom })
	if !errors.Is(err, boom) || calls != 1 {
		t.Errorf("err %v after %d calls, want boom after 1", err, calls)
	}
}
