// Package common holds what the showcase services share: telemetry setup, HTTP serving, and
// Postgres and Redis clients, all instrumented with OpenTelemetry.
package common

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/localdev-build/localdev/tests/scaffolding"
)

// Env returns the environment variable key, or fallback when it's unset.
func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// Duration reads a duration ("90s", "20m") from the environment.
func Duration(key string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return value
}

// Main sets up OpenTelemetry, runs run until the process gets SIGINT or SIGTERM (ldev stops
// services with SIGTERM), then flushes the telemetry that's still buffered.
func Main(run func(ctx context.Context) error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := scaffolding.SetupOtlpOTelSDK(ctx)
	if err != nil {
		log.Fatal().Err(err).Msg("could not set up OpenTelemetry")
	}
	runErr := run(ctx)

	flushCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := shutdown(flushCtx); err != nil {
		log.Warn().Err(err).Msg("could not flush telemetry")
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		log.Error().Err(runErr).Msg("exiting")
		os.Exit(1)
	}
}

// Serve serves handler on API_PORT, with a server span per request, until ctx is done.
func Serve(ctx context.Context, handler http.Handler) error {
	server := &http.Server{
		Addr:              ":" + Env("API_PORT", "8080"),
		Handler:           otelhttp.NewHandler(handler, "http.server"),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		log.Info().Msgf("listening on %s", server.Addr)
		errs <- server.ListenAndServe()
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

// HTTPClient makes requests with a client span each, and passes the trace context on, so the
// called service's spans join the caller's trace.
func HTTPClient() *http.Client {
	return &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 5 * time.Second}
}

// Postgres connects to POSTGRES_URL with a span per query, waiting up to 30 s for the database:
// ldev starts every service at once, so Postgres may still be starting.
func Postgres(ctx context.Context) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(Env("POSTGRES_URL", "postgres://ldev@127.0.0.1:5440/postgres?sslmode=disable"))
	if err != nil {
		return nil, err
	}
	config.ConnConfig.Tracer = otelpgx.NewTracer()
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := waitFor(ctx, "postgres", func(ctx context.Context) error { return pool.Ping(ctx) }); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// Redis connects to REDIS_ADDR with a span per command, waiting up to 30 s for the server.
// Tracing starts once it's reachable, so the pings while Redis starts up don't become failed
// traces.
func Redis(ctx context.Context) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{Addr: Env("REDIS_ADDR", "127.0.0.1:6390")})
	if err := waitFor(ctx, "redis", func(ctx context.Context) error { return client.Ping(ctx).Err() }); err != nil {
		client.Close()
		return nil, err
	}
	if err := redisotel.InstrumentTracing(client); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}

func waitFor(ctx context.Context, what string, ready func(context.Context) error) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		err := ready(ctx)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s is not reachable: %w", what, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
