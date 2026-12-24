package main

import (
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

type families = map[string]*dto.MetricFamily

func reportAnswers(results []result, sending time.Duration) {
	statuses := map[int]int{}
	for _, r := range results {
		statuses[r.status]++
	}
	took := acceptedTimes(results)
	fmt.Printf("answers   %v\n", statuses)
	fmt.Printf("accepted  %d of %d packets in %s: %.0f packets/s\n", len(took), len(results), sending.Round(time.Millisecond), float64(len(took))/sending.Seconds())
	if len(took) == 0 {
		return
	}
	fmt.Printf("answer    %s (accepted only)\n", percentiles(took))
}

// percentiles of times in order, of which there is at least one.
func percentiles(took []time.Duration) string {
	at := func(q float64) time.Duration {
		return took[int(math.Ceil(q*float64(len(took))))-1].Round(100 * time.Microsecond)
	}
	return fmt.Sprintf("p50 %s  p95 %s  p99 %s  max %s", at(.5), at(.95), at(.99), at(1))
}

// acceptedTimes leaves the refusals out: they are quick, and would make a system that refuses look fast.
func acceptedTimes(results []result) []time.Duration {
	var took []time.Duration
	for _, r := range results {
		if r.status == http.StatusOK || r.status == http.StatusAccepted {
			took = append(took, r.took)
		}
	}
	slices.Sort(took)
	return took
}

func reportProcessor(before, after families) {
	if restarted(before, after) {
		fmt.Println("to disk   not measured: the processor started again during the run")
		return
	}
	at := func(name string, q float64) string {
		v, ok := quantile(before, after, name, q)
		if !ok {
			return "unknown"
		}
		return time.Duration(v * float64(time.Second)).Round(100 * time.Microsecond).String()
	}
	fmt.Printf("to disk   p50 %s  p95 %s  p99 %s (receiver to database)\n",
		at("processor_delay_seconds", .5), at("processor_delay_seconds", .95), at("processor_delay_seconds", .99))
	if packets, ok := quantile(before, after, "processor_batch_packets", .5); ok {
		fmt.Printf("batches   p50 %.0f packets, saved in p50 %s  p99 %s\n", packets, at("processor_save_seconds", .5), at("processor_save_seconds", .99))
	}
}

// restarted compares the number each processor draws when it starts. The start time does not serve: it is worked out
// from the clock on the wall, which was seen jumping by seconds on the Linux that Docker runs on.
func restarted(before, after families) bool {
	const instance = "processor_instance"
	return before[instance].GetMetric()[0].GetGauge().GetValue() != after[instance].GetMetric()[0].GetGauge().GetValue()
}

// clockJump is how far the clock moved by itself during the run, or zero when it is too little to matter.
func clockJump(elapsed, byClock time.Duration) time.Duration {
	jump := byClock - elapsed
	if jump.Abs() < 50*time.Millisecond {
		return 0
	}
	return jump
}

// quantile gives the upper edge of the bucket the quantile falls in, counting only what happened between the two
// readings: never better than the truth. It is false when nothing was measured or the last bucket was too small.
func quantile(before, after families, name string, q float64) (float64, bool) {
	a, b := after[name].GetMetric()[0].GetHistogram(), before[name].GetMetric()[0].GetHistogram()
	count := a.GetSampleCount() - b.GetSampleCount()
	if count == 0 {
		return 0, false
	}
	for i, bucket := range a.GetBucket() {
		if float64(bucket.GetCumulativeCount()-b.GetBucket()[i].GetCumulativeCount()) >= q*float64(count) {
			return bucket.GetUpperBound(), !math.IsInf(bucket.GetUpperBound(), 1)
		}
	}
	return 0, false
}

func scrape(url string) families {
	got, err := tryScrape(url)
	if err != nil {
		log.Fatal(err)
	}
	return got
}

// tryScrape is for the readings taken during a run, which go on without one that failed.
func tryScrape(url string) (families, error) {
	res, err := (&http.Client{Timeout: 5 * time.Second}).Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return parse(res.Body)
}

func parse(text io.Reader) (families, error) {
	parser := expfmt.NewTextParser(model.UTF8Validation)
	return parser.TextToMetricFamilies(text)
}
