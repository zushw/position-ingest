package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/brokertest"
)

func TestEachNewSessionLeavesNoConnectionBehind(t *testing.T) {
	proxy := brokertest.NewProxy(t, brokerURL(t))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	sessions := 0
	Keep(ctx, proxy.URL, func(context.Context, *amqp.Connection) error {
		if sessions++; sessions < 5 {
			return errors.New("not good enough")
		}
		for start := time.Now(); proxy.Open() > 1; time.Sleep(10 * time.Millisecond) {
			if time.Since(start) > 3*time.Second {
				t.Errorf("%d connections open in session %d", proxy.Open(), sessions)
				break
			}
		}
		return nil
	})
	if sessions != 5 {
		t.Errorf("%d sessions", sessions)
	}
}

func TestTheLimitsOfTheRealQueue(t *testing.T) {
	if Positions.MaxLength != 1_000_000 || Positions.MaxBytes != 1_000_000_000 {
		t.Errorf("%+v: the disk and the hundred seconds of slack were worked out for a million messages or 1 GB", Positions)
	}
}
