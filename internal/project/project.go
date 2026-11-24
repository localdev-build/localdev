package project

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/localdev-build/localdev/internal"
	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/guard"
	"github.com/rs/zerolog/log"
)

// Curator is the overseeing manager responsible for running the entire project.
// It handles all the logs and metric collection.
type Curator struct {
	projectSpec *config.ProjectSpec
	// processGuard stops every process the curator started if ldev dies without stopping them
	// itself (SIGKILL, a crash). Each process group is registered with it right after it starts.
	// Nil when the guard couldn't be started; registering is then a no-op.
	processGuard *guard.Guard

	tempRoot        string
	collectorStdout *os.File
	startedAt       time.Time

	// saveMu makes saving and discarding environment edits run one at a time.
	saveMu sync.Mutex

	// mu guards the fields below, which change while the web server is reading them.
	mu          sync.RWMutex
	runningSpec *config.ProjectSpec
	collector   *Collector
	project     map[string]*Service // services by name
	// editedEnvironment is what services get when they next start; savedEnvironment is what the
	// Projectfile holds, as of projectfileRevision.
	editedEnvironment, savedEnvironment config.ProjectEnvironment
	projectfileRevision                 config.ProjectfileRevision
	// restarting holds the services being restarted right now.
	restarting map[string]struct{}
	// pastRuns holds how the earlier runs of restarted services ended, oldest first.
	pastRuns     map[string][]BinaryStatus
	shuttingDown bool
}

// NewCurator creates a new instance of Curator. processGuard may be nil; see Curator.processGuard.
func NewCurator(project *config.ProjectSpec, processGuard *guard.Guard) (*Curator, error) {
	dir, err := os.MkdirTemp("", "localdev")
	if err != nil {
		return nil, fmt.Errorf("could not create a temp directory for the project: %w", err)
	}

	stdout, err := os.OpenFile(filepath.Join(dir, "localdevcollector-out.log"), os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, fmt.Errorf("could not create a collector log file: %w", err)
	}

	return &Curator{
		projectSpec:     project,
		runningSpec:     &config.ProjectSpec{},
		processGuard:    processGuard,
		tempRoot:        dir,
		startedAt:       time.Now(),
		collectorStdout: stdout,
		project:         map[string]*Service{},

		editedEnvironment:   project.ProjectEnvironment(),
		savedEnvironment:    project.ProjectEnvironment(),
		projectfileRevision: project.Revision(),
		restarting:          map[string]struct{}{},
		pastRuns:            map[string][]BinaryStatus{},
	}, nil
}

// Start starts up the collector and all the services. It returns an error, before any service has
// been started, if the collector can't be found or started. A service that fails to start is
// logged and reported as failed by ServiceStatuses. Stop the project with Stop.
func (c *Curator) Start() error {
	log.Debug().Msgf("Project temp root directory: %s", c.tempRoot)
	collector, err := NewCollector(c.projectSpec.Collector, config.Opts.CollectorAddress)
	if err != nil {
		return err
	}
	receivers := c.projectSpec.Collector.Receivers
	for _, port := range []struct{ port, what string }{
		{receivers.Grpc, "collector gRPC receiver"},
		{receivers.Http, "collector HTTP receiver"},
	} {
		if err := internal.CheckPortFree(net.JoinHostPort("localhost", port.port), port.what); err != nil {
			return err
		}
	}

	log.Debug().Msgf("running the collector: %s...", collector.Name())
	if err := collector.Start(c.collectorStdout); err != nil {
		return fmt.Errorf("could not start the collector: %w", err)
	}
	c.registerWithGuard(collector.cmd)
	// Published only once started, so readers never see a collector without a process.
	c.mu.Lock()
	c.collector = collector
	c.mu.Unlock()

	go func() {
		err, requested := collector.Wait()
		if !requested {
			log.Error().Err(err).Msgf("the collector exited unexpectedly; telemetry won't be collected. See %s", c.collectorStdout.Name())
			return
		}
		log.Debug().Msg("collector has terminated successfully.")
	}()

	c.startServices()
	return nil
}

