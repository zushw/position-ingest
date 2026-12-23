package queue

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/brokertest"
)

func brokerURL(t *testing.T) string {
	t.Helper()
	address := os.Getenv("TEST_AMQP_URL")
	if address == "" {
		t.Skip("TEST_AMQP_URL is not set")
	}
	return address
}

func dial(t *testing.T, address string) *amqp.Connection {
	t.Helper()
	conn, err := amqp.Dial(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// newQueue names a queue of this test and gives a channel to look into it. Both queues are deleted at the end.
func newQueue(t *testing.T) (Queue, *amqp.Channel) {
	t.Helper()
	ch, err := dial(t, brokerURL(t)).Channel()
	if err != nil {
		t.Fatal(err)
	}
	q := Queue{Name: fmt.Sprintf("test.%d", time.Now().UnixNano()), MaxLength: 1000}
	t.Cleanup(func() {
		_, _ = ch.QueueDelete(q.Name, false, false, false)
		_, _ = ch.QueueDelete(q.Dead(), false, false, false)
	})
	return q, ch
}

func publisher(t *testing.T, address string, q Queue) *Publisher {
	t.Helper()
	p, err := NewPublisher(dial(t, address), q, 2)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublishedMeansTheQueueHoldsIt(t *testing.T) {
	q, ch := newQueue(t)
	p := publisher(t, brokerURL(t), q)
	if err := p.Publish(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ch.Get(q.Name, true)
	if err != nil || !ok || string(got.Body) != "hello" {
		t.Errorf("got %q (%v, %v)", got.Body, ok, err)
	}
}

// The broker confirms even what it has nowhere to put.
func TestPublishFailsWhenTheQueueIsGone(t *testing.T) {
	q, ch := newQueue(t)
	p := publisher(t, brokerURL(t), q)
	if _, err := ch.QueueDelete(q.Name, false, false, false); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if err := p.Publish(t.Context(), []byte("lost")); err == nil {
				t.Error("published to a queue that does not exist")
			}
		})
	}
	wg.Wait()
}

// A broker out of memory or disk stops reading. The caller still gets its answer on time.
func TestPublishReturnsOnTimeWhenTheBrokerStopsReading(t *testing.T) {
	q, _ := newQueue(t)
	proxy := brokertest.NewProxy(t, brokerURL(t))
	defer proxy.Cut() // closing a connection that is stuck gets stuck too
	p := publisher(t, proxy.URL, q)
	proxy.Freeze()

	const limit = 500 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	body := bytes.Repeat([]byte("x"), 60_000)
	answers := make(chan error, 500)
	for range cap(answers) { // 30 MB, more than the buffers between here and there
		go func() { answers <- p.Publish(ctx, body) }()
	}
	late := time.After(limit + 3*time.Second)
	for i := range cap(answers) {
		select {
		case err := <-answers:
			if err == nil {
				t.Error("published through a connection nobody reads")
			}
		case <-late:
			t.Fatalf("%d of %d calls had no answer in time", cap(answers)-i, cap(answers))
		}
	}
}
