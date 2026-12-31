// Package queue owns what the two services have to agree on: the queues with their limits, what a confirmation means, and how a lost
// connection is replaced. Whoever reads from the queue talks to the library of RabbitMQ directly: hiding it would be a layer with one
// user and nothing to swap it for.
package queue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Queue is a work queue with a limit, and a dead letter queue beside it. The first limit reached is the one that
// counts; MaxBytes zero means none.
type Queue struct {
	Name      string
	MaxLength int
	MaxBytes  int64
}

// Positions is the queue of the system. A million messages is about 100 seconds at 10,000 a second. The limit in bytes
// is for the disk: a message has up to 100 positions, and a million of the largest would take almost 8 GB.
var Positions = Queue{Name: "positions", MaxLength: 1_000_000, MaxBytes: 1_000_000_000}

// Dead is the name of the queue that takes what cannot be read.
func (q Queue) Dead() string { return q.Name + ".dead" }

var (
	// ErrRefused means the queue did not take the message, usually because it is full.
	ErrRefused = errors.New("queue refused the message")
	// ErrGone means there is no queue to take it. A new publisher declares it again.
	ErrGone = errors.New("the queue does not exist")
	// ErrAway means there is no connection to the broker now.
	ErrAway = errors.New("the broker is away")
	// ErrBlocked means the broker is short of memory or disk and takes nothing from anyone.
	ErrBlocked = errors.New("the broker is not taking messages")
)

// Declare creates both queues. It is safe to call from every process, at every start.
func Declare(ch *amqp.Channel, q Queue) error {
	if _, err := ch.QueueDeclare(q.Dead(), true, false, false, false, amqp.Table{
		"x-queue-type": "quorum",
	}); err != nil {
		return fmt.Errorf("declare %s: %w", q.Dead(), err)
	}
	arguments := amqp.Table{
		"x-queue-type": "quorum",
		"x-max-length": q.MaxLength,
		// Say no to the publisher. The default, drop-head, would throw away confirmed positions.
		"x-overflow":                "reject-publish",
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": q.Dead(),
		// After 20 failed deliveries a message goes to the dead letter queue: the broker's own default, for the message
		// that ends every processor that takes it. A failure that is not the message's must not count, and it is the
		// processor's to say so.
		"x-delivery-limit": 20,
		// The default, at-most-once, may lose a message on its way to the dead letter queue.
		"x-dead-letter-strategy": "at-least-once",
	}
	if q.MaxBytes > 0 {
		arguments["x-max-length-bytes"] = q.MaxBytes
	}
	if _, err := ch.QueueDeclare(q.Name, true, false, false, false, arguments); err != nil {
		return fmt.Errorf("declare %s: %w", q.Name, err)
	}
	return nil
}

// Publisher spreads messages over a few channels, because one channel handles one message at a time.
type Publisher struct {
	queue    Queue
	channels []*channel
	next     atomic.Uint64
	blocked  atomic.Bool
	waiting  atomic.Int64
	failed   chan error
}

// maxWaiting bounds how many messages may wait for the broker at once. In a normal second there are a few hundred. When the
// broker holds us back they pile up in memory, and saying no at once is better than making a device wait to hear it.
const maxWaiting = 10_000

type channel struct {
	*amqp.Channel
	mu      sync.Mutex
	returns chan amqp.Return
	gone    bool
}

func NewPublisher(conn *amqp.Connection, q Queue, channels int) (*Publisher, error) {
	if channels < 1 {
		return nil, fmt.Errorf("a publisher needs at least one channel, got %d", channels)
	}
	p := &Publisher{queue: q, failed: make(chan error, 1)}
	for range channels {
		ch, err := conn.Channel()
		if err != nil {
			return nil, err
		}
		if err := ch.Confirm(false); err != nil {
			return nil, err
		}
		p.channels = append(p.channels, &channel{Channel: ch, returns: ch.NotifyReturn(make(chan amqp.Return, 1024))})
		closed := ch.NotifyClose(make(chan *amqp.Error, 1))
		go func() {
			if err := <-closed; err != nil { // nil when we closed it ourselves
				p.fail(err)
			}
		}()
	}
	blocked := conn.NotifyBlocked(make(chan amqp.Blocking, 1))
	go func() {
		for b := range blocked {
			p.blocked.Store(b.Active)
		}
	}()
	return p, Declare(p.channels[0].Channel, q)
}

// Failed delivers the reason when this publisher can no longer work and has to be replaced.
func (p *Publisher) Failed() <-chan error { return p.failed }

func (p *Publisher) fail(err error) {
	select {
	case p.failed <- err:
	default: // one reason is enough
	}
}

// Publish returns nil only after the broker has confirmed that the queue holds the message. It always returns
// when ctx ends; the message may still arrive after that, and sending it again does no harm.
func (p *Publisher) Publish(ctx context.Context, body []byte) error {
	if p.blocked.Load() {
		return ErrBlocked
	}
	if p.waiting.Add(1) > maxWaiting {
		p.waiting.Add(-1)
		return ErrBlocked
	}
	// The library looks at ctx only before it writes. When the broker stops reading, the write waits, and so does
	// every caller behind it.
	result := make(chan error, 1)
	go func() {
		defer p.waiting.Add(-1)
		result <- p.publish(ctx, body)
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Publisher) publish(ctx context.Context, body []byte) error {
	ch := p.channels[p.next.Add(1)%uint64(len(p.channels))]
	// Mandatory, so that a message with no queue to go to is handed back.
	confirm, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", p.queue.Name, true, false, amqp.Publishing{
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
	if ch.queueGone() {
		p.fail(ErrGone)
		return ErrGone
	}
	return nil
}

// queueGone says whether the broker handed any message back on this channel. It hands a message back and then
// confirms it, and the library delivers the two in that order, so whoever has its confirmation finds its return
// here. From the first one on every message is refused, including some that did arrive: sending those again is free.
func (c *channel) queueGone() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		select {
		case <-c.returns:
			c.gone = true
		default:
			return c.gone
		}
	}
}