// startServices starts every service with the current environment.
func (c *Curator) startServices() {
	c.mu.Lock()
	defer c.mu.Unlock()

	runningSpecs := map[string]*config.ServiceSpec{}
	services := map[string]*Service{}
	for name := range c.projectSpec.ServiceSpecs() {
		runningSpec := c.serviceRunSpec(name)
		runningSpecs[name] = runningSpec
		services[name] = c.startService(name, runningSpec)
	}
	c.project = services
	c.runningSpec = config.ProjectSpecFromServices(c.projectSpec.Root(), c.editedEnvironment.Shared, runningSpecs)
}

// serviceRunSpec is what a service runs with if started now. c.mu must be held.
func (c *Curator) serviceRunSpec(name string) *config.ServiceSpec {
	return &config.ServiceSpec{
		Name:        name,
		Command:     c.projectSpec.ServiceSpecs()[name].Command,
		Environment: c.prepareEnvironmentVariables(name, c.editedEnvironment.Shared, c.editedEnvironment.Services[name]),
	}
}

// startService starts one service. A service that can't be started is still returned, in the
// failed state, so the UI shows it and why it isn't running.
func (c *Curator) startService(name string, spec *config.ServiceSpec) *Service {
	service := &Service{name: name, runningSpec: spec}

	var (
		command        []string
		stdout, stderr io.WriteCloser
	)
	err := func() error {
		var err error
		if command, err = config.SplitCommand(spec.Command); err != nil {
			return err // only for a Projectfile that wasn't checked when it was read
		}
		if len(command) == 0 {
			return errors.New("no command configured")
		}
		stdoutFile, stderrFile, err := c.openServiceLogs(name)
		if err != nil {
			return err
		}
		stdout, stderr = stdoutFile, stderrFile
		service.stdoutPath, service.stderrPath = stdoutFile.Name(), stderrFile.Name()
		return nil
	}()
	service.binary = NewBinary(c.projectSpec.Root(), command, spec.Environment, stdout, stderr)
	if err != nil {
		service.binary.Fail(err)
	} else {
		log.Trace().Msgf("starting the service %s", name)
		err = service.binary.Start()
	}
	if err != nil {
		log.Error().Err(err).Msgf("could not start service %s", name)
	} else {
		c.registerWithGuard(service.binary)
	}
	go service.Wait()
	return service
}

// openServiceLogs opens the stdout and stderr log files of a service. A restarted service appends
// to them, so the output explaining why it had to be restarted isn't lost.
func (c *Curator) openServiceLogs(name string) (stdout, stderr *os.File, err error) {
	stdoutFile, err := os.OpenFile(filepath.Join(c.tempRoot, fmt.Sprintf("%s-out.log", name)), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return nil, nil, fmt.Errorf("could not create the stdout log file: %w", err)
	}
	stderrFile, err := os.OpenFile(filepath.Join(c.tempRoot, fmt.Sprintf("%s-err.log", name)), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		stdoutFile.Close()
		return nil, nil, fmt.Errorf("could not create the stderr log file: %w", err)
	}
	return stdoutFile, stderrFile, nil
}

// registerWithGuard hands the process group of a started binary to the guard, so the group is
// stopped even if ldev is killed before it can stop it. A binary's PID is its process group ID.
func (c *Curator) registerWithGuard(b *Binary) {
	if pid, err := b.ProcessID(); err == nil {
		c.processGuard.Register(pid)
	}
}

// Stop stops all services in parallel, then the collector, so telemetry the services flush on
// their way out still reaches localdev. Each process group gets SIGTERM and, after grace (or as
// soon as force is closed), SIGKILL. Stop returns once every process has exited.
func (c *Curator) Stop(grace time.Duration, force <-chan struct{}) {
	// From here on no restart replaces a service, so c.project can be read without the lock.
	c.mu.Lock()
	c.shuttingDown = true
	services, collector := c.project, c.collector
	c.mu.Unlock()

	var wg sync.WaitGroup
	for _, service := range services {
		wg.Go(func() { service.binary.Stop(grace, force) })
	}
	wg.Wait()

	if collector != nil {
		collector.Stop(grace, force)
	}
	if err := c.collectorStdout.Close(); err != nil {
		log.Debug().Err(err).Msg("could not close the collector's log file")
	}
}

