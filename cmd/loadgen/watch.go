package main

import (
	"context"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/queue"
)

// clock is how times are printed: the script that takes a part away prints the same way, from the same machine.
const clock = "15:04:05.0"

// sample is how many messages were waiting for a processor at one moment.
type sample struct {
	at      time.Time
	waiting int
}

// watch looks at the queue twice a second until ctx ends. While the broker is away there are no samples.
func watch(ctx context.Context, url string, q queue.Queue) []sample {
	var samples []sample
	queue.Keep(ctx, url, func(ctx context.Context, conn *amqp.Connection) error {
		ch, err := conn.Channel()
		if err != nil {
			return err
		}
		for tick := time.NewTicker(500 * time.Millisecond); ; {
			state, err := ch.QueueDeclarePassive(q.Name, true, false, false, false, nil)
			if err != nil {
				return err
			}
			samples = append(samples, sample{time.Now(), state.Messages})
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	})
	return samples
}

// caughtUp finds the longest backlog, and the first moment after it with less than enough messages waiting. The time
// is zero when that did not happen.
func caughtUp(samples []sample, enough int) (peak sample, back time.Time) {
	after := 0
	for i, s := range samples {
		if s.waiting > peak.waiting {
			peak, after = s, i
		}
	}
	for _, s := range samples[after:] {
		if s.waiting < enough {
			return peak, s.at
		}
	}
	return peak, time.Time{}
}

// refusedBetween says when the first and the last answer other than 202 arrived.
func refusedBetween(p plan, results []result) (first, last time.Time) {
	for _, r := range results {
		if r.status == 202 {
			continue
		}
		at := p.due(r.packet).Add(r.took)
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if at.After(last) {
			last = at
		}
	}
	return first, last
}

func reportFailures(p plan, results []result, samples []sample) {
	if first, last := refusedBetween(p, results); !first.IsZero() {
		fmt.Printf("refused   from %s to %s\n", first.Format(clock), last.Format(clock))
	}
	peak, back := caughtUp(samples, int(p.packetRate))
	switch {
	case peak.waiting < int(p.packetRate):
		fmt.Printf("queue     at most %d waiting: less than a second of load\n", peak.waiting)
	case back.IsZero():
		fmt.Printf("queue     at most %d waiting, at %s; had not caught up at the end of the load\n", peak.waiting, peak.at.Format(clock))
	default:
		fmt.Printf("queue     at most %d waiting, at %s; less than a second of load again at %s\n", peak.waiting, peak.at.Format(clock), back.Format(clock))
	}
}
