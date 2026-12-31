package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/brokertest"
	"github.com/zushw/position-ingest/internal/queue"
)

func newQueue(t *testing.T) (address string, q queue.Queue) {
	t.Helper()
	address = os.Getenv("TEST_AMQP_URL")
	if address == "" {
		t.Skip("TEST_AMQP_URL is not set")
	}
	q = queue.Queue{Name: fmt.Sprintf("test_link_%d", time.Now().UnixNano()), MaxLength: 1000}
	t.Cleanup(func() {
		conn, err := amqp.Dial(address)
		if err != nil {
			return
		}
		defer conn.Close()
		if ch, err := conn.Channel(); err == nil {
			_, _ = ch.QueueDelete(q.Name, false, false, false)
			_, _ = ch.QueueDelete(q.Dead(), false, false, false)
		}
	})
	return address, q
}

func TestWithoutABrokerTheDeviceIsToldToTryLater(t *testing.T) {
	address, q := newQueue(t)
	broker := brokertest.NewProxy(t, address)
	l := &link{}
	send := func() int {
		w := httptest.NewRecorder()
		receive(l)(w, httptest.NewRequest(http.MethodPost, "/v1/positions", strings.NewReader(valid())))
		return w.Code
	}
	// becomes waits for an answer, and fails on any that is neither it nor 503.
	becomes := func(want int, limit time.Duration) {
		t.Helper()
		start := time.Now()
		for got := send(); got != want; got = send() {
			if got != http.StatusServiceUnavailable && got != http.StatusAccepted {
				t.Fatalf("answer %d", got)
			}
			if time.Since(start) > limit {
				t.Fatalf("no %d after %s", want, limit)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	if got := send(); got != http.StatusServiceUnavailable {
		t.Fatalf("answer %d before there is a broker", got)
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		l.keep(ctx, broker.URL, q, 2)
		close(ended)
	}()
	becomes(http.StatusAccepted, 30*time.Second) // creating a queue is slow when the disk is
	broker.Cut()
	becomes(http.StatusServiceUnavailable, time.Second)
	broker.Restore()
	becomes(http.StatusAccepted, 5*time.Second)
	stop()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
}

// The broker hangs without closing anything while there is a lot to send. The write that is stuck holds the lock of its
// channel, and everything that would notice waits for that lock.
func TestAStuckConnectionIsReplacedUnderLoad(t *testing.T) {
	address, q := newQueue(t)
	broker := brokertest.NewProxy(t, address)
	l := &link{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	ended := make(chan struct{})
	go func() {
		l.keep(ctx, broker.URL, q, 2)
		close(ended)
	}()
	body := bytes.Repeat([]byte("x"), 60_000)
	send := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), confirmTimeout)
		defer cancel()
		return l.Publish(ctx, body)
	}
	for start := time.Now(); send() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("never connected")
		}
	}
	broker.Hang()
	hung := time.Now()
	back := make(chan time.Duration, 5000)
	for tick := time.NewTicker(10 * time.Millisecond); ; <-tick.C {
		go func() {
			if send() == nil {
				back <- time.Since(hung)
			}
		}()
		if len(back) > 0 {
			break
		}
		if time.Since(hung) > 20*time.Second {
			t.Fatal("no packet taken 20 s after the connection hung")
		}
	}
	t.Logf("took packets again after %s", <-back)
	stop()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
}

// Whoever closes an idle connection first may do it while a request is on its way, and that request gets no answer. The
// side that sends has to be the first, so ours waits longer than any client is likely to.
func TestAnIdleConnectionIsNotClosedInAHurry(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listener, "amqp://127.0.0.1:1/", queue.Positions, 1, nil) }()
	defer func() { stop(); <-served }()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = io.WriteString(conn, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n")
	if _, err := conn.Read(make([]byte, 4096)); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout + time.Second))
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("idle for less than %s and got %v", readTimeout+time.Second, err)
	}
}

// A device that stops in the middle of its packet would hold its connection, and what it takes of memory, for good.
func TestAPacketThatNeverEndsLosesItsConnection(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listener, "amqp://127.0.0.1:1/", queue.Positions, 1, nil) }()
	defer func() { stop(); <-served }()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = io.WriteString(conn, "POST /v1/positions HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\n{")
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout + 5*time.Second))
	if _, err := io.Copy(io.Discard, conn); err != nil {
		t.Errorf("still open %s after it stopped sending: %v", readTimeout+5*time.Second, err)
	}
}

