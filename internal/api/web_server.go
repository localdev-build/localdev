package api

import (
	"context"
	"embed"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	apimodels "github.com/localdev-build/localdev/internal/api/models"
	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/models"
	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	"github.com/localdev-build/localdev/internal/timeparse"
	"github.com/rs/zerolog/log"
)

// Searcher provides convenient ways of searching through the in-memory store. It exposes a clean API
// which is used by the endpoints to search for logs, metrics, and traces.
type Searcher interface {
	SearchLogs(search.SearchLogsOptions) ([]models.Logline, int, error)
	ListMetrics(search.ListMetricsOptions) []store.MetricInfo
	MetricData(search.MetricDataOptions) (search.MetricData, error)
	ListTraces(search.ListTracesOptions) ([]search.TraceEntry, int)
	Trace(traceID string, exits []search.ProcessExit) ([]store.Span, []search.ProcessExit, error)
}

type manager interface {
	ProjectSpec() *config.ProjectSpec
	CollectorSpec() project.CollectorSpec
	StartedAt() time.Time
	ServiceStatuses() map[string]project.BinaryStatus
	CollectorStatus() project.BinaryStatus
	ServiceOutput(name string, stream project.OutputStream, maxLines int) (project.ServiceOutput, error)
	PastServiceRuns() map[string][]project.BinaryStatus

	EnvironmentState() project.EnvironmentState
	SetSharedEnvironment(env map[string]string) error
	SetServiceEnvironment(name string, env map[string]string) error
	SaveEnvironment() error
	DiscardEnvironmentChanges() error
	RestartService(name string) (project.BinaryStatus, error)
	RestartAllServices() error
}

// WebServer serves the static files and also the underlying API.
type WebServer struct {
	root         *mux.Router
	curator      manager
	searchEngine Searcher
	staticFiles  embed.FS

	server  *http.Server
	handler http.Handler
}

func (s *WebServer) Health(writer http.ResponseWriter, _ *http.Request) {
	apimodels.WriteResponse(writer, http.StatusOK, apimodels.HealthResponse{})
}

// webServerShutdownTimeout bounds how long shutdown waits for open requests (e.g. websockets).
const webServerShutdownTimeout = 2 * time.Second

const (
	// staticFilePrefix is used for the staticFileHandler. If you change the name or the location
	// of the output directory for static assets, you need to match it here and/or in main.go.
	staticFilePrefix = "build"
	// staticIndexFile is used to point "/" route to this file.
	staticIndexFile = "index.html"
)

// NewWebServer creates a new instance of WebServer providing HTTP API.
func NewWebServer(ctx context.Context, serverAddress string, searchEngine Searcher, staticFiles embed.FS, curator manager) *WebServer {
	rootMux := mux.NewRouter()
	result := &WebServer{searchEngine: searchEngine, curator: curator, staticFiles: staticFiles}
	result.server = &http.Server{
		Addr:         serverAddress,
		WriteTimeout: time.Second * 15,
		ReadTimeout:  time.Second * 15,
		IdleTimeout:  time.Second * 60,
		Handler:      rootMux,
	}

	go func() {
		<-ctx.Done()
		log.Debug().Msg("shutting down the webserver")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), webServerShutdownTimeout)
		defer cancel()
		if err := result.server.Shutdown(shutdownCtx); err != nil {
			log.Debug().Err(err).Msg("webserver did not shut down cleanly")
		}
	}()

	apiMux := rootMux.PathPrefix("/api").Subrouter()
	apiMux.HandleFunc("/health", result.Health).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/collector", result.GetCollectorInfo).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/info", result.GetProjectInfo).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/status", result.GetProjectStatus).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/env", result.PutProjectEnvironment).Methods(http.MethodPut)
	apiMux.HandleFunc("/project/env/discard", result.DiscardEnvironmentChanges).Methods(http.MethodPost)
	apiMux.HandleFunc("/project/save", result.SaveProject).Methods(http.MethodPost)
	apiMux.HandleFunc("/project/restart", result.RestartAllServices).Methods(http.MethodPost)
	apiMux.HandleFunc("/project/services/{name}/env", result.PutServiceEnvironment).Methods(http.MethodPut)
	apiMux.HandleFunc("/project/services/{name}/restart", result.RestartService).Methods(http.MethodPost)
	apiMux.HandleFunc("/project/services/{name}/output", result.GetServiceOutput).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/logs", result.ListLogs).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/metrics", result.ListMetrics).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/metrics/series", result.GetMetricSeries).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/traces", result.ListTraces).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/traces/{traceId}", result.GetTrace).Methods(http.MethodGet)

	streamMux := rootMux.PathPrefix("/stream").Subrouter()
	streamMux.HandleFunc("/logs", result.StreamLogs).Methods(http.MethodGet)

	staticHandler := staticFileHandler{staticFiles: staticFiles, prefix: staticFilePrefix, indexPath: staticIndexFile}
	rootMux.PathPrefix("/").Handler(staticHandler)

	result.root = rootMux
	// No CORS headers on purpose: the UI is served from this same origin, and the API exposes
	// service environments (often secrets) that other websites must not be able to read.
	result.handler = allowedHosts(serverAddress, protectWrites(rootMux))
	result.server.Handler = result.handler
	return result
}

