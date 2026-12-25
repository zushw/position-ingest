package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

// readConns is how many reads may be under way, apart from the connections that send.
const readConns = 256

// reads is what somebody looking at the fleet asks while it sends: where a vehicle is, and where it was.
type reads struct {
	vehicles int
	from, to time.Time // the hours asked for are inside this
}

// path is the i-th read: in turns a last position and one hour, each of a vehicle of chance.
func (r reads) path(i int) (path string, hour bool) {
	vehicle := "/v1/vehicles/" + vehicleName(rand.IntN(r.vehicles))
	if i%2 == 0 {
		return vehicle + "/position", false
	}
	start := r.from
	if spare := r.to.Sub(r.from) - time.Hour; spare > 0 {
		start = start.Add(rand.N(spare))
	}
	at := func(t time.Time) string { return url.QueryEscape(t.UTC().Format(time.RFC3339Nano)) }
	return vehicle + "/positions?from=" + at(start) + "&to=" + at(start.Add(time.Hour)), true
}

// ask reads one answer, and says how many positions a period came with.
func ask(client *http.Client, url string) (status, positions int) {
	res, err := client.Get(url)
	if err != nil {
		return 0, 0
	}
	defer res.Body.Close()
	var body struct {
		Positions []struct{} `json:"positions"`
	}
	if res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			return 0, 0
		}
	}
	_, _ = io.Copy(io.Discard, res.Body) // so the connection can be used again
	return res.StatusCode, len(body.Positions)
}

// readWhileSending asks at a fixed rate, from the same moment as the load, and returns what to print. As with the
// packets, a delay counts from the moment the read was due.
func readWhileSending(r reads, target string, rate float64, start time.Time, duration time.Duration) string {
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: readConns, MaxConnsPerHost: readConns}}
	defer client.CloseIdleConnections()
	var positions atomic.Int64
	results := run(plan{packetRate: rate, start: start}, int(rate*duration.Seconds()), readConns, func(i int) int {
		path, _ := r.path(i)
		status, n := ask(client, target+path)
		positions.Add(int64(n))
		return status
	})
	var last, hours []result
	for _, res := range results {
		if res.packet%2 == 0 {
			last = append(last, res)
		} else {
			hours = append(hours, res)
		}
	}
	said := describeReads("last position", last) + describeReads("one hour", hours)
	if read := len(acceptedTimes(hours)); read > 0 {
		said += fmt.Sprintf("          %d positions in an hour, on average\n", positions.Load()/int64(read))
	}
	return said
}

func describeReads(what string, results []result) string {
	statuses := map[int]int{}
	for _, r := range results {
		statuses[r.status]++
	}
	said := fmt.Sprintf("reads     %s: %d asked, answers %v\n", what, len(results), statuses)
	if took := acceptedTimes(results); len(took) > 0 {
		said += fmt.Sprintf("          %s (answered only)\n", percentiles(took))
	}
	return said
}
