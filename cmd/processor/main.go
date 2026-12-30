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
	_ "net/http/pprof" // on the port of the metrics, which only this computer reaches (compose.yaml)
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/config"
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
func process(ctx context.Context, conn *amqp.Connection, q queue.Queue, db database, cfg settings) error {
	session, end := context.WithCancel(ctx)
	defer end()
	// A worker waiting for the database would not notice by itself that its connection is gone.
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
