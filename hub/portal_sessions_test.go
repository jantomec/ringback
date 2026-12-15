package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// sessionRowOf is the part of the Sessions page that's a session's row, by the start of its ID.
func sessionRowOf(t *testing.T, page, short string) string {
	t.Helper()
	_, row, found := strings.Cut(page, `id="s-`+short+`"`)
	if !found {
		t.Fatalf("no row for %s:\n%s", short, page)
	}
	row, _, _ = strings.Cut(row, "</form>")
	return row
}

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
	// Refused: back to Sessions, where the row says why.
	status, to, _ = b.post("/portal/ringback", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"aaaa1111"}, "ringback": {"off"}})
	if _, _, page := b.get("/portal/sessions"); status != http.StatusSeeOther || to != "/portal/sessions" || !strings.Contains(page, "That session can&#39;t be switched") {
		t.Errorf("the Mac's refusal: %d → %q\n%s", status, to, page)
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

// Switching a session from Sessions: its button stays in its row, as the progress of the switch
// while it's pending, then as the new state's; or, when the Mac refuses or doesn't confirm in
// time, as it was, with why in the row.
func TestPortalSwitching(t *testing.T) {
	makeAccount(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent" {
			acceptLink(w, r, "agent", agentOpened, fromAgent, agentFrame, agentClosed)
			return
		}
		portal(w, r)
	}))
	defer server.Close()
	const webshop, docs = "aaaa6666-1111-4111-8111-111111111111", "bbbb7777-2222-4222-8222-222222222222"
	agent := linkStandInAgent(t, server)
	answer := func(reply map[string]any) {
		agent.mu.Lock()
		defer agent.mu.Unlock()
		agent.replies = map[string]map[string]any{"ringback": reply}
	}
	answer(map[string]any{"ok": true})
	// The Mac says which have ringback on, and the hub has heard it.
	says := func(webshopOn bool) {
		t.Helper()
		on := []any{map[string]any{"session_id": docs, "project": "docs", "since": "2026-12-09T08:00:00Z"}}
		off := []any{}
		if webshopOn {
			on = append(on, map[string]any{"session_id": webshop, "project": "webshop", "subject": "Cart refactored", "since": "2026-12-09T08:00:00Z"})
		} else {
			off = append(off, map[string]any{"session_id": webshop, "project": "webshop"})
		}
		agent.write(map[string]any{"type": "sessions", "sessions": on, "off": off})
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			registryMu.Lock()
			heard := false
			for l, listed := range agents {
				heard = heard || (l.name == "render-mac" && len(listed) == len(on) && len(offSessions[l]) == len(off))
			}
			registryMu.Unlock()
			if heard {
				return
			}
		}
		t.Fatal("the hub didn't hear the sessions")
	}
	says(true)
	b := newBrowser(t, server)
	csrf := b.signIn()
	press := func(value string) {
		t.Helper()
		status, to, _ := b.post("/portal/ringback", url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"aaaa6666"}, "ringback": {value}})
		if status != http.StatusSeeOther || to != "/portal/sessions" {
			t.Fatalf("pressed %s: %d → %q", value, status, to)
		}
	}
	const reload = `<noscript><meta http-equiv="refresh" content="2"></noscript>`
	// What the row shows, and whether it's pending: then its button can't be pressed again, and
	// the page loads again by itself without the script.
	shows := func(when string, pending bool, wants ...string) {
		t.Helper()
		_, _, page := b.get("/portal/sessions")
		row := sessionRowOf(t, page, "aaaa6666")
		if pending {
			wants = append(wants, " data-pending", `<button type="button"`, `aria-disabled="true"`)
		} else {
			wants = append(wants, `<button type="submit"`)
			if strings.Contains(row, " data-pending") || strings.Contains(row, "aria-disabled") {
				t.Errorf("%s, the row is still pending:\n%s", when, row)
			}
		}
		for _, want := range append(wants, "Cart refactored") {
			if !strings.Contains(row, want) {
				t.Errorf("%s, the row doesn't have %q:\n%s", when, want, row)
			}
		}
		if strings.Contains(page, reload) != pending {
			t.Errorf("%s, loading again without the script: %v", when, !pending)
		}
		if other := sessionRowOf(t, page, "bbbb7777"); !strings.Contains(other, `<button type="submit"`) || !strings.Contains(other, "Ringback on since") {
			t.Errorf("%s, the other session's row:\n%s", when, other)
		}
	}
	shows("before", false, "Ringback on since", ">Turn Off<")
	_, _, page := b.get("/portal/sessions")
	if main, after, _ := strings.Cut(page, "</main>"); strings.Contains(main, `role="status"`) || !strings.Contains(after, `role="status"`) {
		t.Error("the page has no status for a screen reader outside what's refreshed")
	}

	// Off, pending until the Mac says so.
	press("off")
	shows("pressed", true, "Turning ringback off…", ">Turn Off<", "Turning ringback off in webshop…")
	advance(9 * time.Second)
	shows("after 9 s", true, "Turning ringback off…")
	advance(time.Second)
	shows("after 10 s", true, "Still waiting for render-mac…")
	says(false)
	shows("once it's off", false, `data-say="Ringback is off in webshop."`, ">Ringback off<", ">Turn On<")

	// On, which the Mac never confirms: after 15 s its button is back, with why.
	const gaveUp = "render-mac didn&#39;t confirm. Try again, or check the session on its computer."
	press("on")
	advance(14 * time.Second)
	shows("on, after 14 s", true, "Still waiting for render-mac…")
	advance(time.Second)
	shows("on, after 15 s", false, `class="state bad"`, gaveUp, "Ringback is still off in webshop.", ">Turn On<")
	press("on")
	shows("tried again", true, "Turning ringback on…")
	says(true)
	shows("once it's on", false, "Ringback on since", ">Turn Off<")

	// Off gets 40 s, as an older agent takes 30; and when it's late after that, the row says off.
	press("off")
	advance(39 * time.Second)
	shows("off, after 39 s", true, "Still waiting for render-mac…")
	advance(time.Second)
	shows("off, after 40 s", false, `class="state bad"`, gaveUp, "Ringback is still on in webshop.", ">Turn Off<")
	says(false)
	shows("off, late", false, `class="state"`, ">Ringback off<", ">Turn On<")

	// Refused: why is in the row, until it's tried again, or for 10 min.
	answer(map[string]any{"ok": false, "status": 409, "error": "that session can't be switched"})
	press("on")
	shows("refused", false, `class="state bad"`, "That session can&#39;t be switched.", ">Turn On<")
	advance(10*time.Minute + time.Second)
	shows("long refused", false, `class="state"`, ">Ringback off<")

	// Pending from the press, not from the Mac's answer: here it doesn't answer.
	agent.mu.Lock()
	agent.replies, agent.got = nil, nil
	agent.mu.Unlock()
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		_ = askPortal(b, url.Values{"csrf": {csrf}, "mac": {"render-mac"}, "session": {"aaaa6666"}, "ringback": {"on"}})
	}()
	agent.waitFor("ringback", nil, time.Second)
	shows("before the Mac answers", true, "Turning ringback on…")
	agent.ws.CloseNow()
	<-answered
}

// askPortal posts the ringback form outside the test's goroutine, where it can't fail the test.
func askPortal(b *browser, form url.Values) error {
	response, err := b.client.PostForm(b.base+"/portal/ringback", form)
	if err == nil {
		response.Body.Close()
	}
	return err
}
