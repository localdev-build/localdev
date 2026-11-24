package project

import (
	"os"
	"testing"

	"github.com/localdev-build/localdev/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestCollectorConfigUsesTheConfiguredPortsAndAddress(t *testing.T) {
	spec := config.CollectorSpec{
		Command:   `/bin/echo "custom collector" --flag`,
		Receivers: config.CollectorReceivers{Grpc: "5998", Http: "5999"},
	}
	collector, err := NewCollector(spec, "0.0.0.0:51000")
	require.NoError(t, err)
	t.Cleanup(func() { os.Remove(collector.configFile.Name()) })

	assert.Equal(t, "/bin/echo", collector.collectorPath)
	assert.Equal(t, []string{"custom collector", "--flag", "--config=" + collector.configFile.Name()}, collector.collectorArgs)

	contents, err := os.ReadFile(collector.configFile.Name())
	require.NoError(t, err)
	var generated struct {
		Receivers struct {
			OTLP struct {
				Protocols struct {
					GRPC struct{ Endpoint string } `yaml:"grpc"`
					HTTP struct{ Endpoint string } `yaml:"http"`
				}
			} `yaml:"otlp"`
		}
		Exporters struct {
			OTLP struct{ Endpoint string } `yaml:"otlp_grpc"`
		}
	}
	require.NoError(t, yaml.Unmarshal(contents, &generated))
	assert.Equal(t, "localhost:5998", generated.Receivers.OTLP.Protocols.GRPC.Endpoint)
	assert.Equal(t, "localhost:5999", generated.Receivers.OTLP.Protocols.HTTP.Endpoint)
	assert.Equal(t, "localhost:51000", generated.Exporters.OTLP.Endpoint, "a listener on every interface is reached through localhost")
	assert.NotContains(t, string(contents), "4998")
	assert.NotContains(t, string(contents), "4999")
	assert.NotContains(t, string(contents), "50000")
}

func TestCollectorRefusesAnInvalidCommand(t *testing.T) {
	_, err := NewCollector(config.CollectorSpec{Command: "./collector | tee"}, "localhost:50000")
	assert.ErrorIs(t, err, config.ErrInvalidCommand)
}

func TestDialAddress(t *testing.T) {
	for listen, want := range map[string]string{
		"localhost:50000": "localhost:50000",
		"127.0.0.1:50000": "127.0.0.1:50000",
		"0.0.0.0:50000":   "localhost:50000",
		"[::]:50000":      "localhost:50000",
		":50000":          "localhost:50000",
		"myhost:50000":    "myhost:50000",
	} {
		assert.Equal(t, want, dialAddress(listen), listen)
	}
}
