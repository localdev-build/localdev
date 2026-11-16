#!/usr/bin/env bash
set -euo pipefail

mkdir -p ./bin
./ocb --config ./builder-config.yaml
mv ./collector/localdevcollector ./bin/
