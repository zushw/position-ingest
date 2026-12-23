// Package batch groups items that arrive one by one, so the database is called once per group.
package batch

import "time"

// Run reads from in and calls flush with up to size items. A group that does not fill up is flushed
// wait after its first item arrived, so a quiet moment never leaves an item waiting. It returns when in
// is closed, after flushing what is left, or on the first error of flush.
//
// flush must not keep the slice: it is reused.
func Run[T any](in <-chan T, size int, wait time.Duration, flush func([]T) error) error {
	items := make([]T, 0, size)
	timer := time.NewTimer(wait)
	timer.Stop()
	defer timer.Stop()

	send := func() error {
		timer.Stop()
		if len(items) == 0 {
			return nil
		}
		err := flush(items)
		clear(items) // let the garbage collector have what they pointed to
		items = items[:0]
		return err
	}

	for {
		select {
		case item, ok := <-in:
			if !ok {
				return send()
			}
			items = append(items, item)
			if len(items) == 1 {
				timer.Reset(wait)
			}
			if len(items) == size {
				if err := send(); err != nil {
					return err
				}
			}
		case <-timer.C:
			if err := send(); err != nil {
				return err
			}
		}
	}
}