// The body is still arriving when the process is asked to stop. The device that is sending it gets a real answer.
func TestARequestUnderWayIsAnsweredAfterTheStop(t *testing.T) {
	address, q := newQueue(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listener, address, q, 2, nil) }()
	target := "http://" + listener.Addr().String() + "/v1/positions"
	for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		last := ""
		res, err := http.Post(target, "application/json", strings.NewReader(valid()))
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusAccepted {
				break
			}
			last = res.Status
		}
		if time.Since(start) > 30*time.Second { // creating a queue is slow when the disk is
			t.Fatalf("never took a packet: %s %v", last, err)
		}
	}

	body, send := io.Pipe()
	answer := make(chan int, 1)
	go func() {
		res, err := http.Post(target, "application/json", body)
		if err != nil {
			answer <- 0
			return
		}
		_ = res.Body.Close()
		answer <- res.StatusCode
	}()
	packet := valid()
	_, _ = io.WriteString(send, packet[:20])
	time.Sleep(100 * time.Millisecond) // the request is in the handler
	stop()
	time.Sleep(300 * time.Millisecond)
	_, _ = io.WriteString(send, packet[20:])
	_ = send.Close()
	if got := <-answer; got != http.StatusAccepted {
		t.Errorf("answer %d, want 202", got)
	}
	if err := <-served; err != nil {
		t.Errorf("stopped with %v", err)
	}
}

// A broker with too much to do stops reading for a while, on purpose. Its connection is good: dropping it loses the
// answers that were on the way, and gives the broker more to do.
func TestABusyBrokerIsNotTakenForADeadOne(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not say how much of an interrupted write went, and the services do not run there: see socket.Write")
	}
	address, q := newQueue(t)
	broker := brokertest.NewProxy(t, address)
	l := &link{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go l.keep(ctx, broker.URL, q, 2)
	body := bytes.Repeat([]byte("x"), 60_000)
	send := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), confirmTimeout)
		defer cancel()
		return l.Publish(ctx, body)
	}
	for start := time.Now(); send() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("never connected")
		}
	}
	first := l.current.Load()

	broker.Pause()
	var wg sync.WaitGroup
	for range 400 { // 24 MB, more than the buffers between here and there
		wg.Go(func() { _ = send() })
	}
	time.Sleep(8 * time.Second)
	broker.Resume()
	wg.Wait()
	for start := time.Now(); send() != nil; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("takes nothing after the pause")
		}
	}
	if l.current.Load() != first {
		t.Error("the connection was replaced during the pause")
	}
}

// Each connection takes memory, also when it says nothing. Past the limit the newcomer is told to come back, and those who were there
// first notice nothing.
func TestOneConnectionTooManyIsToldToComeBack(t *testing.T) {
	t.Setenv("MAX_CONNECTIONS", "2")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, listener, "amqp://127.0.0.1:1/", queue.Positions, 1, nil) }()
	defer func() { stop(); <-served }()
	device := func() *http.Client {
		c := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
		t.Cleanup(c.CloseIdleConnections)
		return c
	}
	ask := func(c *http.Client) *http.Response {
		t.Helper()
		res, err := c.Get("http://" + listener.Addr().String() + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		return res
	}
	first, second, third := device(), device(), device()
	for _, c := range []*http.Client{first, second} {
		if got := ask(c).StatusCode; got != http.StatusOK {
			t.Fatalf("%d with a place free", got)
		}
	}
	if res := ask(third); res.StatusCode != http.StatusServiceUnavailable || res.Header.Get("Retry-After") == "" || !res.Close {
		t.Errorf("one too many: %d, Retry-After %q, closed %v", res.StatusCode, res.Header.Get("Retry-After"), res.Close)
	}
	// Full is when somebody needs to look.
	if res, err := http.Get("http://" + listener.Addr().String() + "/metrics"); err != nil || res.StatusCode != http.StatusOK {
		t.Errorf("the metrics cannot be read when it is full: %v (%v)", res, err)
	} else {
		_ = res.Body.Close()
	}
	if got := ask(first).StatusCode; got != http.StatusOK {
		t.Errorf("who was there first got %d", got)
	}
	first.CloseIdleConnections()
	for start := time.Now(); ask(third).StatusCode != http.StatusOK; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			t.Fatal("the place that was left is not given to anybody")
		}
	}
}
