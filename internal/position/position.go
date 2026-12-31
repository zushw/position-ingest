// Package position holds what a device sends and the rules a packet must follow to be accepted.
package position

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	// MaxPerPacket bounds the work one request can cause.
	MaxPerPacket = 100
	// MaxClockSkew is how far ahead of us a device's clock may be. Without a limit, one position dated
	// next year would stay the vehicle's "last position" for a year.
	MaxClockSkew = 2 * time.Minute

	maxVehicleID = 64
)

// Oldest is the first moment a position may have. A tracker that lost its clock says 1970, 1980 or, when the count of weeks of
// the GPS starts again, some 20 years ago. None of them is when it was there.
var Oldest = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// Position is one reading. RecordedAt comes from the device: with the vehicle, to the millisecond, it
// identifies the reading, so the same one sent twice is recognised.
type Position struct {
	RecordedAt time.Time `json:"recorded_at"`
	Lat        float64   `json:"lat"`
	Lon        float64   `json:"lon"`
}

// Packet is what a device sends in one request, and also one message in the queue.
type Packet struct {
	VehicleID string     `json:"vehicle_id"`
	Positions []Position `json:"positions"`
	// ReceivedAt is set by the receiver, never by the device.
	ReceivedAt time.Time `json:"received_at,omitzero"`
}

// UnmarshalJSON exists to tell a coordinate that is missing from one that is zero: 0,0 is a real place, in the
// Gulf of Guinea, and a device that misspells a field would be sent there.
func (p *Position) UnmarshalJSON(data []byte) error {
	var in struct {
		RecordedAt time.Time `json:"recorded_at"`
		Lat        *float64  `json:"lat"`
		Lon        *float64  `json:"lon"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.Lat == nil || in.Lon == nil {
		return errors.New("lat and lon are required")
	}
	*p = Position{RecordedAt: in.RecordedAt, Lat: *in.Lat, Lon: *in.Lon}
	return nil
}

// Decode reads exactly one packet and checks everything that does not depend on the time. Both ends of the queue
// use it, so neither trusts the other.
func Decode(body []byte) (Packet, error) {
	var p Packet
	if err := json.Unmarshal(body, &p); err != nil {
		return Packet{}, err
	}
	if p.VehicleID == "" || len(p.VehicleID) > maxVehicleID {
		return Packet{}, fmt.Errorf("vehicle_id must have 1 to %d bytes", maxVehicleID)
	}
	if len(p.Positions) == 0 || len(p.Positions) > MaxPerPacket {
		return Packet{}, fmt.Errorf("positions must have 1 to %d items", MaxPerPacket)
	}
	for i, pos := range p.Positions {
		if err := pos.check(); err != nil {
			return Packet{}, fmt.Errorf("positions[%d]: %w", i, err)
		}
	}
	return p, nil
}

func (p Position) check() error {
	switch {
	case p.RecordedAt.IsZero():
		return errors.New("recorded_at is required")
	case p.RecordedAt.Before(Oldest):
		return errors.New("recorded_at is before 2020: the clock of the device was not set")
	case p.Lat < -90 || p.Lat > 90:
		return errors.New("lat must be between -90 and 90")
	case p.Lon < -180 || p.Lon > 180:
		return errors.New("lon must be between -180 and 180")
	}
	return nil
}

// Accept refuses a packet from a clock that is ahead, and stamps the others with the time of arrival. A packet is
// accepted whole or not at all, so a device never has to work out which part to send again.
func (p *Packet) Accept(now time.Time) error {
	for i, pos := range p.Positions {
		if pos.RecordedAt.After(now.Add(MaxClockSkew)) {
			return fmt.Errorf("positions[%d]: recorded_at is more than %s in the future", i, MaxClockSkew)
		}
	}
	for i := range p.Positions {
		// MongoDB keeps milliseconds. Cutting here keeps one identity from the door to the database.
		p.Positions[i].RecordedAt = p.Positions[i].RecordedAt.UTC().Truncate(time.Millisecond)
	}
	p.ReceivedAt = now
	return nil
}
