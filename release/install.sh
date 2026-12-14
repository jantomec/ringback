#!/bin/sh
# Installs or updates ringback's parts on this machine from a GitHub release, with no copy of
# the repository (docs/setup.md). Each goes where a build from the repository puts it, so the
# two ways mix, and the binary it replaces is kept beside it as .previous:
#   hub     ~/.local/bin/ringback-hub, and on a first install ~/.config/ringback/hub.toml
#   agent   ~/.local/bin/ringback-agent, on macOS Apple's renderer beside it, and the ringback mod in
#           ~/.claude/skills/ringback, which every Claude Code session loads
#   speech  ~/ringback-speech, with what its install.sh fetches (2.7 GB), the binary in bin/
# Once a part is set up (the hub's config filled in, the agent or node paired), it's started
# as a service, or restarted, with its own `install`; until then this says what's left.
#
#     curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- PART...
#
# RINGBACK_VERSION=v0.2.0 installs that release rather than this one; RINGBACK_FROM=DIR
# installs from a folder that holds a release's files (SHA256SUMS and the archives), to try
# them before they're published (release/README.md).
set -eu
repo=     # the release's repository (owner/name), which its workflow writes here
release=  # and the release, its tag
die() { echo "$*" >&2; exit 1; }
usage="usage: install.sh hub | agent | speech ...  (docs/setup.md)"
[ $# -gt 0 ] || die "$usage"
for part; do
    case $part in hub | agent | speech) ;; *) die "$usage" ;; esac
done

case $(uname -s) in
Darwin) os=darwin arch=universal ;;
Linux)
    os=linux
    case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) arch=$(uname -m) ;;
    esac
    ;;
*) die "ringback installs on macOS and Linux; this is $(uname -s)." ;;
esac

from=${RINGBACK_FROM:-}
if [ -n "$from" ]; then
    from=$(cd "$from" && pwd)
    release="the files in $from"
else
    [ -n "$repo" ] || die "This install.sh isn't a release's: use the one from a release, or set RINGBACK_FROM."
    release=${RINGBACK_VERSION:-$release}
fi

