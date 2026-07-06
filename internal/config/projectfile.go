package config

import (
	"errors"
	"fmt"
	"os"
	"path"

	"github.com/mitchellh/mapstructure"
	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v2"
)

// ProjectSpec is the top-level YAML specification of the Projectfile.
// It can contain two variants, the first is just a list of subdirectories in which
// every service has its own Projectfile, or the services are outlined in one Projectfile.
// It is not valid document which can contain both.
type ProjectSpec struct {
	root string // the path to the Projectfile

	// Services
	Services    any               `yaml:"services"`
	Collector   CollectorSpec     `yaml:"collector,omitempty"`
	Project     any               `yaml:"project"`
	Environment map[string]string `yaml:"env,omitempty"`

	listOfServices []string
	mapOfServices  map[string]*ServiceSpec
}

// ProjectSpecFromServices creates a new instance of a ProjectSpec
func ProjectSpecFromServices(root string, projectEnv map[string]string, services map[string]*ServiceSpec) *ProjectSpec {
	return &ProjectSpec{root: root, Environment: projectEnv, mapOfServices: services}
}

// Root returns the root directory of the Projectfile
func (s *ProjectSpec) Root() string {
	return s.root
}

// ServiceSpecs returns a parsed and processed map of services which are outlined in the Projectfile.
func (s *ProjectSpec) ServiceSpecs() map[string]*ServiceSpec {
	return s.mapOfServices
}

// ServiceSpec outlines the details for the services.
type ServiceSpec struct {
	file        string            // the path to the service's Projectfile
	Name        string            `mapstructure:"name"`
	Command     string            `mapstructure:"command"`
	Environment map[string]string `mapstructure:"env"`
}

// CollectorSpec outlines the details for the collector.
type CollectorSpec struct {
	Command   string `yaml:"command"`
	Receivers struct {
		Grpc string `yaml:"grpc"`
		Http string `yaml:"http"`
	} `yaml:"receivers"`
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

	log.Debug().Msgf("Projectfile parsed: %s", filepath)

	fillDefaults(project)
	return project, nil
}

func fillDefaults(spec *ProjectSpec) {
	spec.Collector.Receivers.Grpc = "4998"
	spec.Collector.Receivers.Http = "4999"
}

// parseProjectfile expects input in a valid YAML format.
func parseProjectfile(contents []byte) (*ProjectSpec, error) {
	project := &ProjectSpec{}
	if err := yaml.Unmarshal(contents, project); err != nil {
		return nil, fmt.Errorf("could not unmarshal Projectfile: %w", err)
	}

	switch project.Services.(type) {
	case []any:
		result := []string{}
		m := project.Services.([]any)
		for _, val := range m {
			result = append(result, val.(string))
		}
		if len(result) != 0 {
			project.listOfServices = result
		}

	case map[string]any:
		result := map[string]*ServiceSpec{}
		m, ok := project.Services.(map[string]any)
		if !ok {
			return nil, errors.New("could not convert interface to map[string]any")
		}
		for serviceName, val := range m {
			serviceSpec := &ServiceSpec{}
			mapstructure.Decode(val, &serviceSpec)
			result[serviceName] = serviceSpec
		}

		if len(result) != 0 {
			project.mapOfServices = result
		}

	case map[any]any:
		result := map[string]*ServiceSpec{}
		m, ok := project.Services.(map[any]any)
		if !ok {
			return nil, errors.New("could not convert interface to map[any]any")
		}
		for k, v := range m {
			name, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("could not convert interface to string: %T", k)
			}
			serviceSpec := &ServiceSpec{}
			mapstructure.Decode(v, &serviceSpec)
			result[name] = serviceSpec
		}
		if len(result) != 0 {
			project.mapOfServices = result
		}

	default:
		return nil, fmt.Errorf("invalid type in the Projectfile: %T", project.Services)
	}

	return project, nil
}
