// Command loadgen plays the part of the vehicles. It sends at a fixed rate whether or not the system
// keeps up, and counts each delay from the moment the packet was due, not from the moment it got a free
// connection: otherwise a slow system would slow the test down and look better than it is.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/queue"
	"github.com/zushw/position-ingest/internal/store"
)

type result struct {
	packet int
	took   time.Duration
	status int // 0 when there was no answer
}

func main() {
	if !measure() {
		os.Exit(1)
	}
}

// measure is false when something that was confirmed is missing, when a good message was set aside, or when it could not
// find out.
func measure() bool {
	target := flag.String("target", "http://localhost:8090", "receiver")
	metrics := flag.String("metrics", "http://localhost:8091/metrics", "processor metrics")
	mongoURI := flag.String("mongo", "mongodb://localhost:27017/?directConnection=true", "database, to check what was saved")
	amqpURL := flag.String("amqp", "amqp://app:app@localhost:5672/", "broker, to see how long the queue gets")
	rate := flag.Int("rate", 10000, "positions per second")
	per := flag.Int("per-packet", 1, "positions per packet")
	vehicles := flag.Int("vehicles", 50000, "vehicles taking turns")
	duration := flag.Duration("duration", 30*time.Second, "how long to send")
	conns := flag.Int("conns", 2048, "connections; too few and the test measures them, not the system")
	calibrate := flag.Bool("calibrate", false, "only call the health route, to find the limit of the generator itself")
	flag.Parse()

	p := plan{run: fmt.Sprintf("r%d-", time.Now().Unix()), packetRate: float64(*rate) / float64(*per), per: *per, vehicles: *vehicles}
	if err := p.check(); err != nil {
		log.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: *conns, MaxConnsPerHost: *conns}}
	send := func(i int) int { return call(client, http.MethodPost, *target+"/v1/positions", p.body(i)) }
	if *calibrate {
		send = func(int) int { return call(client, http.MethodGet, *target+"/healthz", nil) }
	}

	var before families
	var aside int
	if !*calibrate {
		before = scrape(*metrics)
		var err error
		if aside, err = setAside(*amqpURL, queue.Positions); err != nil {
			log.Fatal(err)
		}
	}
	watching, stopWatching := context.WithCancel(context.Background())
	watched, jumped := make(chan []sample, 1), make(chan time.Duration, 1)
	if *calibrate {
		watched <- nil
	} else {
		go func() { watched <- watch(watching, *amqpURL, queue.Positions) }()
	}
	go func() { jumped <- worstJump(watching, clocks(time.Now())) }()
	machine := make(chan [2]worst, 1)
	go func() {
		sync, clean := syncTemp()
		defer clean()
		pause, disk := watchMachine(watching, sync)
		machine <- [2]worst{pause, disk}
	}()
	p.start = time.Now()
	results := run(p, int(p.packetRate*duration.Seconds()), *conns, send)
	sending := time.Since(p.start)
	stopWatching()
	samples := <-watched
	fmt.Printf("asked     %d positions/s, %.0f packets/s, %d per packet, for %s\n", *rate, p.packetRate, *per, *duration)
	reportAnswers(results, sending)
	m := <-machine
	fmt.Printf("machine   stood still for at most %s; slowest sync of the disk %s\n", m[0], m[1])
	if *calibrate {
		return true
	}
	reportFailures(p, results, samples)

	ctx := context.Background()
	db, err := store.Open(ctx, *mongoURI, "positions", false)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	var confirmed []key
	for _, r := range results {
		if r.status == http.StatusAccepted {
			confirmed = append(confirmed, p.keys(r.packet)...)
		}
	}
	waited, err := waitUntilSaved(ctx, db, p.run, len(confirmed))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("backlog   %s to finish after the last packet\n", waited.Round(100*time.Millisecond))
	if jump := <-jumped; jump != 0 {
		fmt.Printf("clock     jumped by up to %s during the run: do not trust \"to disk\"\n", jump.Round(time.Millisecond))
	}
	reportProcessor(before, scrape(*metrics))

	lost, err := missing(confirmed, p.stored(ctx, db))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("check     confirmed %d positions, of which missing in the database: %d\n", len(confirmed), lost)
	asideNow, err := setAside(*amqpURL, queue.Positions)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("set aside %d messages\n", asideNow-aside)
	return lost == 0 && asideNow == aside
}

// run sends packet i when it is due, for every i below total.
func run(p plan, total, conns int, send func(i int) int) []result {
	jobs := make(chan int, total) // room for everything: the schedule never waits for the system
	perWorker := make([][]result, conns)
	var wg sync.WaitGroup
	for w := range conns {
		wg.Go(func() {
			for i := range jobs {
				status := send(i)
				perWorker[w] = append(perWorker[w], result{i, time.Since(p.due(i)), status})
			}
		})
	}
	for i := 0; i < total; {
		for i < total && !p.due(i).After(time.Now()) {
			jobs <- i
			i++
		}
		time.Sleep(time.Millisecond)
	}
	close(jobs)
	wg.Wait()
	return slices.Concat(perWorker...)
}

// plan says which packet is due when, and what is in it.
type plan struct {
	run        string // the prefix of every vehicle of this run
	start      time.Time
	packetRate float64
	per        int
	vehicles   int
}

// step is the time between two positions of the same packet.
const step = time.Second

func (p plan) check() error {
	if p.per < 1 || p.per > position.MaxPerPacket || p.packetRate < 1 {
		return fmt.Errorf("per-packet must be between 1 and %d, and not above rate", position.MaxPerPacket)
	}
	if p.vehicles < 1 || p.vehicles > 1_000_000 { // the number has six digits, so that text and number sort alike
		return fmt.Errorf("vehicles must be between 1 and 1000000")
	}
	// The next packet of a vehicle starts after its last one ended, or the same position would be sent twice.
	turn := time.Duration(float64(p.vehicles) / p.packetRate * float64(time.Second))
	if turn <= time.Duration(p.per-1)*step+time.Millisecond {
		return fmt.Errorf("%d vehicles are too few: each would send again after %s, over its own last positions", p.vehicles, turn)
	}
	return nil
}

func (p plan) due(i int) time.Time {
	return p.start.Add(time.Duration(float64(i) / p.packetRate * float64(time.Second)))
}

// recordedAt is the time of the k-th position of packet i: they end when the packet is due.
func (p plan) recordedAt(i, k int) time.Time {
	return p.due(i).Add(-time.Duration(p.per-1-k) * step)
}

func (p plan) body(i int) []byte {
	packet := position.Packet{VehicleID: fmt.Sprintf("%s%06d", p.run, i%p.vehicles)}
	for k := range p.per {
		packet.Positions = append(packet.Positions, position.Position{
			RecordedAt: p.recordedAt(i, k),
			Lat:        -23.5 + float64(i%1000)/10000, Lon: -46.6 + float64(k)/10000,
		})
	}
	b, err := json.Marshal(packet)
	if err != nil {
		log.Fatal(err)
	}
	return b
}

var firstError sync.Once

func call(client *http.Client, method, url string, body []byte) int {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		firstError.Do(func() { log.Printf("first request without an answer: %v", err) })
		return 0
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body) // so the connection can be used again
	return res.StatusCode
}
