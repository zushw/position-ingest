// Command connections plays vehicles that have a connection each, as real ones do, where cmd/loadgen shares 2,048 among all. It says how
// many are open, what was accepted and how long the answers took. It does not look in the database.
//
// It runs beside the receiver, in the same network, and spreads over ten addresses of the machine itself: Linux gets slow to find a
// free port when half of them are in use towards one address, and Docker follows 65,536 connections between containers at most.
//
//	docker run --rm --network container:position-ingest-receiver-1 --entrypoint connections position-ingest -vehicles 50000
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type fleet struct {
	port                                   int
	every                                  time.Duration
	fresh                                  bool
	counted                                time.Time // answers to what was due before this are not timed: the connections are still being made
	open, accepted, refused, broken, noWay atomic.Int64
	mu                                     sync.Mutex
	took                                   []time.Duration
}

func main() {
	f := &fleet{}
	vehicles := flag.Int("vehicles", 50000, "vehicles, with a connection each")
	flag.IntVar(&f.port, "port", 8080, "of the receiver")
	flag.DurationVar(&f.every, "every", 5*time.Second, "between two packets of a vehicle")
	flag.BoolVar(&f.fresh, "fresh", false, "a new connection for each packet")
	ramp := flag.Duration("ramp", 25*time.Second, "until every vehicle has connected")
	duration := flag.Duration("duration", 25*time.Second, "how long to go on after that")
	flag.Parse()
	if *vehicles < 1 || f.every < time.Second || *ramp < time.Second {
		log.Fatal("at least one vehicle, and every and ramp of at least 1 s")
	}
	start := time.Now()
	f.counted = start.Add(*ramp + f.every)
	for i := range *vehicles {
		go f.vehicle(i, start.Add(time.Duration(float64(*ramp)*float64(i)/float64(*vehicles))))
	}
	for before := int64(0); time.Since(start) < *ramp+*duration; {
		time.Sleep(5 * time.Second)
		now := f.accepted.Load()
		fmt.Printf("%4.0f s  open %d, accepted %d a second, refused %d, broken %d, could not connect %d\n",
			time.Since(start).Seconds(), f.open.Load(), (now-before)/5, f.refused.Load(), f.broken.Load(), f.noWay.Load())
		before = now
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.took); n > 0 {
		slices.Sort(f.took)
		fmt.Printf("answer  p50 %s  p99 %s  max %s (accepted only)\n", f.took[n/2].Round(time.Millisecond), f.took[n*99/100].Round(time.Millisecond), f.took[n-1].Round(time.Millisecond))
	}
}

// vehicle connects at due, and sends until the program ends.
func (f *fleet) vehicle(i int, due time.Time) {
	for {
		time.Sleep(time.Until(due))
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.%d:%d", 1+i%10, f.port), 10*time.Second)
		if err != nil {
			f.noWay.Add(1)
			due = time.Now().Add(time.Second)
			continue
		}
		f.open.Add(1)
		answers := bufio.NewReaderSize(conn, 256)
		for again := true; again; {
			time.Sleep(time.Until(due))
			status, err := send(conn, answers, fmt.Sprintf("c%06d", i))
			switch {
			case err != nil:
				f.broken.Add(1)
			case status == http.StatusAccepted:
				f.accepted.Add(1)
				f.note(due)
			default:
				f.refused.Add(1)
			}
			due = due.Add(f.every - 100*time.Millisecond + rand.N(200*time.Millisecond))
			if status == http.StatusServiceUnavailable {
				due = time.Now().Add(5*time.Second + rand.N(25*time.Second)) // as Retry-After asks
			}
			again = status == http.StatusAccepted && !f.fresh
		}
		f.open.Add(-1)
		_ = conn.Close()
	}
}

func (f *fleet) note(due time.Time) {
	if due.Before(f.counted) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.took = append(f.took, time.Since(due))
}

// send writes one packet by hand: the client of the library would take more memory for each connection than the receiver.
func send(conn net.Conn, answers *bufio.Reader, name string) (status int, err error) {
	body := fmt.Sprintf(`{"vehicle_id":%q,"positions":[{"recorded_at":%q,"lat":-23.5,"lon":-46.6}]}`, name, time.Now().Format(time.RFC3339Nano))
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		return 0, err
	}
	if _, err := io.Copy(conn, strings.NewReader(fmt.Sprintf("POST /v1/positions HTTP/1.1\r\nHost: receiver\r\nContent-Length: %d\r\n\r\n%s", len(body), body))); err != nil {
		return 0, err
	}
	res, err := http.ReadResponse(answers, nil)
	if err != nil {
		return 0, err
	}
	_, err = io.Copy(io.Discard, res.Body)
	return res.StatusCode, err
}
