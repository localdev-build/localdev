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
	"github.com/rs/zerolog/log"
)

// Searcher provides convenient ways of searching through the in-memory store. It exposes a clean API
// which is used by the endpoints to search for logs, metrics, and traces.
type Searcher interface {
	SearchLogs(search.SearchLogsOptions) ([]models.Logline, error)
	SearchMetrics(search.SearchMetricsOptions) ([]models.Metric, error)
	GetMetricData(search.GetMetricDataOptions) (models.Metric, error)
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
	apiMux.HandleFunc("/project/metric/{name}", result.GetMetricData).Methods(http.MethodGet)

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

func (s *WebServer) GetMetricData(writer http.ResponseWriter, req *http.Request) {
	opts, err := parseGetMetricData(req)
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}

	_, err = s.searchEngine.GetMetricData(*opts)
	if err != nil {
		log.Debug().Err(err).Msg("could not search metric data")
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{
			Message: "Internal Server Error",
		})
		return
	}

	result := []apimodels.MetricData{}

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.GetMetricDataResponse{Data: result})
}

func parseGetMetricData(req *http.Request) (*search.GetMetricDataOptions, error) {
	vars := mux.Vars(req)
	name, ok := vars["name"]
	if !ok {
		return nil, errors.New("no name for the metric provided")
	}
	return &search.GetMetricDataOptions{Name: name}, nil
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
	fromTime, err := mapStringToTime(req.URL.Query().Get("from")) // is in the millis
	if err != nil {
		log.Debug().Err(err).Caller().Msg("could not parse the 'from' time")
		return nil, fmt.Errorf("could not parse the 'from' time: %w", err)
	}
	toTime, err := mapStringToTime(req.URL.Query().Get("to")) // is in the millis
	if err != nil {
		log.Debug().Err(err).Caller().Msg("could not parse the 'to' time")
		return nil, fmt.Errorf("could not parse the 'to' time: %w", err)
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

func (s *WebServer) ListMetrics(writer http.ResponseWriter, req *http.Request) {
	includeMetadata := req.URL.Query().Get("metadata") != ""
	fromTime, err := mapStringToTime(req.URL.Query().Get("from")) // time in millis.
	if err != nil {
		log.Debug().Err(err).Caller().Msg("could not parse the 'from' time")
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}
	toTime, err := mapStringToTime(req.URL.Query().Get("to")) // time in millis.
	if err != nil {
		log.Debug().Err(err).Caller().Msg("could not parse the 'to' time")
		apimodels.WriteResponse(writer, http.StatusBadRequest, apimodels.ErrorResponse{Message: err.Error()})
		return
	}
	metrics, err := s.searchEngine.SearchMetrics(search.SearchMetricsOptions{
		From: fromTime,
		To:   toTime,
	})
	if err != nil {
		apimodels.WriteResponse(writer, http.StatusInternalServerError, apimodels.ErrorResponse{
			Message: fmt.Sprintf("could not list metrics: %s", err),
		})
		return
	}

	resultMetrics := []apimodels.Metric{}
	for idx, m := range metrics {
		resultMetrics = append(resultMetrics, mapMetric(m))
		if !includeMetadata {
			resultMetrics[idx].Attributes = nil
		}
	}

	apimodels.WriteResponse(writer, http.StatusOK, apimodels.ListMetricsResponse{Metrics: resultMetrics})
}

func mapStringToTime(s string) (time.Time, error) {
	if s != "" {
		fromValue, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("could not parse 'from': %w", err)
		}
		fromValueSeconds := fromValue / 1000
		fromValueMillis := fromValue % 1000
		return time.Unix(int64(fromValueSeconds), int64(fromValueMillis)), nil
	}
	return time.Time{}, errors.New("no value provided for time")
}

func mapMetric(m models.Metric) apimodels.Metric {
	metricType := "invalid"
	switch m.Value.(type) {
	case *models.SummaryData:
		metricType = "summary"
	case *models.SumData:
		metricType = "sum"
	case *models.HistogramData:
		metricType = "historgram"
	case *models.GaugeData:
		metricType = "gauge"
	case *models.ExponentialHistogramData:
		metricType = "exponential_historgram"
	}

	return apimodels.Metric{
		ID:         m.ID,
		Name:       m.Name,
		Service:    m.Service,
		Attributes: m.Metadata,
		Timestamp:  m.Timestamp,
		Unit:       m.Unit,
		Type:       metricType,
	}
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
