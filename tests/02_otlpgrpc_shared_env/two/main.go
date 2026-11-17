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
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/scaffolding"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/hlog"
	"github.com/rs/zerolog/log"
)

const name = "two"

var (
	tracer  = otel.Tracer(name)
	meter   = otel.Meter(name)
	counter metric.Int64Counter
)

func init() {
	c, err := meter.Int64Counter("counter", metric.WithDescription("counter metric description"), metric.WithUnit("{puppy}"))
	if err != nil {
		panic(err)
	}
	counter = c
}

func tickerExample() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		<-ticker.C
		log.Info().Msg("something not so interesting")
		log.Warn().Msg("this is more of interest")
		log.Error().Msg("oh no, oh no")
		counter.Add(context.Background(), 1)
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
		log.Info().Msg("listening on port 10002")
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
	_, span := tracer.Start(r.Context(), "roll")

	env := os.Environ()
	w.Write([]byte(strings.Join(env, "<br />")))

	defer span.End()
}

// rollHandler is called by one. It has a nested span, and about one call in four fails, so traces
// have errors to show.
func rollHandler(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "roll")
	defer span.End()

	_, lookup := tracer.Start(ctx, "lookup-dice")
	time.Sleep(time.Duration(5+rand.IntN(25)) * time.Millisecond)
	lookup.End()

	if rand.IntN(4) == 0 {
		err := errors.New("the dice fell off the table")
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		log.Error().Ctx(ctx).Err(err).Msg("roll failed")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	log.Info().Ctx(ctx).Msg("rolled a die")
	w.Write([]byte("rolled"))
}

func demoHTTPHandler() http.Handler {
	mux := http.NewServeMux()

	handleFunc := func(pattern string, handlerFunc func(http.ResponseWriter, *http.Request)) {
		// otelhttp sets http.route from the ServeMux pattern.
		mux.Handle(pattern, http.HandlerFunc(handlerFunc))
	}

	handleFunc("/test", testHandler)
	handleFunc("/roll", rollHandler)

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
