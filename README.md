<p align="center">
  <img src="docs/images/icon.png" width="112" alt="Ringback's icon: a terminal prompt with the arcs of a ringing phone">
</p>

<h1 align="center">Ringback</h1>

<p align="center">
  <b>Your Claude Code sessions call you back.</b><br>
  When a session finishes or needs you, your iPhone rings. Talk it through, hands-free,<br>
  and it gets back to work.
</p>

<p align="center">
  <a href="#how-it-works">How it works</a> ·
  <a href="#get-started">Get started</a> ·
  <a href="docs/setup.md">Setup guide</a> ·
  <a href="docs/design.md">Design</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/iPhone-iOS_26+-1f2328?style=flat-square" alt="iPhone on iOS 26 or later">
  <img src="https://img.shields.io/badge/sessions-macOS_or_Linux-1f2328?style=flat-square" alt="Claude Code sessions on macOS or Linux">
  <img src="https://img.shields.io/badge/speech-Linux_+_NVIDIA,_or_the_iPhone-1f2328?style=flat-square" alt="Speech on a Linux machine with an NVIDIA GPU, or on the iPhone itself">
  <img src="https://img.shields.io/badge/license-MIT-1f2328?style=flat-square" alt="MIT license">
</p>

<p align="center">
  <img src="docs/images/hero.svg" width="820" alt="A Claude Code session finishes in a terminal, and an iPhone rings with the call">
</p>

Leave a long task running and walk away. When it's done, the session calls your phone, a
voice tells you what happened, and you answer as you would a colleague: *"Push it and open a
pull request."* The session carries on, and calls again if there's more to decide.

It all runs on your own machines, over your own private network such as
[Nebula](https://github.com/slackhq/nebula). The voice is Claude, through Claude Code on your
subscription, and speech runs on your own GPU or on the iPhone. No API key, and no server of
ours in between.

## What it does

- **Rings like a phone call**, through CallKit, even with the phone locked.
- **Lets you interrupt.** Start talking and the voice stops. It answers in about two seconds.
- **Takes instructions.** "Run the tests again" goes straight to the session.
- **Asks for approval by voice.** Permission prompts and questions from the session come to
  the call.
- **Keeps your hours.** Outside work hours, or while you've paused calls, they wait in the app.
- **Calls back.** Any session with ringback on is one tap away.
- **Shows you what a call can't say:** images, PDFs, clips and 3D models, which render live on
  the computer that runs the session as you turn them on the phone.

## The app

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/screens-dark.png">
    <img src="docs/images/screens-light.png" width="820" alt="Three iPhone screens: Recents with two calls waiting while calls are on hold and a shelf of what sessions showed, Sessions with a card for each session and a count of what it showed that's unopened, and a waiting call swiped to send its question to the Claude app or cancel it">
  </picture>
</p>

It works like the Phone app. The pill beside the tabs holds all calls until you let them
through, and it's in Control Center too. When something calls depend on is down, a banner
says what.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/how-it-works-dark.png">
    <img src="docs/images/how-it-works-light.png" width="820" alt="Claude Code sends a briefing to the agent on the same computer, which asks the hub to ring; the hub pushes to the iPhone and carries your voice; the speech node beside the hub hears you and speaks; your words go between the hub and the agent, whose Haiku answers, and what you said goes back to the session">
  </picture>
</p>

- A **mod** in each Claude Code session writes a short briefing when a turn ends and hands it
  to the **agent** on that computer.
- The agent asks the **hub**, a small always-on service, to ring your **iPhone**.
- On the call, your voice goes through the hub to the **speech node**, a machine with a GPU
  that hears and speaks. Without one, the iPhone does that itself.
- The agent answers you through Claude Code and passes on what you ask the session to do.

The computers with sessions and the speech node only dial out to the hub, and the phone talks only to the hub.
The details, and why it's built this way, are in [docs/design.md](docs/design.md).

## Get started

You need:

- an always-on Mac or Linux server for the hub;
- Claude Code on each computer where you run sessions, macOS or Linux, on a subscription that
  includes Opus;
- an iPhone on iOS 26 or later, a Mac with Xcode, and a paid Apple Developer account;
- a private network that all of them reach, the phone included on mobile data;
- optionally, a Linux machine with an NVIDIA GPU (about 5 GB of GPU memory) for better
  speech. Without one, the iPhone hears and speaks the calls itself.

Install each part with one line on its machine:

```sh
# the hub, on the always-on machine
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- hub

# the speech node, on the GPU machine (optional)
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- speech

# the agent and the Claude Code mod, on each computer where you run Claude Code (macOS or Linux)
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- agent
```

Each line ends by telling you what's left to do: fill in the hub's config, then pair the other
machines from the hub's portal. You build the iPhone app from this repository with Xcode. The
[setup guide](docs/setup.md) walks you through all of it, and through building every part
from source instead. To update a machine, run its line again.

Then, in any Claude Code session:

```
/ringback
```

## Status

A working prototype. Calls, approvals by voice, calling back and showing you files all work
on a real iPhone; some newer features are built but not yet tried on the phone. What's been
tested, the known limits and what's next are in [docs/design.md](docs/design.md).

<details>
<summary><b>Repository and development</b></summary>
<br>

| Folder | What's in it |
|---|---|
| `app/` | The iPhone app (SwiftUI), with its Control Center and Lock Screen extension |
| `mod/` | The Claude Code mod (TypeScript) that adds `/ringback` |
| `hub/` | The hub (Go): push, waiting calls, and the call's audio |
| `speech/` | The speech node (Go, sherpa-onnx on CUDA) |
| `agent/` | The agent (Go): each computer's sessions, and the call's model through Claude Code |
| `render/` | The 3D renderers (C++, Swift) |
| `tools/` | The checks and measurements behind the design |
| `release/` | The release builds and the installer |
| `docs/` | The design, the protocol between the parts, and the setup guide |

The checks to run before a commit take about a minute and a half. They need
`app/Config/Local.xcconfig` (setup step 7) and `brew install opus`:

```sh
(cd app && xcodegen generate && xcodebuild -project Ringback.xcodeproj -scheme Ringback \
  -destination 'generic/platform=iOS' -derivedDataPath build -allowProvisioningUpdates build)
claude plugin validate mod && claude plugin test mod
(cd hub && go vet ./... && go test ./... && go build -o build/ringback-hub . && ./smoke-test.sh)
(cd agent && go vet ./... && go test ./...)
uv run --project tools tools/hub-check/hub_check.py > /dev/null
```

They show that the code builds, not that calls work: ringing, push and audio only count on a
real phone.

</details>

## License

[MIT](LICENSE)
