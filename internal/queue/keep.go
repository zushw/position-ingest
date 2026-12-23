package queue

import (
	"context"
	"fmt"
	"log"
	"net"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/retry"
)

const (
	// dialTimeout bounds how long a stop can wait for a broker that does not answer.
	dialTimeout = 5 * time.Second
	// writeTimeout is how long one write may wait for a broker that stopped reading.
	writeTimeout = 3 * time.Second
)

// socket gives up on a write that is stuck, and on the connection with it. The library has no limit of its own: the
// stuck write holds the lock of its channel, and closing the connection waits for that lock.
type socket struct{ net.Conn }

func (s socket) Write(b []byte) (int, error) {
	if err := s.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return 0, err
	}
	n, err := s.Conn.Write(b)
	if err != nil {
		_ = s.Close() // or each of those waiting behind it would wait as long again
	}
	return n, err
}

func dialBroker(network, address string) (net.Conn, error) {
	conn, err := amqp.DefaultDial(dialTimeout)(network, address)
	if err != nil {
		return nil, err
	}
	return socket{conn}, nil
}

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
		conn, err := amqp.DialConfig(url, amqp.Config{Dial: dialBroker})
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
