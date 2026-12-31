package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/zushw/position-ingest/internal/queue"
)

// A packet that waits for a free connection is late, and its delay says so. Counted from the moment it was sent, a system
// that takes a second for each would look as if nobody waited.
func TestADelayCountsFromWhenThePacketWasDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := plan{start: time.Now(), packetRate: 1000, per: 1, vehicles: 10}
		results := run(p, 3, 1, func(int) int {
			time.Sleep(time.Second)
			return http.StatusAccepted
		})
		for i, r := range results {
			if want := time.Duration(i+1) * time.Second; r.took < want-10*time.Millisecond || r.took > want+10*time.Millisecond {
				t.Errorf("packet %d took %s, want some %s", r.packet, r.took, want)
			}
		}
	})
}

// "None missing" is what this program says. Here a receiver confirms everything and keeps nothing, and the program has to end
// with an error. It runs whole, as another process, because what turns a loss into that error is its last line.
func TestALossEndsTheProgramWithAnError(t *testing.T) {
	if os.Getenv("LOADGEN_ARGS") != "" {
		os.Args = append(os.Args[:1], strings.Split(os.Getenv("LOADGEN_ARGS"), " ")...)
		main()
		os.Exit(0)
	}
	amqpURL, mongoURI := os.Getenv("TEST_AMQP_URL"), os.Getenv("TEST_MONGO_URI")
	if amqpURL == "" || mongoURI == "" {
		t.Skip("TEST_AMQP_URL and TEST_MONGO_URI are not both set")
	}
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Declare(ch, queue.Positions); err != nil { // it looks at the dead letter queue, and nothing is put in either
		t.Fatal(err)
	}
	liar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			fmt.Fprint(w, "# TYPE processor_instance gauge\nprocessor_instance 7\n"+
				"# TYPE processor_delay_seconds histogram\nprocessor_delay_seconds_bucket{le=\"+Inf\"} 0\nprocessor_delay_seconds_sum 0\nprocessor_delay_seconds_count 0\n"+
				"# TYPE processor_batch_packets histogram\nprocessor_batch_packets_bucket{le=\"+Inf\"} 0\nprocessor_batch_packets_sum 0\nprocessor_batch_packets_count 0\n")
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer liar.Close()

	cmd := exec.Command(os.Args[0], "-test.run=TestALossEndsTheProgramWithAnError")
	cmd.Env = append(os.Environ(), "LOADGEN_ARGS=-target "+liar.URL+" -metrics "+liar.URL+"/metrics -mongo "+mongoURI+" -amqp "+amqpURL+" -rate 10 -duration 1s -vehicles 100")
	said, err := cmd.CombinedOutput()
	if !strings.Contains(string(said), "confirmed 10 positions, of which missing in the database: 10") || cmd.ProcessState.ExitCode() != 1 {
		t.Errorf("ended with %d (%v), and said:\n%s", cmd.ProcessState.ExitCode(), err, said)
	}
}
