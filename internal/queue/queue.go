// Package queue is the only place that knows RabbitMQ.
package queue

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	Name     = "positions"
	DeadName = "positions.dead"

	// maxLength bounds the backlog: about 100 seconds at 10,000 messages a second.
	maxLength = 1_000_000
)

// ErrRefused means the queue did not take the message, usually because it is full.
var ErrRefused = errors.New("queue refused the message")

// Declare creates both queues. It is safe to call from every process, at every start.
func Declare(ch *amqp.Channel) error {
	if _, err := ch.QueueDeclare(DeadName, true, false, false, false, amqp.Table{
		"x-queue-type": "quorum",
	}); err != nil {
		return fmt.Errorf("declare %s: %w", DeadName, err)
	}
	if _, err := ch.QueueDeclare(Name, true, false, false, false, amqp.Table{
		"x-queue-type": "quorum",
		"x-max-length": maxLength,
		// Say no to the publisher. The default, drop-head, would throw away confirmed positions.
		"x-overflow":                "reject-publish",
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": DeadName,
		// The default, at-most-once, may lose a message on its way to the dead letter queue.
		"x-dead-letter-strategy": "at-least-once",
	}); err != nil {
		return fmt.Errorf("declare %s: %w", Name, err)
	}
	return nil
}

// Publisher spreads messages over a few channels, because one channel handles one message at a time.
type Publisher struct {
	channels []*amqp.Channel
	next     atomic.Uint64
}

func NewPublisher(conn *amqp.Connection, channels int) (*Publisher, error) {
	p := &Publisher{}
	for range channels {
		ch, err := conn.Channel()
		if err != nil {
			return nil, err
		}
		if err := ch.Confirm(false); err != nil {
			return nil, err
		}
		p.channels = append(p.channels, ch)
	}
	return p, Declare(p.channels[0])
}

// Publish returns nil only after the broker has confirmed that it holds the message.
func (p *Publisher) Publish(ctx context.Context, body []byte) error {
	ch := p.channels[p.next.Add(1)%uint64(len(p.channels))]
	confirm, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", Name, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         body,
	})
	if err != nil {
		return err
	}
	taken, err := confirm.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !taken {
		return ErrRefused
	}
	return nil
}
