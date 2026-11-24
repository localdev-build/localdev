package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseProjectfileSimpleMapOfServices(t *testing.T) {
	data := `
services:
  a:
    command: foo
    env:
       ENV_VAR_A: goo
  b:
    command: bar
    env:
       ENV_VAR_B: bar
`

	project, err := parseProjectfile([]byte(data))
	require.NoError(t, err)

	specA, ok := project.mapOfServices["a"]
	require.True(t, ok)
	assert.Equal(t, "a", specA.Name)
	assert.Equal(t, "foo", specA.Command)
	assert.Equal(t, map[string]string{"ENV_VAR_A": "goo"}, specA.Environment)

	specB, ok := project.mapOfServices["b"]
	require.True(t, ok)
	assert.Equal(t, "bar", specB.Command)
	assert.Equal(t, map[string]string{"ENV_VAR_B": "bar"}, specB.Environment)

	assert.Equal(t, CollectorSpec{Receivers: DefaultReceiverPorts}, project.Collector)
}

func TestParseProjectfileReadsEverySection(t *testing.T) {
	data := `
env:
    SHARED: "1"
store:
    logs: 10
collector:
    command: ./my-collector --feature-gates=x
    receivers:
        grpc: 5998
        http: "5999"
services:
    api:
        command: ./api "hello world"
    worker: &worker
        command: ./worker
    copy: *worker
    nothing:
x-unused:
    note: keys starting with x- are ignored
`
	project, err := parseProjectfile([]byte(data))
	require.NoError(t, err)

	assert.Equal(t, CollectorSpec{
		Command:   "./my-collector --feature-gates=x",
		Receivers: CollectorReceivers{Grpc: "5998", Http: "5999"},
	}, project.Collector)
	assert.Equal(t, map[string]string{"SHARED": "1"}, project.Environment)
	assert.Equal(t, `./api "hello world"`, project.mapOfServices["api"].Command)
	assert.Equal(t, "./worker", project.mapOfServices["copy"].Command, "aliases are followed")
	assert.Equal(t, "", project.mapOfServices["nothing"].Command, "a service without a command is kept, and fails at start")
	require.NotNil(t, project.storeSizes.Logs)
	assert.EqualValues(t, 10, *project.storeSizes.Logs)
}

func TestParseProjectfileRefusesWhatItCantRun(t *testing.T) {
	for name, tc := range map[string]struct{ data, want string }{
		"empty file":          {"", "the Projectfile is empty"},
		"only a comment":      {"# nothing\n", "the Projectfile is empty"},
		"not a mapping":       {"- a\n- b\n", "line 1: the Projectfile must be a mapping with a services section"},
		"invalid YAML":        {"services:\n  a: [\n", "could not parse the Projectfile"},
		"duplicate service":   {"services:\n  a:\n    command: x\n  a:\n    command: y\n", "line 4: services.a is already set on line 2"},
		"no services":         {"env:\n    A: b\n", "the Projectfile has no services section"},
		"old binaries key":    {"binaries:\n    a:\n        command: x\n", "line 1: binaries is now called services"},
		"project key":         {"project: x\nservices:\n    a:\n        command: x\n", "line 1: unknown setting project: a Projectfile can have services, env, collector and store (and x-… keys for YAML anchors)"},
		"duplicate section":   {"services:\n    a:\n        command: x\nservices:\n    b:\n        command: y\n", "line 4: services is already set on line 1"},
		"duplicate setting":   {"services:\n    a:\n        command: x\n        command: y\n", "line 4: services.a.command is already set on line 3"},
		"misspelled section":  {"service:\n    a:\n        command: x\n", "line 1: unknown setting service:"},
		"services as a list":  {"services:\n    - a\n    - b\n", "line 2: services must map each service's name to its settings, not be a list"},
		"services is empty":   {"services:\n", "line 1: services is empty"},
		"services is {}":      {"services: {}\n", "line 1: services is empty"},
		"services is text":    {"services: api\n", "line 1: services must map each service's name to its settings"},
		"service is text":     {"services:\n    api: ./main\n", "line 2: services.api must be a mapping with a command"},
		"service is a list":   {"services:\n    api: [./main]\n", "line 2: services.api must be a mapping with a command"},
		"unknown service key": {"services:\n    api:\n        command: x\n        port: 80\n", "line 4: unknown setting services.api.port: services.api can have command and env"},
		"command is a list":   {"services:\n    api:\n        command: [./main, -v]\n", "line 3: services.api.command must be a single line of text"},
		"command needs shell": {"services:\n    api:\n        command: ./main > out.log\n", `line 3: services.api.command: invalid command: ">" is shell syntax`},
		"unclosed quote":      {"services:\n    api:\n        command: ./main \"a\n", `line 3: services.api.command: invalid command: a double quote (") isn't closed`},
		"path in name":        {"services:\n    ../escape:\n        command: x\n", `line 2: "../escape" can't be a service name`},
		"dot name":            {"services:\n    ..:\n        command: x\n", `line 2: ".." can't be a service name`},
		"empty name":          {"services:\n    \"\":\n        command: x\n", "line 2: a service name can't be empty"},
		"mapping as name":     {"services:\n    ? [a]\n    : {command: x}\n", "line 2: a service name must be text"},
		"collector is text":   {"collector: x\nservices:\n    a:\n        command: x\n", "line 1: collector must be a mapping"},
		"unknown collector":   {"collector:\n    path: x\nservices:\n    a:\n        command: x\n", "line 2: unknown setting collector.path: collector can have command and receivers"},
		"collector command":   {"collector:\n    command: ./c | tee\nservices:\n    a:\n        command: x\n", `line 2: collector.command: invalid command: "|" is shell syntax`},
		"receivers is text":   {"collector:\n    receivers: 4998\nservices:\n    a:\n        command: x\n", "line 2: collector.receivers must be a mapping"},
		"unknown receiver":    {"collector:\n    receivers:\n        udp: 1\nservices:\n    a:\n        command: x\n", "line 3: unknown setting collector.receivers.udp"},
		"port is text":        {"collector:\n    receivers:\n        grpc: abc\nservices:\n    a:\n        command: x\n", "line 3: collector.receivers.grpc must be a port number from 1 to 65535"},
		"port too large":      {"collector:\n    receivers:\n        http: 70000\nservices:\n    a:\n        command: x\n", "line 3: collector.receivers.http must be a port number"},
		"port zero":           {"collector:\n    receivers:\n        grpc: 0\nservices:\n    a:\n        command: x\n", "line 3: collector.receivers.grpc must be a port number"},
		"same ports":          {"collector:\n    receivers:\n        grpc: 4999\nservices:\n    a:\n        command: x\n", "grpc and http can't both use port 4999"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseProjectfile([]byte(tc.data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// The example projects in tests/ must stay valid as the checks get stricter.
func TestExampleProjectfilesAreValid(t *testing.T) {
	paths, err := filepath.Glob("../../tests/*/Projectfile")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			spec, err := ReadProjectfile(path)
			require.NoError(t, err)
			for name, service := range spec.ServiceSpecs() {
				command, err := SplitCommand(service.Command)
				require.NoError(t, err, name)
				assert.NotEmpty(t, command, name)
			}
		})
	}
}
