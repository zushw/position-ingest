package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/batch"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/retry"
)

// database is what a worker needs of it.
type database interface {
	// Ready says whether it answers.
	Ready(ctx context.Context) error
	Save(ctx context.Context, packets []position.Packet) error
}

// readyTimeout is how long to wait for the database to say it is there.
const readyTimeout = 5 * time.Second

// work saves messages until ctx ends, and finishes with the ones it has until over does.
//
// It holds messages only while the database works. The broker counts a failed delivery for every message in hand when
// a connection is lost, and gives up on a message after a number of them: with the database away, that would blame the
// messages for what is not their fault. So a worker waits with its hands empty, and gives back what it cannot save.
func work(ctx, over context.Context, conn *amqp.Connection, q queue.Queue, db database, cfg settings, name string) error {
	for {
		if err := waitReady(ctx, db); err != nil {
			return nil // asked to stop while waiting
		}
		unsaved, err := consume(ctx, over, conn, q, db, cfg, name)
		if err != nil || ctx.Err() != nil {
			return err
		}
		// The queue has these packets again. Saving them here too is how we know that the database takes writes, and not
		// only answers: they will be saved twice, which changes nothing.
		if err := insist(ctx, over, db, unsaved); err != nil {
			return nil
		}
	}
}

func waitReady(ctx context.Context, db database) error {
	return retry.Do(ctx, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, readyTimeout)
		defer cancel()
		return db.Ready(ctx)
	}, func(err error, pause time.Duration) {
		log.Printf("the database does not answer, next try in %s: %.300s", pause.Round(time.Millisecond), err)
	})
}

type item struct {
	tag    uint64
	packet position.Packet
}

// consume takes messages and saves them in batches. It returns nil when ctx ends, the packets of the batch that could
// not be saved when the database fails, and an error when the broker does. Whatever it had in hand is back in the queue.
//
// It has a channel of its own, so "everything up to this message" means only its own messages.
func consume(ctx, over context.Context, conn *amqp.Connection, q queue.Queue, db database, cfg settings, name string) ([]position.Packet, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	defer ch.Close()
	if err := queue.Declare(ch, q); err != nil {
		return nil, err
	}
	if err := ch.Qos(cfg.prefetch, 0, false); err != nil {
		return nil, err
	}
	deliveries, err := ch.Consume(q.Name, name, false, false, false, false, nil)
	if err != nil {
		return nil, err
	}
	// Asks for no more messages. Once, and whoever comes second waits for the first: two questions to the broker at the
	// same time on one channel may each get the answer to the other, and then one waits forever.
	var once sync.Once
	noMore := func() { once.Do(func() { _ = ch.Cancel(name, false) }) }
	defer context.AfterFunc(ctx, noMore)()

	items := make(chan item)
	rejectErr := make(chan error, 1)
	giveUp := make(chan struct{})
	go func() {
		defer close(items)
		for d := range deliveries {
			p, err := decode(d.Body)
			if err != nil {
				// It will never be readable: send it to the dead letter queue and go on.
				log.Printf("set a message aside: %v", err)
				setAside.Inc()
				if err := d.Reject(false); err != nil {
					rejectErr <- err
					return
				}
				continue
			}
			select {
			case items <- item{d.DeliveryTag, p}:
			case <-giveUp:
				return
			}
		}
	}()

	var unsaved []position.Packet
	packets := make([]position.Packet, 0, cfg.batch)
	err = batch.Run(items, cfg.batch, cfg.wait, func(group []item) error {
		packets = packets[:0]
		for _, it := range group {
			packets = append(packets, it.packet)
		}
		if err := save(over, db, packets); err != nil {
			log.Printf("%s gives back what it has in hand: %.300s", name, err)
			unsaved = packets
			return err
		}
		return ch.Ack(group[len(group)-1].tag, true)
	})

	// Everything not acknowledged goes back, and this way of giving it back is not a failed delivery. Without it, closing
	// the channel would be one for each message.
	close(giveUp)
	noMore()
	for range items { // until the reader has ended, which may still be rejecting a message
	}
	_ = ch.Nack(0, true, true) // zero means all

	switch {
	case ctx.Err() != nil:
		return nil, nil
	case unsaved != nil:
		return unsaved, nil
	case err != nil:
		return nil, err
	}
	select {
	case err := <-rejectErr:
		return nil, err
	default:
		return nil, errors.New("lost the broker")
	}
}

func decode(body []byte) (position.Packet, error) {
	p, err := position.Decode(body)
	if err == nil && p.ReceivedAt.IsZero() {
		err = errors.New("it did not come from the receiver")
	}
	return p, err
}

// save tries once. It has until over to finish.
func save(over context.Context, db database, packets []position.Packet) error {
	ctx, cancel := context.WithTimeout(over, saveTimeout)
	defer cancel()
	start := time.Now()
	if err := db.Save(ctx, packets); err != nil {
		saveFailures.Inc()
		return fmt.Errorf("save %d packets: %w", len(packets), err)
	}
	now := time.Now()
	lastSave.SetToCurrentTime()
	saveTime.Observe(now.Sub(start).Seconds())
	batchSize.Observe(float64(len(packets)))
	n := 0
	for _, p := range packets {
		delay.Observe(now.Sub(p.ReceivedAt).Seconds())
		n += len(p.Positions)
	}
	saved.Add(float64(n))
	return nil
}

// insist saves for as long as it takes, sleeping between tries. It gives up only when ctx ends.
func insist(ctx, over context.Context, db database, packets []position.Packet) error {
	return retry.Do(ctx, func(context.Context) error { return save(over, db, packets) }, func(err error, pause time.Duration) {
		log.Printf("next try in %s: %.300s", pause.Round(time.Millisecond), err)
	})
}
