package project

import (
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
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
	runningSpec *config.ProjectSpec
	collector   *Collector
	// processGuard stops every process the curator started if ldev dies without stopping them
	// itself (SIGKILL, a crash). Each process group is registered with it right after it starts.
	// Nil when the guard couldn't be started; registering is then a no-op.
	processGuard *guard.Guard

	tempRoot        string
	collectorStdout *os.File
	startedAt       time.Time
	// contains the instances
	project map[string]*Service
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
	}, nil
}

// Start starts up the collector and all the services. It returns an error, before any service has
// been started, if the collector can't be found or started. A service that fails to start is
// logged and skipped. Stop the project with Stop.
func (c *Curator) Start() error {
	log.Debug().Msgf("Project temp root directory: %s", c.tempRoot)
	collector, err := NewCollector(c.projectSpec.Collector, config.Opts.CollectorAddress)
	if err != nil {
		return err
	}
	c.collector = collector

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

	go func() {
		err, requested := collector.Wait()
		if !requested {
			log.Error().Err(err).Msgf("the collector exited unexpectedly; telemetry won't be collected. See %s", c.collectorStdout.Name())
			return
		}
		log.Debug().Msg("collector has terminated successfully.")
	}()

	runningSpecs := map[string]*config.ServiceSpec{}

	for name, spec := range c.projectSpec.ServiceSpecs() {
		if strings.TrimSpace(spec.Command) == "" {
			log.Error().Msgf("invalid command for the service: %s", name)
			continue
		}

		stdoutLogFile, err := os.OpenFile(filepath.Join(c.tempRoot, fmt.Sprintf("%s-out.log", name)), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
		if err != nil {
			log.Error().Err(err).Msg("could not create stdout log file")
			continue
		}
		stderrLogFile, err := os.OpenFile(filepath.Join(c.tempRoot, fmt.Sprintf("%s-err.log", name)), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			log.Error().Err(err).Msg("could not create stderr log file")
			stdoutLogFile.Close()
			continue
		}

		mergedEnvironment := c.prepareEnvironmentVariables(name, c.projectSpec.Environment, spec.Environment)
		runningSpec := &config.ServiceSpec{
			Name:        name,
			Command:     spec.Command,
			Environment: mergedEnvironment,
		}
		runningSpecs[name] = runningSpec

		service := &Service{
			name:        name,
			runningSpec: runningSpec,
			binary:      NewBinary(c.projectSpec.Root(), runningSpec, stdoutLogFile, stderrLogFile),
		}
		log.Trace().Msgf("starting the service %s", name)
		c.project[name] = service

		if err := service.Start(); err != nil {
			log.Error().Err(err).Msgf("could not start service: %s", name)
		} else {
			c.registerWithGuard(service.binary)
		}
		go service.Wait()
	}

	c.runningSpec = config.ProjectSpecFromServices(c.projectSpec.Root(), c.projectSpec.Environment, runningSpecs)
	return nil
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
	var wg sync.WaitGroup
	for _, service := range c.project {
		wg.Go(func() { service.binary.Stop(grace, force) })
	}
	wg.Wait()

	if c.collector != nil {
		c.collector.Stop(grace, force)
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
		"OTEL_EXPORTER_OTLP_INSECURE": "true",
		"OTEL_RESOURCE_ATTRIBUTES":    fmt.Sprintf("service.name=%s", name), // should be the
	}

	maps.Copy(result, projectEnv)
	maps.Copy(result, binaryEnv)
	return result
}

// LogLocation returns the location of a localdev's log.
func (c *Curator) LogLocation() string {
	return c.collectorStdout.Name()
}

// ProjectSpec returns the project specification which is currently applied and ran.
func (c *Curator) ProjectSpec() *config.ProjectSpec {
	return c.runningSpec
}

// CollectorSpec returns the running specification of the collector.
func (c *Curator) CollectorSpec() CollectorSpec {
	return c.collector.RunningSpec()
}

// StartedAt returns the time when Localdev started up.
func (c *Curator) StartedAt() time.Time {
	return c.startedAt
}

// StatusService returns the state of the Service.
func (c *Curator) StatusService(name string) (any, error) {
	return nil, nil
}

// Service wraps around a command. It contains a modifyiable.
type Service struct {
	name        string
	runningSpec *config.ServiceSpec
	binary      *Binary
}

// Start runs the binary. If it fails to start the binary, it will return an error. This call does not block.
func (s *Service) Start() error {
	return s.binary.Start()
}

// Wait waits for the service to finish and clears up the resources. Wait() blocks the execution.
func (s *Service) Wait() {
	log.Debug().Msg("waiting for the service to finish...")
	err, requested := s.binary.Wait()
	if err != nil && !requested {
		log.Warn().Err(err).Msgf("service %s exited", s.name)
		// do not return back, we need to close the resources.
	}

	err = s.binary.stdoutLogFile.Close()
	if err != nil {
		log.Warn().Err(err).Msgf("could not close the stdout log file")
	}
	err = s.binary.stderrLogFile.Close()
	if err != nil {
		log.Warn().Err(err).Msgf("could not close the stderr log file")
	}
	log.Debug().Msgf("%s has terminated successfully.", s.name)
}
