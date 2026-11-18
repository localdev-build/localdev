package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrInvalidEnvironment is returned for an environment variable a process can't be given.
var ErrInvalidEnvironment = errors.New("invalid environment variable")

// protectedVariables decide which code a process runs: they point it at other programs and
// libraries, or make a runtime load extra code at startup. They can't be set through localdev;
// a value in the environment localdev itself was started with still reaches the services.
var protectedVariables = []string{
	// Finding programs and shared libraries.
	"PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "LD_ORIGIN_PATH",
	// glibc: shared libraries for character set conversion, and its internal settings.
	"GCONV_PATH", "GLIBC_TUNABLES",
	// OpenSSL: configuration that can load libraries, and where engines and providers are found.
	"OPENSSL_CONF", "OPENSSL_ENGINES", "OPENSSL_MODULES",
	// Language runtimes.
	"NODE_OPTIONS", "NODE_PATH",
	"PYTHONPATH", "PYTHONHOME", "PYTHONSTARTUP",
	"PERL5OPT", "PERL5LIB", "PERLLIB",
	"RUBYOPT", "RUBYLIB",
	"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "_JAVA_OPTIONS",
	// Shell startup files.
	"BASH_ENV", "ENV",
}

// protectedVariablePrefix covers every setting of macOS's dynamic linker.
const protectedVariablePrefix = "DYLD_"

// isProtectedVariable reports a variable that can't be set through localdev. Names are
// case-sensitive, like the variables themselves: "path" is an ordinary variable.
func isProtectedVariable(name string) bool {
	return strings.HasPrefix(name, protectedVariablePrefix) || slices.Contains(protectedVariables, name)
}

// ProjectEnvironment holds the environment variables as the Projectfile defines them, without the
// defaults localdev adds when it starts a service (OTEL_EXPORTER_OTLP_ENDPOINT, …).
type ProjectEnvironment struct {
	// Shared is the top-level env, given to every service.
	Shared map[string]string
	// Services is the env of each service, by service name.
	Services map[string]map[string]string
}

// Clone returns a copy that shares nothing with e.
func (e ProjectEnvironment) Clone() ProjectEnvironment {
	result := ProjectEnvironment{
		Shared:   cloneEnvironment(e.Shared),
		Services: make(map[string]map[string]string, len(e.Services)),
	}
	for name, env := range e.Services {
		result.Services[name] = cloneEnvironment(env)
	}
	return result
}

func cloneEnvironment(env map[string]string) map[string]string {
	result := make(map[string]string, len(env))
	maps.Copy(result, env)
	return result
}

// ValidateEnvironment rejects variables that can't be passed to a process, or that localdev
// doesn't allow to be set.
func ValidateEnvironment(env map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(env)) {
		switch {
		case strings.TrimSpace(name) == "":
			return fmt.Errorf("%w: the name is empty", ErrInvalidEnvironment)
		case strings.Contains(name, "="):
			return fmt.Errorf("%w: the name %q contains \"=\"", ErrInvalidEnvironment, name)
		case strings.ContainsRune(name, 0):
			return fmt.Errorf("%w: the name %q contains a NUL character", ErrInvalidEnvironment, name)
		case isProtectedVariable(name):
			return fmt.Errorf("%w: %s can't be set in localdev because it changes which code a service runs; set it in the shell that starts ldev instead", ErrInvalidEnvironment, name)
		case strings.ContainsRune(env[name], 0):
			return fmt.Errorf("%w: the value of %q contains a NUL character", ErrInvalidEnvironment, name)
		}
	}
	return nil
}

// validate reports the first variable of the Projectfile that ValidateEnvironment rejects, and
// where it is defined.
func (e ProjectEnvironment) validate() error {
	if err := ValidateEnvironment(e.Shared); err != nil {
		return fmt.Errorf("env: %w", err)
	}
	for _, name := range slices.Sorted(maps.Keys(e.Services)) {
		if err := ValidateEnvironment(e.Services[name]); err != nil {
			return fmt.Errorf("services.%s.env: %w", name, err)
		}
	}
	return nil
}

// readEnvironment returns the environment variables of a Projectfile. Values are the text written
// in the file: `PORT: 10001` is "10001", `DEBUG: yes` is "yes" and `RATIO: 1.10` is "1.10".
func readEnvironment(contents []byte) (ProjectEnvironment, error) {
	result := ProjectEnvironment{Shared: map[string]string{}, Services: map[string]map[string]string{}}
	root, err := projectfileRoot(contents)
	if err != nil || root == nil {
		return result, err
	}

	if _, env := mappingEntry(root, "env"); env != nil {
		if result.Shared, err = scalarEnvironment(env, "env"); err != nil {
			return result, err
		}
	}
	_, services := mappingEntry(root, "services")
	if services = resolveAlias(services); services == nil || services.Kind != yaml.MappingNode {
		return result, nil
	}
	for i := 0; i+1 < len(services.Content); i += 2 {
		name := services.Content[i].Value
		result.Services[name] = map[string]string{}
		service := resolveAlias(services.Content[i+1])
		if service.Kind != yaml.MappingNode {
			continue
		}
		if _, env := mappingEntry(service, "env"); env != nil {
			scope := fmt.Sprintf("services.%s.env", name)
			if result.Services[name], err = scalarEnvironment(env, scope); err != nil {
				return result, err
			}
		}
	}
	return result, nil
}

// scalarEnvironment reads an env mapping, following YAML aliases and merge keys.
func scalarEnvironment(node *yaml.Node, scope string) (map[string]string, error) {
	result := map[string]string{}
	node = resolveAlias(node)
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return result, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s must be a mapping of names to values", scope)
	}

	var entries map[string]yaml.Node
	if err := node.Decode(&entries); err != nil {
		return nil, fmt.Errorf("could not read %s: %w", scope, err)
	}
	for name, entry := range entries {
		value := resolveAlias(&entry)
		if value.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("%s.%s must be a single value", scope, name)
		}
		if value.Tag != "!!null" {
			result[name] = value.Value
		} else {
			result[name] = ""
		}
	}
	return result, nil
}

// projectfileRoot returns the top-level mapping of a Projectfile, or nil if there is none.
func projectfileRoot(contents []byte) (*yaml.Node, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return nil, fmt.Errorf("could not parse the Projectfile: %w", err)
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) == 0 {
		return nil, nil
	}
	root := resolveAlias(document.Content[0])
	if root.Kind != yaml.MappingNode {
		return nil, nil
	}
	return root, nil
}

// mappingEntry returns the key and value nodes of an entry, or nil if the mapping doesn't have it.
func mappingEntry(mapping *yaml.Node, name string) (key, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == name {
			return mapping.Content[i], mapping.Content[i+1]
		}
	}
	return nil, nil
}

func resolveAlias(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}