// Serve serves the UI and the API on listener until the context given to NewWebServer is done.
func (s *WebServer) Serve(listener net.Listener) error {
	err := s.server.Serve(listener)
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *WebServer) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	s.handler.ServeHTTP(w, req)
}

// GetCollectorInfo returns all information relating to localdev's OTel collector.
func (s *WebServer) GetCollectorInfo(writer http.ResponseWriter, req *http.Request) {
	// command := strings.Split(s.curator.ProjectSpec().Collector.Command, " ")
	collectorSpec := s.curator.CollectorSpec()

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.CollectorInfoResponse{
		Arguments: collectorSpec.Arguments,
		Env:       collectorSpec.Env,
		Location:  collectorSpec.BinaryPath,
		Logfile:   collectorSpec.CollectorConfig,
		Status:    collectorSpec.Status.String(),
	})
}

// GetProjectInfo returns the specification of the project.
func (s *WebServer) GetProjectInfo(writer http.ResponseWriter, _ *http.Request) {
	apimodels.WriteResponse(writer, http.StatusOK, s.projectResponse())
}

func (s *WebServer) projectResponse() apimodels.ProjectResponse {
	environment := s.curator.EnvironmentState()

	binaries := map[string]apimodels.BinarySpec{}
	for name, spec := range s.curator.ProjectSpec().ServiceSpecs() {
		service := environment.Services[name]
		binaries[name] = apimodels.BinarySpec{
			CommandLine:        spec.Command,
			Environment:        service.Edited,
			RunningEnvironment: service.Running,
			EnvironmentUnsaved: service.Unsaved,
			RestartPending:     service.RestartPending,
		}
	}

	return apimodels.ProjectResponse{
		StartedAt:          s.curator.StartedAt(),
		Projectfile:        environment.ProjectfilePath,
		SharedEnvironment:  environment.Shared,
		EnvironmentUnsaved: environment.SharedUnsaved,
		UnsavedChanges:     environment.UnsavedChanges(),
		Binaries:           binaries,
	}
}

// GetProjectStatus returns the live status of every service and of the collector. The UI polls it,
// so it is kept separate from the (static) project information.
func (s *WebServer) GetProjectStatus(writer http.ResponseWriter, _ *http.Request) {
	services := map[string]apimodels.ProcessStatus{}
	for name, status := range s.curator.ServiceStatuses() {
		services[name] = toProcessStatus(status)
	}
	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ProjectStatusResponse{
		Services:  services,
		Collector: toProcessStatus(s.curator.CollectorStatus()),
	})
}

