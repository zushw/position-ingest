package queue

import (
	"errors"
	"net"
	"os"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// dialTimeout bounds how long a stop can wait for a broker that does not answer.
	dialTimeout = 5 * time.Second
	// heartbeat is the longest silence each side allows itself. The broker speaks at least twice in that time.
	heartbeat = 10 * time.Second
	// writeStep is how often a write that does not advance looks for signs of life.
	writeStep = time.Second
)

// socket tells a broker that is busy from one that is gone.
//
// A busy broker stops reading from those who publish, on purpose and for as long as it needs, and goes on sending its
// heartbeat. A write waits for it. When the broker has said nothing for a whole heartbeat it is gone, and the write ends
// and takes the connection with it. The library would wait forever: a stuck write holds the lock that closing needs.
type socket struct {
	net.Conn
	started  time.Time
	heard    atomic.Int64 // when something last arrived, counted from started
	deadline atomic.Int64 // set by whoever closes in a hurry, counted from started; zero is none
}

func dialBroker(network, address string) (net.Conn, error) {
	conn, err := amqp.DefaultDial(dialTimeout)(network, address)
	if err != nil {
		return nil, err
	}
	return &socket{Conn: conn, started: time.Now()}, nil
}

func (s *socket) Read(b []byte) (int, error) {
	n, err := s.Conn.Read(b)
	if n > 0 {
		s.heard.Store(int64(time.Since(s.started)))
	}
	if err != nil {
		_ = s.Close() // frees a write that is stuck, which nothing else would
	}
	return n, err
}

// Write goes on from where a write that ran out of time stopped, so it needs a system that says how much went. Linux,
// where the services run, does. Windows says none when all of it did, and the broker would get it twice.
func (s *socket) Write(b []byte) (int, error) {
	for written := 0; ; {
		if err := s.SetWriteDeadline(time.Now().Add(writeStep)); err != nil {
			return written, err
		}
		n, err := s.Conn.Write(b[written:])
		written += n
		if err == nil {
			return written, nil
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) || s.givenUp() {
			_ = s.Close() // or each of those waiting behind would wait as long again
			return written, err
		}
	}
}

func (s *socket) givenUp() bool {
	now := time.Since(s.started)
	if limit := time.Duration(s.deadline.Load()); limit != 0 && now >= limit {
		return true
	}
	return now-time.Duration(s.heard.Load()) > heartbeat
}

// SetDeadline is how the library asks to be done by a certain time.
func (s *socket) SetDeadline(t time.Time) error {
	limit := int64(0)
	if !t.IsZero() {
		limit = max(1, int64(t.Sub(s.started)))
	}
	s.deadline.Store(limit)
	return s.Conn.SetDeadline(t)
}
