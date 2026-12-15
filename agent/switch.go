package main

// Switching ringback on and off from the phone ("Starting a session from the phone" in
// docs/design.md). A session with ringback on collects from the agent every second, so off
// goes to it as a message (`ringback`) it takes within a second. A session with it off checks
// in every 5 s (`/sessions/{id}/presence`), saying it runs and where, and the answer to its
// next check-in switches it on.

import (
	"sort"
	"time"
)

const (
	// presentFor is how long a check-in counts: the mod checks in every 5 s.
	presentFor = 15 * time.Second
	// collectsWithin is how recent a session's last collect is while ringback is on in it: its
	// mod collects every second.
	collectsWithin = 2 * time.Second
)

// presence is a session running with ringback off, as its mod last checked in.
type presence struct {
	at      time.Time
	project string
	folder  string
}

// checkIn: a session with ringback off runs. Answers {"ringback": "on"} if the phone asked
// for that, once.
func (c *Calls) checkIn(session, project, folder string) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, known := c.present[session]; !known {
		c.notifyChanged()
	}
	c.present[session] = presence{time.Now(), project, folder}
	// Ringback is off where it checks in, so it no longer listens, rather than for listeningFor
	// more, when the phone and the portal would still list it as on. But the same session can be
	// open twice, on in the other copy: that one collected just now, and not the phone's off.
	if last, ok := c.seen.get(session); ok && (c.tookOff[session] || time.Since(last) > collectsWithin) {
		c.seen.pop(session)
		delete(c.tookOff, session)
		c.notifyChanged()
	}
	// Remembered as one that has had ringback on is: once it's closed, the phone can resume it.
	c.projects.remember(session, folder, c.titles.of(session))
	if c.switchOn[session] {
		delete(c.switchOn, session)
		c.log("ringback on in session " + prefix(session, 8) + ", as the phone asked")
		return map[string]any{"ringback": "on"}
	}
	return map[string]any{}
}

// takesSwitches: this session's mod takes ringback off from the phone (a mod from before
// doesn't know the `ringback` message, and would take it for something the voice passed on).
func (c *Calls) takesSwitches(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.switches[session] = true
}

// isPresent says whether a session with ringback off runs now. The caller holds c.mu.
func (c *Calls) isPresent(session string) bool {
	p, ok := c.present[session]
	return ok && time.Since(p.at) < presentFor
}

// switchRingback switches ringback on or off in a running session, as the phone asks.
// Returns 0, or the HTTP status and why.
func (c *Calls) switchRingback(session string, on bool) (int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	listening := c.listening(session)
	switch {
	case on && listening:
		return 0, ""
	case on && c.isPresent(session):
		c.switchOn[session] = true
		return 0, ""
	case on:
		return 404, "it isn't running"
	case !listening:
		delete(c.switchOn, session)
		return 0, ""
	case !c.switches[session]:
		return 409, "that session can't be switched from the phone until it reloads ringback"
	}
	for _, m := range c.waiting[session] {
		if m.Kind == "ringback" {
			return 0, ""
		}
	}
	c.sendLocked(session, "off", nil, "ringback")
	return 0, ""
}

// running is each session that runs now with the mod: those that listen, with ringback on,
// and those that check in with it off; with each one's folder, title and whether ringback is
// on, for the phone's list (projects.go).
func (c *Calls) running() map[string]liveSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	live := map[string]liveSession{}
	for _, session := range c.seen.keys {
		if c.listening(session) && c.named[session][1] != "" {
			live[session] = liveSession{folder: c.named[session][1], ringback: true}
		}
	}
	for session, p := range c.present {
		if time.Since(p.at) >= presentFor {
			delete(c.present, session)
			continue
		}
		if _, on := live[session]; !on && p.folder != "" {
			live[session] = liveSession{folder: p.folder}
		}
	}
	for session, s := range live {
		s.title = c.titles.of(session)
		live[session] = s
	}
	return live
}

// start has the phone's start go ahead (projects.start), unless the session named runs
// already: then ringback is switched on in it, rather than a second copy started.
func (c *Calls) start(projectID, session string) (string, int, string) {
	live := c.running()
	if s, running := live[session]; session != "" && running && folderID(s.folder) == projectID {
		status, why := c.switchRingback(session, true)
		return session, status, why
	}
	return c.projects.start(projectID, session, live)
}

// offList is the sessions running with ringback off, for the hub's list beside those that
// listen: each with its caller's name. The caller holds c.mu.
func (c *Calls) offList() []map[string]any {
	off := []map[string]any{}
	for session, p := range c.present {
		if time.Since(p.at) >= presentFor || c.listening(session) || p.project == "" {
			continue
		}
		off = append(off, map[string]any{"session_id": session, "project": callerName(p.project, c.titles.of(session))})
	}
	sort.Slice(off, func(i, j int) bool { return off[i]["session_id"].(string) < off[j]["session_id"].(string) })
	return off
}

// liveSession is a session that runs now.
type liveSession struct {
	folder, title string
	ringback      bool
}
