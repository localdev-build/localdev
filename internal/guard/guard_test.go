//go:build unix

package guard

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// The test binary doubles as the guard, like ldev does: Start re-executes os.Executable().
func TestMain(m *testing.M) {
	if grace, ok := os.LookupEnv(EnvVar); ok {
		os.Exit(Run(grace))
	}
	os.Exit(m.Run())
}

// startGroup starts script under /bin/sh as the leader of a new process group.
func startGroup(t *testing.T, script string) (pid int, exited <-chan struct{}) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reap, so a dead process doesn't linger as a zombie
		close(done)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	})
	return cmd.Process.Pid, done
}

func exitsWithin(exited <-chan struct{}, d time.Duration) bool {
	select {
	case <-exited:
		return true
	case <-time.After(d):
		return false
	}
}

// simulateCrash closes ldev's end of the pipe without "exit", as the kernel does when ldev dies.
func simulateCrash(g *Guard) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.w.Close()
}

func TestGuardStopsGroupsWhenLdevDies(t *testing.T) {
	g, err := Start(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pid, exited := startGroup(t, "sleep 60")
	g.Register(pid)

	simulateCrash(g)

	if !exitsWithin(exited, 2*time.Second) {
		t.Fatal("the guard did not stop the process group after the pipe closed")
	}
}

func TestGuardKillsAfterGrace(t *testing.T) {
	g, err := Start(300 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	// SIG_IGN survives exec, so sleep ignores SIGTERM too; only SIGKILL stops it.
	pid, exited := startGroup(t, "trap '' TERM; sleep 60")
	time.Sleep(100 * time.Millisecond)
	g.Register(pid)

	start := time.Now()
	simulateCrash(g)

	if !exitsWithin(exited, 3*time.Second) {
		t.Fatal("the guard did not kill a process group that ignores SIGTERM")
	}
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Errorf("killed after %s, before the 300ms grace period", elapsed)
	}
}

func TestGuardReleaseLeavesGroupsAlone(t *testing.T) {
	g, err := Start(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pid, exited := startGroup(t, "sleep 60")
	g.Register(pid)

	g.Release()

	if exitsWithin(exited, 500*time.Millisecond) {
		t.Fatal("the guard stopped a process group after a clean Release")
	}
}

func TestNilGuardIsNoop(t *testing.T) {
	var g *Guard
	g.Register(123)
	g.Release()
}

func TestGuardLeavesUnregisteredGroupsAlone(t *testing.T) {
	g, err := Start(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	kept, keptExited := startGroup(t, "sleep 30")
	released, releasedExited := startGroup(t, "sleep 30")
	g.Register(kept)
	g.Register(released)
	g.Unregister(released)

	simulateCrash(g)
	if !exitsWithin(keptExited, 5*time.Second) {
		t.Error("the registered group was not stopped")
	}
	if exitsWithin(releasedExited, 500*time.Millisecond) {
		t.Error("the unregistered group was stopped")
	}
}
