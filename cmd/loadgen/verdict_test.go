package main

import (
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A run proves something only when it confirmed positions, all of them are stored, nothing else was writing in its time
// and no good message was set aside.
func TestWhatARunHasToShowToPass(t *testing.T) {
	for _, tt := range []struct {
		confirmed, lost, others, aside int
		ok                             bool
	}{
		{100, 0, 0, 0, true},
		{0, 0, 0, 0, false},
		{100, 1, 0, 0, false},
		{100, 0, 1, 0, false},
		{100, 0, 0, 1, false},
	} {
		if ok := passed(tt.confirmed, tt.lost, tt.others, tt.aside); ok != tt.ok {
			t.Errorf("%+v: passed = %v", tt, ok)
		}
	}
}

// At a low rate the last packet is answered before the last ten seconds end: the reading of that point is taken when the
// load ends.
func TestTheProcessorIsReadOnceMoreWhenTheLoadEnds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("# TYPE processor_instance gauge\nprocessor_instance 1\n"))
	}))
	defer server.Close()
	ctx, end := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer end()
	if got := scrapeEvery(ctx, server.URL, time.Now()); len(got) != 2 || got[1] == nil {
		t.Errorf("%d readings, want the one of the start and the one of the end", len(got))
	}
}

// The report is read on the computer, where the addresses the container is given mean nothing.
func TestTheCommandOfTheReportCanBePasted(t *testing.T) {
	flags := flag.NewFlagSet("loadgen", flag.ContinueOnError)
	for _, name := range []string{"target", "metrics", "mongo", "amqp", "report", "duration", "vehicles"} {
		flags.String(name, "", "")
	}
	flags.Int("rate", 10000, "")
	err := flags.Parse([]string{"-target", "http://receiver:8080", "-metrics", "http://processor:8080/metrics",
		"-mongo", "mongodb://mongo:27017", "-amqp", "amqp://app:app@rabbitmq:5672/", "-rate", "500", "-duration", "10m", "-report", "/report/a.md"})
	if err != nil {
		t.Fatal(err)
	}
	const want = "docker compose run --rm -v ./results:/report loadgen -duration 10m -rate 500 -report /report/a.md"
	if got := command(flags); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
