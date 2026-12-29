#!/bin/sh
# Run on Linux x86-64 from an unpacked source tree. Go is only needed here.
set -eu
cd "$(dirname "$0")"
[ "$(uname -s)-$(uname -m)" = Linux-x86_64 ] || {
    echo 'Build and run tests on Linux x86_64. See CLI.md for cross-compilation.' >&2
    exit 2
}
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1
export GOMAXPROCS="${GOMAXPROCS:-2}"
go version
go mod download
go mod verify
go vet ./...
go test -count=1 ./...
go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o yian .
./yian --version
sha256sum yian
