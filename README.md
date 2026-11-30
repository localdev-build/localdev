<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/images/logo-dark.png">
  <img src=".github/images/logo-light.png" alt="localdev.build" width="242">
</picture>

# Localdev

Localdev runs all the services of a project from one file, and shows their logs, metrics and traces
in a web UI on your machine. You don't need Docker, Kubernetes or an account.

## What it does

- Starts every service listed in a `Projectfile` with one command, and stops all of them (and
  whatever they spawned) on Ctrl-C. Services are also stopped if `ldev` itself is killed.
- Starts an OpenTelemetry Collector and points your services at it through the standard `OTEL_*`
  variables, so there's no endpoint to configure in your code.
- Shows each service's status, and tells you when one crashes and why.
- Logs: search, filter by service and level, and jump from a log line to its trace.
- Metrics: gauges, counters, up-down counters, histograms and summaries.
- Traces: a waterfall across services, span details, and traces cut short by a crash.
- Lets you edit environment variables, restart a service, and save the changes back to the
  Projectfile without losing its comments.
- Lets coding agents like Claude Code or Cursor see all of this too, through a built-in MCP server.

Telemetry is kept in memory only, with a fixed size, and is gone when `ldev` exits.

## Install

Localdev runs on macOS and Linux, on amd64 and arm64. Windows isn't supported natively.

With Homebrew, on macOS:

```sh
brew install localdev-build/tap/ldev
```

With the install script, on macOS or Linux:

```sh
curl -fsSL https://localdev.build/install.sh | sh
```

The script checks the download against the release's checksums, and installs into `/usr/local/bin`,
or `~/.local/bin` if it can't write there. `LDEV_VERSION=0.1.0` installs a given version, and
`LDEV_INSTALL_DIR` picks the directory.

Or download a tarball from the [releases page](https://github.com/localdev-build/localdev/releases)
and put both `ldev` and `localdevcollector` in the same directory on your `PATH`.

Upgrading, uninstalling and WSL2: see the
[installation guide](https://docs.localdev.build/installation).

## Quickstart

Write a `Projectfile` next to your code:

```yaml
env:
    DATABASE_URL: postgres://localhost:5432/app
services:
    api:
        command: ./api/main
        env:
            PORT: "8080"
    worker:
        command: ./worker/main
```

Run it:

```sh
ldev Projectfile
```

Then open http://localhost:2345.

Services run from the Projectfile's directory. To show up in the UI, they need an OpenTelemetry SDK
that exports OTLP. `ldev` sets `OTEL_EXPORTER_OTLP_ENDPOINT` and `service.name` for each of them.

The [documentation](https://docs.localdev.build) has a complete walkthrough, the Projectfile
reference, and examples for Go, Python and Node.js. There are also example projects in
[`tests/`](./tests).

## Coding agents

While `ldev` runs, it serves an MCP server at `http://localhost:2345/mcp`. A coding agent can use it
to see which services crashed and why, read their output, and search logs, traces and metrics, so it
can check its changes against the running project. With Claude Code:

```sh
claude mcp add --scope project --transport http localdev http://localhost:2345/mcp
```

`--scope project` saves it in `.mcp.json`: commit that next to your Projectfile, and everyone on the
project gets it.

The tools only read; none of them can change anything. They never return environment values, but
logs, span attributes and service output go to the model like everything else the tools return, and
those can contain secrets.

## Community

Questions, ideas or something to show? Join us on
[Slack](https://join.slack.com/t/localdevbuild/shared_invite/zt-4inwb7uqb-TwC7kQtchmFWqBtqUEaQ1g).
Bugs and feature requests go in [GitHub issues](https://github.com/localdev-build/localdev/issues).

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) to build Localdev from source and run the tests. To report
a security issue, follow [SECURITY.md](./SECURITY.md) instead of opening an issue.

Everyone taking part is expected to follow the [Code of Conduct](./CODE_OF_CONDUCT.md).

## Licence

Localdev is licensed under the [GNU General Public License v3.0](./LICENSE).
