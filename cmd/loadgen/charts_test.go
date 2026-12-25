package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Each point is ten seconds of the run: what was accepted in them, the delay to the disk of what was saved in them,
// and the longest the queue was. What could not be seen is said to be unknown, and not zero.
func TestEveryTenSecondsOfTheRunIsAPoint(t *testing.T) {
	start := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	p := plan{start: start, packetRate: 100, per: 5}
	var results []result
	for i := range 3500 { // 35 s
		status := 202
		if i >= 1000 && i < 1500 { // refused from 10 s to 15 s
			status = 503
		}
		results = append(results, result{packet: i, took: time.Millisecond, status: status})
	}
	samples := []sample{{start.Add(time.Second), 4}, {start.Add(9 * time.Second), 7}, {start.Add(11 * time.Second), 2}, {start.Add(33 * time.Second), 9}}

	h := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "processor_delay_seconds", Help: "h", Buckets: []float64{1, 2, 4}})
	instance := prometheus.NewGauge(prometheus.GaugeOpts{Name: "processor_instance", Help: "h"})
	observed := func(seconds ...float64) families {
		for _, s := range seconds {
			h.Observe(s)
		}
		got := read(t, h)
		got["processor_instance"] = read(t, instance)["processor_instance"]
		return got
	}
	zero := observed()
	first := observed(0.5)
	second := observed(3)
	// Before the start, at 10 s, at 20 s, and none at 30 s.
	got := points(p, 35*time.Second, results, samples, []families{zero, first, second, nil})

	want := []moment{
		{after: 10 * time.Second, accepted: 500, delay: 1, waiting: 7},
		{after: 20 * time.Second, accepted: 250, delay: 4, waiting: 2},
		{after: 30 * time.Second, accepted: 500, delay: unknown, waiting: unknown},
	}
	if !slices.Equal(got, want) {
		t.Errorf("points\n%+v\nwant\n%+v", got, want)
	}
}

// The delay of a processor that started again is not the difference of two readings of it.
func TestAPointAfterARestartHasNoDelay(t *testing.T) {
	h := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "processor_delay_seconds", Help: "h", Buckets: []float64{1}})
	instance := prometheus.NewGauge(prometheus.GaugeOpts{Name: "processor_instance", Help: "h"})
	observed := func(process float64) families {
		instance.Set(process)
		h.Observe(0.5)
		got := read(t, h)
		got["processor_instance"] = read(t, instance)["processor_instance"]
		return got
	}
	p := plan{start: time.Unix(1_800_000_000, 0), packetRate: 1, per: 1}
	got := points(p, 10*time.Second, nil, nil, []families{observed(1), observed(2)})
	if len(got) != 1 || got[0].delay != unknown {
		t.Errorf("%+v", got)
	}
}

func TestTheReportHasThreeChartsAndTheirNumbers(t *testing.T) {
	report := markdown("loadgen -rate 10000", []moment{
		{after: 10 * time.Second, accepted: 9999.6, delay: 0.25, waiting: 12},
		{after: 20 * time.Second, accepted: 10000, delay: unknown, waiting: unknown},
	})
	for _, want := range []string{
		"loadgen -rate 10000",
		"```mermaid\n" + lineColor + "\nxychart-beta\n", // without the colour the line is almost white on white
		`x-axis "seconds since the start" 10 --> 20`,
		"line [10000, 10000]",
		"line [0.25, 0]",
		"line [12, 0]",
		`y-axis "positions a second" 0 --> 11000`,
		"Not measured, and drawn as 0: at 20 s.",
		"| 20 | 10000 | — | — |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q in\n%s", want, report)
		}
	}
	if n := strings.Count(report, "```mermaid"); n != 3 {
		t.Errorf("%d charts", n)
	}
}
