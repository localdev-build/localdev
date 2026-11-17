package project

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
	return c.runningSpec
}

// TODO: think this solution through
type collectorTemplateVariables struct {
	GRPC_RECEIVER_PORT    string
	HTTP_RECEIVER_PORT    string
	OTEL_SERVER_ADDRESS   string
	OTLP_EXPORTER_ADDRESS string
}

// Start stats the Collector. Optionally, if logFile is provided, the output of from the collector will be
// stored in the logFile.
func (c *Collector) Start(ctx context.Context, logFile *os.File) error {
	collectorSpec := &config.ServiceSpec{
		Name:        "__collector__",
		Command:     c.collectorPath + " " + strings.Join(c.collectorArgs, " "),
		Environment: map[string]string{}, /// TODO: Collector env spec.
	}
	c.cmd = NewBinary(c.root, collectorSpec, nil, logFile)
	c.logFile = logFile
	c.runningSpec.Status = RunningState
	return c.cmd.Start(ctx)
}

// Wait awaits the end of the execution of a collector.
func (c *Collector) Wait() (error, bool) {
	log.Debug().Msg("waiting for collector to finish...")
	res, ok := c.cmd.Wait()
	if !ok {
		c.runningSpec.Status = CrashedState
	}

	return res, ok
}

// ProcessID returns the ID of the collector.
func (c *Collector) ProcessID() int {
	pid, _ := c.cmd.ProcessID()
	return pid
}

// New creates a new instance of Collector.
func NewCollector(spec config.CollectorSpec, serverPort string) (*Collector, error) {
	localdevDirectory := filepath.Dir(os.Args[0])
	collectorName := filepath.Join(localdevDirectory, localdevCollectorName)
	collectorArgs := []string{}
	if spec.Command != "" {
		customCollector := strings.Split(spec.Command, " ")
		collectorName = customCollector[0]
		collectorArgs = customCollector[1:]
	}

	path, err := exec.LookPath(collectorName)
	if err != nil {
		return nil, err
	}
	log.Debug().Msgf("found collector: %s", path)

	temp, err := os.CreateTemp("", "localdevcollector-config")
	if err != nil {
		return nil, err
	}
	log.Debug().Msgf("created collector config file: %s", temp.Name())
	collectorArgs = append(collectorArgs, "--config="+temp.Name())
	variables := collectorTemplateVariables{
		GRPC_RECEIVER_PORT:    spec.Receivers.Grpc,
		HTTP_RECEIVER_PORT:    spec.Receivers.Http,
		OTLP_EXPORTER_ADDRESS: serverPort,
		OTEL_SERVER_ADDRESS:   "localhost:5001",
	}

	tmpl, err := template.New("projectfile").Parse(collectorConfigFileContent)
	if err != nil {
		return nil, err
	}

	templateBuffer := bytes.NewBuffer([]byte{})
	err = tmpl.Execute(templateBuffer, variables)
	if err != nil {
		return nil, err
	}

	_, err = io.WriteString(temp, templateBuffer.String())
	if err != nil {
		return nil, fmt.Errorf("could not create collector's config: %w", err)
	}

	return &Collector{
		collectorPath: path,
		collectorArgs: collectorArgs,
		configFile:    temp,

		runningSpec: CollectorSpec{
			BinaryPath: path,
			Arguments:  collectorArgs,
			Env: map[string]string{
				"GRPC_RECEIVER_PORT":    spec.Receivers.Grpc,
				"HTTP_RECEIVER_PORT":    spec.Receivers.Http,
				"OTLP_EXPORTER_ADDRESS": serverPort,
				"OTEL_SERVER_ADDRESS":   "localhost:5001",
			},
			CollectorConfig: temp.Name(),
			Status:          StoppedState,
		},
	}, nil
}