func (c *Curator) prepareEnvironmentVariables(name string, projectEnv, binaryEnv map[string]string) map[string]string {
	// find a better way to set these default, they should be set per project.
	/// TODO: figure out the env variable merging (and detecting the correct defaults).
	result := map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": fmt.Sprintf("http://localhost:%s", c.projectSpec.Collector.Receivers.Grpc),
		// The endpoint is the gRPC receiver. SDKs that default to HTTP (Node.js) would otherwise
		// send HTTP to it, and every export would fail without an error the user sees.
		"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc",
		"OTEL_EXPORTER_OTLP_INSECURE": "true",
		"OTEL_RESOURCE_ATTRIBUTES":    fmt.Sprintf("service.name=%s", name), // should be the
	}

	maps.Copy(result, projectEnv)
	maps.Copy(result, binaryEnv)
	return result
}

// OutputDirectory returns the directory holding the output files of the services and the collector.
func (c *Curator) OutputDirectory() string {
	return c.tempRoot
}

// LogLocation returns the location of a localdev's log.
func (c *Curator) LogLocation() string {
	return c.collectorStdout.Name()
}

// ProjectSpec returns the project specification which is currently applied and ran.
func (c *Curator) ProjectSpec() *config.ProjectSpec {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.runningSpec
}

// CollectorSpec returns the running specification of the collector. Before Start, it is empty
// and its status is InvalidState.
func (c *Curator) CollectorSpec() CollectorSpec {
	c.mu.RLock()
	collector := c.collector
	c.mu.RUnlock()
	if collector == nil {
		return CollectorSpec{}
	}
	return collector.RunningSpec()
}

// StartedAt returns the time when Localdev started up.
func (c *Curator) StartedAt() time.Time {
	return c.startedAt
}

// ServiceStatuses returns the current status of every service, by name. It is empty before Start.
func (c *Curator) ServiceStatuses() map[string]BinaryStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string]BinaryStatus, len(c.project))
	for name, service := range c.project {
		result[name] = service.binary.Status()
	}
	return result
}

// CollectorStatus returns the current status of the collector. Before Start, its state is
// InvalidState.
func (c *Curator) CollectorStatus() BinaryStatus {
	c.mu.RLock()
	collector := c.collector
	c.mu.RUnlock()
	if collector == nil {
		return BinaryStatus{}
	}
	return collector.cmd.Status()
}

// Service wraps around a command. It contains a modifyiable.
type Service struct {
	name        string
	runningSpec *config.ServiceSpec
	binary      *Binary
	// stdoutPath and stderrPath are the files holding the service's output; empty when the
	// service failed before they were created.
	stdoutPath, stderrPath string
}

// Start runs the binary. If it fails to start the binary, it will return an error. This call does not block.
func (s *Service) Start() error {
	return s.binary.Start()
}

// Wait waits for the service to finish and clears up the resources. Wait() blocks the execution.
func (s *Service) Wait() {
	log.Debug().Msg("waiting for the service to finish...")
	err, requested := s.binary.Wait()
	// A service that failed to start has already been reported by startService.
	if err != nil && !requested && s.binary.State() != FailedState {
		log.Warn().Err(err).Msgf("service %s exited", s.name)
		// do not return back, we need to close the resources.
	}

	for _, file := range []io.WriteCloser{s.binary.stdoutLogFile, s.binary.stderrLogFile} {
		if file == nil {
			continue // the service failed before its log files were created
		}
		if err := file.Close(); err != nil {
			log.Warn().Err(err).Msgf("could not close a log file of %s", s.name)
		}
	}
	log.Debug().Msgf("%s has terminated successfully.", s.name)
}
