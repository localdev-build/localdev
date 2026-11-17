package project

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/rs/zerolog/log"
)

// BinaryState reports the state of the service.
type BinaryState int

const (
	// InvalidState returns
	InvalidState BinaryState = iota
	// RunningState represents the running binary.
	RunningState
	// StoppedState represents the stopped binary (exit status 0, or stopped by localdev).
	StoppedState
	// CrashedState represents the crashed binary (exit status is non-zero).
	CrashedState
	// FailedState represents a binary that never ran: it could not be started at all.
	FailedState
)

func (s BinaryState) String() string {
	switch s {
	case InvalidState:
		return "invalid"
	case RunningState:
		return "running"
	case StoppedState:
		return "stopped"
	case CrashedState:
		return "crashed"
	case FailedState:
		return "failed"
	default:
		return "<internal>"
	}
}

// waitDelay bounds how long Wait keeps copying output after the process exits, in case a
// grandchild still holds the output pipe open.
const waitDelay = 2 * time.Second

// groupPollInterval is how often Stop checks whether the process group has exited.
const groupPollInterval = 50 * time.Millisecond

// Binary is a high-level abstraction around the running instance of a program. The program runs
// in its own process group, so stopping it also stops everything it spawned (npm, go run, shells).
type Binary struct {
	dir         string
	binary      string
	arguments   []string
	environment map[string]string

	cmd  *exec.Cmd
	done chan struct{} // closed once the process has exited and been reaped

	stdoutLogFile, stderrLogFile io.WriteCloser
	spec                         *config.ServiceSpec

	mu                 sync.Mutex
	state              BinaryState
	stopping           bool
	exitErr            error
	startAt, stoppedAt time.Time
}

// NewBinary returns a new Binary.
func NewBinary(dir string, spec *config.ServiceSpec, stdoutLogFile io.WriteCloser, stderrLogFile io.WriteCloser) *Binary {
	command := strings.Split(spec.Command, " ")

	return &Binary{
		binary:        command[0],
		dir:           dir,
		arguments:     command[1:],
		environment:   spec.Environment,
		stdoutLogFile: stdoutLogFile,
		stderrLogFile: stderrLogFile,
		spec:          spec,
		done:          make(chan struct{}),
	}
}

// Start starts the process in its own process group. It does not block; use Stop to terminate it
// and Wait to wait for it to exit.
func (b *Binary) Start() error {
	cmd := exec.Command(b.binary, b.arguments...)
	cmd.Dir = b.dir
	cmd.Env = b.mergedEnvironment()
	cmd.WaitDelay = waitDelay
	setProcessGroup(cmd)

	// An *os.File is handed to the child directly, so output lands in the log file unchanged
	// and nothing in ldev has to copy it. A nil writer discards the output.
	if b.stdoutLogFile != nil {
		cmd.Stdout = b.stdoutLogFile
	}
	if b.stderrLogFile != nil {
		cmd.Stderr = b.stderrLogFile
	}

	log.Debug().Fields(map[string]any{"env": b.environment}).Msgf("starting %s", b)

	b.mu.Lock()
	if err := cmd.Start(); err != nil {
		b.mu.Unlock()
		err = fmt.Errorf("could not start %s: %w", b.binary, err)
		b.Fail(err)
		return err
	}
	b.cmd = cmd
	b.startAt = time.Now().UTC()
	b.state = RunningState
	b.mu.Unlock()

	go b.reap()
	return nil
}

// Fail marks a binary that was never started as failed, with err as the reason. It must not be
// called after Start succeeded.
func (b *Binary) Fail(err error) {
	b.mu.Lock()
	b.state = FailedState
	b.exitErr = err
	b.mu.Unlock()
	close(b.done)
}

// reap is the only caller of cmd.Wait.
func (b *Binary) reap() {
	err := b.cmd.Wait()

	b.mu.Lock()
	b.stoppedAt = time.Now().UTC()
	b.exitErr = err
	if err == nil || b.stopping {
		b.state = StoppedState
	} else {
		b.state = CrashedState
	}
	b.mu.Unlock()

	close(b.done)
}

