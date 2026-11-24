package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/rs/zerolog/log"
	"go.yaml.in/yaml/v3"
)

// DefaultReceiverPorts are the ports the collector receives OTLP on, unless the Projectfile sets
// collector.receivers.
var DefaultReceiverPorts = CollectorReceivers{Grpc: "4998", Http: "4999"}

// ProjectSpec is what a Projectfile describes.
type ProjectSpec struct {
	root     string // the directory of the Projectfile
	path     string // the path to the Projectfile
	revision ProjectfileRevision

	Collector   CollectorSpec
	Environment map[string]string

	mapOfServices map[string]*ServiceSpec
	storeSizes    StoreSizeOverrides
}

// ProjectSpecFromServices creates a new instance of a ProjectSpec
func ProjectSpecFromServices(root string, projectEnv map[string]string, services map[string]*ServiceSpec) *ProjectSpec {
	return &ProjectSpec{root: root, Environment: projectEnv, mapOfServices: services}
}

// Root returns the root directory of the Projectfile
func (s *ProjectSpec) Root() string {
	return s.root
}

// Path returns the path to the Projectfile.
func (s *ProjectSpec) Path() string {
	return s.path
}

// StoreSizes returns the store sizes the Projectfile sets; the others are nil.
func (s *ProjectSpec) StoreSizes() StoreSizeOverrides {
	return s.storeSizes
}

// Revision identifies the contents of the Projectfile this specification was read from.
func (s *ProjectSpec) Revision() ProjectfileRevision {
	return s.revision
}

// ProjectEnvironment returns a copy of the environment variables the Projectfile defines.
func (s *ProjectSpec) ProjectEnvironment() ProjectEnvironment {
	result := ProjectEnvironment{Shared: cloneEnvironment(s.Environment), Services: map[string]map[string]string{}}
	for name, spec := range s.mapOfServices {
		result.Services[name] = cloneEnvironment(spec.Environment)
	}
	return result
}

// ServiceSpecs returns a parsed and processed map of services which are outlined in the Projectfile.
func (s *ProjectSpec) ServiceSpecs() map[string]*ServiceSpec {
	return s.mapOfServices
}

// ServiceSpec outlines the details for the services.
type ServiceSpec struct {
	Name string
	// Command is the command as written in the Projectfile; SplitCommand turns it into the
	// program and its arguments. Empty if the Projectfile gives none: the service then shows as
	// failed instead of stopping ldev.
	Command     string
	Environment map[string]string
}

// CollectorSpec outlines the details for the collector.
type CollectorSpec struct {
	// Command runs a custom collector instead of localdevcollector; empty for the default.
	Command   string
	Receivers CollectorReceivers
}

// CollectorReceivers are the ports, on localhost, the collector receives OTLP on.
type CollectorReceivers struct {
	Grpc string
	Http string
}

// ReadProjectfile reads the Projectfile from the given filepath.
func ReadProjectfile(filepath string) (*ProjectSpec, error) {
	content, err := os.ReadFile(filepath)
	if err != nil {
		return nil, err
	}
	project, err := parseProjectfile(content)
	if err != nil {
		return nil, err
	}
	project.root = path.Dir(filepath)
	project.path = filepath
	project.revision = sha256.Sum256(content)

	log.Debug().Msgf("Projectfile parsed: %s", filepath)
	return project, nil
}

// The settings each part of a Projectfile can have. Anything else is refused, so a misspelled
// setting isn't silently ignored.
var (
	projectfileSettings = []string{"services", "env", "collector", "store"}
	serviceSettings     = []string{"command", "env"}
	collectorSettings   = []string{"command", "receivers"}
	receiverSettings    = []string{"grpc", "http"}
)

const projectfileExample = `

services:
    api:
        command: ./api/main`

