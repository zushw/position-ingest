package main

import (
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// read takes the metric through the text a real scrape goes through.
func read(t *testing.T, h prometheus.Histogram) families {
	t.Helper()
	registry := prometheus.NewRegistry()
	registry.MustRegister(h)
	w := httptest.NewRecorder()
	promhttp.HandlerFor(registry, promhttp.HandlerOpts{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	got, err := parse(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestQuantileCountsOnlyThisRunAndRoundsUp(t *testing.T) {
	h := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "h", Help: "h", Buckets: []float64{1, 2, 4, 8}})
	for range 1000 {
		h.Observe(7) // an earlier, slower run
	}
	before := read(t, h)
	for range 99 {
		h.Observe(0.5)
	}
	h.Observe(3)
	after := read(t, h)

	for q, want := range map[float64]float64{.5: 1, .99: 1, 1: 4} {
		if got, ok := quantile(before, after, "h", q); got != want || !ok {
			t.Errorf("quantile %v = %v, %v, want %v", q, got, ok, want)
		}
	}
}

func TestQuantileSaysWhenItDoesNotKnow(t *testing.T) {
	h := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "h", Help: "h", Buckets: []float64{1, 2}})
	before := read(t, h)
	if got, ok := quantile(before, read(t, h), "h", .99); ok {
		t.Errorf("nothing was measured and the answer is %v", got)
	}
	h.Observe(300)
	if got, ok := quantile(before, read(t, h), "h", .99); ok {
		t.Errorf("above the last bucket and the answer is %v", got)
	}
}

func stored(keys ...key) iter.Seq2[key, error] {
	return func(yield func(key, error) bool) {
		for _, k := range keys {
			if !yield(k, nil) {
				return
			}
		}
	}
}

// One confirmed position was lost, and one that was refused was saved: the totals agree and the loss is real.
func TestMissingComparesPositionsAndNotTotals(t *testing.T) {
	confirmed := []key{{2, 10}, {1, 20}, {1, 10}}
	got, err := missing(confirmed, stored(key{1, 10}, key{1, 15}, key{2, 10}))
	if err != nil || got != 1 {
		t.Errorf("missing = %d (%v), want 1", got, err)
	}
	if got, err := missing(confirmed, stored(key{1, 10}, key{1, 20}, key{2, 10}, key{9, 1})); err != nil || got != 0 {
		t.Errorf("missing = %d (%v), want 0", got, err)
	}
}

func TestRefusalsStayOutOfThePercentiles(t *testing.T) {
	var results []result
	for range 60 {
		results = append(results, result{took: time.Millisecond, status: 503})
	}
	for range 40 {
		results = append(results, result{took: time.Second, status: 202})
	}
	took := acceptedTimes(results)
	if len(took) != 40 || took[0] != time.Second {
		t.Errorf("%d times, the first %s, want the 40 accepted", len(took), took[0])
	}
}

func TestRefusesToRepeatItsOwnPositions(t *testing.T) {
	for _, tt := range []struct {
		plan plan
		ok   bool
	}{
		{plan{packetRate: 10000, per: 1, vehicles: 50000}, true},
		{plan{packetRate: 8000, per: 5, vehicles: 50000}, true},
		{plan{packetRate: 10000, per: 1, vehicles: 1}, false},
		{plan{packetRate: 8000, per: 5, vehicles: 8000}, false},
		{plan{packetRate: 10000, per: 1, vehicles: 2_000_000}, false},
	} {
		if err := tt.plan.check(); (err == nil) != tt.ok {
			t.Errorf("%+v: %v", tt.plan, err)
		}
	}
}

// Every position a run sends has an identity of its own.
func TestPositionsOfARunDoNotRepeat(t *testing.T) {
	p := plan{packetRate: 100, per: 5, vehicles: 500, start: time.Unix(1_800_000_000, 123)}
	seen := map[key]bool{}
	for i := range 2000 {
		for _, k := range p.keys(i) {
			if seen[k] {
				t.Fatalf("packet %d repeats %+v", i, k)
			}
			seen[k] = true
		}
	}
}