// Wait blocks until the process exits. It returns the exit error, and whether the exit was
// requested through Stop.
func (b *Binary) Wait() (error, bool) {
	<-b.done
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exitErr, b.stopping
}

// Done returns a channel that is closed once the process has exited.
func (b *Binary) Done() <-chan struct{} {
	return b.done
}

// State returns the current state of the process.
func (b *Binary) State() BinaryState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// BinaryStatus is a point-in-time snapshot of a binary's state.
type BinaryStatus struct {
	State BinaryState
	// PID is the process ID, kept after the process exits; zero if it never ran. PGID is its
	// process group, which also holds everything it spawned: kill(-PGID) signals them all.
	PID, PGID int
	// StartedAt is zero if the binary never ran; StoppedAt is zero while it runs.
	StartedAt, StoppedAt time.Time
	// Err says why a crashed or failed binary isn't running (exit status, signal, start error).
	// It is nil for running binaries and for those that exited cleanly or were stopped by ldev.
	Err error
}

// Status returns a snapshot of the binary's state.
func (b *Binary) Status() BinaryStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	status := BinaryStatus{State: b.state, StartedAt: b.startAt, StoppedAt: b.stoppedAt}
	if b.cmd != nil && b.cmd.Process != nil {
		// Every binary leads its own process group (setProcessGroup), so its PGID is its PID.
		status.PID = b.cmd.Process.Pid
		status.PGID = b.cmd.Process.Pid
	}
	if b.state == CrashedState || b.state == FailedState {
		status.Err = b.exitErr
	}
	return status
}

// Stop asks the whole process group to terminate (SIGTERM). If the group hasn't exited within
// grace, or force is closed, it is killed (SIGKILL). Stop blocks until the process has exited.
func (b *Binary) Stop(grace time.Duration, force <-chan struct{}) {
	b.mu.Lock()
	if b.cmd == nil || b.cmd.Process == nil {
		b.mu.Unlock()
		return
	}
	b.stopping = true
	pid := b.cmd.Process.Pid
	b.mu.Unlock()

	if isClosed(b.done) && !groupAlive(pid) {
		return
	}

	if err := signalGroup(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		log.Warn().Err(err).Msgf("could not send SIGTERM to %s", b)
	}

	deadline := time.NewTimer(grace)
	defer deadline.Stop()
	ticker := time.NewTicker(groupPollInterval)
	defer ticker.Stop()

	// Wait for the leader and anything it spawned, not only the leader: `npm run dev` exits
	// on SIGTERM before the node process it started has finished shutting down.
	for {
		select {
		case <-ticker.C:
			if isClosed(b.done) && !groupAlive(pid) {
				return
			}
			continue
		case <-deadline.C:
			log.Warn().Msgf("%s did not stop within %s, killing it", b, grace)
		case <-force:
		}
		break
	}

	if err := signalGroup(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		log.Warn().Err(err).Msgf("could not send SIGKILL to %s", b)
	}
	<-b.done
}

func (b *Binary) mergedEnvironment() []string {
	// Services inherit ldev's environment (PATH, HOME, …); the merged project and service
	// values come last, and exec.Cmd keeps the last value for duplicate keys.
	result := os.Environ()
	for k, v := range b.environment {
		result = append(result, k+"="+v)
	}
	return result
}

// ProcessID returns a PID, if the binary ever ran.
func (b *Binary) ProcessID() (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != nil && b.cmd.Process != nil {
		return b.cmd.Process.Pid, nil
	}
	return 0, errors.New("binary did not run, no PID associated with it")
}

// String returns the program and its arguments.
func (b *Binary) String() string {
	return strings.TrimSpace(fmt.Sprintf("%s %s", b.binary, strings.Join(b.arguments, " ")))
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
