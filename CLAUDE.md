# ringback

Claude Code sessions call the user's iPhone when they're done, talk the result through and
take spoken replies. `docs/design.md` is the source of truth: how it works, why, what's
turned down, the limits, what's tried on the phone (its "Status") and what's next. Read it
first. `docs/setup.md` installs it and places a test call; `docs/protocol.md` is how the
parts talk to each other.

## The parts

- `app/`: the iPhone app (SwiftUI, generated with XcodeGen), with its Control Center control
  and Lock Screen widget (`app/Controls`); its settings are on a sheet in the app, from the
  gear.
- `hub/` (Go): one always-on machine, a Mac or a Linux server. Push (APNs), work hours, the
  hold and the calls that wait, the sessions you can call, each call's audio (WebRTC, Opus)
  and timing, the portal.
- `speech/` (Go, sherpa-onnx on CUDA): the optional speech node on a Linux machine with an
  NVIDIA GPU. Hears (Silero, Parakeet v2) and speaks (Qwen3-TTS in Phonon's Hadley voice, a
  whole reply in one take, through audio.cpp's server; or Kokoro `af_heart`).
  Without one, the phone's On-device Voice hears and speaks, and only text crosses.
- `agent/` (Go): each computer with sessions, macOS or Linux. The mods' socket, each call's state, and the call's
  model as `claude -p` on the user's subscription.
- `render/` (C++ and Swift): what renders a 3D model a session shows you, on its computer:
  OpenUSD's Storm (`ringback-render`), or on a Mac without it, Apple's fallback.
- `mod/` (TypeScript): the Claude Code mod in each session. `/ringback`, the call briefing,
  and putting permissions and questions to the call.
- `release/`: releases. A tag `v*` builds each part on GitHub (`.github/workflows/release.yml`,
  `release/pack.sh`) and publishes it with `release/install.sh`, which installs or updates a
  machine's parts with one line (`release/README.md`).
- `tools/`: checks and measurements, each with a README. The Python ones run in the tools'
  environment (`uv run --project tools ...`); the stand-in phone the call checks use is
  `tools/stand-in-phone`.

## Status

All of the above is built. What's been tried on the phone with the current code, and what's
only been checked offline, is under "Status" in `docs/design.md`, the one place it's kept;
known problems left until testers report them are under "Limits and risks".

Before calling the phone, try a change offline: `tools/hub-check` for the hub's side of a
call, `tools/session-check` for a real Claude Code session placing its calls through the mod,
agent and hub, and `tools/line-check` for a whole call through the real hub, agent and speech
node with a stand-in phone, and `tools/view-check` for a model's live view through the real hub,
agent and renderer.

## Checks

Run before every commit; together they take about a minute and a half (96 s on 2026-11-03):

```sh
(cd app && xcodegen generate && xcodebuild -project Ringback.xcodeproj -scheme Ringback \
  -destination 'generic/platform=iOS' -derivedDataPath build -allowProvisioningUpdates build)  # 0 Swift warnings
claude plugin validate mod && claude plugin test mod
(cd hub && go vet ./... && go test ./... && go build -o build/ringback-hub . && ./smoke-test.sh)
(cd agent && go vet ./... && go test ./...)
uv run --project tools tools/hub-check/hub_check.py > /dev/null  # the hub's call with stand-ins
```

They prove the code builds, not that calls work. Ringing, push and audio count only when
verified on the phone (see working rules), with the user answering a real call.

## Environment

This repo is public and holds only what someone else needs to install ringback. The
user's personal setup and info (hardware, machines, Nebula addresses, accounts, location)
stay in Claude's private memory for this project. Don't commit IP addresses, hostnames,
keys or certificates.

What it needs to run is under "You need" in `docs/setup.md`.

## Working rules

- Build a rough version, say what's untested, and move on: tuning and edge cases wait
  until testers report a real problem ("Limits and risks" in `docs/design.md`).
- The to-do list is "Next" in `docs/design.md`: tick an item off there when it's done.
- The README is for people deciding to try ringback: keep it short and plain, with no status
  lists, to-dos or details. Those go in `docs/design.md`, and how to set it up in
  `docs/setup.md`.
- Verify every change to calls on the real phone (locked, on mobile data, with headphones).
  Simulator runs and unit tests don't count for ringing, push or audio.
- Facts marked unverified or "not checked" in `docs/design.md` must be checked against
  current docs before building on them.
- A script that measures or checks something for a decision (a benchmark, an evaluation,
  a network check) goes in `tools/<name>/` from the start, with a README that says how to
  rerun it, and the design cites it next to its results. Look at `tools/` before writing
  one. The scratchpad is only for throwaway output such as audio, logs and test state.
- Before every commit, scan the full content of every staged file and the commit message
  for personal details. The list of strings to look for is in Claude's private memory,
  because the list itself is personal.
- Git: commit often, on `main`, without waiting to be asked; push when several commits have
  stacked up or a feature is built. Use a branch only for a change suspected of breaking
  other parts, so `main` keeps a working version until the change is ready; then merge it
  fast-forward and delete the branch. When a pushed feature is built, tag a release (`git tag
  vX.Y.Z && git push origin vX.Y.Z`), the next number after the last tag: the patch for a fix,
  the minor for a feature.
- Installing on the phone over the network needs it unlocked and on the same Wi-Fi as the
  Mac. Ask the user for that before installing, and for the test setup before a test call.
