// Command processor moves packets from the queue to the database, in batches. It tells the broker to
// forget a message only after the database has it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/batch"
	"github.com/zushw/position-ingest/internal/config"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/store"
)

const saveTimeout = 30 * time.Second

var (
	instance = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "processor_instance", Help: "A number drawn at the start: another number is another process.",
	})
	saved = promauto.NewCounter(prometheus.CounterOpts{
		Name: "processor_positions_saved_total", Help: "Positions the database confirmed, repeated ones included.",
	})
	delay = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "processor_delay_seconds", Help: "From the receiver to the database, per packet.",
		Buckets: prometheus.ExponentialBuckets(0.001, 1.25, 56), // 1 ms to about 3.5 minutes
	})
	setAside = promauto.NewCounter(prometheus.CounterOpts{
		Name: "processor_messages_set_aside_total", Help: "Messages sent to the dead letter queue.",
	})
	batchSize = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "processor_batch_packets", Help: "Packets per batch.",
		Buckets: prometheus.ExponentialBuckets(1, 2, 12),
	})
	saveTime = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "processor_save_seconds", Help: "Time the database took per batch.",
		Buckets: prometheus.ExponentialBuckets(0.001, 1.25, 56),
	})
)

type settings struct {
	workers, batch, prefetch int
	wait                     time.Duration
}

func (s settings) check() error {
	// With fewer messages in hand than a batch holds, no batch would ever fill: each would wait for the
	// clock, and the processor would be slow with nothing looking wrong.
	if s.workers < 1 || s.batch < 1 || s.prefetch < s.batch {
		return fmt.Errorf("need WORKERS >= 1 and PREFETCH >= BATCH_SIZE >= 1, got %+v", s)
	}
	// Quorum queues do not go above this.
	if s.prefetch > 2000 {
		return fmt.Errorf("PREFETCH is %d, the broker allows up to 2000", s.prefetch)
	}
	return nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	cfg := settings{
		workers:  config.Int("WORKERS", 4),
		batch:    config.Int("BATCH_SIZE", 500),
		prefetch: config.Int("PREFETCH", 1000),
		wait:     config.Duration("BATCH_WAIT", 50*time.Millisecond),
	}
	if err := cfg.check(); err != nil {
		return err
	}
	db, err := store.Open(ctx, config.String("MONGO_URI", "mongodb://localhost:27017"),
		config.String("MONGO_DATABASE", "positions"), config.Bool("LAST_POSITION", true))
	if err != nil {
		return err
	}
	defer db.Close(context.Background())
	conn, err := amqp.Dial(config.String("AMQP_URL", "amqp://app:app@localhost:5672/"))
	if err != nil {
		return err
	}
	defer conn.Close()

	instance.Set(float64(rand.Uint32()))
	http.Handle("GET /metrics", promhttp.Handler())
	go func() { log.Print(http.ListenAndServe(config.String("ADDR", ":8080"), nil)) }()

	log.Printf("processing with %+v", cfg)
	done := make(chan error, cfg.workers)
	for i := range cfg.workers {
		go func() { done <- work(ctx, conn, queue.Positions, db, cfg, fmt.Sprintf("worker-%d", i)) }()
	}
	var errs error
	for range cfg.workers {
		if err := <-done; err != nil && errs == nil {
			errs = err
			conn.Close() // the others stop too, and what they had not confirmed goes back to the queue
		}
	}
	return errs
}

type item struct {
	tag    uint64
	packet position.Packet
}

// work has a channel of its own, so "everything up to this message" means only its own messages.
func work(ctx context.Context, conn *amqp.Connection, q queue.Queue, db *store.Store, cfg settings, name string) error {
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if err := queue.Declare(ch, q); err != nil {
		return err
	}
	if err := ch.Qos(cfg.prefetch, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(q.Name, name, false, false, false, false, nil)
	if err != nil {
		return err
	}
	// On shutdown, ask for no more messages; the ones already here are still saved.
	stop := context.AfterFunc(ctx, func() { _ = ch.Cancel(name, false) })
	defer stop()

	items := make(chan item)
	decodeErr := make(chan error, 1)
	failed := make(chan struct{})
	go func() {
		defer close(items)
		for d := range deliveries {
			p, err := decode(d.Body)
			if err != nil {
				// It will never be readable: send it to the dead letter queue and go on.
				log.Printf("set a message aside: %v", err)
				setAside.Inc()
				if err := d.Reject(false); err != nil {
					decodeErr <- err
					return
				}
				continue
			}
			select {
			case items <- item{d.DeliveryTag, p}:
			case <-failed:
				return
			}
		}
	}()

	packets := make([]position.Packet, 0, cfg.batch)
	err = batch.Run(items, cfg.batch, cfg.wait, func(group []item) error {
		packets = packets[:0]
		for _, it := range group {
			packets = append(packets, it.packet)
		}
		if err := save(db, packets); err != nil {
			return err
		}
		return ch.Ack(group[len(group)-1].tag, true)
	})
	close(failed)
	if err != nil {
		return err
	}
	select {
	case err := <-decodeErr:
		return err
	default:
	}
	if ctx.Err() == nil {
		return errors.New("lost the broker")
	}
	return nil
}

func decode(body []byte) (position.Packet, error) {
	p, err := position.Decode(body)
	if err == nil && p.ReceivedAt.IsZero() {
		err = errors.New("it did not come from the receiver")
	}
	return p, err
}

func save(db *store.Store, packets []position.Packet) error {
	// Not tied to the shutdown signal: a batch that started is allowed to finish.
	ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
	defer cancel()
	start := time.Now()
	if err := db.Save(ctx, packets); err != nil {
		return err
	}
	now := time.Now()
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
