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
  <img src="https://img.shields.io/badge/sessions-macOS-1f2328?style=flat-square" alt="Claude Code sessions on a Mac">
  <img src="https://img.shields.io/badge/speech-Linux_+_NVIDIA,_or_the_iPhone-1f2328?style=flat-square" alt="Speech on a Linux machine with an NVIDIA GPU, or on the iPhone itself">
  <img src="https://img.shields.io/badge/license-MIT-1f2328?style=flat-square" alt="MIT license">
</p>

<p align="center">
  <img src="docs/images/hero.svg" width="820" alt="A Claude Code session finishes in a terminal, and an iPhone rings with the call">
</p>

Leave a long task running and walk away. When it's done, the session calls your phone, a
voice tells you what happened, and you answer the way you'd answer a colleague: *"Push it and
open a pull request."* Your words reach the session, it carries on, and if there's more to
decide, it calls again.

Ringback runs on your own machines and phone, over a private network of yours such as
[Nebula](https://github.com/slackhq/nebula). The voice is Claude through Claude Code, on
your Claude subscription, and the speech models run on your own GPU, or on the iPhone itself:
no API key, and no server of ours in between.

## What a call is like

- **It rings like a phone call.** Locked phone, headphones in, through CallKit. The voice is
  ready the moment you answer.
- **You can interrupt.** Start talking and the voice stops, the way a person would. It answers
  you in about two seconds.
- **You say what's next.** "Run the tests again", "what did you change in the parser?". It
  passes instructions on, answers from the briefing, and tells you when the session replies.
- **You approve by voice.** A permission prompt or a question from the session comes to the
  call. A clear yes or no, or one of its options, answers it in the terminal.
- **It keeps your hours.** Outside your work hours, or while you've paused calls, calls wait in
  the app and ring when you're back. A question can go to the Claude app instead.
- **You can call back.** Every session with ringback on is one tap away, and so are your recent
  calls. Ask for a better model and Opus takes over the call.

## What a session shows you

A call can't show you a render. So a session can also send you something to look at: an
image, a PDF, a short clip or a 3D model. It arrives as a message from the session, with a
picture, and opens full screen in the app. A 3D model (USD, USDZ, GLB, STL) stays on the
computer that runs the session, which renders it as you turn, move and zoom it on the phone,
and plays its animation. Recents keeps what sessions showed you for a week, and each
session's card in Sessions opens what it showed. It isn't messaging: what you want done about
it, you say on a call or in the terminal.

## The app

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/screens-dark.png">
    <img src="docs/images/screens-light.png" width="820" alt="Three iPhone screens: Recents with two calls waiting while calls are on hold and a shelf of what sessions showed, Sessions with a card for each session and a count of what it showed that's unopened, and a waiting call swiped to send its question to the Claude app or cancel it">
  </picture>
</p>

<p align="center"><sub>Recents, with calls on hold and what sessions showed you &nbsp;·&nbsp; Sessions, each with its call button &nbsp;·&nbsp; a waiting question, sent to the Claude app</sub></p>

Built like the Phone app, with one switch of its own: the pill beside the tabs holds every call
until you let them through, and breathes while it does. It's in Control Center too, and the
app's icon counts the calls that wait. When something calls need is down (your hub, the speech
node, Apple's push), a banner at the top says what, in plain words, and goes once it's back.

## How it works

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/how-it-works-dark.png">
    <img src="docs/images/how-it-works-light.png" width="820" alt="Claude Code sends a briefing to the agent on the same Mac, which asks the hub to ring; the hub pushes to the iPhone and carries your voice; the speech node beside the hub hears you and speaks; your words go between the hub and the agent, whose Haiku answers, and what you said goes back to the session">
  </picture>
</p>

A small **mod** in each Claude Code session writes a spoken briefing when a turn ends, and hands
it to the **agent** on that Mac. The agent asks the **hub**, a small always-on service, to ring
your **iPhone**. When you answer, your voice goes to the hub, which passes it to the **speech
node**, a machine with a GPU: Silero hears when you speak and Parakeet what you said. Your words
go to the agent, where Claude, which decides whether you've finished, answers through Claude Code,
on the session's own Mac, and the speech node's voice speaks the answer. What you ask for
goes back to the session, and its answer comes back to the call. Without a speech node, the
iPhone can hear and speak the call itself, with Apple's speech, and only text goes to the hub.

The Macs and the speech node only ever dial out to the hub, and the phone reaches only the hub.
Between calls the speech node lets go of the GPU and its memory; it loads its models while your
phone rings.

How each part works and why, and what's been tried on the phone so far, are in
[docs/design.md](docs/design.md).

## Get started

You need:

- an always-on Mac for the hub, Intel or Apple silicon (it needs nothing installed but your
  VPN), or a Linux machine;
- for the speech node, a Linux machine with an NVIDIA GPU: about 5 GB of GPU memory and
  5.5 GB of RAM during calls, next to nothing between them, and 8.2 GB on disk. It's optional: without one,
  the iPhone hears and speaks calls itself, and gets more of your words wrong;
- Claude Code on each Mac that runs sessions, on a Claude subscription that includes Opus;
- a Mac with Xcode and XcodeGen, to build the app. The hub, the speech node and each Mac's
  agent install from a release, one line on each machine, with no copy of this repository; or
  build them, with Go, CMake and pkg-config from Homebrew;
- an iPhone on iOS 26 or later, and a paid Apple Developer account, for VoIP pushes;
- to show you 3D models, nothing more on a Mac: Apple's own renderer is the fallback, and
  OpenUSD's, which opens more and renders better, is optional ([render/README.md](render/README.md));
- a private network all of them reach, the phone too on mobile data: Nebula, with a lighthouse
  that relays, is the one it's tested on.

### Install

On each machine, one line installs the parts it runs from the latest
[release](https://github.com/jantomec/ringback/releases), with no copy of this repository, Go
or a compiler:

```sh
# the always-on machine (macOS, or Linux x86-64): the hub
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- hub

# the Linux machine with the NVIDIA GPU, if you have one: the speech node
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- speech

# each Mac that runs Claude Code sessions: the agent, with the ringback mod
curl -fsSL https://github.com/jantomec/ringback/releases/latest/download/install.sh | sh -s -- agent
```

One machine can take several parts at once (`sh -s -- hub speech`). Each part then needs
setting up once, and the line says what's left:

1. **The hub:** your APNs key and its address in `~/.config/ringback/hub.toml`, then
   `~/.local/bin/ringback-hub install`, and an account for its portal
   ([setup](docs/setup.md), steps 1 to 3).
2. **The speech node and each Mac:** pair it with the hub. On the portal's Setup page, make a
   pairing code and run the command it gives on that machine; then `ringback-speech install`
   or `ringback-agent install`, as the line says (steps 4 and 5).
3. **The iPhone app:** build it from this repository with Xcode, for your own developer
   account, and install it on the phone (step 7); then enter the hub's address in its settings
   and pair the phone from its banner.

```sh
git clone https://github.com/jantomec/ringback && cd ringback
cp app/Config/Local.xcconfig.example app/Config/Local.xcconfig   # your team ID and bundle ID
```

Run the same line again to update a machine: it fetches the latest release, keeps each old
binary as `.previous`, and restarts its services. `RINGBACK_VERSION=v0.1.0` before `sh`
installs a given release instead. `ringback-hub version` (and `ringback-agent version`) says
which release a part runs, and the portal's Status shows each part's.

[docs/setup.md](docs/setup.md) takes you through all of it, with building each part from this
repository instead. Once everything is set up, a session calls you like this (the mod loads in
every session):

```sh
claude
> /ringback
```

## Status

Ringback is a working prototype: everything below is built and passes its offline checks.

**Tried on a real phone**, locked, with the current code:
- a locked iPhone rings, you talk with the voice and interrupt it, and what you ask to pass on
  goes once you've heard it announced (a call placed through the agent by hand);
- a call waits while no speech node is linked, and rings once one links;
- with no speech node, the phone hears and speaks a call itself (On-device Voice): you talk,
  interrupt, and it answers, on mobile data;
- a Claude Code session calling when it finishes, its answers coming back to the call, and a
  permission and a question with options it asked, answered by voice, a short "yes" or "no"
  included;
- the session calling again with an answer you hung up on, and not after a "bye";
- calling back from Recents, calling a session from the Sessions tab, and Opus taking over a
  call;
- pairing the phone from the portal, from the app's banner;
- a call that can't reach the hub ending by itself, with the app saying why;
- the hub's portal, from the phone;
- a session showing you an image, a PDF, a clip and a 3D model, as messages from it, and
  turning, moving and playing the model live, rendered on the Mac (on Wi-Fi).

**Not yet tried on the phone:** work hours, the hold switch, its breathing light and the
Lock Screen widget; calling a waiting call now, or cancelling it; calls ringing one at a time,
at least a minute apart, and a missed call ringing again; weak signal; calls and asks surviving a restart of the agent
or the hub.

## To do

What each item means is under "Next" in [docs/design.md](docs/design.md).

- [ ] Try on the phone what's only been checked offline (above)
- [x] A call that can't reach the hub ends and says why, rather than staying silent
- [x] A phone proves it's yours before the hub takes its push token
- [ ] A public hub, so no private network is needed
- [ ] A hub hosted for several users, who install only the app and the Mac client
- [ ] End-to-end encrypted calls with On-device Voice
- [ ] Releases: the parts ready-built, one line to install or update them on a machine: v0.1.0 is out, and the hub, the speech node and a Mac's agent run from it; to try a call through them
- [x] Several sessions calling in turn, with retries
- [ ] A better On-device Voice: it works, but doesn't sound good enough yet (later)
- [ ] On-device Voice on a weak signal (later)
- [ ] A phone-network fallback
- [x] Showing you things: images, PDFs, clips and 3D models a call can't say
- [ ] 3D models on Linux: OpenUSD's live view, and an agent there
- [ ] The call history in iCloud
- [ ] Ending a call by voice: built, to try on a call
- [ ] At least 60 s between calls: built, to try on the phone
- [ ] The model choosing how long to wait for you, 2 to 60 s: built, to try on a call
- [ ] Using the app during a call, to open what a session showed you: built, to try on a call
- [ ] Sending text or a link to the phone: built, to try on the phone
- [ ] The caller's name from where the session started and its title: built, to try on the phone
- [ ] Better speech models: Parakeet stays, writing down whole turns; the voice is now Qwen3; both to try on a call
- [x] The speech node's installer can't fetch ONNX Runtime's headers: Microsoft's repository is back, and a release's install needs none
- [ ] Words said just before a call ends reach the session: built, to try on a call
- [ ] A call you decline puts calls on hold, and waits until you call it: built, to try on the phone
- [ ] "Claude can't call you" on both tabs: built, to see on the phone
- [ ] The voice calls back rather than wait on the line, without the minute between calls: built, to try on a call
- [ ] The voice's style from real phone calls: telling in parts, the next ready for your mm-hmm: built, to try on calls
- [ ] The agent troubleshooting its link with a session: built, to try on a call
- [ ] Starting a session from the phone, in a Ghostty window on the Mac, and switching ringback on and off in running ones: built, to try from the phone
- [ ] Ringback in the car (CarPlay): calls ring and talk there; "Call webshop on Ringback" by Siri is built, to try; its own screens wait for Apple's approval, requested 2026-12-09

<details>
<summary><b>Repository and development</b></summary>
<br>

| Folder | What's in it |
|---|---|
| `app/` | The iPhone app (SwiftUI), with its Control Center and Lock Screen extension |
| `mod/` | The Claude Code mod (TypeScript) that adds `/ringback` |
| `hub/` | The hub (Go): push, waiting calls, and the call's audio and timing |
| `speech/` | The speech node (Go, sherpa-onnx on CUDA): hearing and speaking |
| `agent/` | The agent (Go): each Mac's sessions, and the call's model through Claude Code |
| `render/` | The 3D renderers (C++, Swift): a model a session shows you, rendered on its computer |
| `tools/` | The checks and measurements behind the design, each with a README |
| `release/` | Releases: what builds each part's archive, and the installer ([release/README.md](release/README.md)) |
| `docs/` | The design, the protocol between the parts, the setup guide, and the images here |

Before every commit, these show that everything builds and passes its offline checks, in about
a minute and a half. They need `app/Config/Local.xcconfig` (step 7 of the setup) and
Homebrew's `opus` (`brew install opus`), which a plain `go build` of the hub links:

```sh
(cd app && xcodegen generate && xcodebuild -project Ringback.xcodeproj -scheme Ringback \
  -destination 'generic/platform=iOS' -derivedDataPath build -allowProvisioningUpdates build)
claude plugin validate mod && claude plugin test mod
(cd hub && go vet ./... && go test ./... && go build -o build/ringback-hub . && ./smoke-test.sh)
(cd agent && go vet ./... && go test ./...)
uv run --project tools tools/hub-check/hub_check.py > /dev/null
```

They prove the code builds, not that calls work: ringing, push and audio count only on a real
phone. Before calling the phone, `tools/line-check` places a whole call through the real hub,
agent and speech node, with a stand-in phone, and the speech node checks itself with
`speech/check.sh`.

</details>

## License

[MIT](LICENSE)
