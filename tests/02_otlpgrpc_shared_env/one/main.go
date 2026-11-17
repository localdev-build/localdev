package main

// test based on https://github.com/piotrbelina/code-for-blog/blob/main/zerolog-traceid/main.go

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/scaffolding"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/hlog"
	"github.com/rs/zerolog/log"
)

const name = "one"

var (
	tracer  = otel.Tracer(name)
	meter   = otel.Meter(name)
	counter metric.Int64Counter
	// One instrument of each other kind, so the Metrics page has every kind to show.
	jobDuration metric.Float64Histogram
	queueSize   metric.Int64UpDownCounter
)

func init() {
	c, err := meter.Int64Counter("counter", metric.WithDescription("counter metric description"), metric.WithUnit(""))
	if err != nil {
		panic(err)
	}
	counter = c

	jobDuration, err = meter.Float64Histogram("demo.job.duration",
		metric.WithDescription("Duration of the demo jobs"), metric.WithUnit("ms"))
	if err != nil {
		panic(err)
	}
	queueSize, err = meter.Int64UpDownCounter("demo.queue.size",
		metric.WithDescription("Jobs waiting in the demo queue"), metric.WithUnit("{job}"))
	if err != nil {
		panic(err)
	}
	_, err = meter.Float64ObservableGauge("demo.temperature",
		metric.WithDescription("A made-up temperature"), metric.WithUnit("Cel"),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			o.Observe(20 + 5*rand.Float64())
			return nil
		}))
	if err != nil {
		panic(err)
	}
}

func tickerExample() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		<-ticker.C
		ctx := context.Background()
		processJob(ctx)
		counter.Add(ctx, 1)
		jobDuration.Record(ctx, 5+20*rand.Float64(), metric.WithAttributes(attribute.String("job", "fast")))
		jobDuration.Record(ctx, 100+400*rand.Float64(), metric.WithAttributes(attribute.String("job", "slow")))
		queueSize.Add(ctx, rand.Int64N(5)-2)
	}
}

// twoClient propagates the trace context to two, so its spans join one's trace.
var twoClient = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 2 * time.Second}

// processJob is a root span that calls two; it fails when two does.
func processJob(ctx context.Context) {
	ctx, span := tracer.Start(ctx, "process-job")
	defer span.End()
	log.Info().Ctx(ctx).Msg("normal operation")

	url := os.Getenv("TWO_URL")
	if url == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/roll", nil)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return
	}
	resp, err := twoClient.Do(req)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		log.Error().Ctx(ctx).Err(err).Msg("could not call two")
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		span.SetStatus(codes.Error, "two failed: "+resp.Status)
		log.Warn().Ctx(ctx).Msgf("two failed: %s", resp.Status)
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	shutdown, err := scaffolding.SetupOtlpOTelSDK(ctx)
	if err != nil {
		log.Panic().Err(err).Msg("could not setup Otel")
	}
	defer func() {
		err = errors.Join(err, shutdown(context.Background()))
	}()

	srv := &http.Server{
		Addr:         ":" + os.Getenv("API_PORT"),
		BaseContext:  func(l net.Listener) context.Context { return ctx },
		ReadTimeout:  time.Second,
		WriteTimeout: time.Second,
		Handler:      demoHTTPHandler(),
	}

	go tickerExample()

	srvErr := make(chan error, 1)
	go func() {
		log.Info().Msg("listening on port 10001")
		srvErr <- srv.ListenAndServe()
	}()

	select {
	case err = <-srvErr:
		return
	case <-ctx.Done():
		stop()
	}

	srv.Shutdown(context.Background())
}

func testHandler(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "test1")

	log.Info().Ctx(ctx).Msg("hello from the http handler")

	env := os.Environ()
	w.Write([]byte(strings.Join(env, "<br />")))
	defer span.End()
}

func demoHTTPHandler() http.Handler {
	mux := http.NewServeMux()

	//
	handleFunc := func(pattern string, handlerFunc func(http.ResponseWriter, *http.Request)) {
		// otelhttp sets http.route from the ServeMux pattern.
		mux.Handle(pattern, http.HandlerFunc(handlerFunc))
	}

	handleFunc("/test", testHandler)

	handler := otelhttp.NewHandler(logger(mux), "/")
	return handler
}

func logger(next http.Handler) http.Handler {
	h := hlog.NewHandler(log.Logger)

	traceAndSpan := traceAndSpanEnricher("trace_id", "span_id")

	return h(traceAndSpan(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})))
}

func traceAndSpanEnricher(traceKey, spanKey string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			spanCtx := trace.SpanFromContext(r.Context()).SpanContext()
			traceID := spanCtx.TraceID().String()
			spanID := spanCtx.SpanID().String()

			if traceID != "" {
				l := zerolog.Ctx(r.Context())
				l.UpdateContext(func(c zerolog.Context) zerolog.Context {
					return c.Str(traceKey, traceID)
				})
			}

			if spanID != "" {
				l := zerolog.Ctx(r.Context())
				l.UpdateContext(func(c zerolog.Context) zerolog.Context {
					return c.Str(spanKey, spanID)
				})
			}

			next.ServeHTTP(w, r)
		})
	}
}