// parseProjectfile reads and checks a Projectfile. Errors name the setting, and the line when
// there is one.
func parseProjectfile(contents []byte) (*ProjectSpec, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return nil, fmt.Errorf("could not parse the Projectfile: %w", err)
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) == 0 {
		return nil, errors.New("the Projectfile is empty; it needs at least one service, e.g." + projectfileExample)
	}
	root := resolveAlias(document.Content[0])
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: the Projectfile must be a mapping with a services section, e.g.%s", root.Line, projectfileExample)
	}
	if err := checkSettings(root, "", projectfileSettings); err != nil {
		return nil, err
	}

	project := &ProjectSpec{}
	var err error
	if project.mapOfServices, err = readServices(root); err != nil {
		return nil, err
	}
	if project.Collector, err = readCollector(root); err != nil {
		return nil, err
	}

	// Read separately: decoding the services into strings drops values YAML sees as another type,
	// like `PORT: 10001` or `DEBUG: true`.
	environment, err := readEnvironment(contents)
	if err != nil {
		return nil, err
	}
	if err := environment.validate(); err != nil {
		return nil, err
	}
	project.Environment = environment.Shared
	for name, spec := range project.mapOfServices {
		spec.Environment = environment.Services[name]
	}

	if project.storeSizes, err = readStoreSizes(contents); err != nil {
		return nil, err
	}
	return project, nil
}

// readServices reads the services section, which must name at least one service.
func readServices(root *yaml.Node) (map[string]*ServiceSpec, error) {
	_, services := mappingEntry(root, "services")
	if services == nil {
		return nil, errors.New("the Projectfile has no services section; add one, e.g." + projectfileExample)
	}
	services = resolveAlias(services)
	switch {
	case services.Kind == yaml.SequenceNode:
		return nil, fmt.Errorf("line %d: services must map each service's name to its settings, not be a list, e.g.%s", services.Line, projectfileExample)
	case isNull(services) || services.Kind == yaml.MappingNode && len(services.Content) == 0:
		return nil, fmt.Errorf("line %d: services is empty; add at least one service, e.g.%s", services.Line, projectfileExample)
	case services.Kind != yaml.MappingNode:
		return nil, fmt.Errorf("line %d: services must map each service's name to its settings, e.g.%s", services.Line, projectfileExample)
	}

	if err := checkDuplicateKeys(services, "services"); err != nil {
		return nil, err
	}
	result := map[string]*ServiceSpec{}
	for i := 0; i+1 < len(services.Content); i += 2 {
		key, value := services.Content[i], resolveAlias(services.Content[i+1])
		if err := checkServiceName(key); err != nil {
			return nil, err
		}
		name := key.Value
		scope := "services." + name
		spec := &ServiceSpec{Name: name}
		result[name] = spec

		if isNull(value) {
			continue // no command: the service shows as failed
		}
		if value.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("line %d: %s must be a mapping with a command and, optionally, env", value.Line, scope)
		}
		if err := checkSettings(value, scope, serviceSettings); err != nil {
			return nil, err
		}
		command, err := readCommand(value, scope)
		if err != nil {
			return nil, err
		}
		spec.Command = command
	}
	return result, nil
}

// checkServiceName refuses names that can't be used: the name is part of the service's output
// file names, so it can't contain a path separator.
func checkServiceName(key *yaml.Node) error {
	if key.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: a service name must be text", key.Line)
	}
	name := key.Value
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("line %d: a service name can't be empty", key.Line)
	case name == "." || name == "..", strings.ContainsAny(name, "/\x00"):
		return fmt.Errorf("line %d: %q can't be a service name: it can't contain / or be . or ..", key.Line, name)
	}
	return nil
}

// readCommand returns the command of a service or the collector, checking that it can be run.
func readCommand(mapping *yaml.Node, scope string) (string, error) {
	_, node := mappingEntry(mapping, "command")
	node = resolveAlias(node)
	if node == nil || isNull(node) {
		return "", nil
	}
	if node.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("line %d: %s.command must be a single line of text, like ./main --port 8080", node.Line, scope)
	}
	if _, err := SplitCommand(node.Value); err != nil {
		return "", fmt.Errorf("line %d: %s.command: %w", node.Line, scope, err)
	}
	return node.Value, nil
}

