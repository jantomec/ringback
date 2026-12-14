#!/bin/sh
# Builds one part of ringback for a release, on the kind of machine it's for, into
# OUT/ringback-PART-OS-ARCH.tar.gz, which holds a folder ringback-PART (README.md):
#   hub     on macOS, one binary for Apple silicon and Intel (darwin-universal), or on Linux;
#           with hub.example.toml
#   agent   on macOS, the agent and Apple's renderer, both universal; or on Linux, the agent;
#           with the ringback mod
#   speech  on Linux x86-64: the node, built against sherpa-onnx (which speech/install.sh
#           --for-build fetches, 255 MB), with the install.sh that fetches the rest on the node
# VERSION is the release's tag, such as v0.2.0, and RELEASE_REPO its GitHub repository
# (owner/name); without them the binaries say which commit they were built from.
#
#     release/pack.sh PART OUT
set -eu
die() { echo "$*" >&2; exit 1; }
[ $# = 2 ] || die "usage: release/pack.sh hub | agent | speech OUT"
part=$1
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$2"
out=$(cd "$2" && pwd)
export VERSION="${VERSION:-}" RELEASE_REPO="${RELEASE_REPO:-}"

case $(uname -s) in
Darwin) os=darwin arch=universal ;;
Linux)
    os=linux
    case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) die "No release build for Linux on $(uname -m)." ;;
    esac
    ;;
*) die "No release build for $(uname -s)." ;;
esac

work=$(mktemp -d)
# Go keeps its module cache (the speech node's, in deps/gopath) read-only.
trap 'chmod -R u+w "$work"; rm -rf "$work"' EXIT
dir="$work/ringback-$part"
mkdir -p "$dir"

case $part in
hub)
    "$root/hub/build.sh"
    if [ $os = darwin ]; then
        cp "$root/hub/build/ringback-hub-universal" "$dir/ringback-hub"
    else
        cp "$root/hub/build/ringback-hub" "$dir/ringback-hub"
    fi
    cp "$root/hub/hub.example.toml" "$dir/"
    ;;
agent)
    # Go needs no C here, and macOS 13 is the oldest the hub supports too.
    if [ $os = darwin ]; then
        for a in arm64 amd64; do
            (cd "$root/agent" && CGO_ENABLED=0 GOOS=darwin GOARCH=$a go build -trimpath \
                -ldflags "-X main.version=$VERSION" -o "$work/agent-$a" .)
        done
        lipo -create -output "$dir/ringback-agent" "$work/agent-arm64" "$work/agent-amd64"
        for a in arm64 x86_64; do
            swiftc -O -target $a-apple-macos13 -o "$work/render-$a" "$root"/render/apple/*.swift
        done
        lipo -create -output "$dir/ringback-render-apple" "$work/render-arm64" "$work/render-x86_64"
    else
        (cd "$root/agent" && CGO_ENABLED=0 go build -trimpath \
            -ldflags "-X main.version=$VERSION" -o "$dir/ringback-agent" .)
    fi
    # The mod's files as git has them, without its tests; its version the release's.
    git -C "$root" ls-files mod | grep -v '^mod/tests/' | while IFS= read -r f; do
        mkdir -p "$(dirname "$dir/$f")"
        cp "$root/$f" "$dir/$f"
    done
    case $VERSION in
    v[0-9]*)
        sed "s/\"version\": *\"[^\"]*\"/\"version\": \"${VERSION#v}\"/" "$root/mod/.claude-plugin/plugin.json" \
            > "$dir/mod/.claude-plugin/plugin.json"
        ;;
    esac
    cp "$root/agent/agent.example.toml" "$dir/"
    ;;
speech)
    [ $os = linux ] && [ $arch = amd64 ] || die "The speech node is built on Linux x86-64."
    sh "$root/speech/install.sh" --for-build "$work/deps"
    sh "$root/speech/build.sh" "$work/deps"
    cp "$work/deps/bin/ringback-speech" "$dir/"
    cp "$root/speech/install.sh" "$root/speech/speech.example.toml" "$dir/"
    mkdir "$dir/voices"
    cp "$root/speech/voices/hadley.wav" "$root/speech/voices/hadley.txt" "$dir/voices/"
    ;;
*) die "usage: release/pack.sh hub | agent | speech OUT" ;;
esac

name="ringback-$part-$os-$arch.tar.gz"
tar -C "$work" -czf "$out/$name" "ringback-$part"
echo "packed $out/$name"
