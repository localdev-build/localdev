#! /usr/bin/env bash

set -euo pipefail

VERSION=$(< ./OTELCOLLECTOR_VERSION)
PLATFORM=""

_OS_VENDOR=$(uname | tr -s "[:upper:]" "[:lower:]")
_MACHINE_PLATFORM=$(uname -m)

echo "downloading OCB for ${_OS_VENDOR}/${_MACHINE_PLATFORM} @ ${VERSION}..."

curl  --proto '=https' --tlsv1.2 -sfL -o ocb \
"https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/cmd%2Fbuilder%2Fv${VERSION}/ocb_${VERSION}_${_OS_VENDOR}_${_MACHINE_PLATFORM}"
chmod +x ocb

echo "done!"