// readCollector reads the optional collector section.
func readCollector(root *yaml.Node) (CollectorSpec, error) {
	result := CollectorSpec{Receivers: DefaultReceiverPorts}
	_, collector := mappingEntry(root, "collector")
	collector = resolveAlias(collector)
	if collector == nil || isNull(collector) {
		return result, nil
	}
	if collector.Kind != yaml.MappingNode {
		return result, fmt.Errorf("line %d: collector must be a mapping with command and/or receivers", collector.Line)
	}
	if err := checkSettings(collector, "collector", collectorSettings); err != nil {
		return result, err
	}
	var err error
	if result.Command, err = readCommand(collector, "collector"); err != nil {
		return result, err
	}

	_, receivers := mappingEntry(collector, "receivers")
	receivers = resolveAlias(receivers)
	if receivers == nil || isNull(receivers) {
		return result, nil
	}
	if receivers.Kind != yaml.MappingNode {
		return result, fmt.Errorf("line %d: collector.receivers must be a mapping with grpc and/or http ports", receivers.Line)
	}
	if err := checkSettings(receivers, "collector.receivers", receiverSettings); err != nil {
		return result, err
	}
	for _, receiver := range []struct {
		key  string
		port *string
	}{{"grpc", &result.Receivers.Grpc}, {"http", &result.Receivers.Http}} {
		_, node := mappingEntry(receivers, receiver.key)
		if node = resolveAlias(node); node == nil {
			continue
		}
		port, err := strconv.ParseUint(node.Value, 10, 16)
		if node.Kind != yaml.ScalarNode || err != nil || port == 0 {
			return result, fmt.Errorf("line %d: collector.receivers.%s must be a port number from 1 to 65535", node.Line, receiver.key)
		}
		*receiver.port = strconv.FormatUint(port, 10)
	}
	if result.Receivers.Grpc == result.Receivers.Http {
		return result, fmt.Errorf("collector.receivers: grpc and http can't both use port %s", result.Receivers.Grpc)
	}
	return result, nil
}

// extensionPrefix starts top-level keys that ldev ignores, as in Docker Compose. They hold YAML
// anchors that the rest of the file refers to, like `x-defaults: &defaults`.
const extensionPrefix = "x-"

// checkSettings refuses settings of a mapping that aren't in allowed, or are set twice. scope is
// where the mapping is, like services.api; empty for the top level.
func checkSettings(mapping *yaml.Node, scope string, allowed []string) error {
	if err := checkDuplicateKeys(mapping, scope); err != nil {
		return err
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		if key.Kind == yaml.ScalarNode && slices.Contains(allowed, key.Value) {
			continue
		}
		if scope == "" && key.Kind == yaml.ScalarNode && strings.HasPrefix(key.Value, extensionPrefix) {
			continue
		}
		if scope == "" && key.Value == "binaries" {
			return fmt.Errorf("line %d: binaries is now called services; rename it", key.Line)
		}
		if scope == "" {
			return fmt.Errorf("line %d: unknown setting %s: a Projectfile can have %s (and x-… keys for YAML anchors)",
				key.Line, key.Value, listOf(allowed))
		}
		return fmt.Errorf("line %d: unknown setting %s.%s: %s can have %s", key.Line, scope, key.Value, scope, listOf(allowed))
	}
	return nil
}

// checkDuplicateKeys refuses a key that appears twice in a mapping: YAML keeps only one of them.
func checkDuplicateKeys(mapping *yaml.Node, scope string) error {
	firstLine := map[string]int{}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		key := mapping.Content[i]
		if key.Kind != yaml.ScalarNode {
			continue
		}
		if line, ok := firstLine[key.Value]; ok {
			name := key.Value
			if scope != "" {
				name = scope + "." + key.Value
			}
			return fmt.Errorf("line %d: %s is already set on line %d", key.Line, name, line)
		}
		firstLine[key.Value] = key.Line
	}
	return nil
}

func isNull(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && node.ShortTag() == "!!null"
}

// listOf joins names into "a, b and c".
func listOf(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
