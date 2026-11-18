package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/gorilla/mux"
	apimodels "github.com/localdev-build/localdev/internal/api/models"
	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/project"
	"github.com/rs/zerolog/log"
)

// maxEnvironmentRequestBytes bounds the body of an environment update.
const maxEnvironmentRequestBytes = 1 << 20

// PutProjectEnvironment replaces the shared environment held in memory. The body is
// {"environment": {"NAME": "value"}}. Services get it when restarted; POST /project/save writes it
// to the Projectfile.
func (s *WebServer) PutProjectEnvironment(writer http.ResponseWriter, req *http.Request) {
	env, err := decodeEnvironmentRequest(http.MaxBytesReader(writer, req.Body, maxEnvironmentRequestBytes))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	s.finishEnvironmentChange(writer, s.curator.SetSharedEnvironment(env))
}

// PutServiceEnvironment replaces a service's own environment; see PutProjectEnvironment.
func (s *WebServer) PutServiceEnvironment(writer http.ResponseWriter, req *http.Request) {
	env, err := decodeEnvironmentRequest(http.MaxBytesReader(writer, req.Body, maxEnvironmentRequestBytes))
	if err != nil {
		writeError(writer, http.StatusBadRequest, err.Error())
		return
	}
	s.finishEnvironmentChange(writer, s.curator.SetServiceEnvironment(mux.Vars(req)["name"], env))
}

// SaveProject writes the environment held in memory to the Projectfile.
func (s *WebServer) SaveProject(writer http.ResponseWriter, _ *http.Request) {
	s.finishEnvironmentChange(writer, s.curator.SaveEnvironment())
}

// DiscardEnvironmentChanges replaces the environment held in memory with the Projectfile's.
func (s *WebServer) DiscardEnvironmentChanges(writer http.ResponseWriter, _ *http.Request) {
	s.finishEnvironmentChange(writer, s.curator.DiscardEnvironmentChanges())
}

// RestartService restarts one service with the environment held in memory.
func (s *WebServer) RestartService(writer http.ResponseWriter, req *http.Request) {
	_, err := s.curator.RestartService(mux.Vars(req)["name"])
	s.finishEnvironmentChange(writer, err)
}

// RestartAllServices restarts every service with the environment held in memory.
func (s *WebServer) RestartAllServices(writer http.ResponseWriter, _ *http.Request) {
	s.finishEnvironmentChange(writer, s.curator.RestartAllServices())
}

// finishEnvironmentChange answers with the updated project information, or with what went wrong.
func (s *WebServer) finishEnvironmentChange(writer http.ResponseWriter, err error) {
	switch {
	case err == nil:
		apimodels.WriteResponse(writer, http.StatusOK, s.projectResponse())
	case errors.Is(err, project.ErrUnknownService):
		services := slices.Sorted(maps.Keys(s.curator.ServiceStatuses()))
		writeError(writer, http.StatusNotFound, fmt.Sprintf("%s; services are: %s", err, strings.Join(services, ", ")))
	case errors.Is(err, config.ErrInvalidEnvironment):
		writeError(writer, http.StatusBadRequest, err.Error())
	case errors.Is(err, config.ErrProjectfileChanged), errors.Is(err, project.ErrServiceRestarting):
		writeError(writer, http.StatusConflict, err.Error())
	case errors.Is(err, config.ErrEnvironmentNotEditable):
		writeError(writer, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, project.ErrShuttingDown):
		writeError(writer, http.StatusServiceUnavailable, err.Error())
	default:
		log.Error().Err(err).Msg("could not apply the environment change")
		writeError(writer, http.StatusInternalServerError, err.Error())
	}
}

func writeError(writer http.ResponseWriter, code int, message string) {
	apimodels.WriteResponse(writer, code, apimodels.ErrorResponse{Code: code, Message: message})
}

// decodeEnvironmentRequest reads {"environment": {"NAME": "value"}}. It walks the JSON tokens
// because decoding into a map would silently keep only the last of two variables with one name.
func decodeEnvironmentRequest(body io.Reader) (map[string]string, error) {
	decoder := json.NewDecoder(body)
	if err := expectDelimiter(decoder, '{'); err != nil {
		return nil, err
	}

	var env map[string]string
	for decoder.More() {
		field, err := decoder.Token()
		if err != nil {
			return nil, invalidEnvironmentBody(err)
		}
		if field != "environment" {
			return nil, fmt.Errorf("unknown field %q: the body is {\"environment\": {\"NAME\": \"value\"}}", field)
		}
		if env, err = decodeEnvironmentVariables(decoder); err != nil {
			return nil, err
		}
	}
	if err := expectDelimiter(decoder, '}'); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid body: unexpected data after the JSON object")
	}
	if env == nil {
		return nil, errors.New("the body is missing \"environment\"")
	}
	return env, nil
}

func decodeEnvironmentVariables(decoder *json.Decoder) (map[string]string, error) {
	if err := expectDelimiter(decoder, '{'); err != nil {
		return nil, err
	}
	env := map[string]string{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, invalidEnvironmentBody(err)
		}
		name, _ := token.(string)
		if _, duplicate := env[name]; duplicate {
			return nil, fmt.Errorf("%w: %q is defined twice", config.ErrInvalidEnvironment, name)
		}
		token, err = decoder.Token()
		if err != nil {
			return nil, invalidEnvironmentBody(err)
		}
		value, isString := token.(string)
		if !isString {
			return nil, fmt.Errorf("%w: the value of %q must be a string", config.ErrInvalidEnvironment, name)
		}
		env[name] = value
	}
	return env, expectDelimiter(decoder, '}')
}

func expectDelimiter(decoder *json.Decoder, want json.Delim) error {
	token, err := decoder.Token()
	if err != nil {
		return invalidEnvironmentBody(err)
	}
	if token != want {
		return fmt.Errorf("invalid body: expected %q: the body is {\"environment\": {\"NAME\": \"value\"}}", want.String())
	}
	return nil
}

func invalidEnvironmentBody(err error) error {
	return fmt.Errorf("invalid body: %w", err)
}
