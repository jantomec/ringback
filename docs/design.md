# ringback — design

How ringback works, why it's built this way, and what's left to do. `docs/setup.md` installs
it, and `docs/protocol.md` specifies how its parts talk to each other.

## Goal

Your Claude Code sessions call your iPhone when they finish or need you. Each one tells you
what it did, and you talk it through hands-free, with the phone locked in your pocket and on
mobile data. It all runs on your own machines and your Claude subscription: no API key, and
no server of anyone else's in between, apart from Apple's push service.

## What a call does

1. **It rings like a phone call.** A locked phone rings through CallKit, in your headphones
   too, with the session as the caller, its project and title ("ringback · Whole turns"), and a
   few words on what the call is about.
2. **It's a conversation.** The voice lets you finish: its model reads your words at each
   pause, and waits if you're going on. You can interrupt mid-sentence: the voice stops the
   moment it hears you, then answers you or carries on from the sentence it stopped in, going by
   what you said and what you'd heard. A "mm-hmm" in the middle of a sentence agrees to nothing.
3. **One session per call.** The voice opens with what's new, then what needs you. What you
   want done goes to that session, and its answer comes back to the call. If you've hung up
   by then, or hung up without a word before you'd heard it, the session calls again; not
   after a "bye".
4. **You approve by voice.** A permission prompt or a question the session asks you comes to
   the call. A clear yes or no settles a permission; a question takes one of its options or
   your own words. The terminal shows the prompt at the same time, and whichever you answer
   first decides.
5. **Only while you're away.** `/ringback` switches calling on in a session, and off again
   when you're back.
6. **It keeps your hours.** Outside your work hours, or while you've put calls on hold,
   calls wait in the app and ring when you take calls again. A question that waits can go to
   the Claude app instead.
7. **You can call back.** Any call in your history, and any session with ringback on, is a
   tap away in the app.
8. **The model you choose.** The app's Settings choose the model for conversation, and it
   starts as what your Claude Code sessions use. Ask on a call for a better one and Opus takes
   the call over, with everything said so far.
9. **It understands you.** Recognition copes with non-native accents. When a reply is
   unclear, the voice asks instead of guessing, and a permission is granted only on a clear
   yes.
10. **The session is told how it went.** After each call it gets a note: answered and for how
    long, or not answered. The call's transcript is in the project.

## The parts

```
  Mac with Claude Code sessions        always-on machine             iPhone
  ┌───────────────────────────┐        ┌────────────────────┐        ┌─────────────────┐
  │ session ── ringback mod   │        │ hub                │◀───────│ app             │
  │               │ socket    │  link  │  push, hold, work  │  HTTP, │  CallKit, audio │
  │               ▼           │───────▶│  hours, waiting    │  call  │  Recents,       │
  │ agent ── call's model     │        │  calls, sessions,  │  audio │  Sessions, hold │
  │          (claude -p)      │        │  the call's audio  │        └─────────────────┘
  └───────────────────────────┘        │  and timing,       │                ▲
                                       │  portal            │── Apple push ──┘
  machine with a GPU                   └────────────────────┘
  ┌───────────────────────────┐  link            ▲
  │ speech node: Silero,      │──────────────────┘
  │ Smart Turn, Parakeet,     │
  │ Qwen3-TTS                 │
  └───────────────────────────┘
```

| Part | Runs on | Does |
|---|---|---|
| **app** (`app/`, Swift) | an iPhone on iOS 26 or later | rings through CallKit when a VoIP push comes; carries the call's audio to the hub (WebRTC, Opus), or with On-device voice hears and speaks the call itself; Recents, Sessions and the hold switch; what sessions show you, with its notification extension, and a model's live view; its settings, on a sheet from the gear |
| **hub** (`hub/`, Go) | one always-on machine | the phone's endpoints; pushes through Apple (APNs); work hours, the hold and the calls that wait; the sessions you can call; each call's audio (WebRTC through Pion, Opus through libopus) and its timing; what sessions show you, kept a week, and a model's live view, relayed; the portal |
| **speech node** (`speech/`, Go with sherpa-onnx) | a Linux machine with an NVIDIA GPU | hearing: Silero VAD v5, Smart Turn v3.2, Parakeet TDT 0.6B v2; speaking: Qwen3-TTS 1.7B in Phonon's Hadley voice, through audio.cpp, or Kokoro v1.0 `af_heart` |
| **agent** (`agent/`, Go) | each Mac that runs sessions | the mods' socket; each call's state; the call's model as `claude -p`, on your Claude subscription; the call transcripts; sends what sessions show you to the hub, and streams a model's live view from its renderer |
| **renderer** (`render/`, C++ and Swift) | beside the agent, optional | renders a 3D model a session shows you: its picture, and its live view as H.264; OpenUSD's Storm, or on a Mac without it, Apple's SceneKit |
| **mod** (`mod/`, TypeScript) | each Claude Code session, as a plugin | `/ringback`; has the session write its call briefing; brings what you say on a call to the session as a prompt; puts permissions and questions to the call; the `show` tool |

**Who dials whom.** The agent and the speech node each open one WebSocket to the hub, with a
token from the hub's config, and keep it open. The phone makes requests to the hub and
connects the call's audio to it. The hub pushes to the phone through Apple. Nothing dials the
Macs, the speech node or the phone, so only the hub needs an address the others can reach.

The hub is built for macOS (`hub/build.sh`: one binary for Intel and Apple silicon, libopus
linked in, needing nothing installed), and builds and passes its checks on Linux too, where
`install` makes it a systemd service. The agent runs where the sessions run, on a Mac; it
builds on Linux too, but has no service there yet.

### Who does what in a call

- **The hub owns the call's timing:** the audio both ways; when you start and stop speaking,
  from the speech node's events; stopping the voice the moment you interrupt; cutting each
  reply into pieces to speak; and how much of each you've heard.
- **The agent owns what's said:** the call's state (placed, held, answered, remembered for
  calling back), the model and its tools, holding what's passed on until you've heard
  it announced, the transcript, and the note to the session afterwards.
- **The speech node runs the models:** it hears your audio and says when you speak and what
  you said, and turns text into speech. It has no state of its own about calls.
- **The mod is the session's side:** the briefing, the session's prompts and answers, and
  what the session asks you.

## A call, step by step

1. **The briefing.** When a turn ends in a session with ringback on, the mod has the session
   write its call briefing in one more turn: a first line "Subject: " with 3–8 words, shown on
   the phone as it rings, then at most 300 words written to be spoken: what's new, what needs
   you, and what the voice needs to answer likely questions. The session has its whole
   context and a warm prompt cache then, so this turn is quick and cheap. The mod gives the
   briefing to the agent on its Mac. If you're on a call with that session already, the
   briefing goes to the call as news instead.
2. **Placing the call.** The agent makes a random call ID, which is the call's secret, and
   asks the hub to ring. The hub either holds the call (outside your hours, on hold, or with
   no speech; see the next sections) or rings: a VoIP push to every paired phone with the
   call's ID, project, subject and session, and a word to the speech nodes to load their
   models (about 5 s with Qwen3, while the phone rings). The agent starts the model on the briefing at
   once, so its opening is written while the phone rings, as a person thinks of what to say
   while the other side picks up.
3. **Ringing.** The phone rings for 30 s. Meanwhile the app reaches the hub (`/ping`, each
   try waiting 3 s, then 6, then 12) and makes its WebRTC offer, marked as ringing, with all
   its addresses in it. The hub asks the agent that placed the call to accept it, and the
   audio connects before you answer. Until you do, the phone sends no microphone and the hub
   plays nothing. If the offer couldn't go while it rang, it goes once you've answered. A call
   whose audio hasn't connected 20 s after you answer ends: the phone says why on the call
   ("Ringback can't reach your hub. Check that your VPN is on."), then in a notification and
   on the app's banner. If you hang up first, it still says why.
4. **Answering.** The app tells the hub (`/answered`), and the voice speaks its opening.
5. **Hearing you.** The hub decodes your audio and sends it to the speech node at 16 kHz.
   Silero says when you start and stop speaking. Each time you stop, Parakeet writes down your
   whole turn so far, everything you've said since the voice last started speaking, and when it
   writes nothing, writes it down once more from just before you began (it misses a short "Yes."
   with a second of audio before it). At every pause of about 0.7 s, those words go to the hub:
   whether you've finished is for the model to say. Smart Turn still scores each turn, for the
   log.
6. **The reply.** The hub gives your words to the agent, and the model answers in a Claude Code
   session that stays open for the whole call, so each turn sends only what's new, or writes
   `[wait N]` if you're going on (Whose turn it is, below). Its first words come about 0.9 s after
   your turn on Opus, 1.2 s on Haiku and 2 s on Sonnet (`tools/reply-speed`). The agent passes
   the reply to the hub a sentence at a time as it's written, the hub cuts it into pieces, the
   speech node speaks each, and the hub plays them.
7. **Passing it on.** What you want done goes to the session (Acting on the call, below). The
   mod collects it once a second and submits it to the session as a prompt; the session's
   answer comes back to the call as a note, and the voice tells you once it has finished
   speaking and you aren't. If you hang up before you've heard a reply that came after it to
   its end, the session calls again, with its answer as the briefing; once. Not if you spoke
   once the voice had started on it: a "bye", or anything else you said over it, makes hanging
   up your choice. Noise that cut the voice off doesn't count, once its turn comes back with
   no words.
8. **The end.** Either side hangs up: you, or the voice, once you've said goodbye or only the
   session's work is left (Ending the call, below). The agent finishes the transcript and leaves the
   session a note on how the call went: answered and for how long, with the transcript's path;
   not answered, and when it rings again; or answered but the audio never connected. The note is added to
   the session's conversation without starting a turn, so it can't set off another call, and
   it says it's from ringback: unsigned, the session took it for your words.

### Speaking a reply

The speech node's voice, Qwen3-TTS, speaks a whole reply in one take. The node's hello says so
(`whole_replies`), so the hub waits until the model has written all of the reply and sends it
as one piece. The node streams the take as it's made: first audio comes 0.02–0.07 s after the
text, about 3× faster than it plays, and the voice has no joins to hear. Pieces made
separately, as before, joined audibly wherever they met, and a fresh start at each sentence
changed how sentences began.

A take comes in parts: 0.08 s at first, then twice as much each time, up to about a second.
Played as it came, every reply had a hole after its first 0.08 s, as the second part took
0.12 s to come (on a GPU with 6 GB), and the phone bent the sound to cover it: in a simulated
call, by more than 10 ms in the first second of 16 of 30 replies (`tools/voice-check`). So the
hub starts a reply once it has 0.2 s of it, 0.12 s later than before, and then the same was so
of 1 of 30. It does that too if the voice ever runs dry partway, which its log then says. The joins between the parts
aren't heard: each is a kink of one sample, gone once Opus has coded it.

What it costs is the wait for the whole reply. On Opus the first sentence was complete 1.31 s
after your words were sent and the whole reply 1.66 s (medians; the slowest, 138 words, 4.68 s;
`tools/reply-speed`), so the voice starts about 0.35 s later than it would with the first
sentence alone. Every reply of 102 in real calls was under 65 words. When the model writes
some words and then calls a tool, as when it passes your words to the session, the words before
the tool go at once as a take of their own (the agent's `break`): the turn can go on for
seconds after them.

While a take is still streaming, more of it has arrived than has played, and less than it will
be, so what you've heard of it is its text at the voice's pace: the call's measured seconds a
character once a piece is done, and 0.055 s before. Spread over the audio so far, as for Kokoro's
pieces, it had you hearing nearly all of a reply 3 s into it, so "mm-hmm" seemed to come at the
end.

Cutting a take off, when you interrupt, closes its request to audio.cpp's server, which stops
within a chunk or two: the next reply's first audio came 0.34–0.36 s after a cut, in 30 cuts
at random points (`tools/tts-trial`).

If the server dies, or a take goes 5 s with no audio, at its start or partway, the node starts
it again and the reply goes on: from the sentence it was in, after the voice says "The voice
server crashed and has been restarted. Continuing from the last sentence." (or only the first
sentence of that, when none of the reply had come). The node has no word timings from the
voice, so where that sentence starts comes from the audio it sent and the voice's pace, with a
margin of 15% (at least a second) back, so a sentence may be said twice rather than missed. The
phone still plays what had come before the crash, which runs 3× ahead, so the gap you hear is
shorter than the restart.

A node with `voice = "kokoro"`, and On-device Voice, still take a reply in pieces: the first
sentence on its own as soon as it's complete, then, one second before a piece ends,
everything finished since, up to its last complete sentence. Kokoro makes each sentence on
its own anyway, about 0.12 s to first audio (`speech/README.md`).

### Whose turn it is

The model decides when you've finished, from your words and the conversation, because nothing
else could tell. On 98 turns of 8 real calls by a speaker who stops mid-sentence to find a word,
Smart Turn, which hears only the sound, waited on 7 of the 50 unfinished ones, and Sonnet reading
the words on 41 (`tools/turn-replay`). At each pause the model gets your words so far:

- **It answers,** if you've said what you wanted to. A short, clear answer to a question you've
  heard is finished, even one word.
- **Or it writes `[wait N]`,** and nothing is said. At your next pause it gets your whole turn
  again, written down in one piece with what you've added, and is told it takes the place of the
  words it had. A session's note waits meanwhile, so the voice doesn't talk over your thinking.
  If you've said nothing N seconds later, it's told so and answers. N is the model's: about 3 s
  in the middle of a sentence, longer if you've asked for a moment to think or look something
  up, and as long as you asked for if you said. The agent keeps it from 2 to 60 s whatever the
  model writes, and a `[wait]` with no number is 3 s; the hub times it. Choosing it in the
  reply's words, rather than in structured output, keeps the reply streaming as it's written:
  Claude Code's `--json-schema` sends the reply as a forced tool call at the end, after any other
  tool call, so the voice couldn't start on its first sentence, and runs one more model turn
  after it (tried with Claude Code 2.1.319). Retest if structured output comes to stream its
  text as it's written, ahead of other tool calls. On your 98 turns of 2026-11-06, Opus chose 3 s 15
  times, 4 s 22 times, 5 s 3 times, 8 s twice and 30 s once; on the 23 unfinished turns you went
  on from, its wait was never shorter than you took (0.2 to 3.5 s), and the 7 finished turns it
  waited on cost 49 s, 30 of them on one where you'd said you'd call back
  (`tools/turn-replay --waits`).
- **If you go on before it's spoken,** its reply is stopped where it is and never spoken. Claude
  Code keeps the turn, so your words stay in its session, and your turn goes on.

Your turn ends when the voice starts speaking: the hub tells the speech node, and what you say
from then on, over the voice or after it, is a new turn. Until then Parakeet writes down the
whole turn again at each stop, because it gets far fewer words wrong in a whole turn than in the
stretches between pauses of 0.2 s: on your recordings, 20 of 519 words in turns of about 30 s
against 44, and a word misheard at the first pause can come out right at the next
(`tools/stt-trial`). A turn of 45 s takes at most 0.36 s to write down, with the voice speaking,
inside the 0.5 s before the turn wait ends; a turn over a minute keeps what its last pause heard,
and only what came since is written down again. A pause that brings nothing new, as a cough,
counts as a stop with no words.

Turns are asked about at 0.7 s of pause: sooner would ask in the middle of more sentences, and
later holds up every reply. So the voice's first words come about 0.7 s plus the model's time
after you stop, whether it's sure or not.

### Interruptions

