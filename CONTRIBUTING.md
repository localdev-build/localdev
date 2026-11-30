# Contributing

Thanks for wanting to help. Bug reports, fixes, docs and ideas are all welcome.

Before you start on something big, open an issue first so we can agree on the approach. Small fixes
can go straight to a pull request.

## What you need

- Go 1.27.4 (see `go.mod`)
- Node.js 22 and npm
- macOS or Linux

## Build from source

```sh
git clone https://github.com/localdev-build/localdev
cd localdev

# 1. Download the OpenTelemetry Collector Builder (OCB) into ./ocb
./scripts/install-ocb.sh

# 2. Install the UI's dependencies
(cd frontend && npm ci)

# 3. Build the collector into bin/localdevcollector
./build-collector.sh

# 4. Build the UI and ldev into bin/ldev
./build.sh

# 5. Build the example projects, then run one
./build-tests.sh
./bin/ldev tests/02_otlpgrpc_shared_env/Projectfile
```

Open http://localhost:2345.

Some things to know:

- `scripts/install-ocb.sh` downloads the OCB version in `OTELCOLLECTOR_VERSION`. Run it again when that file
  changes; an old `./ocb` fails with compile errors.
- The UI is embedded into `ldev` from `build/`. Run `./build.sh` again to see UI changes in the binary.
- `ldev` looks for `localdevcollector` next to its own binary, so keep both in `bin/`.

## Working on the UI

Run `ldev` with one of the example projects, then start Vite in another terminal:

```sh
./bin/ldev tests/02_otlpgrpc_shared_env/Projectfile
cd frontend && npm run dev
```

Vite forwards `/api` to `localhost:2345`. To use another address, set `LDEV_SERVER=host:port`.

## Example projects

`./build-tests.sh` builds every `main.go` under `tests/`.

| Directory | What it shows |
|---|---|
| `tests/00_otlpgrpc_basic` | One service sending telemetry over OTLP |
| `tests/00_stdout_basic` | One service with the stdout exporter |
| `tests/01_otlpgrpc_env` | Two services, each with its own environment |
| `tests/02_otlpgrpc_shared_env` | Two services calling each other, and every kind of metric |
| `tests/03_tracing_showcase` | A gateway, Postgres, Redis, a queue and a worker (needs `brew install postgresql@17 redis`) |
| `tests/04_store_sizes` | Very small stores, to watch old records being overwritten |

## Tests and checks

Run these before opening a pull request:

```sh
go vet ./...
go test -race ./...
(cd frontend && npm run lint && npm run build)
```

CI checks the Go formatting, runs `go vet` and the Go tests with `-race` on Linux and macOS, lints and
builds the frontend, and builds `ldev` for Linux and macOS on amd64 and arm64.

## Where things are

| Path | Contents |
|---|---|
| `main.go` | Start-up and shutdown |
| `internal/config` | Flags, reading and writing the Projectfile, store sizes |
| `internal/project` | Running the services and the collector |
| `internal/guard` | Stops the services if `ldev` dies |
| `internal/store` | In-memory storage for logs, metrics and traces |
| `internal/search` | Queries over the store |
| `internal/api` | HTTP API used by the UI |
| `internal/mcp` | MCP server for coding agents, at `/mcp` |
| `internal/otelserver` | Receives telemetry from the collector |
| `collector/`, `builder-config.yaml` | The bundled collector, built with OCB |
| `frontend/` | The React UI |
| `tests/` | Example projects |

The HTTP API under `/api` exists for the UI. It isn't documented and can change in any release.

## Releasing

A release is built by [GoReleaser](https://goreleaser.com) from `.goreleaser.yaml`, when a tag is
pushed (`.github/workflows/release.yml`):

1. Set the version in `VERSION`, e.g. `0.2.0`.
2. Add a `## [0.2.0] - <date>` section to `CHANGELOG.md`. It becomes the release notes;
   `scripts/release-notes.sh 0.2.0` shows what will be used.
3. Commit, then tag and push: `git tag v0.2.0 && git push origin v0.2.0`. A tag like `v0.2.0-rc.1`
   makes a pre-release, which doesn't update Homebrew. It uses the `0.2.0` section of the changelog,
   unless there's a `## [0.2.0-rc.1]` one.

The workflow checks that the tag matches `VERSION`, builds `ldev` and `localdevcollector` for Linux and
macOS on amd64 and arm64, and publishes `ldev_<version>_<os>_<arch>.tar.gz` with `checksums.txt` and
the Homebrew cask. The cask goes to `localdev-build/homebrew-tap` as a pull request from a branch
`ldev-<version>`, because the tap's `main` only takes pull requests: merge it, and `brew install`
gets the new version.

After a release (not a release candidate):

- Copy the version's `CHANGELOG.md` section to the top of `changelog.mdx` in the
  [docs repository](https://github.com/localdev-build/docs), newest first, as
  `<Update label="0.2.0" description="1 March 2027">…</Update>`, with its `###` headings as `##`.
- Run the Pages workflow of the [landing page](https://github.com/localdev-build/localdev-landing-page)
  (**Actions → Pages → Run workflow**), so `https://localdev.build/install.sh` serves the new
  release's `install.sh` straight away instead of after the next daily run.

To build the same archives locally, without publishing: `goreleaser release --snapshot --clean`
(they land in `dist/`). CI does this on every push, and installs the result with `install.sh`.

`install.sh` at the root is the installer for users. `scripts/` has the tools for developing and
releasing: `install-ocb.sh` (downloads OCB), `third-party-notices.sh` (the licences packed into each
archive) and `release-notes.sh`.

## Pull requests

- Keep each pull request to one change, and explain why it's needed.
- Add or update tests for code changes.
- Add screenshots for UI changes.
- If the change affects how Localdev behaves for users, say so in the description, so the docs can
  be updated.

By contributing, you agree that your contribution is licensed under the
[GPL-3.0](./LICENSE), like the rest of the project.

Everyone taking part is expected to follow the [Code of Conduct](./CODE_OF_CONDUCT.md).
