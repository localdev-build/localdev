package models

import "time"

type Log struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Service   string `json:"service"`
	Message   string `json:"message"`
}

type ListLogsRequest struct{}

type ListLogsResponse struct {
	Logs []Log `json:"logs"`
}

type Metric struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Unit       string         `json:"unit"`
	Service    string         `json:"service"`
	Timestamp  time.Time      `json:"timestamp"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

type ListMetricsRequest struct{}

type ListMetricsResponse struct {
	Metrics []Metric `json:"metrics"`
}

type MetricData struct {
}

type GetMetricDataRequest struct{}
type GetMetricDataResponse struct {
	Data []MetricData `json:"data"`
}

type CollectorInfoResponse struct {
	Location  string            `json:"location"`
	Arguments []string          `json:"arguments"`
	Logfile   string            `json:"log_file"`
	Env       map[string]string `json:"env"`
	Status    string            `json:"status"`
}