When you start speaking while the voice talks, the hub stops it at once and keeps the rest of the
reply: the pieces not yet played, and what's still being made. The agent hears how much of it you
heard, word for word. Your words then come at your next pause, and go to the model with what you
heard and what you didn't. They can only be about what you heard, so they can't answer or agree
to anything in the rest. It then does one of three things:

- **Answers you.** Its reply takes the place of the rest, which is dropped, with anything it had
  announced that you hadn't heard yet; it was told that, and does it again if you still want it.
- **Writes `[continue]`,** if you only showed you're listening, or what you said changes nothing.
  The voice goes back to the start of the sentence it stopped in and plays on, as it was, and what
  it held goes as you hear it announced.
- **Writes `[wait N]`,** if you're going on.

Two cases don't need the model, so the voice goes on at once: a stop with no words, as with a
cough, and a bare "mm-hmm", "yeah" or "okay" before you've heard a question in that reply. A
"yes" once you've heard one goes to the model, which takes it as the answer: on a call, a "Yes."
right after a question was one, and a "Yeah." mid-sentence wasn't, so the word alone can't say.
Parakeet can mishear so short a word: in `tools/line-check` a "Mm-hmm." came out as "Mammal.", and
the model, told it had stopped, read that in context and carried on, about a second later than
the word list would have.

A phone that speaks itself can only stop, so with On-device voice the rest is dropped, as it was
before, and the model hears what you'd heard.

Two settings in the app decide what counts as you speaking, and go with each call's offer:
- **Interruption Sensitivity** sets how sure and how long speech must be (0.1 s at the most
  sensitive, 0.35 s at the least): turn it down in noisy places.
- **Ignore Background Noise** is a level gate: speech quieter than a threshold doesn't start a
  turn or stop the voice. With AirPods or the phone at your ear, other people are much farther
  from the microphone than you, so they arrive quieter. Its default kept out another voice
  20 dB below yours, offline. It decides when a turn starts, not what's heard in it. It
  measures the loudness of the speech Silero hears, over as much of it as has come, up to
  400 ms: Pipecat's measure, over the last 400 ms with the silence before the speech and
  smoothed again, rose only as a short word ended, so a loud "yes" never started a turn
  (`tools/short-answers`).

Before that, the phone's voice processing removes echo and background noise, and Voice
Isolation (switched on once in Control Center) more of it.

### Acting on the call

On a call for a session, the model has four tools, served by a small MCP server the agent starts
with each `claude -p`: `pass_to_session` for what you want the session to do or know,
`answer_permission` and `answer_question` for what the session asks you, and `check_session`
(Checking on the session, below). Every call also has `better_model` and `end_call` (Ending the
call, below).

- The model says what it's passing on, or what it will answer, then calls the tool. The message
  is held until you've heard the voice say so, and dropped if you cut it off before; the model is
  then told, and passes it again if you still want it. A tool called before any words waits
  for the sentence after it. If the model reaches for a tool before saying anything, the voice
  says "Okay." at once, so you aren't left in silence.
- What the model writes after a tool isn't spoken if it said something before: it tends to repeat
  itself. Nor is a sentence that names one of its tools: on a call, the model once said the call it
  was about to make ("Then call answer_permission with allow true"). So the agent passes a
  reply on a sentence at a time, which costs no time: the hub speaks only whole sentences.
- Before you've said anything, `pass_to_session` passes nothing: an opening written while the
  phone rings has nothing of yours to pass on.
- The voice does no work itself. Whatever you want written, changed, run or looked up goes to
  the session, even something short. It answers from the briefing only what the briefing
  says.
- When several things need your answer, it says how many, asks them one at a time, and passes
  the answers on together.
- A permission: the model says in plain words what the session wants to do, and whether it
  deletes, overwrites, pushes or spends anything, and takes only a clear yes or no ("I said
  yes" counts). A question: it reads it and its options, and takes your choice or your own
  words; it never chooses for you.
- If you say nothing for 8 s after the voice has finished while the session waits for your
  answer, the voice says it may not have heard you and asks again, once for each thing asked.
  On a call, a "yes" to a permission went unheard, and the voice waited 35 s in silence.

The voice's instructions are in `agent/texts.go`. Its style: short sentences, rounded
numbers, nothing read out that's meant to be seen (tables, lists, code), detail offered
rather than recited, and your words read in context, since speech recognition gets
similar-sounding words wrong, technical ones especially.

**Telling in parts.** With several things to tell, the voice gives one at a time, and goes
on to the next once you've responded, where a "mm-hmm" or "okay" is enough; the first part
says how many there are, each ends on its point, and only the last on a question. That's how
people pass on a lot over the phone: in installments, each acknowledged before the next
(Clark and Brennan, "Grounding in communication", 1991). A part stays at about 40 words at
most: the listening studies favour short replies, and only Clark and Brennan back saying more
per turn when changing speaker is costly, as here.

The model writes all the parts in one reply, with `[pause]` between them, so the next part is
ready before you respond, as a person has their next sentence ready. The first is said as soon
as it's written; once it has played, the next goes as soon as you say "mm-hmm", "okay" or the
like, or make a noise with no words, or after a second of silence, with no turn of the
model's: so about 0.7 s after your "mm-hmm" ends, rather than the 2.5–3.5 s a turn takes. If
you say anything else, the parts not yet said are dropped, and your words go to the model with
them, so it knows what you haven't heard; if you speak over a part, the model is told the
parts after it too, which follow if it carries on, once the part it stopped in has played (fixed
2026-12-15: when the model was asked, the next part went at once, and the hub took it as unheard). A reply that also calls a tool is said
whole, so what it holds goes once you've heard it said, as before. With a briefing of three
updates and a question, the voice before told all of it in a 47-word opening, waited in
silence after "Mm-hmm.", and repeated its question after "Okay."; told to go one at a time it
opened with 17 words, and each "mm-hmm" or "okay" brought the next, at a turn's wait each; in
parts, it opened with "Three things since we last talked. First, the parser fix is merged into
main, and the nightly build passes." and the next parts came with no turn at all
(`TestRealInstallments` in `agent/real_test.go`, Opus 5.5, once each). The second's pause was
timed by the hub at 1.00 s after the part had played (`tools/hub-check`).

### Checking on the session

When the session shows in the app but seems not to hear the call, or its answer doesn't come,
you can ask the voice ("Did the session get that?", "Why isn't it answering?"). It says "Let
me check." and calls `check_session`, which tells it what the agent knows, and it says what it
found:
- whether the session listens: its mod asks the agent for messages once a second, and one that
  hasn't for 10 s isn't listening, as when Claude Code there is closed or stuck;
- whether it's working on a turn, and for how long, or since when it's been idle, which the mod
  says as it asks;
- for each of the last eight things the voice passed to it, on this call or earlier ones: when,
  whether the session took it and how soon, and whether its answer came back; or that it
  wasn't passed, and why, as when you cut the voice off before hearing it say so. A message the
  session took, whose turn has since ended with no answer back, is pointed out: the session may
  have answered in its terminal only.

It's kept in the agent's memory only, so a restart forgets it. Asked whether the session had
the full test suite it had been passed, Opus checked and said "The session got it. It's working
on the test suite right now, and it hasn't sent anything back yet." (`TestRealCheck` in
`agent/real_test.go`, once). What the voice says after `check_session` is spoken, unlike after
its other tools.

### Ending the call

The voice hangs up too, through the model, so its goodbye is its own words, not a script:

- **You say goodbye:** it says a short goodbye back, and hangs up. It doesn't sum anything up.
- **Only the session's work is left,** and you'd only be waiting for its results or its answer:
  the model ends the call itself, without waiting for a goodbye, unless something still waits
  for your answer, or you've asked to wait on the line. It doesn't sum up the call: it says in
  a sentence or two what you agreed and what the session will do, that it'll call you back
  when the session has answered, then a goodbye. What it passes on in the same reply goes
  first. On 13 real calls the session's answer came 7 to 63 s after the voice passed your words
  on, 9 s at the median, and the model's own fillers meanwhile ("While we wait to hear back, is
  there anything else?") weren't spoken, as nothing after a tool is. Asked about the next release,
  the model said "Sure, I'll ask the session about the next release and call you back when it
  answers. Bye for now!", and with "I'll wait on the line" it stayed on (`TestRealCallsBack`
  and `TestRealStaysOn` in `agent/real_test.go`, Opus 5.5, once each). The session's answer
  then comes as its next call, which rings at once: it doesn't wait out the minute between
  calls.

The model calls `end_call` last, after its goodbye. Like the other tools, it's held until
you've heard the reply to its end, and dropped if you speak first: then the call goes on, and
the model is told. It does nothing in the opening, before you've said anything. Once you've
heard it, the agent tells the hub (`hang_up`), and says nothing more, even if the session's
answer comes meanwhile: that rings as a call of its own, as when you hang up. The hub lets the
voice's audio play out, waits a second more for the phone's own buffer, then tells the phone
on the call's data channel, and the phone ends the call through CallKit, as the other side
hanging up. Without that message, the phone would only find its audio lost.

**If you hang up first,** before hearing the voice answer what you said last, or say it would
pass something on, the model gets one more turn once the call has ended, told that you hung up,
and what it passes then goes to the session at once, with your words as they were heard. A turn
it was still writing is stopped first: with Opus 5.5 the stop took 0.01 s, and your request reached
the session 3.6 and 3.9 s after you hung up, in two runs (`TestRealHangUp` in
`agent/real_test.go`). If it hasn't finished within 20 s, your words go anyway, as heard. A
goodbye and nothing else ("Thanks, bye.") passes nothing, without asking the model; words with
an "okay" or a "yes" go to the model, as they may answer what the voice asked. An answer to a
permission or a question isn't given once you've hung up: the terminal asks, as before. The
transcript says what happened.
Before, only what you'd heard announced went, and the model was stopped mid-turn: on a call, a
request said 2 s before hanging up ("ask the session about …, call me back with the answer")
reached the session as nothing but the call's outcome.

### The caller's name

A call rings with the session's project, the folder it started in, and its title in Claude
Code, as "webshop · Checkout page redesign": the name you gave it with `/rename`,
or else the one Claude Code wrote. Several sessions in one project ring apart, and so they're
listed in the app's Sessions tab. The folder is the session's root, which a shell `cd`
doesn't move: named for where it was, a session that had moved into a subfolder rang as
"data". The agent reads the title from the end of the session's transcript, where Claude Code
writes it again as the session goes on (under 1 ms, even for 100 MB), at most every 10 s; a
title that repeats the folder's name is left out, and one over 60 characters is cut.

### Call transcripts

The agent writes each call's transcript into the calling session's project (its root, as
above), under
`.ringback/calls/`: the briefing, your words as recognised, what the voice said and where you
cut it off, and what went to the session. The folder holds its own `.gitignore` of `*`, so
git ignores it without a change to the project. Each message from the call ends with the
transcript's path, and reading a file inside the project needs no permission prompt, which
while you're away would mean another call.

## Where a call's speech runs

Each call uses the first of these:

1. **A speech node linked to the hub.** If several are linked, the hub picks one; for a call
   that rings, it warms them all. Between calls a node holds nothing on the GPU: a small
   process keeps its link (16 MB), and a worker process with the models (2.8 GB of memory,
   2.9 GB of the GPU's, and with Qwen3 audio.cpp's server beside it, 2.6 GB more of memory and
   4.9 GB of the GPU's in all) starts when a call is coming and exits after 60 s without one
   (`speech/README.md`).
2. **The phone itself**, if On-device Voice is on in the app's settings. The hub refuses the
   call's offer for want of a node (503, `"no speech node"`), and the app opens its own link
   to the hub for the call instead (`/phone-speech`, `docs/protocol.md`). The app hears you
   with Apple's on-device recognition (SpeechTranscriber) and a level detector of its own,
   and speaks with the best English voice installed on the phone, through the same audio
   engine, so echo cancellation hears it. Only text crosses the network, and the hub counts
   what you've heard from what the phone says it played.
3. **Neither:** the call doesn't ring. It waits, as a held call does, with the reason; the
   phone gets one notification ("\<project\> wants to talk"), and the app lists the call as
   ringing when the speech computer is back. When a node links, or the phone's own voice is
   turned on, the hub has the agents ask again, and the call rings.

Apple's recognition is the fallback, not the default, because it gets more words wrong: 10.3%
of the words on your own recordings, against Parakeet's 5.9% on the same test (`tools/speech-trial`,
`tools/stt-eval`), answers to permission prompts among them ("allow it once" as "I love it
once"). It did hear in the background with the screen locked, with its final words 0.15 s
after they were asked for, and the app stayed at about 30 MB: the model runs in a system
service.

Nothing about speech nodes is set in the app. A node links to the hub by itself, with its
key from pairing or the hub's token; pairing one, unpairing it, or forgetting one that's gone
for good, is done on the hub's portal.

## When calls ring

**The hold.** Each phone has a hold switch, kept by the hub: on hold, or taking calls. While
every phone is on hold, no call rings, whatever speech there is: calls wait instead. You set
it with the pill beside the app's tabs, with its control in Control Center (also for the Lock
Screen or the Action button), or on the portal, which sets every phone's at once. On hold the
pill breathes in indigo with the number of calls waiting, the app's icon shows that number,
and a Lock Screen widget says when calls are taken again.

**Work hours** are set in the app's settings (From and To, to the minute; From later than
To runs past midnight, and the same time means any time). They set the hold switch at their
edges: on hold when they end, taking calls when they start. Between edges, what you set
stands, as a scheduled Focus you turn off by hand stays off until its next start. The app
sends its hours and time zone with each registration and connection check, and as soon as you
change them. Days of the week aren't covered.

**A held call.** The hub answers that the call is held, and until when, if work hours will
end the hold. The agent keeps the call, without starting the model, and asks again then, or
after 10 min if that's sooner, so hours you widen apply within 10 min; it waits on the wall
clock, so a Mac that slept still asks on time, and keeps its Mac awake meanwhile
(`caffeinate`). A new briefing from the same session replaces the held call's subject and
briefing rather than placing a second call. The hub keeps the calls that wait, and drops one
whose agent hasn't asked about it for 25 min, so a call from a Mac that's gone doesn't wait
forever. When you take calls, the app asks the hub to have them ask again (`/reask`), and they
ring one at a time, in turn.

**Waiting calls in the app** show at the top of Recents, under Waiting, in orange, with when
they ring ("Rings tomorrow at 08:00"). Tapping one calls it now: an outgoing call that
doesn't ring, whose voice opens with the briefing and knows you called while it waited.

