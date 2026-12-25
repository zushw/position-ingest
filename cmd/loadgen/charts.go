package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	pointEvery = 10 * time.Second
	unknown    = -1 // what could not be seen, which is not the same as zero
)

// moment is one point of the charts: the ten seconds that end after after the start.
type moment struct {
	after    time.Duration
	accepted float64 // positions a second
	delay    float64 // seconds from arrival to disk that 99% of the packets saved then stayed under
	waiting  int     // most messages seen in the queue
}

// scrapeEvery reads the processor at the start and at the end of each point, until ctx ends, and once more then, for a
// point that the load ended just before. A reading that could not be taken is nil.
func scrapeEvery(ctx context.Context, url string, start time.Time) []families {
	var readings []families
	for at := start; ; at = at.Add(pointEvery) {
		select {
		case <-ctx.Done():
			last, _ := tryScrape(url)
			return append(readings, last)
		case <-time.After(time.Until(at)):
		}
		reading, _ := tryScrape(url)
		readings = append(readings, reading)
	}
}

// points cuts the time of the load in pieces of ten seconds. What is left over at the end is not a point: it would
// look like a fall.
func points(p plan, duration time.Duration, results []result, samples []sample, readings []families) []moment {
	moments := make([]moment, int(duration/pointEvery))
	for i := range moments {
		moments[i] = moment{after: time.Duration(i+1) * pointEvery, delay: unknown, waiting: unknown}
		if i+1 < len(readings) && readings[i] != nil && readings[i+1] != nil && !restarted(readings[i], readings[i+1]) {
			if delay, ok := quantile(readings[i], readings[i+1], "processor_delay_seconds", .99); ok {
				moments[i].delay = delay
			}
		}
	}
	at := func(since time.Duration) *moment {
		if i := int(since / pointEvery); since >= 0 && i < len(moments) {
			return &moments[i]
		}
		return nil
	}
	for _, r := range results {
		if m := at(p.due(r.packet).Add(r.took).Sub(p.start)); m != nil && r.status == 202 {
			m.accepted += float64(p.per) / pointEvery.Seconds()
		}
	}
	for _, s := range samples {
		if m := at(s.at.Sub(p.start)); m != nil {
			m.waiting = max(m.waiting, s.waiting)
		}
	}
	return moments
}

// lineColor is seen on the light and on the dark page of GitHub. The line is drawn almost white otherwise.
const lineColor = `%%{init: {"themeVariables": {"xyChart": {"plotColorPalette": "#2f81f7"}}}}%%`

// markdown is the report of a run, with charts that GitHub draws from the text.
func markdown(command string, moments []moment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# A run of the load generator\n\nOne point every %d seconds. To run it again (in Git Bash, set MSYS_NO_PATHCONV=1 first):\n\n```\n%s\n```\n",
		int(pointEvery.Seconds()), command)
	seconds := func(m moment) int { return int(m.after.Seconds()) }
	chart := func(title, unit string, of func(moment) float64) {
		var values, missing []string
		top := 0.0
		for _, m := range moments {
			v := of(m)
			if v == unknown {
				missing = append(missing, fmt.Sprintf("at %d s", seconds(m)))
				v = 0
			}
			values = append(values, fmt.Sprintf("%g", math.Round(v*1000)/1000))
			top = max(top, v)
		}
		fmt.Fprintf(&b, "\n## %s\n\n```mermaid\n%s\nxychart-beta\n    title \"%s\"\n    x-axis \"seconds since the start\" %d --> %d\n"+
			"    y-axis \"%s\" 0 --> %g\n    line [%s]\n```\n",
			title, lineColor, title, seconds(moments[0]), seconds(moments[len(moments)-1]), unit, max(1, math.Ceil(top*1.1)), strings.Join(values, ", "))
		if len(missing) > 0 {
			fmt.Fprintf(&b, "\nNot measured, and drawn as 0: %s.\n", strings.Join(missing, ", "))
		}
	}
	chart("Positions accepted a second", "positions a second", func(m moment) float64 { return math.Round(m.accepted) })
	chart("Delay from arrival to disk, 99% under", "seconds", func(m moment) float64 { return m.delay })
	chart("Messages waiting in the queue, at most", "messages", func(m moment) float64 { return float64(m.waiting) })

	b.WriteString("\n## The numbers\n\n| Seconds | Accepted a second | To disk, 99% under (s) | Waiting |\n|---|---|---|---|\n")
	cell := func(v float64) string {
		if v == unknown {
			return "—"
		}
		return fmt.Sprintf("%g", math.Round(v*1000)/1000)
	}
	for _, m := range moments {
		fmt.Fprintf(&b, "| %d | %g | %s | %s |\n", seconds(m), math.Round(m.accepted), cell(m.delay), cell(float64(m.waiting)))
	}
	return b.String()
}
