package queue

import (
	"context"
	"fmt"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/retry"
)

// CheckURL refuses an address that could never work, which insisting would only hide.
func CheckURL(url string) error {
	if _, err := amqp.ParseURI(url); err != nil {
		return fmt.Errorf("address of the broker: %w", err)
	}
	return nil
}

// Keep runs session with a connection to the broker, and with a new one each time session returns an error, until ctx
// ends or session returns nil. Nothing is carried from one connection to the next: coming back is the same as starting.
func Keep(ctx context.Context, url string, session func(context.Context, *amqp.Connection) error) {
	_ = retry.Do(ctx, func(ctx context.Context) error {
		conn, err := amqp.DialConfig(url, amqp.Config{Dial: dialBroker, Heartbeat: heartbeat})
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