**Cancelling a waiting call**, from its swipe action or its details in the app ("Cancel Call"),
or the portal's Status or Calls page ("Cancel call"): it never rings. The hub acts first, so
it works while the Mac that holds the call sleeps: the call leaves the waiting calls at once,
the calls after it can ring (a missed call no longer holds them up), and the hub keeps it as
cancelled for 3 days, unlisted, so its agent hears of it when it next asks about the call. The
agent, told now or then, forgets it and leaves the session a note ("won't ring: the developer
cancelled it on the phone without hearing it"); what the call asked, a permission or a
question the session waits on, goes back to the session's terminal (and the Claude app),
neither allowed nor denied, and the app asks first for a call with a question. Nothing else is
lost: the briefing stays the session's latest, which a call from Sessions opens with, and the
session's next briefing places a new call. A call that rings can't be cancelled; decline it.

**A session that stops listening** (ringback off in it, or the session ended) has its waiting
calls dropped, as its agent sees within half a minute: they won't ring, since the session
couldn't act on what you said.

**One call at a time.** Every Mac's calls share one line, which the hub keeps (`hub/line.go`).
While a call rings or you're on one, a call that would ring is held in turn, as a held call is:
its agent keeps it and asks again, and once the line is free the hub asks the call that's
waited longest, which rings. A call you make yourself takes the line too.

**At least a minute between calls.** Once a call you were on ends, the line rests for 60 s
before a session's next call rings, so you can think about the last one first: a call placed
meanwhile waits in turn until then, with the time ("Rings at 14:05" in the app), and the hub
asks the first in turn again when the rest is over. It matters more now that the voice hangs
up once only the session's work is left, which can be done within the minute. A call you make
yourself doesn't wait, and starts the rest again when it ends; one you didn't answer doesn't
start it, as nothing rings until it does again anyway. Nor does the session's answer to what
the voice passed on, which it said it would call back with: once something is passed on and
its answer hasn't come back to the call, the session's next call within the hour brings it, and
rings as soon as the line is free, ahead of the calls waiting out the rest. The rest is kept in the hub's memory
only, so a hub restarted meanwhile forgets it.

**A call you don't answer** rings again 5 min, 20 min, 1 h, 2½ h and 6 h after it
first rang (at least 5 min after its last ring), and until it does, nothing else rings: you
weren't there, so other calls would only pile up. After its last try it doesn't ring again; it
waits until you call its session, and so does every other call. The phone says whether you
answered, declined or missed a call; one it says nothing of within 75 s, as when it's off,
counts as missed. Meanwhile the call waits under Waiting in the app ("Rings again at 14:05"),
its session is told each time, and calling it now, calling it back from Recents, or calling
its session from Sessions ends the wait: it doesn't ring again, and the next call in turn
rings once you hang up. Each ring starts a fresh model, as the opening is written for it.

**A call you decline** puts every phone on hold, as the hold switch does, so nothing else rings
until you take calls again, from the pill or at the next start of your work hours. The call
itself doesn't ring again: it waits under Waiting ("Declined · call it back") until you call it,
or its session, or cancel it, and the calls after it ring once you take calls. The app shows
the hold at once, and its session is told. A call past its last try, or declined, keeps
waiting so through a time on hold: before, the agent asking about it while on hold made it an
ordinary held call, which rang once you took calls again.

**Calling back.** Tapping any call in Recents calls its session straight away, without
ringing, answered calls too. The agent remembers each call for a day, across restarts, and
the call back gets a fresh model with that call's briefing: for a call you missed, it opens
with what it was about; for one you took, with what changed since, or says nothing has and
asks what you want. If the session wrote a newer briefing since, that follows. If the session
isn't listening any more, the call still connects, but the voice can't pass anything on and
says so. Work hours don't apply: you called. If the agent no longer knows the call, the app
calls the session from Sessions instead, if it's there.

**During another call** (phone, FaceTime, WhatsApp; not another ringback call, after which it
waits its turn), a ringback call rings as call waiting,
with iOS's own Hold & Accept, End & Accept and Decline.

**The connection check.** If the phone can't reach the hub (its VPN off, say), calls ring
but can't connect. So every 30 min the hub wakes the app with a background push, and the app
checks in with the hub. If three tries in about 25 s fail, the app shows a notification
("Claude can't call you"), again after 3 h if the problem stays, and a banner in Recents and
Sessions until the hub is reachable.

## What a session asks

**Permissions.** When Claude Code is about to ask your permission while ringback is on, the
mod puts it to you on a call as well (`PermissionRequest`, which fires only when you'd be
asked, so auto mode's own approvals never ring). The prompt shows in the terminal at the
same time, and whichever you answer first decides. On a no, the session reads your words; a
yes shows as a dim line.

**Questions.** When the session asks you something with options (AskUserQuestion), the mod
holds the question, puts it to you on a call, and gives your answer back as the dialog's own,
so the dialog doesn't show.

**Where it goes:** to the call you're on with that session, as a note; to its call that's
ringing, once you answer; or else to a new call whose briefing asks it. If you don't answer
the call, it waits for the next call with that session you do answer, a call back or the
session's next call. After 15 min without an answer, or when you hang up without one or
switch ringback off, the terminal asks instead.

**Outside your hours** a question waits for the held call, and its 15 min count from when the
call rings. Meanwhile the phone gets one notification ("\<project\> has a question"), as an
ordinary notification your Focus can silence, and the waiting call shows it ("Question ·
rings at 08:00"). Swiping it ("Claude App") sends the question to the Claude app instead: the
agent tells the mod to let the session's dialog show, Remote Control shows it in the Claude
app, and the held call is forgotten and never rings. A permission's prompt shows in the
terminal anyway, and through Remote Control in the Claude app too.

**Remote Control.** A question sent to the Claude app gets there through Remote Control, which
Claude Code starts with every session when "Enable Remote Control for all sessions" is on in
`/config` (`remoteControlAtStartup` in your user settings). Ringback doesn't start it itself:
switching ringback on used to run `/remote-control`, which now and then stopped a few seconds
later to ask something in the terminal, after you'd left, and the session waited on that
question, so it never called. `/ringback` reads the setting, and says when it's off that such
a question will wait in the terminal. Whether Remote Control is on in a session isn't known: no
mod API says so, and the variable Claude Code gives hooks while it is doesn't reach a mod
(`tools/env-check`).

## The model for conversation

The app's Settings sheet, from the gear on Recents and Sessions, chooses the model that talks on
calls, "Default" at first: what a Claude Code session on that Mac would use, the model in its
settings or else Claude Code's own default. The list isn't kept here. Claude Code says which models
it offers, without a model turn, in about 0.5 s (`initialize` on a `claude -p`), and each agent
asks it when it links to the hub, every hour, and when you open the sheet. So a new model shows by
itself, and a name such as `opus` follows new versions. The hub remembers each Mac's list, so a
sleeping Mac's models still show, says which Macs lack a model, and keeps one choice for them all,
as it keeps the hold. It reaches each agent at once, or as it links, because a call needs it
before the phone rings. A Mac that doesn't offer it uses its own default, and the choice stays, in
case it comes back. A call uses the model chosen when it starts.

It's in the app's settings, one level down (Model for Conversation), with the list as the hub
last gave it, and the portal shows it too.

## A better model on the line

When you ask ("can I get a better model on the line?"), the model says so and calls `better_model`,
which is held until you've heard it, like the other tools. Then its process is closed and its
session resumed with Opus (`claude -p --resume <id> --model opus`), with the same tools, so Opus
has the whole conversation, tool calls included. Opus is told it's taking over and speaks first.
From your request to Opus's first words took 6–7 s offline (`tools/handover-check`, in git
history): a short line, then a few seconds of silence. Opus's first turn is mostly uncached and
costs about as much of your usage as ten later turns, once. If Opus isn't available (a usage
limit, or a plan without it), the voice goes silent; there's no way back. On Opus already, it says
so.

The call's Claude Code session runs in a private folder of the call's, and that folder, with
Claude Code's own record of it under `~/.claude/projects`, is deleted when the call ends, so
calls don't pile up there or show in `/resume`.

## The Sessions tab

The app's Sessions tab lists your sessions with ringback on, on every Mac, a card each: the
project, its latest briefing's subject and when, or since when ringback has been on, and a
call of the session's that waits. A session listens while its mod collects from the agent,
once a second; one that hasn't for 30 s isn't listening, nor is one that checks in with
ringback off (Starting a session from the phone). Each agent tells the hub which of its
sessions listen whenever that changes, and every 30 s; the hub drops an agent's sessions when
its link drops, as when its Mac sleeps. The app fetches them every 3 s while the tab shows.

Tapping a card opens what the session showed you ("Showing you things"), with a red count on its
monogram of what you haven't opened; its green phone calls it, always, whatever it showed. A
call starts at once, with a call ID made on the phone. The voice has the
session's latest briefing and opens with what's new; with no briefing yet, it says it knows
nothing of the session's work and asks what you want. A session that stopped listening
meanwhile refuses the call, and the app says so. A call of the session's that waits, held in
turn behind another call, on hold, or outside your work hours, is taken into the call you
make, as a missed one is: its briefing is the session's latest, which the call brings, and what
it asks joins the call, so it doesn't ring after, and the card no longer says a call waits
(fixed 2026-12-14: before, only a missed call was, and the held one stayed and rang later with
what you'd heard). News the session writes while you're on a call with it goes into that call
(the mod's `news`), not into a call of its own.

## Starting a session from the phone

The + on Sessions starts a session on a Mac, as you'd start one there. It works in a project
where a session has had ringback on: a new session, or one of its past sessions resumed. The
Mac's agent opens a Ghostty window in the project's folder and types Claude Code's command
into your shell there, with ringback on. The session shows in Sessions within seconds, and you
call it like any other.

- **What the agent remembers.** Each session that runs with the mod, ringback on or off: its
  folder, its title and when it last ran (`projects.json` beside the agent's state), so a
  session you close can be resumed though ringback was never on in it. At its start it adds the sessions
  of the calls it remembers (it keeps them a day), and the first time, what the mod remembers:
  the sessions that have ringback on, each with the folder its transcript names (a session
  forgets itself in the mod when you switch ringback off, so this is the smaller source). A
  folder that's gone isn't offered.
- **Sessions running with ringback off.** While ringback is off, a session's mod checks in
  with the agent every 5 s, only in a session with a person at the prompt, not a `-p` run such
  as the voice's own model. So the agent knows every session running on its Mac, and the
  answer to a check-in switches ringback on when the phone asks. Off goes to a session that
  listens as a message it collects within a second; only to a mod that says it takes it, as
  one from before would take it for something the voice passed on. Once it's off, its next
  check-in takes it off the sessions that listen, so off shows about as soon as on (fixed
  2026-12-15: before, it counted as listening for 30 s after its last collect, so turning it off
  seemed to fail on the phone and the portal, and turning it on again meanwhile did nothing). Not
  if it collected within the last 2 s, unless that collect took the off: then the same session is
  open twice, and on in the other copy. Sessions reload the mod by themselves when its files
  change.
- **Sessions.** The sessions you can call are its cards, under Ringback On; those running with
  ringback off are listed below them, under Ringback Off, each with Turn On. A card's menu
  (hidden during a call) and its details' Ringback switch turn ringback off; only when a call
  or a question of the session's waits does it ask first, since that call won't ring. Until
  the Mac has done it, the card says "Turning off ringback…" (or the row "Turning on…"), and
  the app fetches the sessions every second, from whichever screen you switched it on (fixed
  2026-12-14: before, only Sessions' own fetch every 3 s showed it, which stops while
  another screen shows, and the row could stay until the app was opened again); a
  refusal, or nothing done in 12 s, stays on the card with Try Again and a ✕, and plays the
  error haptic. Turning on plays the success haptic, as a started session does once it
  listens. Researched before building (best practices from Apple's guidelines, Home, Find My,
  the Claude app): one list of what runs, the state shown in place, no confirmation for what
  the phone can undo, and failures on the item, not in an alert.
- **The portal** has the same: Sessions and Start a Session ("The hub's portal"), with the
  switch's progress in its button.
- **"Connect to it instead".** A project's page in the sheet lists its running sessions first:
  one with ringback off has Turn On, rather than a second copy; resuming a running session
  switches ringback on in it.
- **The sheet.** Projects, the most recently used first, with the Mac's name when there are
  several. A project's page has New Session, and its past sessions that aren't running, to
  resume: at most 8, the most recent first. A session runs if it listens, or if
  `claude agents --json` lists it. A Mac that's asleep isn't linked to the hub, so isn't
  listed.
- **After the tap.** The sheet closes, and a card in Sessions says the session is starting.
  The app knows the session's ID (the agent gives a new session its ID with `--session-id`),
  so the session's own card takes the place of that card once it listens. After 30 s the card
  says the session may be waiting for an answer at the Mac, as for an update, a login or a
  folder to trust, and can be closed. A refusal shows as an alert: the Mac is asleep, the
  folder is gone, the session already runs, or macOS doesn't let the agent control Ghostty.
- **Ringback on.** The agent types `/ringback on`, which sets ringback on rather than
  switching it, as `/ringback` does. A resumed session that had it on keeps it on.
- **Safety.** Only a paired phone may start a session. The phone names a folder by the ID the
  agent made for it, and a session by its ID. The agent types only
  `claude --session-id <new ID> "/ringback on"` or `claude --resume <ID> "/ringback on"`, and
  never runs a path or command sent from the phone.
- **Why a Ghostty window.** You chose it over a background session (`claude --bg`). That would
  need no window, but it works in its own git worktree, commits and pushes by itself, and
  stops after an hour idle, when ringback can't reach it. Ghostty 1.3 and later take
  AppleScript. macOS asks once, on the Mac, whether the agent may control Ghostty (Privacy &
  Security, Automation). From a terminal in Ghostty the script opened a window in the folder
  and ran what it typed, with `claude` found in the shell's path.

## Showing you things

A call can't show you a render, a plot or a recording, and nobody watches the phone during a
call anyway. So a session can send you something to look at, which arrives as a notification
from it: under its project's name, grouped with its other notifications, as its calls ring.
It isn't messaging: you don't reply to it, and what you want done about it you say on a call
or in the terminal.

The mod gives every session a `show` tool, ringback on or off, which takes a file and a
caption. The session uses it when seeing says more than words, or when you ask, as on a call:
the voice passes "show me the render" on like anything else. Its `send_text` tool sends text
the same way: Markdown and a title, up to 256 KB. Its description tells the session when:
when you ask for something in writing, such as a link, a command or notes to keep, also on a
call; and for a link you'll need away from the terminal, such as a claude.ai artifact or a page
it published, or a pull request, since a call can't read one out. The briefing's prompt tells
it to send such a link before the call and say so in the briefing, and so does the prompt that
brings it what the voice passed on; the voice never reads out a link or a command, and has the
session send it. The agent sends the file to the
hub with a small picture of it for lists, the hub keeps them for a week and pushes each phone
a notification, and the app's notification service extension fetches what the notification
shows. Tapping it opens the file in the app's viewer. The hub never shows it to anyone but a
paired phone, and only with its key.

In the app, what sessions showed you is a shelf of pictures in Recents, between the waiting
calls and the history, newest first, with a dot on each you haven't opened; See All has them
all by day, and by project if you pick one. A session's card in Sessions opens what it showed,
and counts what you haven't opened (The Sessions tab). The details of a session's calls, and of
the session, list what it showed, even once it isn't listening. Two other ways were weighed: a
third tab, like the Phone app's Voicemail, which the bottom bar has no room for on a 390 pt
iPhone beside the hold switch, and the gallery can become if there are many; and rows among
the calls, which would read as messages and drown the history. Nothing counts on the app's
icon, which counts the waiting calls, and the app sets that count only when it changes,
since setting it to 0 can clear the notifications delivered (not checked).

- **Images** (PNG, JPEG, GIF; HEIC and WebP open in the app): a notification shows the image
  itself up to 10 MB, so a larger one, or one in a format it can't show, comes with a smaller
  JPEG (`sips`). The app zooms it.
- **PDFs:** a notification can't show one, so it shows Quick Look's picture of its first
  page (`qlmanage`). The app shows the pages.
- **Clips** (MP4, MOV, M4V): a notification shows only its picture, since the extension has
  about 30 s to fetch what it shows, too little for a clip on mobile data; the app fetches the
  clip when you open it. Its controls go to the start, back a frame, play or pause, forward a
  frame and to the end, as a model's animation will.
- **Text** (Markdown): the notification shows the title, then the start of it as plain text,
  which the agent makes (a list item after a bullet, a link as its words). Text that's only a
  link, an address alone or `[words](address)`, shows where it goes instead, and tapping its
  notification opens the link, in Safari or the app that claims it (a pull request in GitHub's):
  it's what you asked for. Anything else opens in the app, drawn from Foundation's Markdown
  parser block by block: headings, lists, quotes, tables, and code in a box with a Copy button,
  scrolling sideways rather than wrapping, so a command stays on one line. Only web and mail
  links open; any other, such as a file's path, shows as code. Copy and Share give the
  Markdown; a link alone is a card with Open Link and Copy Link. On the shelf it's a tile the
  app draws, its title and start, or a link's site, and holding a link's tile opens or copies
  it. ntfy, Bark and Pushcut, which push text to a phone, also open a link from its
  notification, and Pushover shows formatting only in its app. Copy on a held notification was
  left out: copying from outside the app may not work.
- **3D models** (USD, USDZ, STL, GLB/glTF): the model stays on the computer that runs the
  session, which may hold gigabytes of it, and that computer renders it (`render/README.md`):
  with OpenUSD's own renderer, Hydra Storm, where it's installed, as on a Linux workstation
  with an NVIDIA card, through EGL with no display; on a Mac without it, with Apple's SceneKit
  and Model I/O, the fallback, which mishandles some USD files and can't open glTF. The
  notification shows its picture. Without a renderer, or with one that can't open the file,
  the session is told why and what's missing. Opened, the view is live: the computer renders it
  as you turn it (one finger), move it (two) and zoom (a pinch), with a double tap or Reset to
  go back, plays its animation with the same controls as a clip, if it has one, and streams it
  as H.264 video through the hub, as a call's audio goes, with where you look from going back
  on a data channel. It's rendered at the phone's screen pixels, at most 1920 on its long side,
  with 4× multisampling, at up to 8 Mbit/s. The phone sends the camera itself (where it looks
  from, and at what) as your fingers move, on a data channel that neither orders nor resends,
  so nothing a slow network loses adds up or holds up the next; where you let go goes on the
  reliable channel too. The computer renders a move as soon as it comes, at most 60 frames a
  second, only when something changes, and a few frames more, the last a key frame, for the
  picture to sharpen. Reset is a button on the model, apart from the toolbar's. The hub relays: the agent sends the frames over its link, and the hub puts them on
  the phone's video track. Only Apple's fallback streams so far; OpenUSD's renderer makes the
  picture, and its live view is next. Not done either: drawing the last frame turned on the
  phone while the computer catches up, which would hide the network's delay.

The notification is a communication notification, as a message's is: iOS shows the project as
the sender, with its monogram as the app draws it (tried on the phone), which needs the
Communication Notifications capability on the app, not its extension. Files are at most
100 MB.

## Using the app during a call

The call screen's ⌄ at its top left, or a swipe down, minimises it, as Signal, Telegram and
WhatsApp do, and the app is yours meanwhile: what sessions showed you, Recents and Sessions. A
green pill at the top left with the call's time stays on every screen, over an image or text
you've opened too, and brings the call screen back. It has a row of its own above the screen,
since iOS 26's navigation bars float over the space a safe-area inset keeps, and would hide
under it. Opening something shown, from the shelf or its notification, minimises the call
screen first. Calling anyone else meanwhile (a call back, a waiting call now, a session's green
phone) is dimmed; the hold switch works, as it only affects later calls.

Leaving the app works as with any call: iOS shows its own green pill at the top left, in other
apps and on the Home Screen, and tapping it brings Ringback to the front (Apple's iPhone guide:
"To return to the call, tap the green call indicator"). iOS doesn't tell an app why it came to
the front, so its pill and Ringback's icon can't be told apart: coming back from the background
during a call shows the call screen either way, unless you came back to see something shown.
Whether iOS also draws its pill inside Ringback on a notch iPhone, beside Ringback's own, isn't
documented (not checked).

## In the car

A call rings and talks in a car with CarPlay as any phone call does, with no CarPlay code
(tried in a real car, 2026-12-09). Nothing for CarPlay is built. The facts below were checked
against Apple's documentation on 2026-12-09, mostly the CarPlay Developer Guide's October
2026 edition (developer.apple.com/download/files/CarPlay-Developer-Guide.pdf):

- **Calls need no CarPlay code.** Apple's only statement on this is from WWDC17 (session 719):
  "Any app that has already implemented CallKit gets a CarPlay interface for incoming and
  active calls." No current page repeats it. A forum report from an iOS 27.2 beta (thread
  849047, September 2026, unanswered) says an outgoing CallKit call with a generic handle
  showed nothing on the car's screen. A call from the app to a session (outgoing, generic
  handle) hasn't been tried in the car. Xcode 27's Device Hub includes CarPlay Simulator,
  which runs CarPlay on an iPhone attached by a USB cable, as a car would.
- **Ringback's own screens in the car need an entitlement Apple approves.** You request it at
  developer.apple.com/carplay and name the app's category; on 2026-12-09 that was all the form
  asked. Apple gives no time for approval
  and says to request it early; forum posts report weeks. An app can have only one category.
  Two fit:
  - *Communication* (`com.apple.developer.carplay-communication`, iOS 14). An app that only
    calls qualifies if it uses CallKit and handles Siri's `INStartCallIntent`, which Ringback
    doesn't yet. Its templates are lists, tabs, contact, grid, information, alerts and action
    sheets, nested up to 5 deep. For Ringback that would be Recents and Sessions as two tabs
    of lists, with a tap to call.
  - *Voice-based conversational* (`com.apple.developer.carplay-voice-based-conversation`,
    iOS 26.4), for apps that "provide access to a generative model". It must be voice from
    launch, may record only while its voice control screen shows, must not answer with text or
    pictures, and nests up to 3 deep.
- **The screens can be written while waiting, but not run.** The Simulator doesn't run CarPlay
  (a known issue in Xcode 27.2's release notes, and the guide says iOS 27 needs an iPhone and
  CarPlay Simulator). A CarPlay app runs only in CarPlay Simulator or a car, from a
  provisioning profile that holds the entitlement. The guide also says to set signing by hand,
  though Apple's Account Help says automatic signing handles CarPlay.
- **There is no development route around the approval,** even for an app only its developer
  installs. A development build with the entitlement fails in Xcode 27.2: "Entitlement
  com.apple.developer.carplay-communication requires approval from Apple to include in a
  profile. Please request access to the associated capability. To continue building for
  device during request processing, remove entitlement and add upon approval." On iOS "every
  entitlement claimed by the app must be in the profile's allowlist" (TN3125), and Developer
  Mode only lets locally installed apps run. A few capabilities can be used in development
  without approval, such as Family Controls, but CarPlay isn't one of them. Apple's Account
  Help names the request: Identifiers, the App ID, Capability Requests.
- **Widgets reach the car without the entitlement** (iOS 26): "Your app does not need to be a
  CarPlay app to support widgets." A widget in the small home-screen size
  (`.systemSmall`) shows to the left of CarPlay's Dashboard, if you pick it in Settings →
  General → CarPlay. It can't open the app there unless the app is a CarPlay app. Whether its
  buttons work in a non-CarPlay app is unclear: the guide says widgets "support interaction on
  touchscreen vehicles", while WidgetKit's page says that without CarPlay integration the
  system dims the widget "to indicate that a tap doesn't have an effect". Ringback's widget is
  only on the Lock Screen now. Live Activities show in CarPlay too, but "buttons and toggles
  on Live Activities don't perform actions in CarPlay".
- **What sessions show you stays on the phone.** No template shows a document, and the guide
  says never to show a message's content on the car's screen.
- **Calling a session from the car without the entitlement isn't documented.** In June 2026
  Apple staff wrote that Siri with App Intents "will provide a path in CarPlay" (forum thread
  831674). iOS 27's `phone.startCall` App Intents schema "starts calls when people say phrases
  like 'Make a call to Bill'", but its pages don't mention CarPlay. A third-party report (thread 831675) says that tapping a call in CarPlay's Phone
  Recents sends `INStartCallIntent` to its app. Ringback keeps its calls out of the Phone
  app's Recents (`includesCallsInRecents` is off). Neither path has been checked.

### Calling a session by Siri

"Call webshop on Ringback" calls a session the way the Sessions tab's green phone does. The
CarPlay Communication category requires this (Siri's `INStartCallIntent`). It also gives you a
way to call from the car before Apple approves Ringback's own screens there.

- **Finding the session.** Ringback's Intents extension (`app/Intents`) fetches the sessions
  you can call from the hub. It uses the address, token and key the app already shares with
  its other extensions. Then it matches what Siri heard against each session's name ("project ·
  title"), ignoring case, accents, punctuation and spaces, so "web shop" finds "webshop"
  (`tools/siri-names`). The best match wins: the whole name, the project or the title; then the
  start of one, or words that are all in one; then a single word of three letters or more.
- **What Siri says.** One match calls it. Two to five, and Siri asks which one. None, and Siri
  says it found nobody by that name. If the hub can't be reached, Siri says Ringback's calling
  service isn't available.
- **Starting the call.** The extension hands the call to the app, which starts it through
  CallKit. Apple says not to start the call from the extension, and an extension can't use
  CallKit's call controller.
- **Teaching Siri the names.** The app asks once whether Siri may use Ringback. It then tells
  Siri the projects and titles of the sessions it lists, and each session you call. Apple
  doesn't promise that Siri uses them.
- **Why an extension.** Apple's calling sample uses one. To take the intent itself, the app
  would have to support several windows. And Siri only accepts another spelling of the app's
  name ("Ring Back") from an app with an extension.

Apple doesn't say, so none of this is checked: whether Siri starts the app in the background
for the call, whether it works on a locked phone, whether it works in CarPlay without the
entitlement, and how Siri writes down a name that isn't in Contacts.

### Ringback's own screens in the car

Apple assigned the CarPlay Communication entitlement on 2026-12-09. The car shows two tabs, as
the Phone app's own: Recents, the calls that wait and then the call history, and Sessions, the
sessions with ringback on, each with its monogram, name and what it last said or how its call
went. A tap calls, as the app's buttons do, through CallKit, so the car shows its own call
screen; nothing can be called while you're on a call. Sessions starts with Siri's "Call…"
(the list's assistant cell), which Ringback's Siri extension answers (Calling a session by
Siri). The lists follow the app's, and while the car shows them the app fetches the sessions
and waiting calls every 3 s, as its Sessions tab does. What sessions show you stays on the
phone. The car's screen is a scene of its own (`UIApplicationSceneManifest`), which UIKit can
start with no window on the phone. Not tried: the CarPlay Simulator or a car.

## Staying up

- **The agent** writes what it keeps to `voice-state.json` beside its socket
  (`~/.local/state/ringback/`), readable only by you, on every change, and reads it at start:
  held calls with their briefing and what they ask, calls to call back, what missed calls
  asked, what sessions asked and wait for (under the same IDs, so a mod's long poll carries
  on), and the messages and notes waiting for each session. A call that was ringing or on
  during a restart has ended: its session is told so, and it can be called back.
- **The hub** keeps its state in `~/.local/state/ringback/`: the phones (`devices.json`), the
  calls that wait (`waiting.json`), the sessions you can call (`contacts.json`), the calls'
  events (`events.jsonl`), the parts it has seen (`seen.json`) and the portal's account
  (`portal-user.json`). A restart ends the calls that are on, and signs everyone out of the
  portal. What each call is about is kept in memory, so the portal shows calls from before a
  restart without their project.
- **The links** come back by themselves: the agent and the speech node link again after 1, 2,
  4… up to 30 s.
- **The mod** keeps ringback on through a reload of the mod, and when you resume the session
  after Claude Code restarts (`claude --resume`), for 30 days. While the agent is down, it
  offers a briefing again every 30 s for up to 30 min, a newer one taking its place, and the
  line under the prompt says "☎ waiting for the ringback agent…"; what the session asks is
  tried again every 5 s within its 15 min.
- **As services:** each part sets itself up as one with `install`: on a Mac, the hub and the
  agent as launchd agents (at login); on Linux, the hub and the speech node as systemd user
  units (at boot, with lingering on); each started again whenever it stops. `install`
  refuses a config without the address or the token, and a copy of the part already started
  by hand.

## Weak signal

On a weak signal, lost and late packets hurt more than bandwidth, so the call's audio is set
up to lose little and recover the rest (`hub/opus.go`, `hub/call.go`):

- **Opus in 20 ms packets.** The hub sends mono at 24 kbps with Opus's forward error
  correction (FEC: a rougher copy of each packet in the next), set for 10% loss. Its answer
  asks the phone for the same: 24 kbps, only the band speech recognition uses (it hears at
  16 kHz), and FEC (`useinbandfec=1;maxaveragebitrate=24000;maxplaybackrate=16000`). Limited
  to that band, Opus adds FEC from 1% loss on.
- **Recovering your packets.** A jitter buffer passes each packet on as soon as those before
  it have come, and gives up on a missing one once 3 later ones have. libopus rebuilds a lost
  packet from the next one's FEC, or else conceals it; a gap over a second is left out.
- **No words lost to a dropout** (`hub/dropout.go`). The voice plays in real time, so what's
  sent while the network is gone is lost: it breaks up, goes silent, and comes back some words
  later. The phone sends your side 50 times a second, also while you're silent or muted, so
  when none of it has come for 0.25 s, the hub holds the voice. Once it has come again for
  0.1 s, the voice goes on from a quiet moment just before what you can't have heard, so a few
  words may be said twice. If your side stays away, the voice goes on after 8 s all the same.
  You still hear the gap itself: hiding it would take a phone that has the voice some seconds
  ahead (Next).
- **Patient connection checks.** WebRTC checks during a call that the other side is still
  there; the hub ends the call only after 15 s without an answer. With tighter limits, a call
  on a network slower than about 0.5 s round trip ended half a minute in (`tools/ice-check`,
  in git history).
- **Few addresses.** The hub offers only the address it listens on (or its `public_ip`, on
  its `udp_ports`), over UDP and IPv4, and the phone only its VPN's addresses (all its
  addresses if the VPN gives none), so WebRTC doesn't try pairs that can't connect. With every
  address offered, audio connected 2.1–2.4 s after the offer; with only the VPN's, 0.94 s (one
  call on mobile data). For a hub whose address is public (a name is looked up first), the
  phone offers every address it has, since a VPN that's on may not reach it
  (`AudioLink.overVPN`; not tried with a public hub).
- **Reaching the hub.** After the phone moves from Wi-Fi to mobile data, its VPN tunnel can
  stay stale for 10–20 s. The app's tries to reach the hub while it rings send fresh packets,
  which bring the tunnel back sooner, and wait longer each time (3, 6, 12 s), so a slow network
  still gets through.
- **Measured.** The headers alone cost about 50 kbps each way (36 bytes of RTP and SRTP and
  about 88 of UDP, IP and the VPN per packet, counted, not measured), most of the traffic: a
  call is about 0.9 MB a minute. Each call's "ended" report from the phone carries its WebRTC
  stats (bytes, packets, loss, jitter, how much of the voice it made up, round trip), kept in
  the hub's `events.jsonl`. Of the made-up sound, `made_up_ms` is what wasn't silent, about
  0.1 s a reply on a clean network, as the voice fades at its end; `received_too_late` counts
  packets that came after their moment, and `stretched_ms` is how much the phone stretched the
  voice. The hub's log says each dropout it held the voice for, and how long it was. In 117
  calls from 2026-11-22 to 2026-12-15, 7 lost half a second or more one way, up to 12.5 s, and
  two of them 0.9 and 1.1 s of the voice, while the loss over all calls was 0.1%.

These settings were chosen by measuring an earlier implementation of them in Python
(`tools/opus-check` and `tools/ice-check`, in git history). Offline, with 5% and 15% of your
packets lost, 1.7% and 1.9% of your words were heard wrong (1.4% with none lost), against
21.9% and 73.3% without FEC and concealment. On the phone, calls held up on 3G and on the
Network Link Conditioner's Very Bad Network (about 10% lost each way, a 1 s round trip). The
hub's implementation hasn't been tried on a weak network yet (Status).

## The network

Every part reaches the hub at one address on a private network: the phone, from anywhere and
on mobile data too; each Mac's agent; and each speech node. The hub listens there for HTTP
and its links (`listen` in `hub.toml`, with its port: 8787 in the examples, and the app's
default), and the call's audio uses the
same address on UDP ports it picks. The hub also needs the internet, to reach Apple's push
service.

| From | To | What |
|---|---|---|
| phone | hub | requests (`docs/protocol.md`, "The phone"), the call's audio (WebRTC over UDP), or with On-device voice its text link |
| agent | hub | one WebSocket (`/agent`) with the Mac's key, or the agent token |
| speech node | hub | one WebSocket (`/speech`) with the node's key, or the speech token |
| hub | Apple | pushes (HTTPS) |
| Apple | phone | VoIP pushes that ring, background pushes for the connection check, notifications |
| mod | agent | HTTP over a Unix socket on the same Mac |

**Nebula** is what ringback is tested on, with the hub's machine and the phone on the same
Nebula network, and a lighthouse that acts as a relay (`relay.am_relay: true`). Only the
phone can start a tunnel to itself: nothing can open one to a phone on mobile data, and
direct tunnels to it failed, so the phone's traffic goes through the relay. That's why the
phone always dials the hub, and never the other way. Another VPN with the same property (the
phone reaches the hub from anywhere) should work, but hasn't been tried.

**A public address isn't tried yet.** Over plain HTTP, the portal's password, the links'
tokens, the phones' keys and the calls' IDs would cross the internet unencrypted (Security).
The hub has what it would need, checked offline only (`docs/setup.md`, "A public hub"): HTTPS
and WSS (`[tls]` in `hub.toml`); every part pairing, rather than sharing tokens; the call's
audio on its public address (`public_ip`) and a range of UDP ports a firewall can open
(`udp_ports`); a limit on refused requests; the app offering the call's audio every one of its
addresses for a hub on a public address, not only its VPN's, and saying what to check when it
can't reach the hub by where the hub is; and the hub building and installing on Linux. Passkeys for the portal are
still to do (Next).

## Security

The private network is the outer wall: anything on it can reach the hub. Inside it:

- **The links.** An agent or a speech node links only with its own key, from pairing, or a
  token in `hub.toml` (`[tokens]`, optional), sent as `Authorization: Bearer`; anything else
  gets 401.
- **Macs and speech nodes pair** as the phone does: the portal's Setup page, or
  `ringback-hub pair agent` (or `speech`), makes a one-time code for that kind of part (32 random
  bytes, valid 10 minutes, kept only as a hash), and `ringback-agent pair` or `ringback-speech
  pair` run there trades it at `/pair-link` for the part's own key (32 random bytes), written
  into its config, readable only by you; the hub keeps only the key's SHA-256, by the name it
  paired as (`parts.json`), and names its link by that name. Pairing again under the same
  name replaces the key, and forgetting the part on the portal drops it. One that's linked
  with its key can be unpaired there (Unpair, on the status page): its link closes, and it
  can't link again until it pairs again. One linked with the hub's token can't, as it would
  link straight back; its list entry says which it uses.
- **The phone has no token.** A call's ID is the call's secret: random, at least 16
  characters, and it reaches the phone through Apple's push. The hub accepts an offer only
  for a call the agent that owns it knows. A session's ID is a secret of the same kind: with
  it, a call to that session can pass it messages, which it takes as prompts.
- **Calls and sessions come only from agents,** over their links, with a Mac's key or the
  agent token.
- **A phone pairs before the hub trusts it.** The portal, signed in, makes a one-time pairing
  code (32 random bytes, valid 10 minutes, kept only as a hash, in a file only the hub's user
  can read), which opens Ringback as a link (`ringback://pair`); `ringback-hub pair` makes one
  on the hub's machine. The app trades it at `/pair` for the phone's own key (32 random bytes),
  which it keeps in its Keychain, on that device only; the hub keeps only the key's SHA-256,
  with the phone. Every request that names the phone by its push token must carry the key,
  compared in constant time, or gets 401: so only your phones register, get the IDs of the
  waiting calls and the sessions (`/waiting`, `/contacts`), set their hold, or are rung and
  pushed to. The pairing page's sign-in comes back only to a page of the portal.
- **Refused requests.** An address with 30 requests refused (401 or 403) within a minute is
  shut out for a minute (429): every secret the hub checks is random and long, so this is
  about load more than guessing. The hub's own machine isn't counted.
- **The portal** has one account, made on the hub's machine (`ringback-hub portal-user NAME`):
  a password of at least 10 characters, hashed with PBKDF2-SHA256 at 600,000 iterations and
  a random salt, then a one-time passcode from an authenticator app (TOTP, RFC 6238: 6 digits,
  30 s, one step either way, no step used twice). The account is saved only once a passcode
  from the app matches, in `portal-user.json`, readable only by you. A sign-in is a random
  32-byte ID in a cookie (`HttpOnly`, `SameSite=Strict`, `Path=/portal`), kept in memory by its
  hash and ended after 12 h unused; every form carries a CSRF token; five failed sign-ins from
  an address shut it out for a minute. The pages allow no outside scripts or framing.
- **Passkeys** sign in to the portal instead of the password and a passcode, which stay. They
  need the hub on HTTPS by a name (`url` and `[tls]`), whose host is their relying party, so a
  passkey made for it works nowhere else; you add one on the Setup page, signed in. The
  sign-in page always shows its passkey button: until there's a passkey, it opens a page that
  says how to add one, whose button signs in and lands on Setup's Passkeys (or, on a hub
  without HTTPS by a name, why it can't). The checks are the hub's own (`hub/webauthn.go`, W3C Web
  Authentication Level 3, §7.1 and §7.2), with Go's crypto rather than a library: the client
  data's type, challenge (one use,
  5 min) and exact origin; the RP ID's hash; user presence and verification (Face ID, Touch
  ID or the device's code) both required; ES256 or EdDSA keys; the signature; and a counter,
  when the passkey keeps one, that must move on. The attestation isn't checked: the hub asks
  for none. A passkey that fails counts as a failed sign-in. They're kept in `passkeys.json`
  with their account: a new account forgets them.
- **In transit.** The VPN encrypts everything between the parts. Inside it, the call's audio
  is encrypted anyway (SRTP), while HTTP and the links' WebSockets are not, unless the hub
  serves TLS (`[tls]`, TLS 1.2 or later): then the agent and the speech node check its
  certificate against the system's CAs, or a CA of your own (`ca`), and so does the phone.
- **On the hub's machine:** the APNs key (`.p8`) sits beside `hub.toml`, which also holds the
  links' tokens.
- **On each Mac:** the agent's socket and its state file (which holds call IDs) are readable
  only by you. Any program running as you could use the socket as a mod does. Transcripts stay
  in each project's `.ringback/calls/`.
- **The call's model.** It runs with no tools but the call's own, no other MCP
  servers, no slash commands and no settings files (whose hooks could start another call), in
  a folder of the call's outside your project, so the project's `CLAUDE.md` doesn't reach
  them.

## The hub's portal

Pages the hub serves under `/portal/` on its address, for setting up and for the rare times
something's wrong. They're plain HTML and SVG from templates in the hub's binary, refreshed
every 5 s by a small script, with no framework; light and dark, and laid out for a phone too.

- **Status** leads with a sentence on what a call would do now (ring which phone, with which
  speech, or wait and why), what to do if something's wrong, and a map of the system: the
  Macs with their sessions counted, the hub, the speech nodes (models loaded or idle), Apple
  push and the phones (with On-device voice). Each part and link is working, a problem, gone
  or not set up. A Mac that's gone is shown asleep, quietly; a speech node that's gone is a
  problem; a part you haven't set up is drawn dashed, with a link to Setup, and isn't a
  problem. A live call lights its path. To tell "gone" from "not set up", the hub remembers
  the nodes and Macs it has seen (`seen.json`); one gone for good can be forgotten. Under the
  map: the hold, the calls live and waiting, the sessions with their Macs, the phones' facts
  (last check-in, last push, work hours, On-device voice, read-only) and the nodes and Macs.
- **Calls:** the last 50, waiting ones first, grouped by day, with their events.
- **Sessions:** what the app's Sessions tab has, but calling: each linked Mac's sessions with
  ringback on, with Turn Off, and those running with it off, with Turn On; a session started
  from here shows as starting until it listens. Its Start a Session page asks each Mac for its
  projects, as the app's + does: New Session, a running session's Turn On, and Resume. The
  pages name a session by the start of its ID, as they do a call, and the hub finds the whole
  one in what the Mac last said.
- **Turn On and Turn Off** show their own progress: a ring turns in the button you pressed, at
  the same width, until it's the new state's button, while the row's line says "Turning ringback
  off…", and after 10 s "Still waiting for" its computer. A refusal, or no confirmation in 15 s
  turning on or 40 s turning off (an agent from before 2026-12-15 takes 30), brings the old
  button back with why in the row, until you try again, it happens after all or 10 min pass. The
  page refreshes every second meanwhile, in place, so the button keeps the focus and the row its
  place, though those with ringback on come first when it's loaded anew. A screen reader hears
  the switch start and how it ended. Without the script the form works as any, and the page loads
  again every 2 s until it's done. Researched before building (how buttons show progress, and
  what Safari and screen readers do with a disabled one): a ring alone, no tick after, and a
  button that can't be pressed again rather than a disabled one, which would lose the focus.
- **Log:** the hub's last 500 lines, newest first.
- **Setup:** a checklist of the parts, in a fixed order, the needed ones first (Apple push,
  computers, the phone), then the optional ones (a speech node, passkeys), with how many of the
  needed are set up. A part still to do is open with its steps; a done one is closed, with a tick
  and the word Done; an optional one not set up is closed and says Optional; a link to a part
  (from the map, or after signing in to add a passkey) opens it. One `<details>` each, so it
  works without the script; the state is a word, not the tick alone (GOV.UK's task list, whose
  research found a tick alone unclear; Shopify's and Ghost's setup guides close what's done and
  keep the order). The steps give each link's address and token from `hub.toml` (hidden until
  shown, with a copy button).
