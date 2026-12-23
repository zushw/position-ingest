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
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/batch"
	"github.com/zushw/position-ingest/internal/config"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/retry"
	"github.com/zushw/position-ingest/internal/stop"
	"github.com/zushw/position-ingest/internal/store"
)

const (
	// saveTimeout is long on purpose: the driver uses it to wait for a database that is away, and a batch may hold
	// 50,000 positions. A short one could give up on a slow database again and again, and never finish.
	saveTimeout = 30 * time.Second
	// stopGrace is how long everything in hand may still take, all together, after a stop.
	stopGrace = 5 * time.Second
)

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
	saveFailures = promauto.NewCounter(prometheus.CounterOpts{
		Name: "processor_save_failures_total", Help: "Tries to save a batch that failed.",
	})
	lastSave = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "processor_last_save_timestamp_seconds", Help: "When a batch was last saved.",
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
	ctx, end := stop.Context(stop.Limit)
	defer end()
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
	mongoURI, amqpURL := config.String("MONGO_URI", "mongodb://localhost:27017"), config.String("AMQP_URL", "amqp://app:app@localhost:5672/")
	if err := errors.Join(store.CheckURI(mongoURI), queue.CheckURL(amqpURL)); err != nil {
		return err
	}
	instance.Set(float64(rand.Uint32()))
	http.Handle("GET /metrics", promhttp.Handler())
	go func() { log.Print(http.ListenAndServe(config.String("ADDR", ":8080"), nil)) }()

	db := open(ctx, func(ctx context.Context) (*store.Store, error) {
		return store.Open(ctx, mongoURI, config.String("MONGO_DATABASE", "positions"), config.Bool("LAST_POSITION", true))
	})
	if db == nil {
		return nil // asked to stop while waiting
	}
	defer db.Close()

	log.Printf("processing with %+v", cfg)
	queue.Keep(ctx, amqpURL, func(ctx context.Context, conn *amqp.Connection) error {
		return process(ctx, conn, queue.Positions, db, cfg)
	})
	return nil
}

// open insists until connect works, and returns nil only when ctx ends first.
func open(ctx context.Context, connect func(context.Context) (*store.Store, error)) *store.Store {
	var db *store.Store
	err := retry.Do(ctx, func(ctx context.Context) (err error) {
		db, err = connect(ctx)
		return err
	}, func(err error, pause time.Duration) {
		log.Printf("no database, next try in %s: %v", pause.Round(time.Millisecond), err)
	})
	if err != nil {
		return nil
	}
	return db
}

// process runs the workers over one connection. It returns nil when ctx ends, and an error when the connection is no
// longer good.
func process(ctx context.Context, conn *amqp.Connection, q queue.Queue, db saver, cfg settings) error {
	session, end := context.WithCancel(ctx)
	defer end()
	// Without the connection, a worker insisting with the database holds a batch it can no longer acknowledge.
	closed := conn.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		<-closed
		end()
	}()

	over, giveUp := after(session, stopGrace)
	defer giveUp()
	// The workers ask the broker to let them go, and one that is frozen never answers.
	hurry := context.AfterFunc(over, func() { _ = conn.CloseDeadline(time.Now().Add(time.Second)) })
	defer hurry()

	done := make(chan error, cfg.workers)
	for i := range cfg.workers {
		go func() { done <- work(session, over, conn, q, db, cfg, fmt.Sprintf("worker-%d", i)) }()
	}
	var first error
	for range cfg.workers {
		if err := <-done; err != nil && first == nil {
			first = err
			end()
		}
	}
	switch {
	case ctx.Err() != nil:
		return nil
	case first != nil:
		return first
	default:
		return errors.New("the connection was closed")
	}
}

// after returns a context that ends some time after ctx does.
func after(ctx context.Context, wait time.Duration) (context.Context, context.CancelFunc) {
	later, cancel := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(wait, cancel) })
	return later, cancel
}

// saver is the database, seen from here.
type saver interface {
	Save(ctx context.Context, packets []position.Packet) error
}

type item struct {
	tag    uint64
	packet position.Packet
}

// work takes messages until ctx ends, and finishes with the ones it has until over does. It has a channel of its own, so
// "everything up to this message" means only its own messages.
func work(ctx, over context.Context, conn *amqp.Connection, q queue.Queue, db saver, cfg settings, name string) error {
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
	cancelled := make(chan struct{})
	keep := context.AfterFunc(ctx, func() {
		_ = ch.Cancel(name, false)
		close(cancelled)
	})
	// Closing the channel while it is being cancelled hangs: each asks the broker a question, and the library gives
	// the first answer to either of them.
	defer func() {
		if !keep() {
			<-cancelled
		}
	}()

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
		if err := save(ctx, over, db, packets); err != nil {
			return err
		}
		return ch.Ack(group[len(group)-1].tag, true)
	})
	close(failed)
	if err != nil && ctx.Err() != nil {
		log.Printf("%s: stopped with a batch not saved, which goes back to the queue", name)
		return nil
	}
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

// save insists until the database has the packets. When ctx ends it tries no more, and a try already under way has until
// over to finish.
func save(ctx, over context.Context, db saver, packets []position.Packet) error {
	var took time.Duration
	err := retry.Do(ctx, func(context.Context) error {
		start := time.Now()
		defer func() { took = time.Since(start) }()
		try, cancel := context.WithTimeout(over, saveTimeout)
		defer cancel()
		return db.Save(try, packets)
	}, func(err error, pause time.Duration) {
		saveFailures.Inc()
		log.Printf("could not save %d packets, next try in %s: %.300s", len(packets), pause.Round(time.Millisecond), err)
	})
	if err != nil {
		return err
	}
	now := time.Now()
	lastSave.SetToCurrentTime()
	saveTime.Observe(took.Seconds())
	batchSize.Observe(float64(len(packets)))
	n := 0
	for _, p := range packets {
		delay.Observe(now.Sub(p.ReceivedAt).Seconds())
		n += len(p.Positions)
	}
	saved.Add(float64(n))
	return nil
}
