package main

import (
	"fmt"
	"math"
	"time"
)

// The voice, when the network between the hub and your phone drops out for a moment.
//
// The voice plays in real time, so what's sent into a dropout is lost: you'd hear it break up,
// then nothing, then go on some words later. Your phone sends your side 50 times a second, also
// while you're silent or muted, so when nothing has come for lostAfter, the two can't reach each
// other. The hub then holds the voice, and once your side comes again, it goes on from just
// before the first words you can't have heard.
const (
	lostAfter = 250 * time.Millisecond
	// lostEarlier is how long before your last packet the voice may already have been lost: what
	// was on its way then, for a round trip.
	lostEarlier = 200 * time.Millisecond
	// steadyFor is how long your side must have come again before the voice goes on.
	steadyFor = 100 * time.Millisecond
	// gapMax is the longest your packets are apart while they come, on a slow network too.
	gapMax = 120 * time.Millisecond
	// lostAtMost: without your side for this long, the voice goes on all the same. Either the
	// call is about to end, or only your side is gone and you may be hearing the voice.
	lostAtMost = 8 * time.Second
	// wordFrames is how far the voice may go back further, to start between two words (0.6 s).
	wordFrames = 30
)

// heardYou notes that a packet of your side came. The caller holds mu.
func (c *Call) heardYou(t time.Time) {
	if !c.lostAt.IsZero() && (c.backAt.IsZero() || t.Sub(c.lastHeard) > gapMax) {
		c.backAt = t
	}
	c.lastHeard = t
}

// gap is how long your side hasn't come for at t: 0 if it never has, or if the voice has
// stopped waiting for it. The caller holds mu.
func (c *Call) gap(t time.Time) time.Duration {
	if c.lastHeard.IsZero() || c.lastHeard.Equal(c.gaveUp) {
		return 0
	}
	return t.Sub(c.lastHeard)
}

// lost says whether the voice is held at t because your phone can't be reached. As a dropout
// shows, it takes what you can't have heard back; as it ends, the voice goes on. The caller
// holds mu.
func (c *Call) lost(t time.Time) bool {
	gap := c.gap(t)
	if c.lostAt.IsZero() {
		if !c.playing && len(c.queue) == 0 || gap <= lostAfter {
			return false
		}
		c.lostAt, c.heldAt, c.backAt = c.lastHeard, t, time.Time{}
		c.lostBack = c.goBack(c.lostAt.Add(-lostEarlier), t)
		return true
	}
	if gap > gapMax {
		if t.Sub(c.lostAt) < lostAtMost {
			return true
		}
		c.gaveUp = c.lastHeard
		c.say(fmt.Sprintf("your phone's side hasn't come for %.0f s: the voice goes on, %.1f s back", lostAtMost.Seconds(), c.lostBack))
	} else if c.backAt.IsZero() || t.Sub(c.backAt) < steadyFor {
		return true
	} else {
		c.say(fmt.Sprintf("your phone's side was gone for %.1f s: the voice goes on, %.1f s back", c.backAt.Sub(c.lostAt).Seconds(), c.lostBack))
	}
	if p := c.speakingPiece(); p != nil {
		p.start = p.start.Add(t.Sub(c.heldAt)) // the time it was held doesn't count as heard
	}
	c.lostAt = time.Time{}
	return false
}

// voiceNow is the time for what you've heard: it stands still while the voice is held.
func (c *Call) voiceNow() time.Time {
	if c.lostAt.IsZero() {
		return now()
	}
	return c.heldAt
}

// goBack puts what was sent from since on back on the queue, and what came before it up to a
// quiet moment, so the voice doesn't go on in the middle of a word. It says how many seconds
// that is.
func (c *Call) goBack(since, t time.Time) float64 {
	from := len(c.played)
	for from > 0 && !c.played[from-1].at.Before(since) {
		from--
	}
	if from == len(c.played) {
		return 0 // nothing was sent into it
	}
	if from > 0 {
		quietest, at := math.Inf(1), from
		for i := from - 1; i >= max(0, from-wordFrames); i-- {
			if l := loudness(c.played[i].pcm); l < quietest {
				quietest, at = l, i
			}
		}
		from = at
	}
	again := len(c.played) - from
	c.queue = append(append([]outFrame{}, c.played[from:]...), c.queue...)
	c.played = c.played[:from]
	// What you've heard of each piece, as far as it goes now.
	frames := map[int]int{}
	for _, f := range c.played {
		frames[f.piece]++
	}
	for _, f := range c.queue[:again] {
		if p := c.piece(f.piece); p != nil {
			p.start = time.Time{}
			if n := frames[f.piece]; n > 0 {
				p.start = t.Add(-time.Duration(float64(n) * frameSecs * float64(time.Second)))
			}
		}
	}
	return float64(again) * frameSecs
}

// speakingPiece is the last piece that has begun to play.
func (c *Call) speakingPiece() *piece {
	var last *piece
	for _, p := range c.pieces {
		if !p.start.IsZero() {
			last = p
		}
	}
	return last
}

// loudness is the mean square of a frame.
func loudness(pcm []int16) float64 {
	sum := 0.0
	for _, s := range pcm {
		sum += float64(s) * float64(s)
	}
	return sum / float64(max(1, len(pcm)))
}

// The voice starts once this much of it is in, or all of a shorter piece. A voice that streams
// as it speaks sends its first moments in small parts: Qwen3's first is 0.08 s, and on a slow
// GPU the next came 0.12 s later, so you heard one syllable, a hole, and the rest.
const startWith = 10 // frames: 0.2 s

// ready says whether the voice can start, or go on after it ran dry. The caller holds mu.
func (c *Call) ready() bool {
	if len(c.queue) >= startWith {
		return true
	}
	if len(c.queue) == 0 {
		return false
	}
	p := c.piece(c.queue[len(c.queue)-1].piece)
	return p == nil || p.done
}