- **What needs you, on Setup** (`hub/uptodate.go`): the app says which build it runs each time
  it checks in (`app_build`, with the waiting calls, a connection check and registering), and
  the hub keeps it with the phone; computers and speech nodes say their release in their
  hello. A part that's older than what the hub has is still set up, but says Update instead of
  Done, without the tick, and is open: both versions, then Update Ringback or the line that
  updates it, then its steps folded. Setup's tab has an orange dot on every page while a part
  calls need isn't set up, or any part has an update, with the parts named for VoiceOver. It
  clears when the part reports the new version, not when you look, and can't be dismissed.
  Not counted: an optional part never set up; a part that's offline, which Status shows; a part
  or hub built from a commit, which can't be told older; a phone that hasn't said its build (an
  app from before it did); and an older app on a hub iOS can't install from. Researched before
  building (Apple's guidelines on tab bar badges, Carbon's status indicators, GOV.UK's task
  list, Home Assistant's updates and repairs): a dot, not a number, as the dock's one number is
  the calls waiting, and not red, which here is for what's broken.
- **Pair this phone** (`/portal/pair`): opened on the iPhone, from the app's "Pair this iPhone"
  banner or by hand. Signed out, it signs you in first and comes back. Its one button makes a
  one-time pairing code and opens Ringback with it at once (`ringback://pair?hub=…&code=…`,
  through a refresh, with an Open Ringback link should Safari not follow), and the app trades
  the code for the phone's key (Security).

The portal changes four things: **the hold**, on every paired phone at once, so the app shows
it too (work hours still end it at their next start, as they end the app's); **forgetting** a
node or a Mac that's gone for good, or **unpairing** one that's linked with its own key;
**cancelling** a waiting call; and the **pairing codes** it makes. Everything else has
one home: secrets and addresses in `hub.toml`, what the phone owns on the phone (shown on the
portal, read-only).

Signing in is described under Security. Passkeys would be better, but browsers offer them only
on HTTPS, and need a domain name rather than an IP address (not checked): a name of your own
with a certificate, or a private certificate authority installed on each device (Next).

## Choices, and what was turned down

**The shape of the system**
- **One hub, a speech node, an agent on each Mac.** The phone reaches one machine, never the
  Macs, which only dial out; the models run only where there's a GPU: on a machine of their
  own, or on the hub's when that's a Linux machine with an NVIDIA card, which can be both.
  Turned down: the voice on every Mac (it needs Apple silicon and a phone that reaches each
  Mac) and a hub on every Mac (calls from two Macs couldn't queue).
- **Go for the hub, the agent and the speech node:** small, compiled, and needing nothing
  installed. A Python environment for the voice took 1.7 GB of disk, and a small Python service
  about 50 MB of memory, against the hub's few MB; C would need its own HTTP, JSON and key
  handling.
- **Natively on the speech node,** not in Docker, to keep its footprint small on a machine
  that runs other work. A Coral Edge TPU can't run Kokoro or Parakeet.
- **Claude Code stays on the session's Mac,** not on the hub: the hub needs no login, and the
  call's model runs on your subscription where Claude Code already is.

**Ringing and reaching the phone**
- **An app, not the phone network** (Twilio and the like): per-minute and number costs are
  hard to justify for a personal tool, narrowband audio hurts recognition, and the call's
  audio would need a public address. Kept as a fallback for weak data (Next).
- **The phone dials the hub,** since nothing can open a tunnel to a phone on mobile data.
- **Pairing by a link from the portal,** opened on the phone, rather than a QR code the app
  scans or a code typed in its settings: no camera access and no typing, and the portal's
  sign-in, with its passcode, is the proof. The app's banner opens the pairing page itself,
  since it knows the hub's address.
- **The connection check comes from the hub as a push,** and the app answers it. Pinging the
  phone raised false alarms (a locked, idle phone stops answering within 30 s) and tests the
  wrong direction; iOS doesn't run apps on a timer.
- **Call waiting** when you're on another call, rather than refusing the call as busy: you
  choose.

**Hearing and speaking**
- **Parakeet v2** for speech-to-text, kept after a trial of five larger models on the speech node
  (`tools/stt-trial`): Qwen3-ASR 1.7B, Granite Speech 5.0 2B, Cohere Transcribe, Canary-Qwen 2.5B
  and Parakeet Ultra, on your recordings, through Opus and cut as a call cuts them. On the 464
  scripted words, the only neutral reference, it made 41 errors (8.8%) against 40–52, too close to
  separate, at about half the time of the leading rivals (67 ms against 120–316), with half their GPU memory,
  loading in 2 s rather than 5–27. It also keeps your fillers through Opus, which help tell when you
  haven't finished: 45, against 13–19 for Qwen3, Granite and Cohere. The 5.9% of the first comparison
  (`tools/stt-eval`) came from the Mac's runtime and a reference corrected from Whisper's own text;
  on the node, it's 8.6% before Opus. Whisper large-v3-turbo was about as accurate but 12 times
  slower, and invented words on short clips. Apple's on-device recognition got 10.3% wrong on that
  comparison and takes no vocabulary, so it's the fallback only. A bigger gain than any model may
  be how speech is cut: on free speech Parakeet made 44 errors cut stretch by stretch, as a call
  did, and 20 with each turn of about 30 s written down at once (`tools/stt-trial`, `turns.py`);
  a turn of 45 s takes 0.13–0.36 s to write down, with the voice speaking or not, inside the
  0.5 s it has. So a call writes down your whole turn (Whose turn it is).
- **Qwen3-TTS 1.7B Base for the voice, in Phonon's Hadley voice,** a whole reply in one take
  (`tools/tts-trial`). Picked by ear: a blind test of six voices, then long stretches, where
  Hadley sounded best and pieces joined audibly. A take had to keep its words: Ming-3.0-tts-0.5B,
  the blind test's other favourite, skipped words past about 50 words a take (7 of 64), as its
  makers' own advice to cut text at 24 words suggests. Qwen3 kept every phrase up to 200 words
  in 96 takes, and skipped in 2 of 24 at 300. It's Apache 2.0, makes Hadley from a 6.7 s clip,
  and holds about 3× real time with 3 GB of the GPU. No larger model with a free licence did
  better on paper. Kokoro `af_heart` stays as `voice = "kokoro"`: faster (40×), but
  a sentence at a time. Breeze TTS 2 sounded best in the blind test and is non-commercial.
- **The model decides when you've finished,** not Smart Turn, a fixed wait or a list of words.
  Smart Turn hears audio only, and it closed 89 of 98 real turns after 0.2 s of silence, scoring
  "But uh there should be some kind of" 0.98; it told turns you went on from barely better than
  chance (AUC 0.58, where 0.5 is chance), and giving its score to the model, whole or only when
  very low, didn't help (`tools/turn-replay`). A fixed wait of 2 s would have caught 35 of the 42
  turns you resumed from, added 1.7 s to every reply, and still spoken over a longer pause. Words
  alone at the end of a turn (a filler, "the", "of") caught 14. LiveKit's turn detector can't be
  used: its good version is cloud-only, and its licence bars the local one outside LiveKit's
  framework. Better audio, such as p99lab's turn-1-mini or your pitch against your own range, may
  yet add something the words can't, at the pauses where they leave the model unsure; that needs
  your audio, measured at each pause.
- **Stopping the voice keeps the rest of its reply,** rather than dropping it and having the model
  say it again: carrying on then costs nothing, and takes no time. Before, 32 of 48 "interruptions"
  on one morning's calls cut off a reply you'd heard none of, and a "Yeah." dropped what the
  voice had announced: nine messages, five of them the same one.
- **A level gate for other people's voices,** not a model. A model trained on a sample of
  your voice (VoxLock, kept as the tag `voxlock`) kept a voice 6 dB below yours out
  entirely, but slowed every interruption by about 0.1 s, raised Parakeet's errors from 5.9% to
  7.0%, and could mute you for a whole call. With AirPods, other people arrive quiet enough
  for a gate.
- **No settings on the call screen,** which has only Audio, End and Mute, as iOS's has; with
  the call minimised, the app's own settings can be changed, for later calls.

**The voice**
- **The silence at the start of the voice's replies stays,** not trimmed (your decision,
  2026-11-08): Kokoro began each sentence with about 0.3 s of it, Qwen3's preset voice about
  0.08 s, and Hadley's wasn't measured. Reopen if you find the replies slow to start.
- **The call's model on your subscription through Claude Code,** not the API, for a personal tool; in a
  session that stays open for the call, not a `claude -p` per turn (3.2 s each, 1.7 of it
  start-up).
- **The session's briefing as the voice's context.** The session's last message is too
  little; a fork of the whole session is slow to start and costs more on every call.
- **Tools for acting,** not tags in the reply: nothing ends the model's turn after a tag, and it
  went on to imagine the session's answers. Messages are **held until heard,** since one passed
  as soon as it was written had to be taken back when you cut the voice off.
- **The session writes the subject** with its briefing, rather than a separate model call.
- **The voice's model runs outside your project,** so your `CLAUDE.md` doesn't load into it
  and calls don't fill your `/resume` list; the agent writes a plain transcript into the
  project instead.
- **A call back gets a fresh model,** not the missed call's, whose opening was written for a
  call the session placed.

**The session's side**
- **A mod,** not settings hooks and an MCP channel: a custom channel loads only at a session's
  start, behind a warning screen every time, so calling couldn't be switched on mid-session.
  The mod does it all from inside Claude Code: `/ringback`, the line under the prompt, prompts
  for the session, and holding tool calls.
- **A switch you turn on when you leave,** not a call after a minute idle, which would make
  every call a minute late.
- **Permissions from `PermissionRequest`,** which fires only when you'd be asked; at
  `tool.check`, auto mode's routine approvals would have rung you.
- **Told afterwards how the call went,** rather than asking the briefing what it didn't check:
  that led 6 of 8 briefings to say they couldn't confirm the call would reach you
  (`tools/briefing-check`).
- **What a missed call asked waits** with it, for when it rings again or you call it back,
  rather than going to the terminal at once (which shows it too, and whichever answers first
  decides); and outside your hours it waits for the morning call, with a notification, rather
  than going to the Claude app at once. You choose from the app.
- **A missed call holds the others up** until its next try, and after its last until you call
  back, rather than letting them ring meanwhile: you weren't there for the first.
- **A call you decline puts the phones on hold** and waits for you to call it, rather than
  ringing again in 5 min: you were there and chose not to take it, so the others wait for you
  too, and ring once you take calls.

**The app**
- **Like the Phone app:** Recents and Sessions as tabs, with the hold switch beside them.
- **Settings in the app,** on a sheet from the gear on both tabs, as Apple's guidelines ask of
  an app's own settings ("Add only the most rarely changed options to the system-provided
  Settings app", HIG, Settings) and as other apps keep theirs (Signal, WhatsApp, Telegram,
  Slack, Tailscale and Home Assistant all do). Until 2026-12-09 they were in the Settings app,
  like the Phone app's, which cost time pickers (lists in 15-minute steps instead), words at the
  ends of sliders, a check that the hub's address answers, and new settings reaching the hub at
  once (within half an hour instead); and the model, whose list comes from your Macs, couldn't be
  there at all, so settings were in two places. What iOS owns (the microphone, notifications,
  Siri) stays in iOS's Settings: the app's settings show them, with a button to change them
  there.
- **Google's WebRTC library** in manual-audio mode, so CallKit owns the audio session; a
  WebRTC client that takes the audio session over clashes with CallKit.
- **One hold for the whole hub,** not a pause on a speech node: with a node paused, the
  phone's own voice would still take calls.

**Installing**
- **Releases on GitHub,** built by its Actions from a tag, each part on the kind of machine it's
  for (`release/README.md`), so a machine needs only `curl` and `tar`, not Go, a compiler or a
  copy of the repository: one line installs or updates its parts. Turned down for now: a
  Homebrew tap (a second repository to keep up) and Developer ID signing with notarization: the
  parts are for your own machines, and macOS quarantines only what a browser or another app
  downloads, not `curl`. The app can't come in a release: the hub's APNs key works only for an
  app of the same developer team, so it's built with your own account.
- **The app's updates from your own hub** ("Updating the app from the hub", below), so a new
  build reaches the phone wherever it reaches the hub, such as over Nebula, not only on the
  Mac's Wi-Fi or by cable, as Xcode installs. Turned down for now: TestFlight, which needs an
  App Store Connect record, an upload to Apple, the phone moved to Apple's production pushes
  (and maybe a new APNs key), and builds that expire after 90 days; and Xcode over Nebula,
  which finds the phone by Bonjour on the local network, which Nebula doesn't carry.
- **Parts named for what they are** (`hub`, `agent`, `speech`, as the code names them), not
  for the machine, so one machine can hold several, and another system or processor is only
  another build.
- **The mod in `~/.claude/skills/ringback`,** where Claude Code loads a plugin in every session
  and reloads it when its files change, from the agent's archive, so the two always match.
  Turned down: adding it to `CLAUDE_CODE_PLUGIN_DIRS`, which means editing `settings.json` from
  a shell script, and a plugin marketplace, which would update the mod apart from the agent.
- **Each part says what it was built as,** a release's tag or the commit, in `version` and in
  its hello, and the portal shows it, so parts from different releases are plain to see; the
  portal's Setup gives the line that installs the hub's own release.

**Updating the app from the hub**
- **A Mac builds, the hub keeps, the phone installs.** `app/publish.sh`, on the Mac that builds
  the app and is paired with the hub as a computer with sessions, builds the app as committed
  and uploads it with that agent's key (`/app/build`). Its build number counts the repository's
  commits, so each is higher than the last, and it says what changed for the app since the
  hub's build, from the commits that touched `app/`. It's a development build, signed as Xcode
  signs it, for the phones on your developer account, with its pushes from Apple's sandbox, so
  nothing changes for the hub's push; the first install still comes from Xcode, which also
  turns on Developer Mode.
- **The app hears of it with the waiting calls** (`/waiting`'s `app`), so there's no check of
  its own: on opening, and every 3 s while Sessions shows. One newer than its own build is
  offered by a card above Recents' calls and Sessions' cards, below any problem: "Update
  Available", the build and the first thing new, with Update and Not Now, which hides it for a
  day or until a newer build. Settings has it too, under App, with all that's new, whether or
  not the card was hidden. Neither shows during a call.
- **Update asks the hub for a link** (`/app/install`) and opens it: iOS asks to confirm, then
  installs the build in place, keeping the app's settings, Keychain and pairing. iOS's installer
  fetches the manifest and the build with no key or cookie, so each link carries a token that
  lasts 30 minutes; it needs the hub at HTTPS by a name iOS trusts (`url`). The portal's Setup
  has the same link, as Install Ringback under Phone, for Safari on the phone.
- **The confirmation can't be skipped,** and iOS doesn't open the app again after installing.
- **The app closes itself to be updated.** Since iOS 26 an install waits while the app is open
  ("Waiting…" on its icon, until it's force-quit, as a developer reported to Apple; here on iOS
  27 too, on the first update from the card, and during a call until the call ended). iOS
  doesn't tell the app what you chose, but it fetches the build only once you tap Install, so
  the hub follows each link's install (`/app/progress`: asked, the manifest read, downloading,
  downloaded) and the card says the same: "Tap Install when iOS asks", then "Downloading", then
  the app goes to the Home Screen and quits, once no call is on. Cancelled, the card offers
  Update again 5 s after you're back in the app. 12 s after it closes, the hub sends a
  notification to open it again, unless the app has already said it runs the new build; not a
  local one, as developers disagree on whether those arrive after an update before the app is
  opened. Quitting itself is against Apple's guidelines (QA1561), and going to the Home Screen
  first uses a call that isn't public: both would matter in the App Store, where this build
  doesn't go. With a hub from before it followed installs, the card says to swipe the app away.
- Researched before building (Apple's guidelines on alerts, Google Play's flexible updates,
  Signal's update banner, App Center, Siren and Sparkle): a card in place, not an alert on
  opening; hidden for a day at most; a row in Settings that stays; nothing during a call.

## Limits and risks

- **A long reply waits, and can skip.** The voice starts only once the whole reply is written:
  about 5 s for 150 words (estimated from one timed reply). One take of 300 words skipped a
  phrase in 2 of 24, and a take stops at 2048 of Qwen3's frames, 164 s. Replies on calls have
  all been under 65 words, so neither has come up on a call.
- **audio.cpp's server can crash when a take is cut off.** It did once in 33 cut-offs ("double
  free or corruption"), and hung. The node starts it again and the reply goes on from the
  sentence it was in (above), but where that is comes from the voice's pace: a reply full of
  numbers, which the voice reads slower, could skip the end of a sentence; and the hub, not
  told of the repeat, places what you've heard of that reply behind by it.
- **A missed call can hold every call up for long.** After its last try, nothing rings until
  you call its session back or cancel it, however many calls wait; the app lists them under
  Waiting. And a
  call waiting its turn on a Mac that went to sleep holds the line until its agent asks again,
  or until the hub drops it 25 min after it last asked.
- **The phone's tunnel can stop receiving.** Once (2026-11-03), after the phone moved from
  home Wi-Fi to mobile data to another Wi-Fi, for over two minutes its Nebula packets reached
  the hub and the hub answered, but nothing reached the phone. Moving between networks, with
  another VPN beside Nebula, a tunnel doesn't always recover by itself. Ringback can't fix it; it
  notices: a call whose audio can't connect ends, with a notification and a banner saying the
  hub can't be reached, and the connection check warns between calls.
- **A stale tunnel delays a call.** After the phone changes network, the VPN can take 10–20 s
  to reach the hub again; the app keeps trying, for up to 20 s after you answer, then ends the
  call and says why.
- **What sessions show you is kept on the hub as it came,** for a week, readable by whoever runs
  the hub's machine. On your own hub that's you; on one someone hosts, it would need the
  end-to-end encryption under Next.
- **Every ring costs an opening from the model** on your subscription, even if you decline it, so a call
  you keep missing costs six; and a held call keeps its Mac awake until it rings.
- **Other people's voices and noise.** The background filter's default is an absolute level,
  and how loud each microphone delivers your voice on a call isn't measured; it leaves about
  5 dB under your quietest speech on your recordings. Gym noise or someone talking near you
  could still stop the voice or be heard as you, and the filter could swallow your own quiet
  speech. If that proves fragile, the next step is a gate set relative to your own level on
  the call.
- **Short words can go unheard or misheard.** On calls, "wait" said while the voice talked
  wasn't heard (Silero needs 0.2 s of speech), and short "yes" answers to a permission weren't:
  the background filter's volume lagged behind a short word, and Parakeet wrote nothing for a
  short "Yes." with audio before it. Both are fixed (`tools/short-answers`: of 168 short
  answers in Kokoro's voices at -25 to -35 LUFS, 134 were heard before and 167 after), and on
  the phone your short "Yes.", "No." and "Bye." were each heard the first time, three of three. Parakeet still writes "No." as "Noble." now and then,
  and "Okay." as "Locate."; the voice reads them in context. The voice asks again after 8 s of
  silence, and the speech node logs each stretch Silero took for speech that started no turn,
  and why ("not taken for speech", `journalctl --user -u ringback-speech`).
- **Mods are new,** so their API may change. That the terminal prompt shows while the mod
  waits on `PermissionRequest`, and that whichever answers first decides, was seen in one
  run; the docs don't say it. Where Claude Code's built-in guard mod loads (managed settings,
  or a Team or Enterprise login), an installed mod's classic-event hooks don't run, so
  permissions wouldn't reach the phone.
- **Remote Control is taken as on** when your settings start it with every session; in a
  session started before the setting, switched off since, or without a claude.ai subscription,
  a question sent to the Claude app waits in the terminal. A project's own settings can turn it
  off, which `/ringback` doesn't read.
- **The Sessions tab lags a little:** a session switched off can show for up to about a
  minute, and calling it then is refused.
- **The connection check relies on background pushes,** which iOS delivers at most a few an
  hour, sometimes late, and none after you swipe the app away until you open it again. So its
  warning can come late or not at all.
- **The VPN on the phone can go off by itself:** Nebula did once, with Always On set, cause
  unknown. The connection check is there for this.
- **Opus unavailable** leaves the voice silent, with no way back.
- **The voice can wait when you've finished.** The model waited on about 9 of 48 finished turns,
  in a replay (`tools/turn-replay`), and each then takes the seconds it chose more: 3 or 4 s on
  most, and in a replay where Opus chose them, 30 s once, where you'd said you'd call back. It's
  tuned on those same turns, and from one speaker. A model the app still lists after it's
  retired could leave a call silent until the list next refreshes (not tried).
- **A crash mid-call** may leave that call's Claude Code session under `~/.claude/projects`
  (not checked).
- **Several speech nodes aren't balanced:** a call goes to any one of them, and for a call
  that rings, all of them load their models.
- **After a reboot,** on a Mac the hub and the agent start only once you log in (launchd
  agents), and with FileVault and no automatic login, not before someone does; nothing has
  been tried through a reboot yet, on a Mac or on Linux.
- **Words said as you hang up** go through one more turn of the model on the Mac, of up to
  20 s: an agent restarted meanwhile loses them, and the model may pass on something you'd only
  asked the voice, which then calls you back about it.
- **Development builds** use Apple's sandbox push environment, and their provisioning profiles
  expire; Xcode needs device support for the phone's iOS version.

## Status

Ringback is a working prototype. Here is what has been tried on the real phone with the
current code, and what has only been checked offline.

**Tried on the phone** (locked, on mobile data, with AirPods, unless it says otherwise):
- In a car with CarPlay (2026-12-09, by you; how the phone was set up wasn't noted): a call
  rings and talks like any other phone call, with no CarPlay code in the app.
- A call placed through the agent as a session's mod places it, by hand rather than from a
  Claude Code session: it rings, the audio connects while it rings, and the voice starts
  0.1–0.4 s after you answer. You talk it through and interrupt it (Haiku knew what you'd
  heard), and what you ask to pass on goes once you've heard it announced. Parakeet took
  0.07–0.09 s to write down each of your turns, and the voice answered 1.7–2.6 s after each.
- A call with no speech node waits instead of ringing, with its notification, the app's banner
  and the call under Waiting; when the node links again, the call rings within a second, and
  the node loads its models in 2.1 s (unlocked, on Wi-Fi).
- On-device Voice, with no speech node, on mobile data (one call, 64 s): the phone's link
  connected while it rang, the voice started 1.85 s after you answered, you interrupted it,
  and it answered each of your four turns. Apple's recognizer had your words 0.45–0.51 s after
  you stopped, all right ("the first two" as "the 1st 2"), and the phone made each sentence's
  speech in 0.07–0.33 s. It works, but not well enough to use: the voice sounds flatter than
  Kokoro in its pacing, pronunciation and intonation, with an Enhanced voice (Samantha).
- A real Claude Code session's call (2026-11-03): the session finished a task, the agent
  placed the call, the audio connected 1.9 s before you answered, the voice started 0.16 s
  after, answered from the briefing and took an interruption.
- A session's answer coming back to a call, and its permission answered on it (2026-11-03,
  one call of 4 min 41 s): the session called 10.4 s after its turn ended. Four times, what
  you asked went to the session and its answer reached the call 4.5–9.1 s later, the voice
  telling you 1.4–1.7 s after it came. The session's permission to compile and run came to
  the call 7.7 s after you'd asked for that; allowed by voice, it ran at once and its output
  came back. The voice answered 2.0–3.5 s after each of your turns. Your first "yes" went
  unheard, with 35 s of silence after it, and the voice read out a tool call; it now leaves
  out a sentence naming a tool, not yet tried on the phone.
- A session's question with options, and the voice asking again (2026-11-03, one call of
  1 min 27 s): the session's question placed a call at once, which rang 1 s later and opened
  with the question and its options; your choice went to the session, which carried on. When
  your "yes" to its next permission went unheard, the voice asked again 8 s after it had
  finished. That "yes" wasn't taken for speech, and the next was taken but written down as
  nothing (both since fixed, below); "It's a yes." was heard. You hung up 0.3 s into the
  voice telling the session's answer, and nothing called back (since fixed, below).
- Short answers, a permission refused, and calling again with an answer you didn't hear
  (2026-11-03, two calls of 43 s and 19 s): the session's permission came outside your work
  hours and was held; when you set the phone to take calls, it rang 4 s later. A short
  "Yes." (0.4 s) and "No." (0.3 s) were each heard the first time and written down right in
  0.07–0.09 s, and the voice answered 1.7–1.8 s after each; refused, the session didn't run
  that command. You hung up 2.1 s into the voice telling the session's answer, and the
  session called again at once, with "The answer you didn't hear": the phone rang within a
  second, and the voice opened with the answer. Your "Bye." (0.2 s) was heard too.
- A "bye" over the session's answer (2026-11-04, one call of 18 s, locked, on mobile data,
  through the hub, agent and speech node as they are now): you allowed a permission, the
  session's answer reached the call 1.8 s later, you said "Okay, bye." 1.7 s into the voice
  telling it and hung up 1.5 s after that, and nothing called again. The audio connected
  0.52 s after the offer.
- The phone choosing its addresses for the call's audio by the hub's (2026-11-04, one call,
  locked, on mobile data): for the hub on Nebula it offered only the VPN's addresses, as
  before. The audio connected 1.14 s after the offer, slower than
  the 0.29–0.45 s of the five calls before it, but 2.5 s before you answered, and the voice
  started 0.16 s after you did; the address lookup comes before the offer, so the time after
  it isn't the lookup's. A hub on a public address isn't tried.
- Calling back a call from Recents: connected 1.5 s after the tap, the voice opening with
  "Nothing new since our last call" and what had happened since. On that call, Opus on the
  line: Haiku said so, the handover took 0.37 s once you'd heard it, Opus spoke about 6 s
  after you asked and carried on with the whole conversation.
- Calling a session from the Sessions tab: connected 0.8 s after the tap, opening on the
  session's latest briefing; the session was told afterwards.
- Pairing the phone from the portal's link, on mobile data, from the app's banner.
- A call that can't reach the hub (the hub stopped right after it pushed): it rang, and once
  answered stayed silent until the app gave up 20 s after you answered: the phone said
  "Ringback can't reach your hub. Check that your VPN is on." on the call, ended it, and said
  so in a notification. Hung up after a few seconds instead, a notification said "The call
  didn't connect" and why (on Wi-Fi).
- The portal on a real hub, from the phone's Safari: signing in, the map, and taking calls.
- What a session shows you (2026-11-05, unlocked, on Wi-Fi, by hand through the agent and
  hub): an image, a PDF and a clip each arrived as a notification, and the clip played, with
  its controls. The image didn't zoom, and nothing listed them in the app; both since fixed
  (the viewer's zoom, and the Shown shelf), since tried (below).
- A model's live view (2026-11-05, unlocked, on Wi-Fi, through the hub, with Apple's
  renderer on the Mac): it opened, turned, moved, zoomed and played. The picture was blurry at
  first, as the phone asked for it at the size of the viewer while it was still opening (96 ×
  64); sharp once it waited for its size. Turning felt smoother once the Mac rendered each
  move as it came, at up to 60 frames a second, and the phone sent them on a channel that
  neither orders nor resends. How long a turn takes to show on the phone isn't measured.
  The Shown shelf in Recents was looked at and kept, and Sessions' cards open what a session
  showed, with their count. The notifications come as from the session: its name and
  monogram, as a message's sender.
- In the app, apart from the hub, with an earlier build whose code for them hasn't changed:
  ringing as call waiting during another call, a call recorded as ended when the app is
  closed mid-call, the call screens.

**Built, checked offline only** (Go tests in each part, `hub/smoke-test.sh` with stand-in
agents and node, `tools/hub-check` with a stand-in phone, agent and node, `tools/session-check`
with a real session, agent and hub, `tools/line-check` with the real hub, agent and node and a
stand-in phone, `claude plugin test mod`, `tools/app-screens` and `tools/portal-screens` for
how things look):
- held calls, work hours, and the hold set from the app's pill or Control Center, or put on
  from the portal, with the pill's breathing light, the icon's badge and the Lock Screen
  widget;
- the connection check's push, and the app checking in with the hub;
- calling a waiting call now;
- a held call's question sent to the Claude app;
- the voice leaving out a sentence that names a tool;
- the model deciding when you've finished, with `[wait N]` for the seconds it chooses, kept from 2
  to 60 (built on 2026-11-08: the agent's tests, `tools/hub-check` and a replay of real turns, not
  `tools/line-check` yet), and a reply you speak over kept and carried on from the start of its
  sentence, or dropped for a new one (the agent's tests, `tools/hub-check`, `check.sh` on the GPU,
  `tools/line-check` with the real model and node and a Kokoro voice for yours, and a replay of
  real turns); on no call with a person yet;
- the voice held through a dropout and going on from before it, and a reply starting with enough
  to play on (Weak signal, Speaking a reply; 2026-12-15): the hub's tests, and `tools/hub-check`,
  where the stand-in phone's network goes for 1.5 s in the middle of a reply: none of it is
  lost, where the hub before lost 1.4 to 1.6 s. Nobody has heard it on a call yet;
- turns of 20 s to 2 minutes written down without the speech node dying (`speech/README.md`,
  Audio longer than 20 s): on the GPU, 64 runs; not on a call yet;
- the phone's report of how much of the voice it made up, stretched or got too late (Weak
  signal): the app builds; not on the phone yet;
