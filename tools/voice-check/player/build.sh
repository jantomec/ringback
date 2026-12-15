#!/bin/sh
# Builds the player into the folder given, with the hub's own Opus encoder and packages.
set -e
here=$(cd "$(dirname "$0")" && pwd)
hub=$here/../../../hub
mkdir -p "$1"
cp "$hub/go.mod" "$hub/go.sum" "$hub/opus.go" "$here/main.go" "$here/page.html" "$1/"
cd "$1" && go build -o player .
