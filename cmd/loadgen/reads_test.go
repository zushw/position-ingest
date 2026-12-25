package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Half of the reads ask for a last position and half for an hour, of many vehicles and many hours, all inside the
// time that has a past: an hour with nothing in it would answer quickly and prove nothing.
func TestReadsAskForLastPositionsAndForHoursOfThePast(t *testing.T) {
	from := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	r := reads{vehicles: 1000, from: from, to: from.Add(3 * time.Hour)}
	vehicles, hours := map[string]bool{}, map[string]bool{}
	last := 0
	for i := range 2000 {
		path, hour := r.path(i)
		u, err := url.Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		vehicle, route, _ := strings.Cut(strings.TrimPrefix(u.Path, "/v1/vehicles/"), "/")
		vehicles[vehicle] = true
		if !hour {
			last++
			if route != "position" || u.RawQuery != "" || len(vehicle) != 7 {
				t.Fatalf("a last position is asked as %s", path)
			}
			continue
		}
		start, err1 := time.Parse(time.RFC3339, u.Query().Get("from"))
		end, err2 := time.Parse(time.RFC3339, u.Query().Get("to"))
		if route != "positions" || err1 != nil || err2 != nil || end.Sub(start) != time.Hour || start.Before(r.from) || end.After(r.to) {
			t.Fatalf("an hour is asked as %s", path)
		}
		hours[u.Query().Get("from")] = true
	}
	if last != 1000 || len(vehicles) < 500 || len(hours) < 100 {
		t.Errorf("%d last positions, %d vehicles, %d hours", last, len(vehicles), len(hours))
	}
}

func TestAReadCountsThePositionsOfItsAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/positions") {
			_, _ = w.Write([]byte(`{"vehicle_id":"v000001","positions":[{"lat":1},{"lat":2},{"lat":3}]}`))
			return
		}
		http.Error(w, "try again later", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	if status, n := ask(server.Client(), server.URL+"/v1/vehicles/v000001/positions"); status != 200 || n != 3 {
		t.Errorf("%d, %d positions", status, n)
	}
	if status, n := ask(server.Client(), server.URL+"/v1/vehicles/v000001/position"); status != 503 || n != 0 {
		t.Errorf("%d, %d positions", status, n)
	}
}
