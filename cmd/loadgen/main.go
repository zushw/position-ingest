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
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/zushw/position-ingest/internal/position"
	"github.com/zushw/position-ingest/internal/store"
)

var firstError sync.Once

type result struct {
	took   time.Duration
	status int // 0 when there was no answer
}

func main() {
	target := flag.String("target", "http://localhost:8090", "receiver")
	metrics := flag.String("metrics", "http://localhost:8091/metrics", "processor metrics")
	mongoURI := flag.String("mongo", "mongodb://localhost:27017", "database, to check what was saved")
	rate := flag.Int("rate", 10000, "positions per second")
	per := flag.Int("per-packet", 1, "positions per packet")
	vehicles := flag.Int("vehicles", 50000, "vehicles taking turns")
	duration := flag.Duration("duration", 30*time.Second, "how long to send")
	conns := flag.Int("conns", 2048, "connections; too few and the test measures them, not the system")
	calibrate := flag.Bool("calibrate", false, "only call the health route, to find the limit of the generator itself")
	flag.Parse()
	if *per < 1 || *per > position.MaxPerPacket || *rate < *per {
		log.Fatal("per-packet must be between 1 and 100, and not above rate")
	}

	packetRate := float64(*rate) / float64(*per)
	total := int(packetRate * duration.Seconds())
	run := fmt.Sprintf("r%d-", time.Now().Unix())
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: *conns, MaxConnsPerHost: *conns}}

	var before map[string]*dto.MetricFamily
	if !*calibrate {
		before = scrape(*metrics)
	}
	start := time.Now()
	due := func(i int) time.Time { return start.Add(time.Duration(float64(i) / packetRate * float64(time.Second))) }

	jobs := make(chan int, total) // room for everything: the schedule never waits for the system
	perWorker := make([][]result, *conns)
	var wg sync.WaitGroup
	for w := range *conns {
		wg.Go(func() {
			for i := range jobs {
				status := 0
				if *calibrate {
					status = call(client, http.MethodGet, *target+"/healthz", nil)
				} else {
					status = call(client, http.MethodPost, *target+"/v1/positions", body(run, i, *vehicles, *per, due(i)))
				}
				perWorker[w] = append(perWorker[w], result{time.Since(due(i)), status})
			}
		})
	}
	for i := 0; i < total; {
		for i < total && !due(i).After(time.Now()) {
			jobs <- i
			i++
		}
		time.Sleep(time.Millisecond)
	}
	close(jobs)
	wg.Wait()
	sending := time.Since(start)

	var took []time.Duration
	statuses := map[int]int{}
	for _, r := range slices.Concat(perWorker...) {
		statuses[r.status]++
		took = append(took, r.took)
	}
	slices.Sort(took)
	at := func(q float64) time.Duration {
		return took[int(math.Ceil(q*float64(len(took))))-1].Round(100 * time.Microsecond)
	}
	fmt.Printf("asked     %d positions/s, %.0f packets/s, %d per packet, for %s\n", *rate, packetRate, *per, *duration)
	fmt.Printf("sent      %d packets in %s: %.0f packets/s\n", total, sending.Round(time.Millisecond), float64(total)/sending.Seconds())
	fmt.Printf("answers   %v\n", statuses)
	fmt.Printf("answer    p50 %s  p95 %s  p99 %s  max %s\n", at(.5), at(.95), at(.99), took[len(took)-1].Round(100*time.Microsecond))
	if *calibrate {
		return
	}

	confirmed := statuses[http.StatusAccepted] * *per
	wait := waitUntilSaved(*metrics, before, float64(confirmed))
	after := scrape(*metrics)
	fmt.Printf("backlog   %s to finish after the last packet\n", wait.Round(100*time.Millisecond))
	fmt.Printf("to disk   p50 %s  p95 %s  p99 %s (receiver to database)\n",
		quantile(before, after, "processor_delay_seconds", .5), quantile(before, after, "processor_delay_seconds", .95), quantile(before, after, "processor_delay_seconds", .99))
	fmt.Printf("batches   p50 %.0f packets, saved in p50 %s  p99 %s\n", rawQuantile(before, after, "processor_batch_packets", .5),
		quantile(before, after, "processor_save_seconds", .5), quantile(before, after, "processor_save_seconds", .99))

	ctx := context.Background()
	db, err := store.Open(ctx, *mongoURI, "positions", false)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close(ctx)
	stored, err := db.CountPrefix(ctx, run)
	if err != nil {
		log.Fatal(err)
	}
	// A packet without an answer may still have been saved, so there can be more than was confirmed,
	// never less.
	fmt.Printf("check     confirmed %d positions, found %d in the database, missing %d\n", confirmed, stored, max(0, int64(confirmed)-stored))
}

// body builds the packet that vehicle i%vehicles has due: its last positions, one second apart.
func body(run string, i, vehicles, per int, due time.Time) []byte {
	p := position.Packet{VehicleID: fmt.Sprintf("%s%06d", run, i%vehicles)}
	for k := range per {
		p.Positions = append(p.Positions, position.Position{
			RecordedAt: due.Add(-time.Duration(per-1-k) * time.Second),
			Lat:        -23.5 + float64(i%1000)/10000, Lon: -46.6 + float64(k)/10000,
		})
	}
	b, err := json.Marshal(p)
	if err != nil {
		log.Fatal(err)
	}
	return b
}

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

func waitUntilSaved(url string, before map[string]*dto.MetricFamily, want float64) time.Duration {
	const name = "processor_positions_saved_total"
	start := time.Now()
	for time.Since(start) < 2*time.Minute {
		if counter(scrape(url), name)-counter(before, name) >= want {
			return time.Since(start)
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Print("gave up waiting for the processor")
	return time.Since(start)
}

func scrape(url string) map[string]*dto.MetricFamily {
	res, err := http.Get(url)
	if err != nil {
		log.Fatal(err)
	}
	defer res.Body.Close()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(res.Body)
	if err != nil {
		log.Fatal(err)
	}
	return families
}

func counter(f map[string]*dto.MetricFamily, name string) float64 {
	return f[name].GetMetric()[0].GetCounter().GetValue()
}

func quantile(before, after map[string]*dto.MetricFamily, name string, q float64) time.Duration {
	return time.Duration(rawQuantile(before, after, name, q) * float64(time.Second)).Round(100 * time.Microsecond)
}

// rawQuantile gives the upper edge of the bucket the quantile falls in, counting only what happened
// between the two readings. The answer is never better than the truth.
func rawQuantile(before, after map[string]*dto.MetricFamily, name string, q float64) float64 {
	a, b := after[name].GetMetric()[0].GetHistogram(), before[name].GetMetric()[0].GetHistogram()
	need := q * float64(a.GetSampleCount()-b.GetSampleCount())
	for i, bucket := range a.GetBucket() {
		if float64(bucket.GetCumulativeCount()-b.GetBucket()[i].GetCumulativeCount()) >= need {
			return bucket.GetUpperBound()
		}
	}
	return math.Inf(1)
}
