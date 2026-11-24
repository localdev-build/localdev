package project

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/localdev-build/localdev/internal/config"
)

// spawningService starts a process in the background, appends its PID to $PID_FILE, and waits.
// With ignoreTerm, the shell and the background process ignore SIGTERM (SIG_IGN is inherited).
func spawningService(ignoreTerm bool) string {
	script := "#!/bin/sh\n"
	if ignoreTerm {
		script += "trap '' TERM\n"
	}
	return script + "sleep 300 &\necho $! >> \"$PID_FILE\"\nwait\n"
}

// readPIDs waits until the file holds at least n PIDs, one per line, and returns them.
func readPIDs(t *testing.T, path string, n int) []int {
	t.Helper()
	var pids []int
	waitFor(t, fmt.Sprintf("%d PIDs in %s", n, filepath.Base(path)), 5*time.Second, func() bool {
		data, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		pids = pids[:0]
		for _, line := range strings.Fields(string(data)) {
			pid, err := strconv.Atoi(line)
			if err != nil {
				return false
			}
			pids = append(pids, pid)
		}
		return len(pids) >= n
	})
	return pids
}

// Stopping ldev must leave nothing running: not the services, not what they started in the
// background, not the processes of earlier runs, and not a service that ignores SIGTERM.
func TestCuratorStopLeavesNoProcesses(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "polite.sh"), []byte(spawningService(false)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stubborn.sh"), []byte(spawningService(true)), 0o755))
	politePIDs, stubbornPIDs := filepath.Join(dir, "polite.pids"), filepath.Join(dir, "stubborn.pids")
	projectfile := filepath.Join(dir, "Projectfile")
	require.NoError(t, os.WriteFile(projectfile, []byte(fmt.Sprintf(`
services:
    polite:
        command: ./polite.sh
        env:
            PID_FILE: %q
    stubborn:
        command: ./stubborn.sh
        env:
            PID_FILE: %q
`, politePIDs, stubbornPIDs)), 0o644))

	spec, err := config.ReadProjectfile(projectfile)
	require.NoError(t, err)
	curator := newTestCurator(t, spec)
	curator.startServices()
	readPIDs(t, politePIDs, 1)
	readPIDs(t, stubbornPIDs, 1)

	// A restart replaces the polite service; its first run must be gone as well.
	_, err = curator.RestartService("polite")
	require.NoError(t, err)

	var services []int
	for _, status := range curator.ServiceStatuses() {
		services = append(services, status.PID)
	}
	for _, runs := range curator.PastServiceRuns() {
		for _, run := range runs {
			services = append(services, run.PID)
		}
	}
	require.Len(t, services, 3, "two services, one of them restarted")
	background := append(readPIDs(t, politePIDs, 2), readPIDs(t, stubbornPIDs, 1)...)

	const grace = 300 * time.Millisecond
	start := time.Now()
	curator.Stop(grace, nil)
	assert.Less(t, time.Since(start), grace+3*time.Second, "Stop returns soon after the grace period")

	for _, status := range curator.ServiceStatuses() {
		assert.Equal(t, StoppedState, status.State)
	}
	for _, pid := range append(services, background...) {
		waitFor(t, fmt.Sprintf("process %d to exit", pid), 3*time.Second, func() bool { return processGone(pid) })
	}
}
