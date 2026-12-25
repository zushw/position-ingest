package main

import (
	"fmt"
	"testing"
	"time"
)

// Every vehicle gets the same number of positions, one at each step, all before the end; the vehicles do not come
// in the order of their names, and no two positions have the same coordinates, which would compress to nothing.
func TestThePastHasEveryVehicleAtEveryStep(t *testing.T) {
	const vehicles, each, every = 200, 7, 5 * time.Second
	end := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	p := newPast(vehicles, each, every, end)
	times := map[string][]time.Time{}
	places := map[[2]float64]bool{}
	inOrder := 0
	for r := range each {
		packets := p.round(r)
		if len(packets) != vehicles {
			t.Fatalf("round %d has %d packets", r, len(packets))
		}
		for i, packet := range packets {
			pos := packet.Positions[0]
			times[packet.VehicleID] = append(times[packet.VehicleID], pos.RecordedAt)
			places[[2]float64{pos.Lat, pos.Lon}] = true
			if i > 0 && packet.VehicleID > packets[i-1].VehicleID {
				inOrder++
			}
		}
	}
	if len(times) != vehicles {
		t.Fatalf("%d vehicles, want %d", len(times), vehicles)
	}
	moments := map[time.Time]bool{}
	for v := range vehicles {
		got := times[fmt.Sprintf("v%06d", v)] // the names the load generator uses
		if len(got) != each {
			t.Fatalf("vehicle %d has %d positions", v, len(got))
		}
		moments[got[0]] = true
		for i, at := range got {
			if at.Before(end.Add(-each*every)) || !at.Before(end) || at != at.Truncate(time.Millisecond) {
				t.Fatalf("vehicle %d at %s, outside the past or finer than the database keeps", v, at)
			}
			if i > 0 && at.Sub(got[i-1]) != every {
				t.Fatalf("vehicle %d has %s between two positions", v, at.Sub(got[i-1]))
			}
		}
	}
	if len(moments) < vehicles/2 {
		t.Errorf("%d moments for %d vehicles: they send almost all together", len(moments), vehicles)
	}
	if len(places) != vehicles*each {
		t.Errorf("%d places for %d positions", len(places), vehicles*each)
	}
	if most := each * (vehicles - 1) * 3 / 4; inOrder > most {
		t.Errorf("%d pairs in the order of the names, of %d", inOrder, each*(vehicles-1))
	}
}
