// Package stop ends a process that was asked to, on time.
package stop

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Limit is how long a process may take to end. Docker kills it after 10 s.
const Limit = 9 * time.Second

// Context ends when the process is asked to stop. If the process is still there limit later, whatever it is waiting
// for, it ends all the same: nothing is lost by that, since what was not confirmed comes again.
func Context(limit time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	context.AfterFunc(ctx, func() {
		time.AfterFunc(limit, func() {
			log.Printf("still busy %s after being asked to stop: ending anyway", limit)
			os.Exit(1)
		})
	})
	return ctx, cancel
}