# get NAME FILE: one of the release's files
get() {
    if [ -n "$from" ]; then
        cp "$from/$1" "$2"
    elif command -v curl > /dev/null; then
        curl -fsSL --retry 3 -o "$2" "https://github.com/$repo/releases/download/$release/$1"
    else
        wget -q -O "$2" "https://github.com/$repo/releases/download/$release/$1"
    fi
}
sha256() {
    if command -v sha256sum > /dev/null; then sha256sum < "$1"; else shasum -a 256 < "$1"; fi | cut -c1-64
}
# put FILE DEST: installs a binary, keeping the one it replaces as DEST.previous
put() {
    mkdir -p "$(dirname "$2")"
    [ ! -e "$2" ] || cp -p "$2" "$2.previous"
    cp "$1" "$2.new"
    chmod 755 "$2.new"
    mv -f "$2.new" "$2"
}
# paired FILE: whether an agent's or a node's config has its key from pairing, or a token
# that isn't the example's
paired() {
    [ -f "$1" ] || return 1
    grep -q -E '^key *= *"[0-9a-f]{64}"' "$1" && return
    grep -q -E '^token *= *"[^"]{16,}"' "$1" && ! grep -q -E '^token *= *"SAME AS' "$1"
}
next=
later() { next="$next
  $*"; }

bin="$HOME/.local/bin"
claude="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"

hub() {
    put "$1/ringback-hub" "$bin/ringback-hub"
    config="$HOME/.config/ringback/hub.toml"
    if [ ! -e "$config" ]; then
        mkdir -p "$(dirname "$config")"
        (umask 077 && cp "$1/hub.example.toml" "$config")
        later "hub: fill in $config (docs/setup.md, step 2), then: $bin/ringback-hub install"
    elif cmp -s "$1/hub.example.toml" "$config"; then
        later "hub: $config is still the example: fill it in (docs/setup.md, step 2), then: $bin/ringback-hub install"
    else
        "$bin/ringback-hub" install
    fi
    echo "hub: $("$bin/ringback-hub" version), in $bin"
}

agent() {
    put "$1/ringback-agent" "$bin/ringback-agent"
    [ ! -e "$1/ringback-render-apple" ] || put "$1/ringback-render-apple" "$bin/ringback-render-apple"
    # The mod: its files changed in place, so running sessions reload it; files a newer
    # release dropped go, but not the types Claude Code writes beside its manifest.
    mod="$claude/skills/ringback"
    mkdir -p "$mod"
    (cd "$mod" && find . -type f ! -path './.claude-plugin/types/*') | while IFS= read -r f; do
        [ -e "$1/mod/$f" ] || rm -f "$mod/$f"
    done
    cp -R "$1/mod/." "$mod/"
    # A ringback mod loaded from elsewhere too, as from a copy of the repository, would run
    # beside this one.
    dirs=${CLAUDE_CODE_PLUGIN_DIRS:-}
    if [ -f "$claude/settings.json" ]; then
        dirs="$dirs:$(sed -n 's/.*"CLAUDE_CODE_PLUGIN_DIRS" *: *"\([^"]*\)".*/\1/p' "$claude/settings.json")"
    fi
    echo "$dirs" | tr ':' '\n' | while IFS= read -r d; do
        case $d in "~"/*) d="$HOME/${d#"~/"}" ;; esac
        if [ -n "$d" ] && grep -q -s '"name": *"ringback"' "$d/.claude-plugin/plugin.json"; then
            echo "Note: sessions here also load a ringback mod from $d (CLAUDE_CODE_PLUGIN_DIRS): take it out of that setting, so they load only $mod, which matches this agent."
        fi
    done
    if paired "$HOME/.config/ringback/agent.toml"; then
        "$bin/ringback-agent" install
    else
        later "agent: pair this computer with the hub: make a pairing code on the hub's portal (Setup), or with \`ringback-hub pair agent\` on the hub's machine, and run the command it gives here; then: $bin/ringback-agent install"
    fi
    echo "agent: $("$bin/ringback-agent" version), in $bin; the mod in $mod"
}

speech() {
    dir="$HOME/ringback-speech"
    sh "$1/install.sh" "$dir"
    put "$1/ringback-speech" "$dir/bin/ringback-speech"
    if paired "$dir/speech.toml" && ! grep -q -E '^hub *= *".*HUB-ADDRESS' "$dir/speech.toml"; then
        "$dir/bin/ringback-speech" install
    else
        later "speech: pair the node with the hub: make a pairing code on the hub's portal (Setup), or with \`ringback-hub pair speech\` on the hub's machine, and run the command it gives here; then: $dir/bin/ringback-speech install"
    fi
    echo "speech: $("$dir/bin/ringback-speech" version), in $dir"
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [ -n "$from" ]; then
    get SHA256SUMS "$tmp/SHA256SUMS" 2> /dev/null || die "$from has no SHA256SUMS: make it there with \`shasum -a 256 *.tar.gz > SHA256SUMS\`."
else
    get SHA256SUMS "$tmp/SHA256SUMS" || die "Can't fetch release $release's SHA256SUMS."
fi
for part; do
    name="ringback-$part-$os-$arch.tar.gz"
    want=$(awk -v name="$name" '$2 == name || $2 == "*" name { print $1 }' "$tmp/SHA256SUMS")
    if [ -z "$want" ]; then
        has=$(sed -n 's/.*ringback-\([a-z]*-[a-z]*-[a-z0-9]*\)\.tar\.gz$/\1/p' "$tmp/SHA256SUMS" | tr '\n' ' ')
        die "Release $release has no $part for $os-$arch; it has: $has"
    fi
    echo "$part: fetching $name ($release)"
    get "$name" "$tmp/$name"
    [ "$(sha256 "$tmp/$name")" = "$want" ] || die "$name isn't the file SHA256SUMS names."
    tar -xzf "$tmp/$name" -C "$tmp"
    "$part" "$tmp/ringback-$part"
done
[ -z "$next" ] || echo "Left to do:$next"
