package main

import (
	"strings"
	"testing"
	"time"
)

// A reply told in parts ([pause] between them): the first is said at once, and each next one
// as soon as you say "mm-hmm" or stay silent for the pause, with no turn of the model's. Saying
// anything else drops the rest, and the model is told what you didn't hear. A reply that calls
// a tool is said whole.

const twoParts = "Two things. First, the build passes. [pause] Second, the docs are fixed."

func said(hub *fakeHub, callID string, n int) map[string]any {
	m, _ := hub.wait(0, 3*time.Second, func(m map[string]any) bool {
		return m["type"] == "said" && m["call_id"] == callID && m["reply"] == float64(n)
	})
	return m
}

func TestPartsGoOnAfterMmHmm(t *testing.T) {
	hub := newFakeHub(t)
	a := startAgent(t, hub, "")
	callID := onCall(t, a, "p1-session", fakeReply{Match: "What's new", Steps: []fakeStep{say(twoParts)}})
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "What's new?"})
	first, _ := hub.reply(callID, 2, 5*time.Second)
	check(t, "the first part is said", first == "Two things. First, the build passes.", first)
	check(t, "with a pause after it", said(hub, callID, 2)["pause"] == 1.0, said(hub, callID, 2))
	a.played(callID, first)
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "Mm-hmm."})
	second, _ := hub.reply(callID, 3, 3*time.Second)
	check(t, "a mm-hmm brings the next", strings.TrimSpace(second) == "Second, the docs are fixed.", second)
	check(t, "the last has no pause", said(hub, callID, 3)["pause"] == nil, said(hub, callID, 3))
	check(t, "and the model has no turn for it", len(a.turns()) == 2, a.turns())
	a.played(callID, second)
	hub.send(map[string]any{"type": "ended", "call_id": callID, "lasted": 20.0})
	a.waitMessage("p1-session", "outcome", 3*time.Second)
	transcript := callTranscript(a)
	check(t, "the transcript has both parts, and your mm-hmm between", strings.Contains(transcript,
		"**Voice:** Two things. First, the build passes.\n\n**Developer:** Mm-hmm.\n\n**Voice:** Second, the docs are fixed."), transcript)
}

func TestPartsGoOnAfterSilence(t *testing.T) {
	hub := newFakeHub(t)
	a := startAgent(t, hub, "")
	callID := onCall(t, a, "p2-session", fakeReply{Match: "What's new", Steps: []fakeStep{say(twoParts)}})
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "What's new?"})
	first, _ := hub.reply(callID, 2, 5*time.Second)
	a.played(callID, first)
	hub.send(map[string]any{"type": "quiet", "call_id": callID, "waited": true})
	second, _ := hub.reply(callID, 3, 3*time.Second)
	check(t, "silence brings the next", strings.TrimSpace(second) == "Second, the docs are fixed.", second)
}

func TestPartsDroppedWhenYouSpeak(t *testing.T) {
	hub := newFakeHub(t)
	a := startAgent(t, hub, "")
	callID := onCall(t, a, "p3-session",
		fakeReply{Match: "What's new", Steps: []fakeStep{say(twoParts)}},
		fakeReply{Match: "which build", Steps: []fakeStep{say("The nightly one.")}},
	)
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "What's new?"})
	first, _ := hub.reply(callID, 2, 5*time.Second)
	a.played(callID, first)
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "Wait, which build?"})
	turn := a.waitTurn(3, 3*time.Second)
	check(t, "the model is told what you didn't hear", strings.Contains(turn, `"Second, the docs are fixed."`) &&
		strings.HasSuffix(turn, "Wait, which build?"), turn)
	reply, _ := hub.reply(callID, 3, 3*time.Second)
	check(t, "and answers you", reply == "The nightly one.", reply)
	a.played(callID, reply)
	hub.send(map[string]any{"type": "quiet", "call_id": callID, "waited": true})
	time.Sleep(200 * time.Millisecond)
	check(t, "the rest is never said", hub.count(isType("say", 4)) == 0)
}

func TestPartsGiveWayToATool(t *testing.T) {
	hub := newFakeHub(t)
	a := startAgent(t, hub, "")
	callID := onCall(t, a, "p4-session", fakeReply{Match: "push", Steps: []fakeStep{
		say("Two things. First, it's merged. [pause] Second, I'll have it push."),
		tool("pass_to_session", map[string]any{"message": "Push it."}),
	}})
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "Okay, push it."})
	reply, _ := hub.reply(callID, 2, 5*time.Second)
	check(t, "with a tool, it's said whole", reply == "Two things. First, it's merged. Second, I'll have it push.", reply)
	check(t, "with no pause", said(hub, callID, 2)["pause"] == nil)
}

// Stopped over a part by something the model has to judge, and it carries on: the sentence it
// stopped in plays to its end, and only then comes the next part, as it would have.
func TestPartsWaitWhileItCarriesOn(t *testing.T) {
	hub := newFakeHub(t)
	a := startAgent(t, hub, "")
	callID := onCall(t, a, "p5-session",
		fakeReply{Match: "What's new", Steps: []fakeStep{say(twoParts)}},
		fakeReply{Match: "Mammal", Steps: []fakeStep{say("[continue]")}},
	)
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "What's new?"})
	first, _ := hub.reply(callID, 2, 5*time.Second)
	hub.send(map[string]any{"type": "speaking", "call_id": callID})
	hub.send(map[string]any{"type": "heard", "call_id": callID, "reply": float64(2), "text": "Two things. First, the"})
	from := hub.mark()
	hub.send(map[string]any{"type": "interrupted", "call_id": callID, "reply": 2, "heard": "Two things. First, the", "paused": true})
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "Mammal.", "interrupted": true})
	resume, _ := hub.wait(from, 5*time.Second, isType("resume", 2))
	check(t, "the model has it carry on", resume != nil, resume)
	time.Sleep(300 * time.Millisecond)
	check(t, "the next part waits while the sentence plays", hub.count(isType("say", 4)) == 0)
	// Stopped again meanwhile, it's the first part that you heard.
	from = hub.mark()
	hub.send(map[string]any{"type": "interrupted", "call_id": callID, "reply": 2, "heard": "Two things. First, the build", "paused": true})
	hub.send(map[string]any{"type": "turn", "call_id": callID, "text": "Mm-hmm.", "interrupted": true})
	resume, _ = hub.wait(from, 5*time.Second, isType("resume", 2))
	check(t, "and it can be stopped and carry on again", resume != nil, resume)
	a.played(callID, first)
	from = hub.mark()
	hub.send(map[string]any{"type": "quiet", "call_id": callID, "waited": true})
	next, _ := hub.wait(from, 3*time.Second, func(m map[string]any) bool { return m["type"] == "say" })
	check(t, "once it has played, the next part comes", next != nil && strings.TrimSpace(next["text"].(string)) == "Second, the docs are fixed.", next)
}
