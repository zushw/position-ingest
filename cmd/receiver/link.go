package main

import (
	"context"
	"log"
	"sync/atomic"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/queue"
)

// link publishes through whatever connection to the broker there is now. While there is none it refuses, so the
// device is told to try later instead of finding nobody.
type link struct {
	current atomic.Pointer[queue.Publisher]
}

func (l *link) Publish(ctx context.Context, body []byte) error {
	p := l.current.Load()
	if p == nil {
		return queue.ErrAway
	}
	return p.Publish(ctx, body)
}

// keep holds a connection until ctx ends.
func (l *link) keep(ctx context.Context, url string, q queue.Queue, channels int) {
	queue.Keep(ctx, url, func(ctx context.Context, conn *amqp.Connection) error {
		p, err := queue.NewPublisher(conn, q, channels)
		if err != nil {
			return err
		}
		l.current.Store(p)
		defer l.current.Store(nil)
		log.Print("the broker is there")
		select {
		case err := <-p.Failed():
			return err
		case <-ctx.Done():
			return nil
		}
	})
}
