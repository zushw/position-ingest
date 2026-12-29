// Command receiver takes packets over HTTP and puts them in the queue. It says 202 only after the
// broker has confirmed that it holds the packet. It also answers the reads, straight from the database, without
// which packets are received all the same.
//
// With SAVE_DIRECTLY, which is there only to be measured, there is no queue: it says 202 after the database has the
// packet.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/zushw/position-ingest/internal/config"
	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/stop"
	"github.com/zushw/position-ingest/internal/store"
)

const (
	maxBody        = 64 << 10
	confirmTimeout = 5 * time.Second
	readTimeout    = 10 * time.Second
	idleTimeout    = 2 * time.Minute // by default it is readTimeout

	minRetry, maxRetry = 5, 30 // seconds
)

var answers = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "receiver_packets_total", Help: "Packets by answer.",
}, []string{"answer"})

type publisher interface {
	Publish(ctx context.Context, body []byte) error
}

func main() {
	ctx, end := stop.Context(stop.Limit)
	defer end()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	url, channels := config.String("AMQP_URL", "amqp://app:app@localhost:5672/"), config.Int("PUBLISH_CHANNELS", 8)
	if channels < 1 {
		return fmt.Errorf("PUBLISH_CHANNELS is %d, need at least 1", channels)
	}
	if err := queue.CheckURL(url); err != nil {
		return err
	}
	mongoURI := config.String("MONGO_URI", "mongodb://localhost:27017")
	if err := store.CheckURI(mongoURI); err != nil {
		return err
	}
	// Connect and not Open: creating the history is the processor's, and starting must not wait for the database.
	database := config.String("MONGO_DATABASE", "positions")
	db, err := store.Connect(mongoURI, database)
	if err != nil {
		return err
	}
	defer db.Close()
	listener, err := net.Listen("tcp", config.String("ADDR", ":8080"))
	if err != nil {
		return err
	}
	log.Printf("receiving on %s", listener.Addr())
	if config.Bool("SAVE_DIRECTLY", false) {
		log.Print("saving directly, without the queue")
		d := newDirect()
		return serveThrough(ctx, listener, d, func(ctx context.Context) { d.keep(ctx, mongoURI, database) }, db)
	}
	return serve(ctx, listener, url, queue.Positions, channels, db)
}

func serve(ctx context.Context, listener net.Listener, url string, q queue.Queue, channels int, db history) error {
	broker := &link{}
	return serveThrough(ctx, listener, broker, func(ctx context.Context) { broker.keep(ctx, url, q, channels) }, db)
}

// serveThrough answers on listener and hands the packets to pub, which keep holds ready.
func serveThrough(ctx context.Context, listener net.Listener, pub publisher, keep func(context.Context), db history) error {
	// keep outlives the signal to stop: requests already here still wait for their answer.
	keepCtx, letGo := context.WithCancel(context.WithoutCancel(ctx))
	defer letGo()
	gone := make(chan struct{})
	go func() {
		keep(keepCtx)
		close(gone)
	}()

	srv := &http.Server{Handler: routes(pub, db), ReadTimeout: readTimeout, IdleTimeout: idleTimeout}

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(listener) }()

	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), confirmTimeout+time.Second)
		defer cancel()
		err := srv.Shutdown(shutdown)
		letGo()
		<-gone
		return err
	case err := <-failed:
		return err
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
			// Drawn, so that 50,000 devices refused together do not come back in the same second.
			w.Header().Set("Retry-After", strconv.Itoa(minRetry+rand.IntN(maxRetry-minRetry+1)))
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
