#!/usr/bin/env bash

set -eou pipefail 

cd frontend && npm run build && cd - 

go build -o ./bin/ldev *.go
