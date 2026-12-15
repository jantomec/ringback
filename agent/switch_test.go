package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A session with ringback off checks in; the phone switches it on, and its next check-in is
// told so, once. One that listens is switched off by a message it collects.
func TestSwitchingRingbackFromThePhone(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	folder := filepath.Join(t.TempDir(), "webshop")
	os.Mkdir(folder, 0o755)
	c := newCalls(nil, func(string) {}, "")
	c.projects.running = func() map[string]bool { return nil }
	opened := 0
	c.projects.launch = func(string, string) error { opened++; return nil }

	if status, _ := c.switchRingback(sessionA, true); status != 404 {
		t.Errorf("a session that doesn't run: %d", status)
	}
	if got := c.checkIn(sessionA, "webshop", folder); len(got) != 0 {
		t.Fatalf("a check-in nobody asked about: %v", got)
	}
	live := c.running()
	if s, ok := live[sessionA]; !ok || s.ringback || s.folder != folder {
		t.Fatalf("running with ringback off: %v", live)
	}
	listed := c.projects.list(live)
	if len(listed) != 1 || listed[0]["sessions"].([]map[string]any)[0]["ringback"] != false {
		t.Fatalf("the phone's list: %v", listed)
	}
	// Once it's closed, it's still there to resume, though it never had ringback on.
	if listed := c.projects.list(nil); len(listed) != 1 || listed[0]["sessions"].([]map[string]any)[0]["running"] != false {
		t.Fatalf("closed, to resume: %v", listed)
	}

	// Resuming it from the phone switches ringback on in it rather than opening a window.
	started, status, _ := c.start(folderID(folder), sessionA)
	if status != 0 || started != sessionA || opened != 0 {
		t.Fatalf("resuming a running session: %q %d, %d windows", started, status, opened)
	}
	if got := c.checkIn(sessionA, "webshop", folder); got["ringback"] != "on" {
		t.Fatalf("the next check-in: %v", got)
	}
	if got := c.checkIn(sessionA, "webshop", folder); len(got) != 0 {
		t.Fatalf("told twice: %v", got)
	}

	// On, it listens; a mod from before can't take off.
	c.collect(sessionA, "webshop", folder, "0")
	if status, _ := c.switchRingback(sessionA, false); status != 409 {
		t.Errorf("off, to a mod that doesn't take it: %d", status)
	}
	c.takesSwitches(sessionA)
	for range 2 {
		if status, why := c.switchRingback(sessionA, false); status != 0 {
			t.Fatalf("off: %d %s", status, why)
		}
	}
	messages := c.collect(sessionA, "webshop", folder, "0")
	if len(messages) != 1 || messages[0].Kind != "ringback" || messages[0].Text != "off" {
		t.Fatalf("what the session collects: %v", messages)
	}
	if status, _ := c.switchRingback(sessionA, true); status != 0 {
		t.Errorf("on, while it listens: %d", status)
	}
}

// Off shows at the session's next check-in, not once it hasn't collected for listeningFor: it's
// listed with those that have it off, and can be switched on again at once.
func TestOffShowsAtTheNextCheckIn(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	folder := filepath.Join(t.TempDir(), "webshop")
	os.Mkdir(folder, 0o755)
	c := newCalls(nil, func(string) {}, "")
	c.projects.running = func() map[string]bool { return nil }
	listed := func() (on, off int) {
		c.mu.Lock()
		defer c.mu.Unlock()
		return len(c.contacts()), len(c.offList())
	}
	c.checkIn(sessionA, "webshop", folder)
	c.takesSwitches(sessionA)
	c.collect(sessionA, "webshop", folder, "0")
	if on, off := listed(); on != 1 || off != 0 {
		t.Fatalf("on: %d listen, %d with it off", on, off)
	}
	select { // what checking in and collecting changed, told already
	case <-c.changed:
	default:
	}

	c.switchRingback(sessionA, false)
	c.collect(sessionA, "webshop", folder, "0") // takes the off
	c.checkIn(sessionA, "webshop", folder)
	if on, off := listed(); on != 0 || off != 1 {
		t.Fatalf("off, and checked in: %d listen, %d with it off", on, off)
	}
	select {
	case <-c.changed:
	default:
		t.Error("the hub isn't told at once")
	}
	if s := c.running()[sessionA]; s.ringback || s.folder != folder {
		t.Errorf("the phone's projects: %+v", s)
	}
	c.mu.Lock()
	report := c.sessionReport(sessionA, "")
	c.mu.Unlock()
	if !strings.Contains(report, "Claude Code runs there, but ringback is switched off in it") {
		t.Errorf("what the voice hears of it: %s", report)
	}

	c.switchRingback(sessionA, true)
	if got := c.checkIn(sessionA, "webshop", folder); got["ringback"] != "on" {
		t.Errorf("on again, at the next check-in: %v", got)
	}
	c.collect(sessionA, "webshop", folder, "0")
	if on, off := listed(); on != 1 || off != 0 {
		t.Errorf("on again: %d listen, %d with it off", on, off)
	}
}

// The same session open twice, with ringback on in one copy only: the other's check-ins don't
// take it off the list, nor drop its waiting calls. Switched off in the terminal, it's off once
// its collects have stopped.
func TestCheckInBesideACopyThatListens(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	c := newCalls(nil, func(string) {}, "")
	listens := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.listening(sessionA)
	}
	c.takesSwitches(sessionA)
	c.collect(sessionA, "webshop", "", "0")
	c.checkIn(sessionA, "webshop", "")
	if !listens() {
		t.Fatal("a copy's check-in took the session that listens off")
	}
	// One copy takes the phone's off, and the other goes on collecting.
	c.switchRingback(sessionA, false)
	c.collect(sessionA, "webshop", "", "0")
	c.collect(sessionA, "webshop", "", "0")
	c.checkIn(sessionA, "webshop", "")
	if !listens() {
		t.Fatal("the copy that took the off took the other one off too")
	}

	c.mu.Lock()
	c.seen.set(sessionA, time.Now().Add(-collectsWithin))
	c.mu.Unlock()
	c.checkIn(sessionA, "webshop", "")
	if listens() {
		t.Error("it stopped collecting and checked in, and still counts as listening")
	}
}
