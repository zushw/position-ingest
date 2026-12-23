// Command receiver takes packets over HTTP and puts them in the queue. It says 202 only after the
// broker has confirmed that it holds the packet.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/config"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
)

const (
	maxBody        = 64 << 10
	confirmTimeout = 5 * time.Second
)

var answers = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "receiver_packets_total", Help: "Packets by answer.",
}, []string{"answer"})

type publisher interface {
	Publish(ctx context.Context, body []byte) error
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	conn, err := amqp.Dial(config.String("AMQP_URL", "amqp://app:app@localhost:5672/"))
	if err != nil {
		return err
	}
	defer conn.Close()
	pub, err := queue.NewPublisher(conn, queue.Positions, config.Int("PUBLISH_CHANNELS", 8))
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/positions", receive(pub))
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.Handle("GET /metrics", promhttp.Handler())
	srv := &http.Server{Addr: config.String("ADDR", ":8080"), Handler: mux, ReadTimeout: 10 * time.Second}

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Printf("receiving on %s", srv.Addr)

	select {
	case <-ctx.Done():
		// Requests already here still get their answer from the broker.
		shutdown, cancel := context.WithTimeout(context.Background(), 2*confirmTimeout)
		defer cancel()
		return srv.Shutdown(shutdown)
	case err := <-failed:
		return err
	case err := <-pub.Failed():
		// Start again with a new connection and the queue declared; whoever got no answer sends again.
		return fmt.Errorf("lost the broker: %w", err)
	}
}

func receive(pub publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			reply(w, http.StatusBadRequest, "could not read the body")
			return
		}
		p, err := position.Decode(raw)
		if err != nil {
			reply(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := p.Accept(time.Now()); err != nil {
			reply(w, http.StatusBadRequest, err.Error())
			return
		}
		body, err := json.Marshal(p)
		if err != nil {
			reply(w, http.StatusInternalServerError, "could not encode the packet")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), confirmTimeout)
		defer cancel()
		if err := pub.Publish(ctx, body); err != nil {
			w.Header().Set("Retry-After", "5")
			reply(w, http.StatusServiceUnavailable, "try again later")
			return
		}
		reply(w, http.StatusAccepted, "")
	}
}

func reply(w http.ResponseWriter, status int, message string) {
	answers.WithLabelValues(http.StatusText(status)).Inc()
	if message == "" {
		w.WriteHeader(status)
		return
	}
	http.Error(w, message, status)
}