func toProcessStatus(status project.BinaryStatus) apimodels.ProcessStatus {
	result := apimodels.ProcessStatus{
		Status:    status.State.String(),
		PID:       status.PID,
		PGID:      status.PGID,
		StartedAt: status.StartedAt,
		StoppedAt: status.StoppedAt,
	}
	if status.Err != nil {
		result.Error = status.Err.Error()
	}
	return result
}

// Log list limits: the newest logs are returned when more match. The default matches the most
// the Logs page keeps (MAX_LOGS in Logs.tsx).
const (
	defaultLogLimit = 2000
	maxLogLimit     = 10000
)

// ListLogs returns logs, newest first. Optional query parameters: from and to (see
// parseTimeRange), levels and services (comma-separated), trace_id, q (part of the message or of
// an attribute value) and limit (default 2000, at most 10000).
func (s *WebServer) ListLogs(writer http.ResponseWriter, req *http.Request) {
	opts, err := parseListLogsRequest(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	logs, total, err := s.searchEngine.SearchLogs(*opts)
	if err != nil {
		log.Debug().Err(err).Msg("could not search the logs")
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{
			Message: "Internal Server Error",
		})
		return
	}

	resultLogs := []apimodels.Log{}
	for idx := range logs {
		resultLogs = append(resultLogs, apimodels.Log{
			ID:         logs[idx].ID,
			Timestamp:  logs[idx].Timestamp.Format(time.DateTime),
			Level:      logs[idx].Level.String(),
			Service:    logs[idx].Service,
			Message:    logs[idx].Message,
			TraceID:    logs[idx].TraceID,
			SpanID:     logs[idx].SpanID,
			Attributes: logs[idx].Attributes,
		})
	}

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ListLogsResponse{Logs: resultLogs, Total: total})
}

func parseListLogsRequest(req *http.Request) (*search.SearchLogsOptions, error) {
	fromTime, toTime, err := parseTimeRange(req)
	if err != nil {
		return nil, err
	}

	query := req.URL.Query()
	opts := &search.SearchLogsOptions{
		From:    fromTime,
		Until:   toTime,
		TraceID: query.Get("trace_id"),
		Query:   query.Get("q"),
		Limit:   defaultLogLimit,
	}
	if levels := query.Get("levels"); levels != "" {
		for name := range strings.SplitSeq(levels, ",") {
			level, ok := models.ParseLogLevel(name)
			if !ok {
				return nil, fmt.Errorf("unknown log level %q: use trace, debug, info, warn, error or fatal", name)
			}
			opts.Levels = append(opts.Levels, level)
		}
	}
	if services := query.Get("services"); services != "" {
		opts.Services = strings.Split(services, ",")
	}
	if value := query.Get("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > maxLogLimit {
			return nil, fmt.Errorf("limit must be between 1 and %d, not %q", maxLogLimit, value)
		}
		opts.Limit = limit
	}
	return opts, nil
}

// ListMetrics returns every metric reported by the services. Optional from and to (Unix
// milliseconds) keep only metrics with points in that range.
func (s *WebServer) ListMetrics(writer http.ResponseWriter, req *http.Request) {
	from, to, err := parseTimeRange(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	metrics := s.searchEngine.ListMetrics(search.ListMetricsOptions{From: from, To: to})
	result := make([]apimodels.MetricInfo, 0, len(metrics))
	for _, m := range metrics {
		result = append(result, apimodels.MetricInfo{
			MetricDescriptor: toMetricDescriptor(m.MetricDescriptor),
			AttributeKeys:    m.AttributeKeys,
			SeriesCount:      m.SeriesCount,
			FirstPoint:       m.FirstPoint,
			LastPoint:        m.LastPoint,
		})
	}
	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ListMetricsResponse{Metrics: result})
}