- the model for conversation: the agent asking Claude Code, the hub keeping the lists and the
  choice, and the app's sheet (the agent's and hub's tests, `tools/app-screens`);
- the voice as Qwen3-TTS in Hadley's voice, a whole reply in one take: its words, speed and
  first audio on long takes, and cutting a take off (`tools/tts-trial`), the hub holding a reply
  for it and the agent's `break` (their tests), the node (`check.sh` on the GPU), and a whole
  call (`tools/line-check`: the voice answered 2.6–3.6 s after you stopped, with the model's
  first words taking 2.0–3.1 s that day), and going on after its server is killed or frozen
  partway through a reply (`check.sh`); not on the phone yet;
- the app during a call: the call screen minimised and brought back, over the app and over an
  item opened meanwhile (`tools/app-screens`, with a made-up call); not on a call, nor iOS's
  own pill and coming back from the background;
- text and links a session sends you: the agent's, the hub's and the mod's tests, and the app's
  text, link and shelf in `tools/app-screens`; a real Opus session sent a command when asked
  and a link alone when a call needed one, and none for a link asked for in the terminal (one
  try each, 2026-11-09); a session sent a note and a link to the phone through the live hub
  (APNs 200, 2026-11-09 07:39), not yet looked at on the phone; the briefing's link before a
  call isn't tried;
