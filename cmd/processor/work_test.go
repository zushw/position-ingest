package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/store"
)

// services connects to the real broker and database, with a queue and a database of this test only.
func services(t *testing.T) (*amqp.Connection, queue.Queue, *store.Store) {
	t.Helper()
	amqpURL, mongoURI := os.Getenv("TEST_AMQP_URL"), os.Getenv("TEST_MONGO_URI")
	if amqpURL == "" || mongoURI == "" {
		t.Skip("TEST_AMQP_URL and TEST_MONGO_URI are not both set")
	}
	name := fmt.Sprintf("test_%d", time.Now().UnixNano())
	db, err := store.Open(context.Background(), mongoURI, name, true)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		t.Fatal(err)
	}
	q := queue.Queue{Name: name, MaxLength: 1000}
	t.Cleanup(func() {
		if ch, err := conn.Channel(); err == nil {
			_, _ = ch.QueueDelete(q.Name, false, false, false)
			_, _ = ch.QueueDelete(q.Dead(), false, false, false)
		}
		_ = conn.Close()
		_ = db.Drop(context.Background())
		_ = db.Close(context.Background())
	})
	return conn, q, db
}

func TestWhatCannotBeReadIsSetAsideAndTheRestIsSaved(t *testing.T) {
	conn, q, db := services(t)
	p, err := queue.NewPublisher(conn, q, 1)
	if err != nil {
		t.Fatal(err)
	}
	good := fmt.Sprintf(`{"vehicle_id":"good","received_at":%q,"positions":[{"recorded_at":"2026-12-23T12:00:00Z","lat":1,"lon":2}]}`,
		time.Now().Format(time.RFC3339Nano))
	bad := []string{"not json", "{}", "null", `{"vehicle":"abc","pos":[1]}`}
	for _, body := range append(bad, good) {
		if err := p.Publish(t.Context(), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	cfg := settings{workers: 1, batch: 10, prefetch: 10, wait: 10 * time.Millisecond}
	go func() { done <- work(ctx, conn, q, db, cfg, "worker") }()

	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		dead, err := ch.QueueDeclarePassive(q.Dead(), true, false, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, saved, err := db.Last(ctx, "good")
		if err != nil {
			t.Fatal(err)
		}
		if saved && dead.Messages == len(bad) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d messages set aside, want %d; good one saved: %v", dead.Messages, len(bad), saved)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	if err := <-done; err != nil {
		t.Errorf("worker stopped with %v", err)
	}
}