// GetMetricSeries returns the series of one metric (query parameters service and name), with
// points in the optional from–to range (Unix milliseconds). The name is a query parameter, not a
// path segment, because metric names may contain "/".
func (s *WebServer) GetMetricSeries(writer http.ResponseWriter, req *http.Request) {
	service, name := req.URL.Query().Get("service"), req.URL.Query().Get("name")
	if service == "" || name == "" {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: "service and name are required"})
		return
	}
	from, to, err := parseTimeRange(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	data, err := s.searchEngine.MetricData(search.MetricDataOptions{Service: service, Name: name, From: from, To: to})
	if errors.Is(err, search.ErrMetricNotFound) {
		apimodels.WriteResponse(writer, http.StatusNotFound, apimodels.ErrorResponse{
			Message: fmt.Sprintf("service %q has not reported a metric named %q", service, name),
		})
		return
	}
	if err != nil {
		log.Debug().Err(err).Msg("could not get the metric data")
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{Message: "Internal Server Error"})
		return
	}

	response := apimodels.MetricSeriesResponse{
		Metric: toMetricDescriptor(data.Metric),
		Series: make([]apimodels.MetricSeries, 0, len(data.Series)),
	}
	for _, series := range data.Series {
		points := make([]apimodels.MetricPoint, 0, len(series.Points))
		for _, p := range series.Points {
			point := apimodels.MetricPoint{
				Time: p.Time, Value: p.Value, Increase: p.Increase, Rate: p.Rate,
				Count: p.Count, Sum: p.Sum, Avg: p.Avg, Min: p.Min, Max: p.Max,
				P50: p.P50, P95: p.P95, P99: p.P99, Bounds: p.Bounds, Counts: p.Counts,
			}
			for _, q := range p.Quantiles {
				point.Quantiles = append(point.Quantiles, apimodels.Quantile{Quantile: q.Quantile, Value: q.Value})
			}
			points = append(points, point)
		}
		response.Series = append(response.Series, apimodels.MetricSeries{Attributes: series.Attributes, Points: points})
	}
	apimodels.WriteResponse(writer, http.StatusOK, response)
}

// Service output limits, in lines.
const (
	defaultOutputLines = 100
	maxOutputLines     = 5000
)

// GetServiceOutput returns the last lines a service wrote. Optional query parameters: stream
// (stderr, the default, or stdout) and tail (lines; default 100, at most 5000). The response
// names the file with the whole output.
func (s *WebServer) GetServiceOutput(writer http.ResponseWriter, req *http.Request) {
	name := mux.Vars(req)["name"]
	query := req.URL.Query()
	stream := project.OutputStream(query.Get("stream"))
	switch stream {
	case "":
		stream = project.Stderr
	case project.Stderr, project.Stdout:
	default:
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: fmt.Sprintf("stream must be stderr or stdout, not %q", stream)})
		return
	}
	lines := defaultOutputLines
	if value := query.Get("tail"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxOutputLines {
			apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: fmt.Sprintf("tail must be between 1 and %d, not %q", maxOutputLines, value)})
			return
		}
		lines = n
	}

	output, err := s.curator.ServiceOutput(name, stream, lines)
	if errors.Is(err, project.ErrUnknownService) {
		services := slices.Sorted(maps.Keys(s.curator.ServiceStatuses()))
		apimodels.WriteResponse(writer, http.StatusNotFound, apimodels.ErrorResponse{
			Message: fmt.Sprintf("no service %q; services are: %s", name, strings.Join(services, ", ")),
		})
		return
	}
	if err != nil {
		log.Debug().Err(err).Msg("could not read the service output")
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{Message: "could not read the service output"})
		return
	}
	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ServiceOutputResponse{
		Service:   output.Service,
		Stream:    string(output.Stream),
		Path:      output.Path,
		Lines:     append([]string{}, output.Lines...),
		Truncated: output.Truncated,
	})
}

// Trace list limits: the newest traces are returned when more match.
const (
	defaultTraceLimit = 200
	maxTraceLimit     = 2000
)