- the caller's name as the session's project and title, from where it started (the agent's and
  the mod's tests, and the agent reading the titles of real transcripts); not on the phone yet;
- at least a minute between calls: a session's call placed within a minute of the end of one
  you were on waits until then (the hub's tests, `tools/hub-check` with a 2 s rest); not on the
  phone yet;
- the voice ending the call, through the model, once you've said goodbye or only the session's
  work is left (the agent's tests, `tools/hub-check`, and a goodbye on a whole call in
  `tools/line-check`); not on the phone yet;
- your whole turn written down again at each pause until the voice speaks, and the model told it
  takes the place of the words it had (the hearing and agent tests, `tools/hub-check`, `check.sh`
  on the GPU, and a whole call in `tools/line-check`, where a sentence paused for 2.2 s reached
  the model whole); not on the phone yet;
- the hub serving HTTPS and WSS (`[tls]`), renewed without a restart, and the agent and the
  speech node linking to it; the app's side isn't tried at all;
- Macs and speech nodes pairing and linking with their own keys (a Mac's agent paired with
  a real hub and linked; the speech node only in its tests), and unpairing one that's linked;
- the call's audio on a public address and a range of ports, and refused requests shut out;
- cancelling a waiting call from the app or the portal, also while its Mac sleeps, and a
  session's waiting calls dropped once it stops listening (the hub's tests and smoke test, the
  agent's and the mod's tests; the app's screens not looked at);
- one call at a time, and a call you don't answer ringing again 5 min to 6 h after, with
  nothing else ringing meanwhile, and waiting after its last try until you call back (the hub's
  tests, its smoke test and hub-check, and the agent's tests);
- what the app and the portal say about reaching the hub by whether it's on a private address
  (for yours, the same words as before);
- the hub on Linux: `hub/build.sh` building it there with libopus linked in, its checks and
  smoke test passing, and `install` making a systemd user service that came back 12 s after a
  kill (on the speech node's machine, then taken away). Since 2026-11-19 the hub runs so,
  on one Linux machine with the speech node (a 6 GB card; `speech/check.sh` passed there with
  4.7 GB of it in use, the models loaded), and the agent and the node link to it; no call has
  been tried through it yet;
- releases (Installing, `release/README.md`): v0.1.0, built on GitHub's machines from its tag
  and published in 3.5 min, then installed with its one line: the hub and the agent on a Mac,
  into a home folder of their own (4 s; Claude Code loaded the mod), and the hub and the speech
  node on the Linux machine that runs them, in place of builds from a checkout (6 s; both came
  back as services, the node and a Mac's agent linked again within 3 s, and the node's binary
  spoke a sentence with Qwen3 and heard it back word for word with Parakeet); and the agent on
  a Mac that runs sessions, paired with a code from the hub and started as a launchd service,
  which linked at once, then updated to v0.1.1 by running its line again (restarted with the
  mod's new version, the old binary kept, linked again within a second). A new Mac's agent had failed to keep its projects at its first save,
  before its state folder was made (it does now). Calls have gone through a released hub and
  speech node since (19 from 2026-12-12 to 14, 37 minutes in all). v0.5.0 went the same way on
  2026-12-16 onto the hub's machine, with the speech node, and a Mac and a Linux computer that
  run sessions: each part said its version and linked again within two seconds, and the node's
  binary passed `speech/check.sh` on the GPU (53 ok). Not yet: a call through v0.5.0; an Intel
  Mac (each binary's Intel half hasn't run); and the portal's Status and Setup with a release's
  hub, which the hub's tests check;
- the agent on Linux (2026-12-14): its tests pass there (a PDF's picture with the machine's
  `pdftoppm`), and on the Linux machine that runs the hub, its archive, packed there, installed
  with the release's `install.sh` from those files, paired with a throwaway hub's code,
  installed as a systemd user service (linked at once), installed again (restarted) and
  uninstalled, all taken away after. Not yet: a session on Linux placing a call through it,
  with a real `claude`;
- the app's updates from the hub (2026-12-14): the hub's tests (an upload refused without an
  agent's key or with a bad build, the build offered with the waiting calls, a link only for a
  paired phone and an HTTPS hub, its manifest and build fetched only with its token, for 30
  minutes, and the same link on Setup); `app/publish.sh`'s build and export, signed for
  development as Xcode signs it, with the build number in the app and each extension. On the
  phone (2026-12-15, iOS 27, over the hub's HTTPS address): build 216 installed from Setup's
  Install Ringback in Safari, a development build, in place of one from Xcode. iOS asked to
  confirm, and with a ringback call going on in the app it held the install until the call
  ended, then installed it. The app's own Update card, from build 216 to 221 the same day: it
  worked, but iOS waited until the app was closed by hand, and the card offered Update Again
  meanwhile. From build 222 to 226, later that day, the app closed itself once the phone had
  the build, and 226 was running 15 s after, 3 s after the notification to open it again (by
  the hub's log). Not yet: the Settings row;
- Setup's updates and its tab's dot (2026-12-15): the hub's tests (a build said at each
  check-in, an older one marked until the phone says the hub's, the dot on every page, older
  releases told from commits), and the pages in WebKit at a phone's and a desktop's width, light
  and dark. Not yet: on the portal itself, with a phone that says its build, in VoiceOver, and
  the page loading again when you come back to it from installing;
- a model's live view, through the real hub, agent and Apple's renderer on one Mac, with a
  stand-in phone decoding the video (`tools/view-check`): the first frame 0.15 s after the
  phone opens it, a turn of the camera changing the picture 0.05 s after it's sent, the
  settled view as sharp as the renderer's own still (43 dB), playing, going to a frame, and
  closing it stopping the renderer; with no network between, so the phone will see more;
- a session showing you a model: the agent rendering its picture with Apple's fallback on
  this Mac, and refusing a GLB, saying why (by hand, through the agent and hub as installed,
  2026-11-05; the agent's tests with a stand-in renderer); OpenUSD's renderer rendering USD,
  GLB and STL, built with `render/build.sh` on a Linux workstation with an NVIDIA card, and on
  a Mac against conda-forge's OpenUSD in a scratch folder (`build.sh` isn't run on a Mac); no
  agent runs on Linux yet to show them; the app's Shown shelf, its gallery and the viewer's zoom
  (`tools/app-screens`);
- the weak-signal settings in the hub;
- Interruption Sensitivity and Ignore Background Noise, with real noise or someone talking
  near you;
- calls, asks and messages surviving a restart of the agent or the hub;
- a stop with no words making the voice carry on;
- your last words reaching the session when you hang up before the voice has answered them, or
  before you've heard it say it would pass something on (the agent's tests, and
  `TestRealHangUp` with the real model, Opus 5.5, stopped mid-turn: it passed your request on itself
  3.6–3.9 s after the hang-up), and the call not ending on a goodbye you went on before hearing (the
  hub's and the agent's tests); not on a call yet;
- a call you decline putting the phones on hold and waiting until you call it, with the others
  ringing once you take calls, and a call past its last try still waiting after a time on hold
  (the hub's and the agent's tests, the declined row in `tools/app-screens`); not on the phone
  yet;
- the banners in Sessions as well as Recents (`tools/app-screens`);
- the voice saying it'll call back once the session has answered, and hanging up, rather than
  waiting on the line (`TestRealCallsBack` and `TestRealStaysOn`, Opus 5.5, once each), and the
  session's answer then ringing without waiting out the minute between calls (the hub's and
  the agent's tests); not on a call yet;
- the voice telling several things in parts, the next said at your "mm-hmm" or after a second
  of silence, without a turn of the model's (the agent's tests, `tools/hub-check` for the
  pause, and `TestRealInstallments` with Opus 5.5, once); not on a call yet;
- the voice checking on the session (`check_session`: the agent's tests and `TestRealCheck`
  with Opus 5.5, once); not on a call yet;
- starting a session from the phone (Starting a session from the phone): the agent's
  remembering, listing and starting, and its refusals (its tests, with a stand-in window), the
  hub passing the phone's requests to an agent (`TestStartingSessions`), `/ringback on` and
  `off` (the mod's tests), and Ghostty's AppleScript run from a terminal; switching ringback
  on and off: the mod's check-ins and its taking off (the mod's tests), the agent's switch
  and lists (`TestSwitchingRingbackFromThePhone`), the hub passing them on and listing
  sessions with ringback off (`TestStartingSessions`), the portal's Sessions and Start pages
  (`TestPortalSessions`, and snapshots in WebKit at a phone's width, light and dark); not yet
  from the agent's service or the phone, and the app's screens for them not yet seen
  (`tools/app-screens` doesn't photograph them);
- the portal's Turn On and Turn Off showing their progress, and off showing at the session's next
  check-in (2026-12-15): the hub's tests (`TestPortalSwitching`: pending, confirmed, given up and
  refused) and the agent's (`TestOffShowsAtTheNextCheckIn`, and a waiting call dropped then); the
  page in WebKit at 390 and 1100 px, light and dark, with a stand-in computer: in every frame the
  same button at the same place and width, through its refreshes and one that came late, the
  focus kept; and the form without the script. With the real hub and agent and a stand-in for
  the mod, off took 2.5–3.5 s in four tries, against 31.5 s with the agent from before. Not yet:
  on the phone, with a real session, or heard in VoiceOver;
- calling a session by Siri (Calling a session by Siri): matching the names (`tools/siri-names`,
  19 of 19), and the app with its Siri extension signed and installed on the phone; not yet
  tried on the phone;
- the settings in the app (The app, under Choices): `tools/app-screens` in light and dark,
  on the iPhone Duo simulator (the only one Xcode 27.1's iOS 27.1 runs); not yet on the phone,
  where the values kept from the Settings app should carry over.

## Next

The to-do list, roughly in order; the README lists it too, one line an item. The four from
a phone proving it's yours go together, toward a hub someone hosts for others, so that each
of them installs only the iPhone app and the Mac client: a hub on the internet needs its
phones and other parts paired, several users on one hub need that too, and they'd want the
host unable to read their calls.

- [ ] **Try on the phone what's only been checked offline** (Status): held calls and the hold
  switch, weak signal, and restarts.
- [x] **A call that can't reach the hub ends and says why** (tried on the phone). A call you're
  on whose audio can't connect, or is lost, ends through CallKit, with a notification and the
  app's banner saying why: that the hub can't be reached, as the connection check says, or the
  error. It waits 20 s after you answer, says the reason on the call before ending, and says
  why when you hang up first too.
- [x] **A phone proves it's yours before the hub takes its push token** (tried on the phone).
  The app's banner sends an unpaired phone to the portal's pairing page, whose
  one-time link opens Ringback, which trades it for the phone's key; every request that names
  the phone by its push token carries the key (Security). A phone registered before this
  pairs once.
- [ ] **A public hub,** so no private network is needed: HTTPS and WSS with a certificate for a
  domain name; the phone, the Macs and the speech nodes paired with the hub (a one-time code
  from the portal) instead of trusting the network; the call's audio on the public address
  (its UDP ports open); then passkeys for the portal. Ready: the phone's pairing (tried on the
  phone); HTTPS and WSS by a name (`[tls]`, in use over Nebula since 2026-12-09: the agent and
  the speech node link by it), the Macs' and speech nodes' pairing, the call's audio on the
  public address, a limit on refused requests, and passkeys for the portal (checked offline;
  `docs/setup.md`, "A public hub"), the app's audio for a hub on a public address, and the hub
  on Linux. Left: trying passkeys and HTTPS from the phone, and the hub on an address the
  internet reaches.
- [ ] **A hosted hub for several users.** Someone runs the hub, and each user has their own
  account and sees only their own phones, Macs, sessions and calls: a call rings only its
  user's phones, the portal shows each user only theirs, and each Mac's agent links as its
  user's. The host's speech nodes are shared, or a user relies on On-device Voice. The app
  comes from the App Store or TestFlight under the host's developer account, so users need no
  account of their own, and pushes go through the host's production APNs key. Needs the
  pairing above, and the end-to-end encryption below so the host can't read the calls.
- [ ] **End-to-end encrypted calls with On-device Voice.** With the phone hearing and speaking,
  only text crosses the hub, so the hub needn't read it. The phone and each Mac's agent would
  share keys from pairing them directly (a code the agent shows, so the hub can't swap the
  keys), and the call's words, its subject and the push's text would cross the hub encrypted.
  Cutting replies into pieces and counting what you've heard would move from the hub to the
  agent, and the hub's log would lose the words it keeps now. The model still runs through
  Anthropic, as it does now. With a speech node it can't be end to end: the node has to hear
  you.
- [x] **Releases: the parts ready-built** (Installing, `release/README.md`). A tag builds the
  hub (macOS, Linux x86-64), the agent with the mod (macOS, with Apple's renderer, and Linux
  x86-64) and the speech node (Linux x86-64) on GitHub's machines and publishes them with `install.sh`: on each machine
  one line installs or updates its parts by name, with no copy of the repository, Go or a
  compiler, and starts each as a service once it's set up. Not signed: they're for your own
  machines. Out since v0.1.0 (2026-12-12); the hub, the speech node and the agents run from
  v0.5.0 (Status).
- [x] **Several sessions in turn, with retries** (checked offline, not tried on the phone).
  One queue for every Mac's calls: a second call waits for the first to end. A call you
  decline or miss tries again 5 min, 20 min, 1 h, 2½ h and 6 h after its first ring, with the
  queue paused in between; after the last, every call waits until you call that session back.
- [ ] **A better On-device Voice** (later). It works, but sounds flat even with an Enhanced
  voice, and apps can't use Siri's voices. Apple's on-device models improve with iOS updates,
  and nothing says newer iPhones get better ones, so this waits rather than taking much work:
  a Premium voice is the one cheap thing to try (the app picks the best voice installed).
  Kokoro, or Parakeet if its hearing falls short, on the phone only if that stays poor.
- [ ] **The voice some seconds ahead on the phone,** so a dropout isn't heard at all (Weak signal):
  a reply is made 3× faster than it plays, so the phone could have the rest of it and play on
  by itself. Only if the hub's log shows dropouts still spoiling calls: the app would have to
  play it beside WebRTC's own sound, with the echo still taken out, and stop at once when you
  speak.
- [ ] **On-device voice on a weak signal** (later, with the item above), even with a speech
  node linked, since only text crosses the network.
- [ ] **A phone-network fallback** for where data is too weak: SIP trunks from a local
  operator, or an LTE modem with an ordinary SIM on the hub's machine, priced first.
- [x] **Showing you things** (tried on the phone): a session sends you an image, a PDF, a clip
  or a 3D model, as a message from it ("Showing you things"); a model you turn, move, zoom
  and play live, rendered on its own computer, with Apple's renderer on a Mac.
- [ ] **3D models on Linux:** OpenUSD's renderer renders a model's picture on Linux (checked on
  a workstation with an NVIDIA card) but can't stream its live view yet, which needs `serve`
  in `ringback-render`, encoding H.264 there (NVENC). The agent itself runs on Linux now, as a
  systemd user service, with the mod from a release (2026-12-14); it can't start a session from
  the phone there (that opens Ghostty through AppleScript), and makes pictures of PNG, JPEG and
  GIF itself, of a PDF with `pdftoppm` and of a clip with `ffmpeg`.
- [ ] **The call history in iCloud,** rather than on the phone only.
- [ ] **Ending a call by voice** (Ending the call): when you say goodbye, the voice says it back
  and hangs up; when only the session's work is left, it says what you agreed and what the
  session will do, says goodbye and hangs up; speaking before its end keeps the call on. Built;
  left: trying it on a call.
- [ ] **At least 60 s between calls** (At least a minute between calls): once a call you were on
  ends, a session's next call waits a minute; not calls you make yourself. Built; left: trying
  it on the phone.
- [ ] **The model choosing how long to wait** (Whose turn it is): `[wait N]`, from 2 to 60 s, in
  place of a fixed 3 s. Built; left: trying it on a call.
- [ ] **Using the app during a call** (Using the app during a call): the call screen minimises
  to a green pill at the top left, which brings it back, so what a session showed you opens
  during the call. Built; left: trying it on a call.
- [ ] **Sending text or a link to the phone** (Showing you things): `send_text` sends Markdown,
  shown in the app, and a link alone opens from its notification; the session sends a link
  you'll need on a call. Built; left: trying it on the phone.
- [ ] **The caller's name from where the session started and its title** (The caller's name):
  a call rings as "project · title", from the session's root, and its transcript goes there.
  Built; left: trying it on the phone.
- [ ] **Better speech models:** five rivals to each model were tried on the speech node
  (`tools/stt-trial`, `tools/tts-trial`). Parakeet v2 stays, and the voice is now Qwen3-TTS in
  Hadley's voice, a whole reply in one take, and your whole turn is written down at once. Left:
  trying both on a call, and a test on your own technical words.
- [x] **The speech node's installer can't fetch ONNX Runtime's headers** (fixed, 2026-12-12).
  `speech/install.sh` stopped at `onnxruntime-linux-x64-1.28.2.tgz` from 2026-11-19, when
  Microsoft took github.com/microsoft/onnxruntime and several related repositories off GitHub
  without saying why, so a new speech node couldn't be installed from nothing; the folder was
  copied from a node that had it meanwhile. The release answers again with the pinned file (the
  same SHA-256), which a release's build fetches on GitHub's machine, and a node installed from
  a release needs no headers at all, since it builds nothing (Installing). If the repository
  goes again, two other sources were compared, neither tried as an install: Microsoft's own
  `Microsoft.ML.OnnxRuntime` 1.28.0 on api.nuget.org (139 MB; Microsoft never put 1.28.2 on
  NuGet or PyPI), whose licence and headers are the pinned files once its CRLF line ends are
  made LF, all but the two in `include/core/providers`, which the node doesn't read; and the
  same version's `onnxruntime-linux-x64-glibc2_17-MinSizeRel-1.28.2.zip` from
  `csukuangfj/onnxruntime-libs`, with which the node built the same binary.
- [ ] **Words said just before a call ends reach the session** (Ending the call, "If you hang up
  first"). Found on a call of 2026-11-22: hung up 2 s after "ask the session about …, call me
  back", the request reached the session as nothing but the call's outcome, as the agent
  stopped the model mid-turn and passed only what you'd heard announced. Now the model gets one
  more turn, told you hung up, and what it passes goes at once, with your words as heard; your
  words go anyway after 20 s; a bare goodbye passes nothing. Seen beside it, the voice spoke
  once after hanging up: you went on before hearing its goodbye, and the hub, cutting the reply
  still to come, named the one it had cut before, which never came, so the goodbye played; the
  agent then took "not cut off" for "heard it all", hung up, and answered you. The hub now names
  the next reply after both (`nextReply` in `hub/call.go`), and the agent counts only what you
  heard. Built; left: trying it on a call.
- [ ] **A call you decline puts calls on hold** (A call you decline), and waits under Waiting
  until you call it. Built; left: trying it on the phone.
- [ ] **"Claude can't call you" on both tabs**: the banners show in Sessions too. Built; left:
  seeing it on the phone.
- [ ] **The voice calls back rather than wait on the line** (Ending the call): once only the
  session's answer is left, it says it'll call back when the session has answered, and hangs
  up; that call doesn't wait out the minute between calls. Built; left: trying it on a call.
- [ ] **The voice's style from real phone calls** (Telling in parts): a message in parts,
  each answered before the next, with the next ready for your "mm-hmm". Built; left: trying
  it on calls. Not tried: a short "Mm." while the model writes, and replies made ready for a
  yes or a no to the voice's question, which would cost a model turn and a take each.
- [ ] **The agent troubleshooting its link with a session** (Checking on the session): asked
  whether the session got something or why it isn't answering, the voice checks how far each
  thing passed to it got, and whether the session listens and works. Built; left: trying it on
  a call.
- [ ] **Ringback in the car** (In the car). A call rings and talks in the car already (tried
  in a real car), but you can't start one there: calling a session means picking up the phone.
  Decided (2026-12-09): Ringback's own screens in the car, so you can call a session from the
  car as the Phone app calls from its Recents and Favorites. They need the Communication
  entitlement from Apple (there's no development route): requested and assigned on
  2026-12-09. Built (`app/Ringback/CarPlay.swift`): Recents and Sessions as two tabs of lists,
  a tap to call, and Siri's "Call…" at the top of Sessions. Left: the capability switched on
  for the app's ID, and trying it in CarPlay Simulator and the car. Siri's
  `INStartCallIntent` (Calling a session by Siri) is built and on the phone; left: trying it on
  the phone and in the car.
- [ ] **Starting a session from the phone** (Starting a session from the phone): the + on
  Sessions opens a Ghostty window on a Mac, with a new session in a project where ringback has
  been on, or a past session resumed, with ringback on; Sessions lists the sessions running
  with ringback off, and switches ringback on and off in them; the portal has the same. Built;
  left: trying it from the phone.
