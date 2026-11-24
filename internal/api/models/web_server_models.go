package models

import (
	"encoding/json"
	"net/http"
	"time"
)

type ErrorResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type BinaryResponse struct {
	Name        string    `json:"name"`
	CommandLine string    `json:"commandLine"`
	StartTime   time.Time `json:"startTime"`
}

type ProjectResponse struct {
	StartedAt time.Time `json:"startAt"`
	// Projectfile is the path "Save to Projectfile" writes to.
	Projectfile string `json:"projectfile"`
	// SharedEnvironment is the top-level env being edited; EnvironmentUnsaved is set if it differs
	// from the Projectfile.
	SharedEnvironment  map[string]string `json:"environment"`
	EnvironmentUnsaved bool              `json:"environmentUnsaved"`
	// UnsavedChanges is set if the shared env or the env of any service isn't saved.
	UnsavedChanges bool                  `json:"unsavedChanges"`
	Binaries       map[string]BinarySpec `json:"binaries"`
}

type BinarySpec struct {
	CommandLine string `json:"command"`
	// Environment is the service's own env being edited, without the shared variables and the
	// defaults localdev adds.
	Environment map[string]string `json:"environment,omitempty"`
	// RunningEnvironment is everything the current process was started with.
	RunningEnvironment map[string]string `json:"runningEnvironment,omitempty"`
	// EnvironmentUnsaved is set if Environment differs from the Projectfile.
	EnvironmentUnsaved bool `json:"environmentUnsaved"`
	// RestartPending is set if the service would start with a different environment now.
	RestartPending bool `json:"restartPending"`
}

// ProcessStatus is the state of a service or of the collector.
type ProcessStatus struct {
	// Status is "running", "stopped" (exited cleanly or stopped by localdev), "crashed" (exited
	// with an error), "failed" (could not be started) or "invalid" (not started yet).
	Status string `json:"status"`
	// PID and PGID of the process (kept after it exits); omitted if it never ran.
	PID       int       `json:"pid,omitempty"`
	PGID      int       `json:"pgid,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	StoppedAt time.Time `json:"stoppedAt,omitzero"`
	// Error says why a crashed or failed process isn't running.
	Error string `json:"error,omitempty"`
}

type ProjectStatusResponse struct {
	Services  map[string]ProcessStatus `json:"services"`
	Collector ProcessStatus            `json:"collector"`
}

// ServiceOutputResponse is the end of what a service wrote to stdout or stderr.
type ServiceOutputResponse struct {
	Service string `json:"service"`
	// Stream is stderr or stdout.
	Stream string `json:"stream"`
	// Path is the file with the whole output; empty if the service failed before it existed.
	Path string `json:"path"`
	// Lines are the last lines, oldest first; overly long lines are cut.
	Lines []string `json:"lines"`
	// Truncated is set when there is more output before Lines.
	Truncated bool `json:"truncated"`
}

// HealthResponse answers /api/health.
type HealthResponse struct {
	// Version is ldev's version, like 0.1.0.
	Version string `json:"version"`
}

func WriteResponse(writer http.ResponseWriter, httpCode int, response any) {
	responseBytes, err := json.Marshal(response)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(httpCode)
	writer.Write(responseBytes)
}
