package stop

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestAProcessThatHangsEndsAnyway(t *testing.T) {
	const limit = 500 * time.Millisecond
	if os.Getenv("HANG") != "" {
		Context(limit)
		_, _ = os.Stdout.WriteString("ready")
		select {} // deaf to the request
	}
	if runtime.GOOS == "windows" {
		t.Skip("there is no SIGTERM to send")
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestAProcessThatHangsEndsAnyway")
	cmd.Env = append(os.Environ(), "HANG=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if _, err := out.Read(make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	asked := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	select {
	case <-ended:
		if took := time.Since(asked); took < limit {
			t.Errorf("ended after %s, before its limit", took)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still there")
	}
}
