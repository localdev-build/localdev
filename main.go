package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/localdev-build/localdev/internal"
	"github.com/localdev-build/localdev/internal/api"
	"github.com/localdev-build/localdev/internal/config"
	"github.com/localdev-build/localdev/internal/guard"
	"github.com/localdev-build/localdev/internal/otelserver"
	"github.com/localdev-build/localdev/internal/project"
	"github.com/localdev-build/localdev/internal/search"
	"github.com/localdev-build/localdev/internal/store"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

//go:embed build/*
var staticFiles embed.FS

//go:embed VERSION
var versionFile string

// localdevVersion is the version, without the newline the VERSION file ends with.
var localdevVersion = strings.TrimSpace(versionFile)

// shutdownGrace is how long services get to exit after SIGTERM before they are killed.
const shutdownGrace = 5 * time.Second

func printIntro(serverURL, outputDirectory string) {
	fmt.Println()
	fmt.Printf("    localdev v%s\n", localdevVersion)
	fmt.Println()
	fmt.Printf("\tWeb server:     http://%s\n", serverURL)
	fmt.Printf("\tMCP server:     http://%s/mcp\n", serverURL)
	fmt.Printf("\tService output: %s\n", outputDirectory)
	fmt.Println()
}

func main() {
	if grace, ok := os.LookupEnv(guard.EnvVar); ok {
		os.Exit(guard.Run(grace))
	}
	os.Exit(run())
}

// run starts localdev and blocks until it is told to stop. Everything that can fail is done
// before the first service starts; after that, every exit path stops the services first.
func run() int {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stdout})
	config.ParseFlagsOrDie()

	if config.Opts.Version {
		fmt.Println(localdevVersion)
		return 0
	}

	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	if config.Opts.Debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
	}

	projectfilePath := config.Opts.Projectfile
	if !filepath.IsAbs(projectfilePath) {
		projectfilePath = filepath.Join(config.Opts.WD, projectfilePath)
	}
	projectfile, err := config.ReadProjectfile(projectfilePath)
	if err != nil {
		// Printed as it is: the errors can include an example spanning several lines.
		fmt.Fprintf(os.Stderr, "ldev: %s: %v\n", config.Opts.Projectfile, err)
		return 1
	}

	environmentStoreSizes, err := config.StoreSizesFromEnvironment(os.LookupEnv)
	if err != nil {
		log.Error().Err(err).Msg("invalid store size in the environment")
		return 1
	}
	storeSizes := config.ResolveStoreSizes(projectfile.StoreSizes(), environmentStoreSizes, config.Opts.StoreSizes)
	log.Debug().Msgf("store sizes: %d logs, %d metric points, %d trace spans", storeSizes.Logs, storeSizes.MetricPoints, storeSizes.TraceSpans)
	store, err := store.New(store.LogCount(storeSizes.Logs), store.MetricPointCount(storeSizes.MetricPoints), store.TraceSpanCount(storeSizes.TraceSpans))
	if err != nil {
		log.Error().Err(err).Msg("could not allocate the store")
		return 1
	}

	// Bind both ports before starting anything, so a conflict is a clean start-up error.
	telemetryListener, err := internal.Listen(config.Opts.CollectorAddress, "telemetry server (-collector-address)")
	if err != nil {
		log.Error().Err(err).Msg("could not start")
		return 1
	}
	webListener, err := internal.Listen(config.Opts.ServerAddress, "web server (-server)")
	if err != nil {
		telemetryListener.Close()
		log.Error().Err(err).Msg("could not start")
		return 1
	}

	searchEngine := search.NewEngine(store)

	// The guard stops the services if ldev is killed (SIGKILL) or crashes before stopping them.
	processGuard, err := guard.Start(shutdownGrace)
	if err != nil {
		log.Warn().Err(err).Msg("services won't be stopped if ldev is killed")
	}

	curator, err := project.NewCurator(projectfile, processGuard)
	if err != nil {
		processGuard.Release()
		log.Error().Err(err).Msg("could not set up the project")
		return 1
	}

	// The servers outlive the services: they are stopped only after every service and the
	// collector have exited, so telemetry flushed during shutdown is still received.
	serveCtx, stopServing := context.WithCancel(context.Background())
	defer stopServing()

	serverErrors := make(chan error, 2)
	telemetryServer := otelserver.NewTelemetryServer(store)
	go func() {
		log.Debug().Msgf("running a telemetry server: %s", config.Opts.CollectorAddress)
		if err := telemetryServer.Serve(serveCtx, telemetryListener); err != nil {
			serverErrors <- fmt.Errorf("telemetry server: %w", err)
		}
	}()

	server := api.NewWebServer(serveCtx, localdevVersion, config.Opts.ServerAddress, searchEngine, staticFiles, curator)
	go func() {
		log.Debug().Msgf("webserver listens at %s", config.Opts.ServerAddress)
		if err := server.Serve(webListener); err != nil {
			serverErrors <- fmt.Errorf("web server: %w", err)
		}
	}()

	exitCode := 0
	if err := curator.Start(); err != nil {
		log.Error().Err(err).Msg("could not start the project")
		exitCode = 1
	} else {
		printIntro(config.Opts.ServerAddress, curator.OutputDirectory())

		select {
		case sig := <-signals:
			log.Info().Msgf("received %s, stopping services (press Ctrl-C again to force)...", sig)
		case err := <-serverErrors:
			log.Error().Err(err).Msg("stopping services")
			exitCode = 1
		}
	}

	force := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		select {
		case <-signals:
			log.Warn().Msg("killing services")
			close(force)
		case <-stopped:
		}
	}()
	curator.Stop(shutdownGrace, force)
	close(stopped)
	// Not deferred: a panic must leave the guard armed so it still cleans up.
	processGuard.Release()

	return exitCode
}
