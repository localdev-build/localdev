package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rs/zerolog/log"
)

// Opts contains the global command-line arguments for Localdev.
var Opts struct {
	WD            string
	Version       bool
	Debug         bool
	Projectfile   string
	ServerAddress string
	// CollectorAddress is where ldev receives telemetry from the collector.
	CollectorAddress string
	// StoreSizes holds the store sizes given on the command line.
	StoreSizes StoreSizeOverrides
}

// usageExitCode is the exit code for a command line ldev can't use, as for an invalid flag.
const usageExitCode = 2

// ParseFlagsOrDie parses the command line flags. It exits if they can't be used.
func ParseFlagsOrDie() {
	dir, err := os.Getwd()
	if err != nil {
		log.Fatal().Err(err).Msg("could not fetch the work directory")
	}
	Opts.WD = dir

	flags := flag.CommandLine
	flags.BoolVar(&Opts.Version, "version", false, "Print the version and exit")
	flags.BoolVar(&Opts.Debug, "verbose", false, "Log what ldev does in detail")
	flags.StringVar(&Opts.ServerAddress, "server", "localhost:2345", "The address (host:port) of the web UI, its API and the MCP server (/mcp)")
	flags.StringVar(&Opts.CollectorAddress, "collector-address", "localhost:50000", "The address (host:port) where ldev receives telemetry from the collector")
	registerStoreSizeFlags(flags, &Opts.StoreSizes)
	flags.Usage = func() { printUsage(flags.Output(), flags) }

	flag.Parse()

	if Opts.Version {
		return
	}
	projectfile, err := projectfileArgument(flags.Args())
	if err != nil {
		fmt.Fprintf(flags.Output(), "ldev: %v\n\n", err)
		flags.Usage()
		os.Exit(usageExitCode)
	}
	Opts.Projectfile = projectfile
}

// projectfileArgument returns the one argument left after the flags: the Projectfile.
func projectfileArgument(args []string) (string, error) {
	switch {
	case len(args) == 0:
		return "", fmt.Errorf("which Projectfile should it run?")
	case len(args) > 1 && strings.HasPrefix(args[1], "-"):
		return "", fmt.Errorf("flags go before the Projectfile: ldev %s %s", strings.Join(args[1:], " "), args[0])
	case len(args) > 1:
		return "", fmt.Errorf("expected one Projectfile, got %d arguments: %s", len(args), strings.Join(args, " "))
	}
	return args[0], nil
}

func printUsage(out io.Writer, flags *flag.FlagSet) {
	fmt.Fprintf(out, "Usage: ldev [flags] <Projectfile>\n\n")
	fmt.Fprintf(out, "Runs the services in the Projectfile, and shows their logs, metrics and traces in a web UI.\n\n")
	fmt.Fprintf(out, "Flags:\n")
	flags.PrintDefaults()
}
