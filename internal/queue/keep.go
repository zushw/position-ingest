package queue

import (
	"context"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/retry"
)

// dialTimeout bounds how long a stop can wait for a broker that does not answer.
const dialTimeout = 5 * time.Second

// Keep runs session with a connection to the broker, and with a new one each time session returns an error, until ctx
// ends or session returns nil. Nothing is carried from one connection to the next: coming back is the same as starting.
func Keep(ctx context.Context, url string, session func(context.Context, *amqp.Connection) error) {
	_ = retry.Do(ctx, func(ctx context.Context) error {
		conn, err := amqp.DialConfig(url, amqp.Config{Dial: amqp.DefaultDial(dialTimeout)})
		if err != nil {
			return err
		}
		// The deadline is for a connection that is stuck: closing it would get stuck too.
		defer func() { _ = conn.CloseDeadline(time.Now().Add(time.Second)) }()
		return session(ctx, conn)
	}, func(err error, pause time.Duration) {
		log.Printf("no broker, next try in %s: %v", pause.Round(time.Millisecond), err)
	})
}
