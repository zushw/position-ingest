package main

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func read(t *testing.T, h prometheus.Histogram) map[string]*dto.MetricFamily {
	t.Helper()
	m := &dto.Metric{}
	if err := h.Write(m); err != nil {
		t.Fatal(err)
	}
	return map[string]*dto.MetricFamily{"h": {Metric: []*dto.Metric{m}}}
}

func TestQuantileCountsOnlyThisRunAndRoundsUp(t *testing.T) {
	h := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "h", Buckets: []float64{1, 2, 4, 8}})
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
		if got := rawQuantile(before, after, "h", q); got != want {
			t.Errorf("quantile %v = %v, want %v", q, got, want)
		}
	}
}
