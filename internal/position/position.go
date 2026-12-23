// Package position holds what a device sends and the rules a packet must follow to be accepted.
package position

import (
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

// Position is one reading. RecordedAt comes from the device: with the vehicle it identifies the
// reading, so the same one sent twice is recognised.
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

// Accept validates the packet and stamps it with the time of arrival. A packet is accepted whole or
// not at all, so a device never has to work out which part to send again.
func (p *Packet) Accept(now time.Time) error {
	if p.VehicleID == "" || len(p.VehicleID) > maxVehicleID {
		return fmt.Errorf("vehicle_id must have 1 to %d bytes", maxVehicleID)
	}
	if len(p.Positions) == 0 || len(p.Positions) > MaxPerPacket {
		return fmt.Errorf("positions must have 1 to %d items", MaxPerPacket)
	}
	for i := range p.Positions {
		if err := p.Positions[i].accept(now); err != nil {
			return fmt.Errorf("positions[%d]: %w", i, err)
		}
	}
	p.ReceivedAt = now
	return nil
}

func (p *Position) accept(now time.Time) error {
	switch {
	case p.RecordedAt.IsZero():
		return errors.New("recorded_at is required")
	case p.RecordedAt.After(now.Add(MaxClockSkew)):
		return fmt.Errorf("recorded_at is more than %s in the future", MaxClockSkew)
	case p.Lat < -90 || p.Lat > 90:
		return errors.New("lat must be between -90 and 90")
	case p.Lon < -180 || p.Lon > 180:
		return errors.New("lon must be between -180 and 180")
	}
	// MongoDB keeps milliseconds. Cutting here keeps one identity from the door to the database.
	p.RecordedAt = p.RecordedAt.UTC().Truncate(time.Millisecond)
	return nil
}
