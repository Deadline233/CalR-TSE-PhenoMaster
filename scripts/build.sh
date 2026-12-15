#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
go test -mod=vendor ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -buildvcs=false -trimpath -ldflags='-s -w -H=windowsgui' -o dist/TSE_TimePlot.exe ./cmd/tse-timeplot
printf '%s\n' 'Built dist/TSE_TimePlot.exe'
