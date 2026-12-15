package main

import (
	"testing"
	"time"
)

// A call whose voice plays frames a tick apart, and whose phone sends all the time, both up to
// t: frame i of piece 1 is loud, but for a quiet one every half a second, as between words.
func playingCall(sent, queued int, t time.Time) (*Call, *piece) {
	c := &Call{id: "test", short: "test", replying: true, playing: true, replyNo: 2}
	p := &piece{id: 1, text: "Some words.", samples: (sent + queued) * 480, done: true}
	p.start = t.Add(-time.Duration(sent) * 20 * time.Millisecond)
	c.pieces = []*piece{p}
	for i := 0; i < sent+queued; i++ {
		f := outFrame{piece: 1, pcm: []int16{int16(i + 1000), 3000}}
		if i%25 == 0 {
			f.pcm = []int16{int16(i), 0}
		}
		if i < sent {
			f.at = p.start.Add(time.Duration(i) * 20 * time.Millisecond)
			c.played = append(c.played, f)
		} else {
			c.queue = append(c.queue, f)
		}
	}
	c.lastHeard = t
	return c, p
}

const tick = 20 * time.Millisecond

// tickVoice is what play does at t while the voice isn't held: the next frame goes.
func tickVoice(c *Call, t time.Time) {
	f := c.queue[0]
	f.at = t
	c.queue, c.played = c.queue[1:], append(c.played, f)
}

func TestADropoutLosesNoWords(t *testing.T) {
	start := time.Now()
	c, p := playingCall(200, 300, start) // 4 s in, of 10
	gone := start.Add(10 * tick)         // your last packet
	var heldFor time.Duration
	var reached []outFrame // what the phone got: nothing from 0.1 s before your last packet, until you're back
	back := gone.Add(1500 * time.Millisecond)
	sentAfter := map[int]bool{}
	for at := start; at.Before(back.Add(2 * time.Second)); at = at.Add(tick) {
		if !at.After(gone) || !at.Before(back) {
			c.heardYou(at)
		}
		if c.lost(at) {
			heldFor += tick
			continue
		}
		tickVoice(c, at)
		if f := c.played[len(c.played)-1]; at.Before(gone.Add(-100*time.Millisecond)) || !at.Before(back) {
			reached = append(reached, f)
			sentAfter[int(f.pcm[0])%1000] = true
		}
	}
	// Every frame since the start came through, the ones sent into the dropout a second time.
	from, to := 200, len(c.played)
	for i := from; i < to; i++ {
		if !sentAfter[i%1000] {
			t.Fatalf("frame %d (%.2f s in) never reached the phone", i, float64(i)*frameSecs)
		}
	}
	if heldFor < 1300*time.Millisecond || heldFor > 1500*time.Millisecond {
		t.Errorf("held for %v of a 1.5 s dropout", heldFor)
	}
	if !c.lostAt.IsZero() {
		t.Error("still held")
	}
	// It went on at a quiet frame, and not from far back.
	for i := 1; i < len(reached); i++ {
		if reached[i].pcm[0]%1000 < reached[i-1].pcm[0]%1000 {
			if reached[i].pcm[1] != 0 {
				t.Errorf("it went on in the middle of a word, at frame %d", reached[i].pcm[0]%1000)
			}
		}
	}
	// What you've heard stands where the voice does.
	end := back.Add(2 * time.Second)
	if got, want := end.Sub(p.start), time.Duration(len(c.played))*tick; got < want-3*tick || got > want+3*tick {
		t.Errorf("the piece counts as %v in, with %v of it played", got, want)
	}
}

func TestShortGapsDontHoldTheVoice(t *testing.T) {
	start := time.Now()
	c, _ := playingCall(50, 300, start)
	for i := 0; i < 200; i++ {
		at := start.Add(time.Duration(i) * tick)
		if i%10 == 0 {
			c.heardYou(at) // only every 0.2 s, in bursts
		}
		if c.lost(at) {
			t.Fatalf("held at %v, with your side never gone for longer than 0.2 s", at.Sub(start))
		}
		tickVoice(c, at)
	}
}

func TestTheVoiceDoesntWaitForever(t *testing.T) {
	start := time.Now()
	c, _ := playingCall(50, 1000, start)
	held := 0
	for at := start; at.Before(start.Add(12 * time.Second)); at = at.Add(tick) {
		if c.lost(at) {
			held++
			continue
		}
		tickVoice(c, at)
	}
	if secs := float64(held) * frameSecs; secs < 7 || secs > 8 {
		t.Errorf("held for %.1f s with your side gone for good", secs)
	}
}

func TestAPhoneThatNeverSendsHoldsNothing(t *testing.T) {
	c, _ := playingCall(50, 10, time.Now())
	c.lastHeard = time.Time{}
	if at := time.Now().Add(time.Second); c.lost(at) || c.gap(at) != 0 {
		t.Error("the voice waits for a side that never came")
	}
}

func TestAReplyWaitsOutADropout(t *testing.T) {
	// Your side is gone, and only then the reply is ready: none of it is sent before you're back.
	start := time.Now()
	c, p := playingCall(0, 100, start)
	c.playing, p.start = false, time.Time{}
	if !c.lost(start.Add(time.Second)) {
		t.Fatal("the reply starts into a dropout")
	}
	if len(c.queue) != 100 || c.lostBack != 0 {
		t.Errorf("%d frames queued, %.1f s back, for a reply that hadn't started", len(c.queue), c.lostBack)
	}
}

func TestGoBackAcrossPieces(t *testing.T) {
	at := time.Now()
	c, p := playingCall(100, 0, at)
	q := &piece{id: 2, text: "More.", samples: 50 * 480, start: at}
	c.pieces = append(c.pieces, q)
	for i := 0; i < 10; i++ {
		c.played = append(c.played, outFrame{piece: 2, pcm: []int16{3000}, at: at.Add(time.Duration(i) * tick)})
	}
	t0 := at.Add(10 * tick)
	c.goBack(at.Add(-5*tick), t0)
	if !q.start.IsZero() {
		t.Error("the second piece still counts as begun")
	}
	if n := len(c.played); n != 75 || t0.Sub(p.start) != 75*tick {
		t.Errorf("%d frames of the first piece played, and %v counted", n, t0.Sub(p.start))
	}
	if c.queue[0].piece != 1 || c.queue[len(c.queue)-1].piece != 2 || len(c.queue) != 35 {
		t.Errorf("%d frames queued, from piece %d to %d", len(c.queue), c.queue[0].piece, c.queue[len(c.queue)-1].piece)
	}
}

func TestTheVoiceStartsWithEnough(t *testing.T) {
	c := &Call{id: "test", short: "test", pieces: []*piece{{id: 1}}}
	if c.ready() {
		t.Error("ready with nothing to say")
	}
	c.audio(1, make([]int16, 1920)) // Qwen3's first part, 0.08 s
	if c.ready() {
		t.Error("it starts with 0.08 s, and runs dry before the next part")
	}
	c.audio(1, make([]int16, 3840))
	if !c.ready() {
		t.Error("it doesn't start with 0.24 s")
	}
	short := &Call{id: "test", short: "test", pieces: []*piece{{id: 1}}}
	short.audio(1, make([]int16, 1920))
	short.spoken(1, 0.08, 0.1)
	if !short.ready() {
		t.Error("a piece shorter than that never starts")
	}
}
