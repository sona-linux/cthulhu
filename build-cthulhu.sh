#!/usr/bin/env bash

set -euo pipefail


go build -o cthulhu ./cmd/cthulhu
go build -tags brlapi -o cthulhu-braille ./cmd/cthulhu-braille
echo "Cthulhu has been built."
exit 0
