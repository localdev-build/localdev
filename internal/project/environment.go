package project

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/localdev-build/localdev/internal/config"
)

var (
	// ErrServiceRestarting is returned while the service is already being restarted.
	ErrServiceRestarting = errors.New("the service is already restarting")
	// ErrShuttingDown is returned once localdev has started stopping the project.
	ErrShuttingDown = errors.New("localdev is shutting down")
)

const (
	// restartGrace is how long a service gets to exit after SIGTERM before it is killed.
	restartGrace = 5 * time.Second
	// maxPastRuns bounds how many ended runs are remembered per service.
	maxPastRuns = 32
)

// EnvironmentState is the environment being edited, compared with what is saved and running.
type EnvironmentState struct {
	// ProjectfilePath is the file the edits are saved to.
	ProjectfilePath string
	// Shared is the edited top-level env; SharedUnsaved is set if it differs from the Projectfile.
	Shared        map[string]string
	SharedUnsaved bool
	Services      map[string]ServiceEnvironment
}

// ServiceEnvironment is the environment of one service.
type ServiceEnvironment struct {
	// Edited is the service's own env, without the shared variables and localdev's defaults.
	Edited map[string]string
	// Running is everything the current process was started with.
	Running map[string]string
	// Unsaved is set if Edited differs from the Projectfile.
	Unsaved bool
	// RestartPending is set if the service would start with a different environment now.
	RestartPending bool
}

// UnsavedChanges reports whether any edit isn't in the Projectfile yet.
func (s EnvironmentState) UnsavedChanges() bool {
	if s.SharedUnsaved {
		return true
	}
	for _, service := range s.Services {
		if service.Unsaved {
			return true
		}
	}
	return false
}

// EnvironmentState returns a snapshot of the edited, saved and running environments.
func (c *Curator) EnvironmentState() EnvironmentState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	edited := c.editedEnvironment.Clone()
	state := EnvironmentState{
		ProjectfilePath: c.projectSpec.Path(),
		Shared:          edited.Shared,
		SharedUnsaved:   !maps.Equal(edited.Shared, c.savedEnvironment.Shared),
		Services:        make(map[string]ServiceEnvironment, len(c.project)),
	}
	for name, service := range c.project {
		running := service.runningSpec.Environment
		state.Services[name] = ServiceEnvironment{
			Edited:         edited.Services[name],
			Running:        maps.Clone(running),
			Unsaved:        !maps.Equal(edited.Services[name], c.savedEnvironment.Services[name]),
			RestartPending: !maps.Equal(c.serviceRunSpec(name).Environment, running),
		}
	}
	return state
}

// SetSharedEnvironment replaces the edited top-level env. Running services keep their environment
// until they are restarted, and the Projectfile is only written by SaveEnvironment.
func (c *Curator) SetSharedEnvironment(env map[string]string) error {
	if err := config.ValidateEnvironment(env); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.editedEnvironment.Shared = maps.Clone(env)
	return nil
}

// SetServiceEnvironment replaces the edited env of a service; see SetSharedEnvironment.
func (c *Curator) SetServiceEnvironment(name string, env map[string]string) error {
	if err := config.ValidateEnvironment(env); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.projectSpec.ServiceSpecs()[name]; !ok {
		return fmt.Errorf("%w %q", ErrUnknownService, name)
	}
	c.editedEnvironment.Services[name] = maps.Clone(env)
	return nil
}

// SaveEnvironment writes the edits to the Projectfile. It returns config.ErrProjectfileChanged,
// and writes nothing, if the file was changed by something else since localdev read it.
func (c *Curator) SaveEnvironment() error {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()

	c.mu.RLock()
	desired, revision := c.editedEnvironment.Clone(), c.projectfileRevision
	unchanged := maps.Equal(desired.Shared, c.savedEnvironment.Shared) &&
		maps.EqualFunc(desired.Services, c.savedEnvironment.Services, func(a, b map[string]string) bool { return maps.Equal(a, b) })
	c.mu.RUnlock()
	if unchanged {
		return nil
	}

	revision, err := config.WriteProjectEnvironment(c.projectSpec.Path(), desired, revision)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.savedEnvironment, c.projectfileRevision = desired, revision
	return nil
}

// DiscardEnvironmentChanges drops the edits and reads the environment from the Projectfile again,
// including changes made to the file since localdev read it. Services defined in the file after
// localdev started are ignored until localdev is started again.
func (c *Curator) DiscardEnvironmentChanges() error {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()

	spec, err := config.ReadProjectfile(c.projectSpec.Path())
	if err != nil {
		return err
	}
	fromFile := spec.ProjectEnvironment()
	environment := config.ProjectEnvironment{Shared: fromFile.Shared, Services: map[string]map[string]string{}}
	for name := range c.projectSpec.ServiceSpecs() {
		environment.Services[name] = fromFile.Services[name]
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.editedEnvironment, c.savedEnvironment = environment.Clone(), environment.Clone()
	c.projectfileRevision = spec.Revision()
	return nil
}

// RestartService stops a service, if it is running, and starts it with the current environment.
// It returns the status of the new process: a service that can't start is reported as failed.
func (c *Curator) RestartService(name string) (BinaryStatus, error) {
	c.mu.Lock()
	previous, ok := c.project[name]
	switch {
	case c.shuttingDown:
		c.mu.Unlock()
		return BinaryStatus{}, ErrShuttingDown
	case !ok:
		c.mu.Unlock()
		return BinaryStatus{}, fmt.Errorf("%w %q", ErrUnknownService, name)
	}
	if _, busy := c.restarting[name]; busy {
		c.mu.Unlock()
		return BinaryStatus{}, fmt.Errorf("%w: %s", ErrServiceRestarting, name)
	}
	c.restarting[name] = struct{}{}
	c.mu.Unlock()

	previous.binary.Stop(restartGrace, nil)
	if pid, err := previous.binary.ProcessID(); err == nil {
		c.processGuard.Unregister(pid)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.restarting, name)
	if c.shuttingDown {
		return BinaryStatus{}, ErrShuttingDown
	}

	c.pastRuns[name] = append(c.pastRuns[name], previous.binary.Status())
	if excess := len(c.pastRuns[name]) - maxPastRuns; excess > 0 {
		c.pastRuns[name] = slices.Delete(c.pastRuns[name], 0, excess)
	}

	spec := c.serviceRunSpec(name)
	service := c.startService(name, spec)
	c.project[name] = service
	// Copied: ProjectSpec hands the current specification to readers outside the lock.
	specs := maps.Clone(c.runningSpec.ServiceSpecs())
	specs[name] = spec
	c.runningSpec = config.ProjectSpecFromServices(c.projectSpec.Root(), c.editedEnvironment.Shared, specs)
	return service.binary.Status(), nil
}

// RestartAllServices restarts every service at once. Services already restarting are left to it.
func (c *Curator) RestartAllServices() error {
	c.mu.RLock()
	names := slices.Collect(maps.Keys(c.project))
	c.mu.RUnlock()

	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			if _, err := c.RestartService(name); !errors.Is(err, ErrServiceRestarting) {
				errs[i] = err
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// PastServiceRuns returns how the earlier runs of restarted services ended, by service name.
func (c *Curator) PastServiceRuns() map[string][]BinaryStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string][]BinaryStatus, len(c.pastRuns))
	for name, runs := range c.pastRuns {
		result[name] = slices.Clone(runs)
	}
	return result
}