// ListTraces returns trace summaries, newest first. Optional query parameters: from and to (Unix
// milliseconds; the trace overlaps the range), services (comma-separated; a trace with a span
// from any of them), status (error or ok), minDuration (milliseconds), q (trace ID prefix, or part
// of the root operation or a service name) and limit (default 200, at most 2000).
func (s *WebServer) ListTraces(writer http.ResponseWriter, req *http.Request) {
	opts, err := parseListTracesRequest(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	opts.Exits = s.processExits()
	traces, total := s.searchEngine.ListTraces(opts)
	response := apimodels.ListTracesResponse{Traces: make([]apimodels.TraceSummary, 0, len(traces)), Total: total}
	for _, t := range traces {
		response.Traces = append(response.Traces, apimodels.TraceSummary{
			TraceID:       t.TraceID,
			RootName:      t.Root.Name,
			RootService:   t.Root.Service,
			RootMissing:   t.RootMissing,
			Start:         t.Start,
			DurationMs:    milliseconds(t.End.Sub(t.Start)),
			SpanCount:     t.SpanCount,
			ErrorCount:    t.ErrorCount,
			Services:      t.Services,
			Interruptions: toInterruptions(t.Interruptions),
		})
	}
	apimodels.WriteResponse(writer, http.StatusOK, response)
}

func parseListTracesRequest(req *http.Request) (search.ListTracesOptions, error) {
	query := req.URL.Query()
	from, to, err := parseTimeRange(req)
	if err != nil {
		return search.ListTracesOptions{}, err
	}
	opts := search.ListTracesOptions{From: from, To: to, Query: query.Get("q"), Limit: defaultTraceLimit}

	if services := query.Get("services"); services != "" {
		opts.Services = strings.Split(services, ",")
	}
	switch status := query.Get("status"); status {
	case "":
	case "error":
		opts.Status = search.ErrorTraces
	case "ok":
		opts.Status = search.OKTraces
	default:
		return search.ListTracesOptions{}, fmt.Errorf("status must be error or ok, not %q", status)
	}
	if value := query.Get("minDuration"); value != "" {
		ms, err := strconv.ParseFloat(value, 64)
		if err != nil || ms < 0 {
			return search.ListTracesOptions{}, fmt.Errorf("minDuration must be a number of milliseconds, not %q", value)
		}
		opts.MinDuration = time.Duration(ms * float64(time.Millisecond))
	}
	if value := query.Get("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > maxTraceLimit {
			return search.ListTracesOptions{}, fmt.Errorf("limit must be between 1 and %d, not %q", maxTraceLimit, value)
		}
		opts.Limit = limit
	}
	return opts, nil
}

// GetTrace returns all spans of a trace, sorted by start time.
func (s *WebServer) GetTrace(writer http.ResponseWriter, req *http.Request) {
	traceID := mux.Vars(req)["traceId"]
	spans, interruptions, err := s.searchEngine.Trace(traceID, s.processExits())
	if errors.Is(err, search.ErrTraceNotFound) {
		apimodels.WriteResponse(writer, http.StatusNotFound, apimodels.ErrorResponse{
			Message: fmt.Sprintf("trace %s not found: it was never received, or it has been dropped to make room for newer ones", traceID),
		})
		return
	}
	if err != nil {
		log.Debug().Err(err).Msg("could not get the trace")
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{Message: "Internal Server Error"})
		return
	}

	response := apimodels.TraceResponse{
		TraceID:       strings.ToLower(traceID),
		Spans:         make([]apimodels.Span, 0, len(spans)),
		Interruptions: toInterruptions(interruptions),
	}
	for _, span := range spans {
		events := make([]apimodels.SpanEvent, 0, len(span.Events))
		for _, event := range span.Events {
			events = append(events, apimodels.SpanEvent{Time: event.Time, Name: event.Name, Attributes: event.Attributes})
		}
		response.Spans = append(response.Spans, apimodels.Span{
			TraceID:       span.TraceID,
			SpanID:        span.SpanID,
			ParentSpanID:  span.ParentSpanID,
			Name:          span.Name,
			Kind:          span.Kind.String(),
			Service:       span.Service,
			Scope:         span.Scope,
			Start:         span.Start,
			DurationMs:    milliseconds(span.End.Sub(span.Start)),
			Status:        span.Status.String(),
			StatusMessage: span.StatusMessage,
			Attributes:    span.Attributes,
			Resource:      span.Resource,
			Events:        events,
		})
	}
	apimodels.WriteResponse(writer, http.StatusOK, response)
}

