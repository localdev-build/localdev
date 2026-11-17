package otelserver

// TelemetryServer implements the GRPC server as outlined by the OTel Spec (OTLP)
// https://opentelemetry.io/docs/specs/otlp/ and provided generated Go code in
// https://github.com/open-telemetry/opentelemetry-proto-go and
// https://github.com/open-telemetry/opentelemetry-proto/tree/v1.7.0/opentelemetry/proto/collector

import (
	"context"

	"google.golang.org/grpc/encoding"
	_ "google.golang.org/grpc/encoding/gzip"

	"github.com/localdev-build/localdev/internal"
	"github.com/localdev-build/localdev/internal/store"

	"github.com/rs/zerolog/log"
	logscolpb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metricscolpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracescolpb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
)

func init() {
	encoding.RegisterCompressor(encoding.GetCompressor("gzip"))
}

type logServer struct {
	logscolpb.UnimplementedLogsServiceServer
	store *store.Store
}

// Export handles the logs from the collector.
func (s *logServer) Export(ctx context.Context, req *logscolpb.ExportLogsServiceRequest) (*logscolpb.ExportLogsServiceResponse, error) {
	log.Debug().Msgf("received resource logs, number: %d", len(req.ResourceLogs))
	s.store.AppendLogs(req.ResourceLogs)

	return &logscolpb.ExportLogsServiceResponse{
		PartialSuccess: &logscolpb.ExportLogsPartialSuccess{
			RejectedLogRecords: 0,
		},
	}, nil
}

type metricServer struct {
	metricscolpb.UnimplementedMetricsServiceServer
	store *store.Store
}

// Export handles the incoming metrics from the collector.
func (s *metricServer) Export(ctx context.Context, req *metricscolpb.ExportMetricsServiceRequest) (*metricscolpb.ExportMetricsServiceResponse, error) {
	log.Debug().Msgf("received metrics logs, number: %d", len(req.ResourceMetrics))
	s.store.AppendMetrics(req.ResourceMetrics)

	// return nil, status.Error(codes.Unimplemented, "not implemented")
	return &metricscolpb.ExportMetricsServiceResponse{
		PartialSuccess: &metricscolpb.ExportMetricsPartialSuccess{
			RejectedDataPoints: 0,
		},
	}, nil
}

type traceServer struct {
	tracescolpb.UnimplementedTraceServiceServer
	store *store.Store
}

// Export handles the traces from the collector.
func (s *traceServer) Export(ctx context.Context, req *tracescolpb.ExportTraceServiceRequest) (*tracescolpb.ExportTraceServiceResponse, error) {
	log.Debug().Msgf("received trace logs, number: %d", len(req.ResourceSpans))
	s.store.AppendTraces(req.ResourceSpans)

	return &tracescolpb.ExportTraceServiceResponse{
		PartialSuccess: &tracescolpb.ExportTracePartialSuccess{
			RejectedSpans: 0,
		},
	}, nil
}

// TelemetryServer provides the entry point to the OTLP grpc handlers.
type TelemetryServer struct {
	logsHandler    *logServer
	metricsHandler *metricServer
	traceHandler   *traceServer
}

// NewTelemetryServer returns a new instance of the TelemetryServer
func NewTelemetryServer(store *store.Store) *TelemetryServer {
	return &TelemetryServer{
		logsHandler:    &logServer{store: store},
		metricsHandler: &metricServer{store: store},
		traceHandler:   &traceServer{store: store},
	}
}

// ServeTelemetryServer serves the TelemetryServer on the specified address.
func (s *TelemetryServer) Serve(ctx context.Context, addr string, opts ...grpc.ServerOption) error {
	listener, err := internal.Listen("tcp", addr)
	if err != nil {
		return err
	}

	grpcServer := grpc.NewServer(opts...)
	logscolpb.RegisterLogsServiceServer(grpcServer, s.logsHandler)
	metricscolpb.RegisterMetricsServiceServer(grpcServer, s.metricsHandler)
	tracescolpb.RegisterTraceServiceServer(grpcServer, s.traceHandler)

	go func() {
		<-ctx.Done()
		log.Debug().Msg("stopping the telemetry server")
		grpcServer.GracefulStop()
	}()

	return grpcServer.Serve(listener)
}
