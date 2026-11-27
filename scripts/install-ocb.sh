#! /usr/bin/env bash

# Downloads the OpenTelemetry Collector Builder (OCB) into ./ocb at the repository root, at the
# version in OTELCOLLECTOR_VERSION. Used to build localdevcollector; see CONTRIBUTING.md.
# (The install.sh at the root is the end-user installer for ldev itself.)

set -euo pipefail

cd "$(dirname "$0")/.."

VERSION=$(< ./OTELCOLLECTOR_VERSION)

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$OS" in
    darwin|linux) ;;
    *) echo "unsupported operating system: $OS (localdev runs on macOS and Linux)" >&2; exit 1 ;;
esac

# The release assets are named amd64 and arm64; uname -m says x86_64 or aarch64 on Linux.
MACHINE=$(uname -m)
case "$MACHINE" in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) echo "unsupported architecture: $MACHINE (localdev runs on amd64 and arm64)" >&2; exit 1 ;;
esac

echo "downloading OCB for ${OS}/${ARCH} @ ${VERSION}..."

curl --proto '=https' --tlsv1.2 -sfL -o ocb \
    "https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/cmd%2Fbuilder%2Fv${VERSION}/ocb_${VERSION}_${OS}_${ARCH}"
chmod +x ocb

echo "done!"
