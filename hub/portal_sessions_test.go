package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The portal's Sessions and Start pages: the sessions a Mac runs, ringback on and off, switched
// from the page, and starting one, each passed to the Mac's agent by the start of its ID.
func TestPortalSessions(t *testing.T) {
	makeAccount(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent" {
			acceptLink(w, r, "agent", agentOpened, fromAgent, agentFrame, agentClosed)
			return
		}
		portal(w, r)
	}))
	defer server.Close()
	const on, off, past, started = "aaaa1111-1111-4111-8111-111111111111", "bbbb2222-2222-4222-8222-222222222222",
		"cccc3333-3333-4333-8333-333333333333", "dddd4444-4444-4444-8444-444444444444"
	agent := linkStandInAgent(t, server)
	agent.mu.Lock()
	agent.replies = map[string]map[string]any{
		"ringback": {"ok": true},
		"start":    {"ok": true, "session_id": started},
		"projects": {"ok": true, "projects": []any{map[string]any{"id": "f0f0f0f0f0f0", "project": "webshop", "sessions": []any{
			map[string]any{"session_id": off, "title": "Refactor cart", "seen": "2026-12-09T08:00:00Z", "running": true, "ringback": false},
			map[string]any{"session_id": past, "title": "Fix checkout totals", "seen": "2026-12-08T08:00:00Z", "running": false},
		}}}},
	}
	agent.mu.Unlock()
	agent.write(map[string]any{"type": "sessions",
		"sessions": []any{map[string]any{"session_id": on, "project": "docs · Release notes", "subject": "Notes written", "since": "2026-12-09T08:00:00Z"}},
		"off":      []any{map[string]any{"session_id": off, "project": "webshop · Refactor cart"}}})
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && fullSession("render-mac", "bbbb2222") == ""; time.Sleep(10 * time.Millisecond) {
	}

	b := newBrowser(t, server)
	csrf := b.signIn()
	_, _, page := b.get("/portal/sessions")
	for _, want := range []string{"docs · Release notes", "Notes written", "Turn Off", "webshop · Refactor cart", "Turn On", "Start a Session", `value="bbbb2222"`} {
		if !strings.Contains(page, want) {
			t.Errorf("Sessions doesn't show %q", want)
		}
	}
	if strings.Contains(page, off) || strings.Contains(page, on) {
		t.Error("Sessions shows a whole session ID")
	}

	// Turn On: the agent gets the whole ID; the row says so until the Mac has done it.
	status, to, _ := b.post("/portal/ringback", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"bbbb2222"}, "ringback": {"on"}})
	if status != http.StatusSeeOther || to != "/portal/sessions" {
		t.Fatalf("Turn On: %d → %q", status, to)
	}
	if asked := agent.waitFor("ringback", nil, time.Second); asked["session_id"] != off || asked["on"] != true {
		t.Errorf("the agent was asked: %v", asked)
	}
	if _, _, page := b.get("/portal/sessions"); !strings.Contains(page, "Turning ringback on…") {
		t.Error("the row doesn't say it's turning on")
	}
	if status, _, page := b.post("/portal/ringback", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"eeee5555"}, "ringback": {"off"}}); status != http.StatusNotFound || !strings.Contains(page, "isn&#39;t running") {
		t.Errorf("a session the Mac doesn't list: %d", status)
	}
	agent.mu.Lock()
	agent.replies["ringback"] = map[string]any{"ok": false, "status": 409, "error": "that session can't be switched from the phone until it reloads ringback"}
	agent.mu.Unlock()
	if status, _, page := b.post("/portal/ringback", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"aaaa1111"}, "ringback": {"off"}}); status != http.StatusConflict || !strings.Contains(page, "That session can&#39;t be switched") {
		t.Errorf("the Mac's refusal: %d\n%s", status, page)
	}

	// Start a Session: the projects, the running one to turn on, a new session and one to resume.
	_, _, page = b.get("/portal/start")
	for _, want := range []string{"webshop", "Running, ringback off", "New Session", "Fix checkout totals", "Resume", `value="cccc3333"`} {
		if !strings.Contains(page, want) {
			t.Errorf("Start doesn't show %q", want)
		}
	}
	status, to, _ = b.post("/portal/start", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "project": {"f0f0f0f0f0f0"}, "name": {"webshop"}, "title": {"Fix checkout totals"}, "session": {"cccc3333"}})
	if status != http.StatusSeeOther || to != "/portal/sessions" {
		t.Fatalf("Resume: %d → %q", status, to)
	}
	if asked := agent.waitFor("start", nil, time.Second); asked["session_id"] != past || asked["project_id"] != "f0f0f0f0f0f0" {
		t.Errorf("the agent was asked: %v", asked)
	}
	if _, _, page := b.get("/portal/sessions"); !strings.Contains(page, "Starting on render-mac…") || !strings.Contains(page, "Fix checkout totals") {
		t.Errorf("Sessions doesn't show it starting:\n%s", page)
	}
	b.post("/portal/start", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "project": {"f0f0f0f0f0f0"}, "name": {"webshop"}})
	if asked := agent.waitFor("start", func(m map[string]any) bool { return m["session_id"] == nil }, time.Second); asked["project_id"] != "f0f0f0f0f0f0" {
		t.Errorf("a new session asked: %v", asked)
	}
}
