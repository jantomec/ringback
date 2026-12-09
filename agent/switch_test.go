package main

import (
	"os"
	"path/filepath"
	"testing"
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
