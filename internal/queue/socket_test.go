package queue

import (
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// The other end of a pipe that nobody reads is a broker that holds us back.
func TestAWriteWaitsWhileTheBrokerSpeaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, broker := net.Pipe()
		s := &socket{Conn: ours, started: time.Now()}
		go func() {
			for buf := make([]byte, 16); ; {
				if _, err := s.Read(buf); err != nil {
					return
				}
			}
		}()
		silent := make(chan struct{})
		go func() {
			for start := time.Now(); time.Since(start) < time.Minute; time.Sleep(5 * time.Second) {
				_, _ = broker.Write([]byte("alive"))
			}
			close(silent)
		}()

		start := time.Now()
		if _, err := s.Write([]byte("a message")); err == nil {
			t.Fatal("written, and nobody read it")
		}
		<-silent
		if took := time.Since(start); took < time.Minute || took > time.Minute+heartbeat {
			t.Errorf("gave up after %s: the broker spoke for a minute and then stopped", took)
		}
	})
}

func TestAWriteEndsWhenSomebodyIsInAHurry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, broker := net.Pipe()
		defer broker.Close()
		s := &socket{Conn: ours, started: time.Now()}
		start := time.Now()
		go func() {
			time.Sleep(2 * time.Second)
			_ = s.SetDeadline(time.Now().Add(time.Second))
		}()
		if _, err := s.Write([]byte("a message")); err == nil {
			t.Fatal("written, and nobody read it")
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("ended after %s, asked to be done in 3", took)
		}
	})
}

func TestAWriteThatIsHeldBackArrivesWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, broker := net.Pipe()
		s := &socket{Conn: ours, started: time.Now()}
		got := make(chan string, 1)
		go func() {
			var all []byte
			for buf := make([]byte, 3); len(all) < 9; {
				time.Sleep(1500 * time.Millisecond) // longer than each step of the write
				n, _ := broker.Read(buf)
				all = append(all, buf[:n]...)
			}
			got <- string(all)
		}()
		if n, err := s.Write([]byte("a message")); n != 9 || err != nil {
			t.Fatalf("wrote %d, %v", n, err)
		}
		if g := <-got; g != "a message" {
			t.Errorf("arrived as %q", g)
		}
	})
}
