package position

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func packet(change func(*Packet)) *Packet {
	p := &Packet{VehicleID: "v1", Positions: []Position{{RecordedAt: now, Lat: -23.5, Lon: -46.6}}}
	change(p)
	return p
}

// receive puts the packet through what a request goes through.
func receive(t *testing.T, sent *Packet) error {
	t.Helper()
	body, err := json.Marshal(sent)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Decode(body)
	if err != nil {
		return err
	}
	return p.Accept(now)
}

func TestAccept(t *testing.T) {
	tests := []struct {
		name    string
		change  func(*Packet)
		wantErr string
	}{
		{"valid", func(*Packet) {}, ""},
		{"late position is still history", func(p *Packet) { p.Positions[0].RecordedAt = now.Add(-24 * time.Hour) }, ""},
		{"clock ahead, at the limit", func(p *Packet) { p.Positions[0].RecordedAt = now.Add(MaxClockSkew) }, ""},
		{"clock ahead, past the limit", func(p *Packet) { p.Positions[0].RecordedAt = now.Add(MaxClockSkew + 1) }, "in the future"},
		{"no vehicle", func(p *Packet) { p.VehicleID = "" }, "vehicle_id"},
		{"vehicle too long", func(p *Packet) { p.VehicleID = strings.Repeat("v", 65) }, "vehicle_id"},
		{"no positions", func(p *Packet) { p.Positions = nil }, "positions must"},
		{"too many positions", func(p *Packet) { p.Positions = make([]Position, MaxPerPacket+1) }, "positions must"},
		{"clock never set", func(p *Packet) { p.Positions[0].RecordedAt = time.Unix(0, 0) }, "before 2020"},
		{"the first moment taken", func(p *Packet) { p.Positions[0].RecordedAt = Oldest }, ""},
		{"no time", func(p *Packet) { p.Positions[0].RecordedAt = time.Time{} }, "recorded_at"},
		{"bad latitude", func(p *Packet) { p.Positions[0].Lat = 90.1 }, "lat"},
		{"bad longitude", func(p *Packet) { p.Positions[0].Lon = -180.1 }, "lon"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := receive(t, packet(tt.change))
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("got %v, want an error about %q", err, tt.wantErr)
			}
		})
	}
}

func TestAcceptKeepsWhatMongoCanKeep(t *testing.T) {
	p := packet(func(p *Packet) { p.Positions[0].RecordedAt = now.Add(1_234_567 * time.Nanosecond) })
	if err := p.Accept(now); err != nil {
		t.Fatal(err)
	}
	if want := now.Add(time.Millisecond); !p.Positions[0].RecordedAt.Equal(want) {
		t.Errorf("recorded_at = %s, want %s", p.Positions[0].RecordedAt, want)
	}
	if !p.ReceivedAt.Equal(now) {
		t.Errorf("received_at = %s, want %s", p.ReceivedAt, now)
	}
}

// What the receiver accepts has to be readable at the other end of the queue, or a confirmed position is set aside. The cut to
// the millisecond happens between the two.
func TestWhatIsAcceptedCanBeReadAgain(t *testing.T) {
	for _, at := range []string{"0001-01-01T00:00:00.0005Z", "0000-12-31T23:59:59.9999Z", "2020-01-01T00:00:00.0005Z", "2026-12-23T12:01:59.9999999Z"} {
		p, err := Decode([]byte(`{"vehicle_id":"v1","positions":[{"recorded_at":"` + at + `","lat":1,"lon":2}]}`))
		if err != nil || p.Accept(now) != nil {
			continue
		}
		body, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Decode(body); err != nil {
			t.Errorf("%s was accepted, and then: %v", at, err)
		}
	}
}
