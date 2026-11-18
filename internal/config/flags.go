package config

import (
	"flag"
	"os"

	"github.com/rs/zerolog/log"
)

// Opts contains the global command-line arguments for Localdev.
var Opts struct {
	WD               string
	Version          bool
	Debug            bool
	Projectfile      string
	ServerAddress    string
	SocketAddress    string
	CollectorAddress string
	// StoreSizes holds the store sizes given on the command line.
	StoreSizes StoreSizeOverrides
}

// ParseFlagsOrDie parses the command line flags and dies if it can not be processed.
func ParseFlagsOrDie() {
	dir, err := os.Getwd()
	if err != nil {
		log.Fatal().Err(err).Msg("could not fetch the work directory")
	}
	Opts.WD = dir

	flag.BoolVar(&Opts.Version, "version", false, "Display the version and exit")
	flag.BoolVar(&Opts.Debug, "verbose", false, "Enable verbose (debug) level of logging")
	flag.StringVar(&Opts.ServerAddress, "server", "localhost:2345", "The address (including port) of the webserver")
	flag.StringVar(&Opts.SocketAddress, "socket", "localhost:2346", "The address (including port) of the websocket")
	flag.StringVar(&Opts.CollectorAddress, "collector-address", "localhost:50000", "The address (including port) of the websocket")
	registerStoreSizeFlags(flag.CommandLine, &Opts.StoreSizes)

	flag.Parse()

	if Opts.Version {
		return
	}
	if len(flag.Args()) != 1 {
		log.Fatal().Msg("missing required entrypoint file")
	}
	Opts.Projectfile = flag.Arg(0)
}
