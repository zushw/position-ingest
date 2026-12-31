package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/brokertest"
	"github.com/zushw/position-ingest/internal/position"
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
		db.Close()
	})
	return conn, q, db
}

func TestWhatCannotBeReadIsSetAsideAndTheRestIsSaved(t *testing.T) {
	conn, q, db := services(t)
	p, err := queue.NewPublisher(conn, q, 1)
	if err != nil {
		t.Fatal(err)
	}
	good := message("good")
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
	go func() { done <- work(ctx, context.WithoutCancel(ctx), conn, q, db, cfg, "worker") }()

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

func message(vehicle string) string {
	return fmt.Sprintf(`{"vehicle_id":%q,"received_at":%q,"positions":[{"recorded_at":"2026-12-23T12:00:00Z","lat":1,"lon":2}]}`,
		vehicle, time.Now().Format(time.RFC3339Nano))
}

// saverFunc is a database that does what the test says.
type saverFunc func(ctx context.Context, packets []position.Packet) error

func (f saverFunc) Save(ctx context.Context, packets []position.Packet) error { return f(ctx, packets) }

func (f saverFunc) Ready(context.Context) error { return nil }

// silent is a database that does not even answer.
type silent struct{ asked chan struct{} }

func (s silent) Ready(context.Context) error {
	s.asked <- struct{}{}
	return errors.New("no answer")
}

func (s silent) Save(context.Context, []position.Packet) error {
	panic("nobody should save without asking first")
}

func publish(t *testing.T, conn *amqp.Connection, q queue.Queue, count int) {
	t.Helper()
	p, err := queue.NewPublisher(conn, q, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := range count {
		if err := p.Publish(t.Context(), []byte(message(fmt.Sprintf("v%03d", i)))); err != nil {
			t.Fatal(err)
		}
	}
}

// waiting says how many messages are ready to be delivered.
func waiting(t *testing.T, conn *amqp.Connection, name string) int {
	t.Helper()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	state, err := ch.QueueDeclarePassive(name, true, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return state.Messages
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still not true after 10 s: %s", what)
		}
	}
}

func TestADatabaseThatComesBackGetsEverything(t *testing.T) {
	conn, q, db := services(t)
	publish(t, conn, q, 20)
	var tries atomic.Int32
	flaky := saverFunc(func(ctx context.Context, packets []position.Packet) error {
		if tries.Add(1) <= 4 {
			return errors.New("the database is away")
		}
		return db.Save(ctx, packets)
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- work(ctx, context.WithoutCancel(ctx), conn, q, flaky, settings{workers: 1, batch: 10, prefetch: 20, wait: 10 * time.Millisecond}, "worker")
	}()

	eventually(t, "20 positions saved", func() bool {
		n, err := everything(t.Context(), db)
		return err == nil && n == 20
	})
	stop()
	if err := <-done; err != nil {
		t.Errorf("worker stopped with %v", err)
	}
	if n := waiting(t, conn, q.Dead()); n != 0 {
		t.Errorf("%d good messages were set aside", n)
	}
}

func TestAStopWithTheDatabaseAwayLeavesTheMessagesInTheQueue(t *testing.T) {
	conn, q, _ := services(t)
	publish(t, conn, q, 20)
	tried := make(chan struct{}, 100)
	away := saverFunc(func(context.Context, []position.Packet) error {
		tried <- struct{}{}
		return errors.New("the database is away")
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- work(ctx, context.WithoutCancel(ctx), conn, q, away, settings{workers: 1, batch: 10, prefetch: 20, wait: 10 * time.Millisecond}, "worker")
	}()
	for range 5 { // by the fifth try the pause is long
		<-tried
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("worker stopped with %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("the worker did not stop")
	}
	eventually(t, "20 messages back in the queue", func() bool { return waiting(t, conn, q.Name) == 20 })
}

func TestProcessingGoesOnWhenTheBrokerComesBack(t *testing.T) {
	conn, q, db := services(t)
	broker := brokertest.NewProxy(t, os.Getenv("TEST_AMQP_URL"))
	publish(t, conn, q, 20)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	go func() {
		queue.Keep(ctx, broker.URL, func(ctx context.Context, conn *amqp.Connection) error {
			return process(ctx, conn, q, db, settings{workers: 2, batch: 10, prefetch: 20, wait: 10 * time.Millisecond})
		})
		close(ended)
	}()
	saved := func(want int64) func() bool {
		return func() bool {
			n, err := everything(t.Context(), db)
			return err == nil && n == want
		}
	}
	eventually(t, "the first 20 saved", saved(20))
	broker.Cut()
	publish(t, conn, q, 40) // 20 of them again
	broker.Restore()
	eventually(t, "the other 20 saved", saved(40))
	stop()
	<-ended
	eventually(t, "nothing left in the queue", func() bool { return waiting(t, conn, q.Name) == 0 })
}

// While the database has not answered, the message is still the queue's: if the processor dies now, it is delivered
// again.
func TestAMessageIsAcknowledgedOnlyAfterItIsSaved(t *testing.T) {
	conn, q, db := services(t)
	broker := brokertest.NewProxy(t, os.Getenv("TEST_AMQP_URL"))
	publish(t, conn, q, 20)
	doomed, err := amqp.Dial(broker.URL)
	if err != nil {
		t.Fatal(err)
	}
	saving, release := make(chan struct{}, 10), make(chan struct{})
	slow := saverFunc(func(context.Context, []position.Packet) error {
		saving <- struct{}{}
		<-release
		return errors.New("died before it was saved")
	})
	cfg := settings{workers: 1, batch: 20, prefetch: 20, wait: time.Second}
	ended := make(chan struct{})
	go func() {
		_ = process(t.Context(), doomed, q, slow, cfg)
		close(ended)
	}()
	<-saving
	time.Sleep(200 * time.Millisecond) // an early acknowledgement would have arrived by now
	broker.Cut()
	close(release)
	<-ended

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { _ = process(ctx, conn, q, db, cfg) }()
	eventually(t, "20 positions saved by the next one", func() bool {
		n, err := everything(t.Context(), db)
		return err == nil && n == 20
	})
}

// Saved, and killed before it could say so: the batch is delivered and saved again, and changes nothing.
func TestABatchSavedTwiceIsThereOnce(t *testing.T) {
	conn, q, db := services(t)
	broker := brokertest.NewProxy(t, os.Getenv("TEST_AMQP_URL"))
	publish(t, conn, q, 20)
	doomed, err := amqp.Dial(broker.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := settings{workers: 1, batch: 20, prefetch: 20, wait: time.Second}
	err = process(t.Context(), doomed, q, saverFunc(func(ctx context.Context, packets []position.Packet) error {
		defer broker.Cut()
		return db.Save(ctx, packets)
	}), cfg)
	if err == nil {
		t.Fatal("the connection was cut and nobody noticed")
	}

	var again atomic.Int32
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		_ = process(ctx, conn, q, saverFunc(func(ctx context.Context, packets []position.Packet) error {
			err := db.Save(ctx, packets)
			again.Add(int32(len(packets)))
			return err
		}), cfg)
	}()
	eventually(t, "the 20 saved again", func() bool { return again.Load() == 20 })
	if n, err := everything(t.Context(), db); err != nil || n != 20 {
		t.Errorf("%d positions (%v), want 20", n, err)
	}
}

// The broker counts a failed delivery for every message in hand when a connection is lost, and gives up on a message after
// 20. With the database away the fault is not of the messages, so there must be none in hand.
func TestLostConnectionsWithTheDatabaseAwaySetNothingAside(t *testing.T) {
	for name, away := range map[string]func(tried chan struct{}) database{
		"it does not answer": func(tried chan struct{}) database { return silent{tried} },
		"it answers and does not save": func(tried chan struct{}) database {
			return saverFunc(func(context.Context, []position.Packet) error {
				tried <- struct{}{}
				return errors.New("no space left")
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			conn, q, _ := services(t)
			publish(t, conn, q, 20)
			for session := range 25 {
				broker := brokertest.NewProxy(t, os.Getenv("TEST_AMQP_URL"))
				own, err := amqp.Dial(broker.URL)
				if err != nil {
					t.Fatal(err)
				}
				tried := make(chan struct{}, 1000)
				ended := make(chan struct{})
				go func() {
					_ = process(t.Context(), own, q, away(tried), settings{workers: 1, batch: 10, prefetch: 20, wait: 10 * time.Millisecond})
					close(ended)
				}()
				for range 2 { // by the second try, what it had is back in the queue
					select {
					case <-tried:
					case <-time.After(10 * time.Second):
						t.Fatalf("session %d did not try: %d set aside, %d in the queue", session+1, waiting(t, conn, q.Dead()), waiting(t, conn, q.Name))
					}
				}
				eventually(t, "nothing in hand", func() bool { return waiting(t, conn, q.Name) == 20 })
				broker.Cut() // no goodbye
				select {
				case <-ended:
				case <-time.After(10 * time.Second):
					t.Fatalf("session %d did not end", session+1)
				}
			}
			if n := waiting(t, conn, q.Dead()); n != 0 {
				t.Errorf("%d good messages were set aside", n)
			}
		})
	}
}

// A stop is not a failed delivery either, however often it happens.
func TestManyStopsSetNothingAside(t *testing.T) {
	conn, q, _ := services(t)
	publish(t, conn, q, 20)
	for stops := range 25 {
		ctx, stop := context.WithCancel(t.Context())
		saving := make(chan struct{}, 100)
		ended := make(chan error, 1)
		go func() {
			ended <- process(ctx, conn, q, saverFunc(func(context.Context, []position.Packet) error {
				saving <- struct{}{}
				<-ctx.Done()
				return errors.New("stopped in the middle")
			}), settings{workers: 1, batch: 10, prefetch: 20, wait: 10 * time.Millisecond})
		}()
		select {
		case <-saving:
		case <-time.After(10 * time.Second):
			t.Fatalf("stop %d: no message, %d set aside", stops+1, waiting(t, conn, q.Dead()))
		}
		stop()
		select {
		case err := <-ended:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("stop %d did not end", stops+1)
		}
	}
	eventually(t, "20 messages in the queue", func() bool { return waiting(t, conn, q.Name) == 20 })
	if n := waiting(t, conn, q.Dead()); n != 0 {
		t.Errorf("%d good messages were set aside", n)
	}
}

func TestAStopDoesNotWaitForAFrozenBroker(t *testing.T) {
	conn, q, db := services(t)
	publish(t, conn, q, 20)
	broker := brokertest.NewProxy(t, os.Getenv("TEST_AMQP_URL"))
	own, err := amqp.Dial(broker.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	go func() {
		_ = process(ctx, own, q, db, settings{workers: 2, batch: 10, prefetch: 20, wait: 10 * time.Millisecond})
		close(ended)
	}()
	eventually(t, "20 positions saved", func() bool {
		n, err := everything(t.Context(), db)
		return err == nil && n == 20
	})
	broker.Freeze()
	stop()
	select {
	case <-ended:
	case <-time.After(stopGrace + 2*time.Second):
		t.Fatalf("still there %s after the stop", stopGrace+2*time.Second)
	}
}

// Every batch in hand shares the same few seconds: ten of them cannot take ten times as long.
func TestAStopWithManySlowBatchesInHandEndsOnTime(t *testing.T) {
	conn, q, _ := services(t)
	publish(t, conn, q, 100)
	saving := make(chan struct{}, 100)
	slow := saverFunc(func(ctx context.Context, _ []position.Packet) error {
		saving <- struct{}{}
		select {
		case <-time.After(2 * time.Second):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	go func() {
		_ = process(ctx, conn, q, slow, settings{workers: 1, batch: 10, prefetch: 100, wait: 10 * time.Millisecond})
		close(ended)
	}()
	<-saving
	stop()
	select {
	case <-ended:
	case <-time.After(stopGrace + 2*time.Second):
		t.Fatalf("still there %s after the stop, %d batches later", stopGrace+2*time.Second, len(saving))
	}
}

// What is in hand is held in memory, and is delivered again when the processor dies.
func TestAWorkerHoldsNoMoreThanThePrefetch(t *testing.T) {
	conn, q, _ := services(t)
	publish(t, conn, q, 50)
	saving := make(chan struct{}, 100)
	slow := saverFunc(func(ctx context.Context, _ []position.Packet) error {
		saving <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	ctx, stop := context.WithCancel(t.Context())
	over, giveUp := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- work(ctx, over, conn, q, slow, settings{workers: 1, batch: 10, prefetch: 20, wait: 10 * time.Millisecond}, "worker")
	}()
	defer func() { stop(); giveUp(); <-done }()
	<-saving
	eventually(t, "20 of the 50 in hand", func() bool { return waiting(t, conn, q.Name) <= 30 })
	time.Sleep(200 * time.Millisecond) // more would have come by now
	if n := waiting(t, conn, q.Name); n != 30 {
		t.Errorf("%d left in the queue, want 30", n)
	}
}

// The time from the receiver to the disk, which the README gives, is this count.
func TestTheDelayOfEachPacketIsCounted(t *testing.T) {
	read := func() (packets uint64, seconds float64) {
		var m dto.Metric
		if err := delay.Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetHistogram().GetSampleCount(), m.GetHistogram().GetSampleSum()
	}
	packets, seconds := read()
	at := time.Now().Add(-10 * time.Second)
	nothing := saverFunc(func(context.Context, []position.Packet) error { return nil })
	if err := save(t.Context(), nothing, []position.Packet{{ReceivedAt: at}, {ReceivedAt: at}}); err != nil {
		t.Fatal(err)
	}
	nowPackets, nowSeconds := read()
	if nowPackets-packets != 2 || nowSeconds-seconds < 20 || nowSeconds-seconds > 30 {
		t.Errorf("%d packets and %.1f s counted, want 2 and some 20", nowPackets-packets, nowSeconds-seconds)
	}
}

// everything counts the positions of a database that is the test's own.
func everything(ctx context.Context, db *store.Store) (int64, error) {
	return db.Count(ctx, time.Unix(0, 0), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
}