// processExits lists the service processes that have ended while ldev runs: a crash (non-zero
// exit, a signal), a clean exit or a restart, including the earlier runs of restarted services.
func (s *WebServer) processExits() []search.ProcessExit {
	if s.curator == nil {
		return nil
	}
	var exits []search.ProcessExit
	add := func(service string, status project.BinaryStatus) {
		if status.StoppedAt.IsZero() || (status.State != project.CrashedState && status.State != project.StoppedState) {
			return
		}
		exit := search.ProcessExit{Service: service, At: status.StoppedAt, Crashed: status.State == project.CrashedState, Reason: "exited"}
		if status.Err != nil {
			exit.Reason = status.Err.Error()
		}
		exits = append(exits, exit)
	}
	for service, runs := range s.curator.PastServiceRuns() {
		for _, status := range runs {
			add(service, status)
		}
	}
	for service, status := range s.curator.ServiceStatuses() {
		add(service, status)
	}
	return exits
}

func toInterruptions(exits []search.ProcessExit) []apimodels.Interruption {
	result := make([]apimodels.Interruption, 0, len(exits))
	for _, exit := range exits {
		result = append(result, apimodels.Interruption{Service: exit.Service, At: exit.At, Crashed: exit.Crashed, Reason: exit.Reason})
	}
	return result
}

func milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

func toMetricDescriptor(d store.MetricDescriptor) apimodels.MetricDescriptor {
	return apimodels.MetricDescriptor{
		Service:     d.Service,
		Name:        d.Name,
		Description: d.Description,
		Unit:        d.Unit,
		Type:        d.Kind.String(),
		Temporality: d.Temporality.String(),
	}
}

// parseTimeRange reads the optional from and to query parameters: a duration ago ("10m",
// "2h", "1d"), an RFC 3339 time, or Unix milliseconds (what the UI sends).
func parseTimeRange(req *http.Request) (from, to time.Time, err error) {
	now := time.Now()
	parse := func(name string) (time.Time, error) {
		t, err := timeparse.Parse(req.URL.Query().Get(name), now)
		if err != nil {
			return time.Time{}, fmt.Errorf("%s: %w", name, err)
		}
		return t, nil
	}
	if from, err = parse("from"); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if to, err = parse("to"); err != nil {
		return time.Time{}, time.Time{}, err
	}
	return from, to, nil
}

type staticFileHandler struct {
	staticFiles embed.FS
	prefix      string
	indexPath   string
}

func (h staticFileHandler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path, err := filepath.Abs(req.URL.Path)
	if err != nil {
		log.Error().Err(err).Msg("could not ")
		http.Error(w, "could not ", http.StatusBadRequest)
		return
	}

	realpath := filepath.Join(h.prefix, path)
	_, err = h.staticFiles.Open(realpath)
	if os.IsNotExist(err) {
		index, err := h.staticFiles.ReadFile(filepath.Join(h.prefix, h.indexPath))
		if err != nil {
			log.Error().Err(err).Msg("internal error serving static files")
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		w.Write(index)
		return
	}
	if err != nil {
		log.Error().Err(err).Msg("internal error serving static files")
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	staticFiles, err := fs.Sub(h.staticFiles, h.prefix)
	http.FileServer(http.FS(staticFiles)).ServeHTTP(w, req)
}
