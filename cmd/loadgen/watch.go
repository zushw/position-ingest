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

// setAside counts the messages in the dead letter queue.
func setAside(url string, q queue.Queue) (int, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return 0, err
	}
	state, err := ch.QueueDeclarePassive(q.Dead(), true, false, false, false, nil)
	return state.Messages, err
}

// worstJump compares two clocks until ctx ends, and returns how far they were apart at the worst moment.
func worstJump(ctx context.Context, read func() (elapsed, byClock time.Duration)) time.Duration {
	worst := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return worst
		case <-time.After(500 * time.Millisecond):
		}
		if jump := clockJump(read()); jump.Abs() > worst.Abs() {
			worst = jump
		}
	}
}

// clocks gives the time since start as counted, which no correction touches, and as the clock on the wall says.
func clocks(start time.Time) func() (elapsed, byClock time.Duration) {
	return func() (time.Duration, time.Duration) {
		now := time.Now()
		return now.Sub(start), now.Round(0).Sub(start.Round(0))
	}
}

// caughtUp finds the longest backlog, and the moment from which fewer than enough messages were waiting for good. A
// single low reading does not count: when the queue does not answer in 250 ms, the broker says zero and not that it does
// not know (rabbit_quorum_queue.erl, stat). The time is zero when
// the backlog was still there at the last look.
func caughtUp(samples []sample, enough int) (peak sample, back time.Time) {
	for i, s := range samples {
		if s.waiting > peak.waiting {
			peak = s
		}
		if s.waiting < enough {
			continue
		}
		back = time.Time{}
		if i+1 < len(samples) {
			back = samples[i+1].at
		}
	}
	return peak, back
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
	fmt.Println(describeQueue(samples, int(p.packetRate)))
}

// describeQueue speaks of the messages waiting for a worker. The broker does not say here how many the workers hold,
// up to PREFETCH each, so a short queue is not called an absence of backlog.
func describeQueue(samples []sample, second int) string {
	peak, back := caughtUp(samples, second)
	switch {
	case len(samples) == 0:
		return "queue     never seen: the broker did not answer"
	case peak.waiting < second:
		return fmt.Sprintf("queue     at most %d waiting, besides what the workers held", peak.waiting)
	case back.IsZero():
		return fmt.Sprintf("queue     at most %d waiting, at %s; had not caught up at the end of the load", peak.waiting, peak.at.Format(clock))
	default:
		return fmt.Sprintf("queue     at most %d waiting, at %s; less than a second of load again at %s", peak.waiting, peak.at.Format(clock), back.Format(clock))
	}
}
