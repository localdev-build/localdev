package project

import (
	"bytes"
	_ "embed"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"
	"time"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/rs/zerolog/log"
)

// localdevCollectorName is the default name of the binary.
const localdevCollectorName = "localdevcollector"

//go:embed collector-config.template.yaml
var collectorConfigFileContent string

// CollectorSpec contains all the enriched information of the running collector.
type CollectorSpec struct {
	BinaryPath      string
	Arguments       []string
	Env             map[string]string
	CollectorConfig string
	Status          BinaryState
}

// Collector is responsible for collecting metrics, logs, and other data from the project. It will
// run a separate OTEL collector process for the entire project.
type Collector struct {
	root          string
	collectorPath string
	collectorArgs []string

	runningSpec CollectorSpec

	configFile, logFile *os.File
	cmd                 *Binary
}

// Name returns the path to the collector.
func (c *Collector) Name() string {
	return c.collectorPath
}

// Descriptor returns the formatted string how the collector is being spun up. Only for debugging purposes.
func (c *Collector) Descriptor() string {
	if c.cmd != nil {
		return c.cmd.String()
	}
	return ""
}

// RunningSpec returns the information about the currently running spec. This spec is slightly more
// enriched
func (c *Collector) RunningSpec() CollectorSpec {
	spec := c.runningSpec
	if c.cmd != nil {
		spec.Status = c.cmd.State()
	}
	return spec
}

// collectorTemplateVariables fill collector-config.template.yaml.
type collectorTemplateVariables struct {
	GRPC_RECEIVER_PORT    string
	HTTP_RECEIVER_PORT    string
	OTLP_EXPORTER_ADDRESS string // where ldev receives telemetry from the collector
}

// Start starts the Collector. Its output goes to logFile; nil discards it.
func (c *Collector) Start(logFile *os.File) error {
	command := append([]string{c.collectorPath}, c.collectorArgs...)
	c.cmd = NewBinary(c.root, command, nil, nil, logFile)
	c.logFile = logFile
	return c.cmd.Start()
}

// Wait awaits the end of the execution of a collector. It returns the exit error, and whether
// the exit was requested through Stop.
func (c *Collector) Wait() (error, bool) {
	log.Debug().Msg("waiting for collector to finish...")
	return c.cmd.Wait()
}

// Stop terminates the collector; see Binary.Stop.
func (c *Collector) Stop(grace time.Duration, force <-chan struct{}) {
	if c.cmd != nil {
		c.cmd.Stop(grace, force)
	}
}

// ProcessID returns the ID of the collector.
func (c *Collector) ProcessID() int {
	pid, _ := c.cmd.ProcessID()
	return pid
}

// NewCollector prepares the collector: localdevcollector, or the one the Projectfile names, with
// a generated config that receives OTLP on the receiver ports and exports it to telemetryAddress.
func NewCollector(spec config.CollectorSpec, telemetryAddress string) (*Collector, error) {
	var (
		path          string
		collectorArgs []string
		err           error
	)
	if spec.Command != "" {
		command, err := config.SplitCommand(spec.Command)
		if err != nil {
			return nil, fmt.Errorf("collector.command: %w", err)
		}
		collectorArgs = command[1:]
		path, err = exec.LookPath(command[0])
		if err != nil {
			return nil, fmt.Errorf("could not find the collector from the Projectfile (%q): %w", command[0], err)
		}
	} else {
		path, err = defaultCollectorPath()
		if err != nil {
			return nil, err
		}
	}
	log.Debug().Msgf("found collector: %s", path)

	variables := collectorTemplateVariables{
		GRPC_RECEIVER_PORT:    spec.Receivers.Grpc,
		HTTP_RECEIVER_PORT:    spec.Receivers.Http,
		OTLP_EXPORTER_ADDRESS: dialAddress(telemetryAddress),
	}
	var collectorConfig bytes.Buffer
	if err := collectorConfigTemplate.Execute(&collectorConfig, variables); err != nil {
		return nil, fmt.Errorf("could not create the collector's config: %w", err)
	}

	temp, err := os.CreateTemp("", "localdevcollector-config")
	if err != nil {
		return nil, err
	}
	log.Debug().Msgf("created collector config file: %s", temp.Name())
	if _, err := temp.Write(collectorConfig.Bytes()); err != nil {
		return nil, fmt.Errorf("could not create the collector's config: %w", err)
	}
	collectorArgs = append(collectorArgs, "--config="+temp.Name())

	return &Collector{
		collectorPath: path,
		collectorArgs: collectorArgs,
		configFile:    temp,

		runningSpec: CollectorSpec{
			BinaryPath: path,
			Arguments:  collectorArgs,
			Env: map[string]string{
				"GRPC_RECEIVER_PORT":    variables.GRPC_RECEIVER_PORT,
				"HTTP_RECEIVER_PORT":    variables.HTTP_RECEIVER_PORT,
				"OTLP_EXPORTER_ADDRESS": variables.OTLP_EXPORTER_ADDRESS,
			},
			CollectorConfig: temp.Name(),
			Status:          StoppedState,
		},
	}, nil
}

var collectorConfigTemplate = template.Must(template.New("collector-config").Option("missingkey=error").Parse(collectorConfigFileContent))

// dialAddress turns the address ldev listens on into one the collector can connect to: a listener
// on every interface (0.0.0.0:50000, :50000) is reached through localhost.
func dialAddress(listenAddress string) string {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return listenAddress
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}

// defaultCollectorPath finds localdevcollector next to the real ldev binary (following symlinks,
// e.g. Homebrew's bin/ldev -> Cellar/…/ldev), falling back to PATH.
func defaultCollectorPath() (string, error) {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		candidate := filepath.Join(filepath.Dir(exe), localdevCollectorName)
		if path, err := exec.LookPath(candidate); err == nil {
			return path, nil
		}
	}

	path, err := exec.LookPath(localdevCollectorName)
	if err != nil {
		return "", fmt.Errorf("could not find %s next to ldev or in PATH: %w", localdevCollectorName, err)
	}
	return path, nil
}
