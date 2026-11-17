package api

import (
	"context"
	"embed"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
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
	"github.com/rs/zerolog/log"
)

// Searcher provides convenient ways of searching through the in-memory store. It exposes a clean API
// which is used by the endpoints to search for logs, metrics, and traces.
type Searcher interface {
	SearchLogs(search.SearchLogsOptions) ([]models.Logline, error)
	ListMetrics(search.ListMetricsOptions) []store.MetricInfo
	MetricData(search.MetricDataOptions) (search.MetricData, error)
}

type manager interface {
	ProjectSpec() *config.ProjectSpec
	CollectorSpec() project.CollectorSpec
	StartedAt() time.Time
	ServiceStatuses() map[string]project.BinaryStatus
	CollectorStatus() project.BinaryStatus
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
	apiMux.HandleFunc("/project/logs", result.ListLogs).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/metrics", result.ListMetrics).Methods(http.MethodGet)
	apiMux.HandleFunc("/project/metrics/series", result.GetMetricSeries).Methods(http.MethodGet)

	streamMux := rootMux.PathPrefix("/stream").Subrouter()
	streamMux.HandleFunc("/logs", result.StreamLogs).Methods(http.MethodGet)

	staticHandler := staticFileHandler{staticFiles: staticFiles, prefix: staticFilePrefix, indexPath: staticIndexFile}
	rootMux.PathPrefix("/").Handler(staticHandler)

	result.root = rootMux
	// No CORS headers on purpose: the UI is served from this same origin, and the API exposes
	// service environments (often secrets) that other websites must not be able to read.
	result.handler = allowedHosts(serverAddress, rootMux)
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
	project := s.curator.ProjectSpec()

	binaries := map[string]apimodels.BinarySpec{}
	for name, spec := range project.ServiceSpecs() {
		binaries[name] = apimodels.BinarySpec{
			CommandLine: spec.Command,
			Environment: spec.Environment,
		}
	}

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ProjectResponse{
		StartedAt:         s.curator.StartedAt(),
		SharedEnvironment: project.Environment,
		Binaries:          binaries,
	})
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

func (s *WebServer) ListLogs(writer http.ResponseWriter, req *http.Request) {
	opts, err := parseListLogsRequest(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	logs, err := s.searchEngine.SearchLogs(*opts)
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
			ID:        logs[idx].ID,
			Timestamp: logs[idx].Timestamp.Format(time.DateTime),
			Level:     logs[idx].Level.String(),
			Service:   logs[idx].Service,
			Message:   logs[idx].Message,
		})
	}

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ListLogsResponse{Logs: resultLogs})
}

func parseListLogsRequest(req *http.Request) (*search.SearchLogsOptions, error) {
	fromTime, toTime, err := parseTimeRange(req)
	if err != nil {
		return nil, err
	}

	listOfLogLevel := req.URL.Query().Get("levels")
	logLevels := []models.LogLevel{}
	if listOfLogLevel != "" {
		for rawLevel := range strings.SplitSeq(listOfLogLevel, ",") {
			level := models.MapToLogLevel(rawLevel)
			if level != models.Invalid {
				logLevels = append(logLevels, level)
			}
		}
	}

	listOfServices := req.URL.Query().Get("services")
	services := []string{}

	if listOfServices != "" {
		services = strings.Split(listOfServices, ",")
	}

	return &search.SearchLogsOptions{
		From:     fromTime,
		Until:    toTime,
		Levels:   logLevels,
		Services: services,
	}, nil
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

// parseTimeRange reads the optional from and to query parameters (Unix milliseconds).
func parseTimeRange(req *http.Request) (from, to time.Time, err error) {
	parse := func(name string) (time.Time, error) {
		value := req.URL.Query().Get(name)
		if value == "" {
			return time.Time{}, nil
		}
		ms, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("%s must be a time in Unix milliseconds: %w", name, err)
		}
		return time.UnixMilli(ms), nil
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
