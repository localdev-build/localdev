package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/localdev-build/localdev/internal/api"
	"github.com/localdev-build/localdev/internal/config"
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
var localdevVersion string

func printIntro(serverURL string) {
	fmt.Println()
	fmt.Printf("    localdev v%s\n", localdevVersion)
	fmt.Printf("\tWeb server: http://%s\n", serverURL)
	fmt.Println()
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stdout})
	config.ParseFlagsOrDie()

	if config.Opts.Version {
		fmt.Println(localdevVersion)
		os.Exit(0)
	}

	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	if config.Opts.Debug {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
	}

	projectfile, err := config.ReadProjectfile(filepath.Join(config.Opts.WD, config.Opts.Projectfile))
	if err != nil {
		log.Fatal().Err(err).Msg("could not read the Projectfile")
	}

	// can not err out as the numbers are currently hardwired,
	store, _ := store.New(store.LogCount(30_000), store.MetricCount(20_000), store.TraceCount(10_000))
	searchEngine := search.NewEngine(store)

	telemetryServer := otelserver.NewTelemetryServer(store)
	go func() {
		log.Debug().Msgf("running a telemetry server: %s", config.Opts.CollectorAddress)
		err := telemetryServer.Serve(ctx, config.Opts.CollectorAddress)
		if err != nil {
			log.Fatal().Err(err).Msg("could not start telemetry server")
		}
	}()

	curator, err := project.NewCurator(projectfile)
	if err != nil {
		log.Fatal().Err(err).Msgf("could not start up the project")
	}
	curator.Start(ctx)

	printIntro(config.Opts.ServerAddress)

	server := api.NewWebServer(ctx, config.Opts.ServerAddress, searchEngine, staticFiles, curator)
	log.Debug().Msgf("webserver listens at %s", config.Opts.ServerAddress)
	if err := server.ListenAndServe(); err != nil {
		log.Fatal().Err(err).Msg("failed to start the web server")
	}
}
