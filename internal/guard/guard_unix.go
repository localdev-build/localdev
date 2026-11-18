//go:build unix

package guard

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const pollInterval = 50 * time.Millisecond

// Start launches the guard: the current executable, in guard mode.
func Start(grace time.Duration) (*Guard, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("could not locate the ldev binary: %w", err)
	}

	// Both ends are close-on-exec, so only the guard (via ExtraFiles) gets the read end and no
	// service inherits the write end; otherwise the pipe would never close when ldev dies.
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), EnvVar+"="+grace.String())
	cmd.ExtraFiles = []*os.File{r}
	cmd.Stderr = os.Stderr
	// Its own process group, so signals aimed at ldev's group (Ctrl-C) don't reach it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		w.Close()
		return nil, fmt.Errorf("could not start the guard process: %w", err)
	}
	// ldev never waits for the guard: it outlives ldev by design.
	_ = cmd.Process.Release()

	return &Guard{w: w}, nil
}

// Run is the guard process's main function. graceValue is the value of EnvVar.
func Run(graceValue string) int {
	// The guard acts only when the pipe closes; signals meant for ldev must not stop it.
	signal.Ignore(syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)

	grace, err := time.ParseDuration(graceValue)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ldev guard: invalid grace period %q\n", graceValue)
		return 1
	}

	groups := map[int]struct{}{}
	scanner := bufio.NewScanner(os.NewFile(pipeFD, "ldev-guard"))
	for scanner.Scan() {
		line := scanner.Text()
		if line == exitMessage {
			return 0
		}
		pgid, err := strconv.Atoi(line[min(1, len(line)):])
		if err != nil || pgid <= 1 {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			groups[pgid] = struct{}{}
		case strings.HasPrefix(line, "-"):
			delete(groups, pgid)
		}
	}

	// The pipe closed without "exit": ldev died with its services still running.
	alive := aliveGroups(slices.Collect(maps.Keys(groups)))
	if len(alive) == 0 {
		return 0
	}
	fmt.Fprintf(os.Stderr, "ldev exited unexpectedly; stopping the processes it started (%d process groups)...\n", len(alive))
	stopGroups(alive, grace)
	return 0
}

func stopGroups(groups []int, grace time.Duration) {
	for _, pgid := range groups {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}

	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if len(aliveGroups(groups)) == 0 {
			return
		}
		time.Sleep(pollInterval)
	}

	for _, pgid := range aliveGroups(groups) {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
}

func aliveGroups(groups []int) []int {
	var alive []int
	for _, pgid := range groups {
		err := syscall.Kill(-pgid, 0)
		if err == nil || errors.Is(err, syscall.EPERM) {
			alive = append(alive, pgid)
		}
	}
	return alive
}
