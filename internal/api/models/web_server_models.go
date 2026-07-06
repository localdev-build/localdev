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
	StartedAt         time.Time             `json:"startAt"`
	SharedEnvironment map[string]string     `json:"environment"`
	Binaries          map[string]BinarySpec `json:"binaries"`
}

type BinarySpec struct {
	CommandLine string            `json:"command"`
	Environment map[string]string `json:"environment,omitempty"`
}

type HealthResponse struct {
}

func WriteResponse(writer http.ResponseWriter, httpCode int, response any) {
	responseBytes, err := json.Marshal(response)
	if err != nil {
		writer.WriteHeader(http.StatusInternalServerError)
		return
	}

	writer.WriteHeader(httpCode)
	writer.Write(responseBytes)
}
