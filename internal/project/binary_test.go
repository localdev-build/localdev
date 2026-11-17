//go:build unix

package project

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/localdev-build/localdev/internal/config"
)

// startScript runs body as a shell script via a Binary, with stdout going to a file. Scripts are
// used because NewBinary splits the command on spaces.
func startScript(t *testing.T, body string, env map[string]string) (*Binary, string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "service.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	stdoutPath := filepath.Join(dir, "stdout.log")
	stdout, err := os.Create(stdoutPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stdout.Close() })

	b := NewBinary(dir, &config.ServiceSpec{Command: "/bin/sh " + script, Environment: env}, stdout, nil)
	if err := b.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { b.Stop(0, closedChan()) })
	return b, stdoutPath
}

func closedChan() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	var pid int
	waitFor(t, "the grandchild PID", 5*time.Second, func() bool {
		data, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
		return err == nil
	})
	return pid
}

func processGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

func TestBinaryStopTerminatesWholeProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	b, _ := startScript(t, "sleep 60 &\necho $! > "+pidFile+"\nwait\n", nil)
	grandchild := readPID(t, pidFile)

	start := time.Now()
	b.Stop(5*time.Second, nil)

	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Stop took %s; SIGTERM should have been enough", elapsed)
	}
	if got := b.State(); got != StoppedState {
		t.Errorf("State() = %s, want %s", got, StoppedState)
	}
	if _, requested := b.Wait(); !requested {
		t.Error("Wait() reported an unrequested exit")
	}
	waitFor(t, "the grandchild to exit", 2*time.Second, func() bool { return processGone(grandchild) })
}

func TestBinaryStopKillsAfterGrace(t *testing.T) {
	// SIG_IGN is inherited across exec, so sleep ignores SIGTERM as well.
	b, _ := startScript(t, "trap '' TERM\nsleep 60\n", nil)
	time.Sleep(100 * time.Millisecond) // let the shell install the trap

	start := time.Now()
	b.Stop(300*time.Millisecond, nil)
	elapsed := time.Since(start)

	if elapsed < 300*time.Millisecond || elapsed > 3*time.Second {
		t.Errorf("Stop took %s, want about the 300ms grace period", elapsed)
	}
	if got := b.State(); got != StoppedState {
		t.Errorf("State() = %s, want %s", got, StoppedState)
	}
}

func TestBinaryStopForce(t *testing.T) {
	b, _ := startScript(t, "trap '' TERM\nsleep 60\n", nil)
	time.Sleep(100 * time.Millisecond)

	start := time.Now()
	b.Stop(time.Minute, closedChan())
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("forced Stop took %s", elapsed)
	}
}

func TestBinaryExitStates(t *testing.T) {
	tests := []struct {
		name    string
		script  string
		want    BinaryState
		wantErr string
	}{
		{"clean exit", "exit 0\n", StoppedState, ""},
		{"non-zero exit", "exit 3\n", CrashedState, "exit status 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := startScript(t, tt.script, nil)
			err, requested := b.Wait()
			if requested {
				t.Error("Wait() reported a requested exit")
			}
			if got := b.State(); got != tt.want {
				t.Errorf("State() = %s, want %s (err: %v)", got, tt.want, err)
			}
			status := b.Status()
			if status.StartedAt.IsZero() || status.StoppedAt.Before(status.StartedAt) {
				t.Errorf("StartedAt = %v, StoppedAt = %v", status.StartedAt, status.StoppedAt)
			}
			if got := errString(status.Err); got != tt.wantErr {
				t.Errorf("Status().Err = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

func TestBinaryStatusWhileRunningAndAfterStop(t *testing.T) {
	b, _ := startScript(t, "sleep 60\n", nil)

	status := b.Status()
	if status.State != RunningState || status.StartedAt.IsZero() || !status.StoppedAt.IsZero() || status.Err != nil {
		t.Errorf("running: Status() = %+v", status)
	}
	if pgid, err := syscall.Getpgid(status.PID); err != nil || status.PID == 0 || status.PGID != pgid {
		t.Errorf("PID = %d, PGID = %d; the process's real PGID is %d (err: %v)", status.PID, status.PGID, pgid, err)
	}

	b.Stop(time.Second, nil)
	// Killed by ldev's SIGTERM: stopped, and the signal is not reported as an error.
	status = b.Status()
	if status.State != StoppedState || status.StoppedAt.IsZero() || status.Err != nil {
		t.Errorf("after Stop: Status() = %+v", status)
	}
}

func TestBinaryFail(t *testing.T) {
	b := NewBinary(t.TempDir(), &config.ServiceSpec{}, nil, nil)
	b.Fail(errors.New("no command configured"))

	status := b.Status()
	if status.State != FailedState || errString(status.Err) != "no command configured" || !status.StartedAt.IsZero() || status.PID != 0 {
		t.Errorf("Status() = %+v", status)
	}
	if !isClosed(b.Done()) {
		t.Error("Done() not closed after Fail")
	}
	b.Stop(time.Second, nil) // must not block
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestBinaryStartFailure(t *testing.T) {
	b := NewBinary(t.TempDir(), &config.ServiceSpec{Command: "/nonexistent/ldev-test-binary"}, nil, nil)
	if err := b.Start(); err == nil {
		t.Fatal("Start succeeded for a missing binary")
	}
	select {
	case <-b.Done():
	case <-time.After(time.Second):
		t.Fatal("Done() not closed after a failed start")
	}
	if status := b.Status(); status.State != FailedState || status.Err == nil {
		t.Errorf("Status() = %+v, want the failed state with an error", status)
	}
	b.Stop(time.Second, nil) // must not block
}

func TestBinaryInheritsEnvironment(t *testing.T) {
	t.Setenv("LDEV_TEST_PARENT", "from-parent")
	t.Setenv("LDEV_TEST_OVERRIDDEN", "from-parent")

	b, stdoutPath := startScript(t,
		"echo \"$LDEV_TEST_PARENT $LDEV_TEST_OVERRIDDEN $LDEV_TEST_SERVICE\"\n",
		map[string]string{"LDEV_TEST_OVERRIDDEN": "from-service", "LDEV_TEST_SERVICE": "service-only"})
	b.Wait()

	out, err := os.ReadFile(stdoutPath)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.TrimSpace(string(out)), "from-parent from-service service-only"; got != want {
		t.Errorf("service saw %q, want %q", got, want)
	}
}
