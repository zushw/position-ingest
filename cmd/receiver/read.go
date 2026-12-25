package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/zushw/position-ingest/internal/position"
)

const (
	maxPositions = 10_000 // in one answer: almost 14 hours at one every 5 s
	// databaseTimeout is what a read may take of the database, so that one that is away or frozen is told in under 2 s.
	databaseTimeout = 1800 * time.Millisecond
	// lookFor is how long a read goes on through a long period before it answers with what it has.
	lookFor = time.Second
	// readsAtOnce bounds the memory the reads take from the process that receives: each answer under way is held in it.
	readsAtOnce = 32
	// answerTimeout is what a read may take in all, the taking of the answer included.
	answerTimeout = 5 * time.Second
)

// history is what the reads need of the database.
type history interface {
	Last(ctx context.Context, vehicle string) (position.Position, bool, error)
	Between(ctx context.Context, vehicle string, from, to time.Time, limit int, lookFor time.Duration) ([]position.Position, time.Time, error)
}

func routes(pub publisher, db history) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/positions", receive(pub))
	underWay := make(chan struct{}, readsAtOnce)
	mux.HandleFunc("GET /v1/vehicles/{id}/position", bounded(underWay, lastPosition(db)))
	mux.HandleFunc("GET /v1/vehicles/{id}/positions", bounded(underWay, period(db)))
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.Handle("GET /metrics", promhttp.Handler())
	return mux
}

// bounded refuses at once a read there is no place for, and gives up on one whose answer is not taken in time, which
// frees its place. Only reads pass here: the deadline is of one answer, and the server takes it off after it.
func bounded(underWay chan struct{}, read http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case underWay <- struct{}{}:
			defer func() { <-underWay }()
		default:
			http.Error(w, "try again later", http.StatusServiceUnavailable)
			return
		}
		// It fails only on a writer without a connection, as the ones of tests.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(answerTimeout))
		read(w, r)
	}
}

func lastPosition(db history) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
		defer cancel()
		vehicle := r.PathValue("id")
		p, ok, err := db.Last(ctx, vehicle)
		switch {
		case err != nil:
			unavailable(w, err)
		case !ok:
			http.Error(w, "no position of this vehicle", http.StatusNotFound)
		default:
			write(w, struct {
				VehicleID  string    `json:"vehicle_id"`
				RecordedAt time.Time `json:"recorded_at"`
				Lat        float64   `json:"lat"`
				Lon        float64   `json:"lon"`
			}{vehicle, p.RecordedAt, p.Lat, p.Lon})
		}
	}
}

func period(db history) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		from, errFrom := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
		to, errTo := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
		if errFrom != nil || errTo != nil || !from.Before(to) {
			http.Error(w, "from and to are RFC 3339 times, and from is before to", http.StatusBadRequest)
			return
		}
		// No position is accepted that is dated further ahead than this, so there is nothing to look through there.
		if latest := time.Now().Add(position.MaxClockSkew); to.After(latest) {
			to = latest
		}
		ctx, cancel := context.WithTimeout(r.Context(), databaseTimeout)
		defer cancel()
		vehicle := r.PathValue("id")
		found, next, err := db.Between(ctx, vehicle, from, to, maxPositions, lookFor)
		if err != nil {
			unavailable(w, err)
			return
		}
		if found == nil {
			found = []position.Position{} // an empty list, and not null
		}
		write(w, struct {
			VehicleID string              `json:"vehicle_id"`
			Positions []position.Position `json:"positions"`
			NextFrom  time.Time           `json:"next_from,omitzero"` // ask again from here for the rest
		}{vehicle, found, next})
	}
}

// unavailable keeps what went wrong for the log: the caller only needs to know to come back.
func unavailable(w http.ResponseWriter, err error) {
	log.Printf("read: %.300s", err)
	http.Error(w, "try again later", http.StatusServiceUnavailable)
}

func write(w http.ResponseWriter, answer any) {
	w.Header().Set("Content-Type", "application/json")
	// It fails when the caller has gone or does not take the answer in time. JSON can write every time given here: each is
	// of a stored position, or after one.
	_ = json.NewEncoder(w).Encode(answer)
}
