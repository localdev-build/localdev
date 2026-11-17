package project

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/rs/zerolog/log"
)

// Curator is the overseeing manager responsible for running the entire project.
// It handles all the logs and metric collection.
type Curator struct {
	projectSpec *config.ProjectSpec
	runningSpec *config.ProjectSpec
	collector   *Collector

	tempRoot        string
	collectorStdout *os.File
	startedAt       time.Time
	// contains the instances
	project map[string]*Service
}

// NewCurator creates a new instance of Curator. Errors only if
func NewCurator(project *config.ProjectSpec) (*Curator, error) {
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
		tempRoot:        dir,
		startedAt:       time.Now(),
		collectorStdout: stdout,
		project:         map[string]*Service{},
	}, nil
}

// Start starts up the collector and all the subprojects. The entire cancellation process should
// be managed by the provided context. If the subproject fails, it will not be started again,
// it will be marked as failed.
func (c *Curator) Start(ctx context.Context) {
	log.Debug().Msgf("Project temp root directory: %s", c.tempRoot)
	collector, err := NewCollector(c.projectSpec.Collector, config.Opts.CollectorAddress)
	if err != nil {
		log.Fatal().Err(err).Msg("could not find the collector binary")
	}
	c.collector = collector

	log.Debug().Msgf("running the collector: %s...", collector.Name())
	err = collector.Start(ctx, c.collectorStdout)
	if err != nil {
		log.Fatal().Err(err).Msg("could not start up the collector")
		if c.collectorStdout != nil {
			err := c.collectorStdout.Close()
			if err != nil {
				log.Error().Err(err).Msg("could not close the collector's log file")
			}
		}
	}

	go func() {
		log.Debug().Msg("waiting for the collector...")
		err, terminated := collector.Wait()
		if !terminated {
			log.Error().Err(err).Msg("collector terminated early.")
			return
		}
		log.Debug().Msg("collector has terminated successfully.")
	}()

	runningSpecs := map[string]*config.ServiceSpec{}

	for name, spec := range c.projectSpec.ServiceSpecs() {
		arguments := strings.Split(spec.Command, " ")
		if len(arguments) < 1 {
			log.Error().Msgf("invalid command for the project: %s", name)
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

		err = service.Start(ctx)
		if err != nil {
			log.Error().Err(err).Msgf("could not start service: %s", name)
		}
		go func() {
			service.Wait()
		}()
	}

	c.runningSpec = config.ProjectSpecFromServices(c.projectSpec.Root(), c.projectSpec.Environment, runningSpecs)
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
// Stop the process with the cancellable context provided as input to this method.
func (s *Service) Start(ctx context.Context) error {
	/// TODO: how do I track the crashed status?
	err := s.binary.Start(ctx)
	return err
}

// Wait waits for the service to finish and clears up the resources. Wait() blocks the execution.
func (s *Service) Wait() {
	log.Debug().Msg("waiting for the service to finish...")
	err, terminated := s.binary.Wait()
	if err != nil && !terminated {
		log.Warn().Err(err).Msg("could not wait for service")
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
