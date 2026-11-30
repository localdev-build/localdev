# Changelog

All notable changes to Localdev. The format follows [Keep a Changelog](https://keepachangelog.com),
and versions follow [Semantic Versioning](https://semver.org). While Localdev is at 0.x, a minor
version can change how things work.

## [0.1.0] - 2026-12-01

The first public release.

### Added

- Run every service of a project from one `Projectfile` with `ldev Projectfile`. Ctrl-C stops all of
  them and whatever they started, and so does killing `ldev`.
- A bundled OpenTelemetry Collector. Every service gets the standard `OTEL_*` variables, so there's no
  endpoint to configure in your code.
- A web UI at `http://localhost:2345`:
  - Service status: running, stopped, crashed or failed to start, with PID and exit reason, and a
    notification when a service crashes.
  - Each service's stdout and stderr, under Project → Services → Output.
  - Logs: search, filter by service and level, and jump from a log line to its trace.
  - Metrics: gauges, counters, up-down counters, histograms and summaries.
  - Traces: a waterfall across services, span details, and traces cut short by a crash, naming the
    process that stopped.
  - An environment editor: change variables, restart a service, and save the changes back to the
    Projectfile without losing its comments.
- An MCP server for coding agents at `http://localhost:2345/mcp`. Claude Code, Cursor and other agents
  can check service status and output, and search logs, traces and metrics. Its seven tools only read.
- Configurable memory limits for logs, metric points and trace spans: the Projectfile's `store`
  section, `LDEV_STORE_*` variables or `-store-*` flags.
- Several projects at once: `-server` and `-collector-address` move Localdev, and `collector.receivers`
  moves the collector's ports.
- A custom collector, built with OCB 0.165.0 or later, can replace the bundled one through
  `collector.command`.
- Projectfile errors point to the line. A `command` can use quotes; shell syntax is refused.
- Install with Homebrew (`brew install localdev-build/tap/ldev`, macOS), the install script (macOS and
  Linux), or a tarball. Builds for macOS and Linux, on amd64 and arm64.

### Security

- The UI, the API and the MCP server listen on `localhost` by default. Requests with an unexpected
  `Host` header are refused.
- Changes (editing variables, saving the Projectfile, restarting services) and MCP requests are only
  accepted from the same machine, and not from other websites' pages.
- Variables that change which code a service runs, like `PATH`, `LD_PRELOAD` or `NODE_OPTIONS`, can't
  be set through Localdev. A Projectfile that sets one doesn't start.
- The MCP tools never return environment values. Logs, span attributes and service output that an
  agent reads go to its model provider, so they can carry secrets there.

### Known limitations

- Windows isn't supported natively. WSL2 may work, but hasn't been tested.
- Telemetry is kept in memory only, and is gone when `ldev` exits. When a store is full, the oldest
  records are overwritten.
- Services only show logs, metrics and traces if they send them over OTLP.
- The services' output files stay in the system temp directory after `ldev` exits.
- The HTTP API is undocumented and may change in any release.
