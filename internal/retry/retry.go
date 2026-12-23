// Package retry insists on something that will work again, without hammering it.
package retry

import (
	"context"
	"math/rand/v2"
	"time"
)

const (
	firstPause = 100 * time.Millisecond
	maxPause   = 5 * time.Second
)

// Do calls try until it returns nil or ctx ends, and sleeps in between: up to 0.1 s after the first failure, twice as
// much after each one, never more than 5 s. The first try happens even when ctx has already ended. onFail hears of each
// failure and of the pause that follows; there is none after the last.
//
// Something that worked for longer than the longest pause and then failed starts from the shortest one again.
func Do(ctx context.Context, try func(context.Context) error, onFail func(err error, pause time.Duration)) error {
	limit := firstPause
	for {
		started := time.Now()
		err := try(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(started) > maxPause {
			limit = firstPause
		}
		// Between half the limit and all of it, so that those who failed together do not come back together.
		pause := limit/2 + rand.N(limit/2)
		onFail(err, pause)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		limit = min(2*limit, maxPause)
	}
}
