#!/bin/sh
# Builds the helper for each system into the folder given as the first argument.
set -eu
out=${1:?usage: build.sh OUTPUT_FOLDER}
name=run-o-matic-garmin-helper
mkdir -p "$out"
build() { CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags "-s -w" -o "$out/$3" .; }
build darwin arm64 "$name-mac-apple-silicon"
build darwin amd64 "$name-mac-intel"
build windows amd64 "$name.exe"
build linux amd64 "$name-linux"
