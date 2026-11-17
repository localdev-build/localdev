package project

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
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
	// StoppedState represents the stopped binary (exit status 0).
	StoppedState
	// CrashedState represents the crashed binary (exit status is non-zero).
	CrashedState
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
	default:
		return "<internal>"
	}
}

// Binary is a high-level abstraction around the running instance of a program.
type Binary struct {
	dir         string
	binary      string
	arguments   []string
	environment map[string]string

	ctx                           context.Context
	cmd                           *exec.Cmd
	state                         BinaryState
	stdout, stderr                io.ReadCloser
	startAt, stoppedAt, crashedAt time.Time

	stdoutLogFile, stderrLogFile io.WriteCloser
	spec                         *config.ServiceSpec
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
	}
}

// Start starts the process as outlined. Use the cancellable context provided as an argument to
// the method to terminate the running binary.
func (b *Binary) Start(ctx context.Context) error {
	b.startAt = time.Now()
	b.ctx = ctx
	b.cmd = exec.CommandContext(ctx, b.binary, b.arguments...)
	b.cmd.Dir = b.dir

	/// TODO: succinctly manage the environment variables.
	if len(b.environment) != 0 {
		b.cmd.Env = b.mergeEnvironmentValues()
	}
	// platform-specific (!)
	// b.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: os()}

	stderr, err := b.cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("could not receive stderr pipe from binary: %w", err)
	}
	b.stderr = stderr

	stdout, err := b.cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("could not receive stdout pipe from binary: %w", err)
	}
	b.stdout = stdout

	err = b.cmd.Start()
	log.Debug().Fields(map[string]any{"env": b.cmd.Env}).Msg("running the service")
	b.state = RunningState
	if err != nil {
		b.stoppedAt = time.Now().UTC()
		b.state = StoppedState
		return fmt.Errorf("could not start the binary: %s", err)
	}

	if b.stderrLogFile != nil {
		go b.pollOutput(b.binary, "stderr", b.stderr, b.stderrLogFile)
	}
	if b.stdoutLogFile != nil {
		go b.pollOutput(b.binary, "stdout", b.stdout, b.stdoutLogFile)
	}
	return nil
}

// Wait returns an error (if it terminated) and a boolean, to mark if it was caused by context cancellation.
func (b *Binary) Wait() (error, bool) {
	err := b.cmd.Wait()
	b.stoppedAt = time.Now().UTC()
	if err != nil && errors.Is(b.ctx.Err(), context.Canceled) {
		b.state = StoppedState
		return err, true
	}
	b.state = CrashedState
	return err, false
}

func (b *Binary) pollOutput(name string, file string, read io.ReadCloser, logFile io.WriteCloser) {
	log.Debug().Msgf("reading %s from %s ...", file, name)
	scanner := bufio.NewScanner(read)

	for scanner.Scan() {
		if logFile != nil {
			_, err := logFile.Write([]byte(scanner.Text()))
			if err != nil {
				log.Warn().Err(err).Msgf("could not write %s into the log file", file)
			}
		}
	}
}

func (b *Binary) mergeEnvironmentValues() []string {
	result := make([]string, 0, len(b.environment))
	for k, v := range b.environment {
		result = append(result, fmt.Sprintf("%s=%s", k, v))
	}

	return result
}

// ProcessID returns a PID, if the binary ever ran. If it did not
func (b *Binary) ProcessID() (int, error) {
	if b.cmd != nil {
		return b.cmd.Process.Pid, nil
	}
	return 0, errors.New("binary did not run, no PID associated with it")
}

// String returns the program arugments which
func (b *Binary) String() string {
	return fmt.Sprintf("%s %s", b.binary, strings.Join(b.arguments, " "))
}
