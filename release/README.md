# Releases

Ready-built parts, so a machine installs ringback without a copy of this repository, Go or a
compiler. Installing from a release is in [docs/setup.md](../docs/setup.md); this is what a
release holds, how one is made, and how to try one first. The iPhone app isn't in it: it's
built with Xcode for your own developer account (setup step 7).

## What's in one

| File | For | Holds |
|---|---|---|
| `ringback-hub-darwin-universal.tar.gz` | a hub on macOS 13 or later, Apple silicon or Intel | `ringback-hub`, `hub.example.toml` |
| `ringback-hub-linux-amd64.tar.gz` | a hub on Linux x86-64 | `ringback-hub`, `hub.example.toml` |
| `ringback-agent-darwin-universal.tar.gz` | each Mac that runs sessions | `ringback-agent`, `ringback-render-apple` (Apple's renderer), `mod/`, `agent.example.toml` |
| `ringback-agent-linux-amd64.tar.gz` | each Linux x86-64 computer that runs sessions | `ringback-agent`, `mod/`, `agent.example.toml` |
| `ringback-speech-linux-amd64.tar.gz` | the speech node | `ringback-speech`, its `install.sh`, `speech.example.toml`, `voices/` |
| `install.sh` | every machine | the installer, with the release's repository and tag written in |
| `SHA256SUMS` | | each file's SHA-256, which `install.sh` checks |

An archive is named for its part, by what the part is (`hub`, `agent`, `speech`) rather than
the machine, so a machine can hold several, and for the platform, with Go's names: the system
(`darwin`, `linux`) and the processor (`amd64`, `arm64`, or `universal` for a Mac binary with
both). Another platform is one more `release/pack.sh` run in the workflow, on a runner of that
kind, with its case in `pack.sh` and `install.sh`; the part has to run as a service there too
(launchd on macOS, systemd on Linux). The Linux binaries are built on Ubuntu
24.04, so they need its C library (glibc 2.39) or a newer one.

The binaries aren't signed with a Developer ID or notarized: they're for your own machines, and
macOS quarantines only what a browser or another app downloads, not `curl`. Each is ad-hoc
signed, as Apple silicon needs, by the Go linker and `swiftc`.

## Making one

Push a tag that starts with `v`:

```sh
git tag v0.2.0 && git push origin v0.2.0
```

[`.github/workflows/release.yml`](../.github/workflows/release.yml) builds each part on the
kind of machine it's for (`release/pack.sh`: the hub and the agent on macOS, the hub, the agent
and the speech node on Ubuntu), then publishes the archives, `SHA256SUMS` and `install.sh` as the
tag's release. Each binary is built as the release: `ringback-hub version` (and the agent's and
the node's) prints its tag, the agent and the node send it in their hello, and the portal's
Status shows what each part runs. The hub also knows its repository, so the portal's Setup
shows the line that installs a new agent or speech node from the same release. A binary built
from a copy of the repository says the commit it was built from instead.

GitHub is at times short of Apple silicon Macs: the `macos` job then waits, is cancelled after
15 minutes ("not acquired by Runner"), and nothing is published. Of the first eleven runs
(December 2026), that ended four of the five started after 13:00 UTC, and none of the six
started before 11:00 UTC, which took 2 to 4 minutes. Run it again later, with Re-run failed jobs
on the run's page or by pushing the same tag on the same commit again:

```sh
git push origin :refs/tags/v0.2.0 && git push origin v0.2.0
```

A tag with a hyphen, such as `v0.2.0-rc.1`, is published as a pre-release, which
`install.sh` skips unless asked for it by name (`RINGBACK_VERSION`).

## Trying one first

Run the workflow by hand (the repository's Actions, release, Run workflow): it builds the
archives and keeps them with the run, without publishing them.

Or build the parts for this machine (a Mac: `hub` and `agent`; Linux x86-64: `hub`, `agent`
and `speech`), and install them from that folder, into a home folder of their own, where nothing is
set up, so no service starts:

```sh
release/pack.sh hub dist && release/pack.sh agent dist
(cd dist && shasum -a 256 *.tar.gz > SHA256SUMS)
mkdir -p /tmp/try && HOME=/tmp/try RINGBACK_FROM=dist sh release/install.sh hub agent
```

On a recent Apple silicon Mac the two took 20 s, building libopus included (2026-12-12). The
speech node's fetches sherpa-onnx (255 MB) to build against.
