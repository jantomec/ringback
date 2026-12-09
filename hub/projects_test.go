package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func postPhone(server *httptest.Server, path string, body map[string]any) (int, map[string]any) {
	data, _ := json.Marshal(body)
	response, err := http.Post(server.URL+path, "application/json", bytes.NewReader(data))
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	var answer map[string]any
	json.NewDecoder(response.Body).Decode(&answer)
	return response.StatusCode, answer
}

// The phone lists what its linked Macs can start and starts one: the hub asks that Mac's
// agent, and only for a paired phone.
func TestStartingSessions(t *testing.T) {
	os.Remove(devicesPath)
	defer os.Remove(devicesPath)
	defer os.Remove(pairingPath)
	key, err := pairWith(t, makeCode(t), "start-token")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/agent":
			acceptLink(w, r, "agent", agentOpened, fromAgent, agentFrame, agentClosed)
		default:
			phoneRoutes[r.URL.Path](w, r)
		}
	}))
	defer server.Close()
	agent := linkStandInAgent(t, server)
	project := map[string]any{"id": "a1b2c3d4e5f6", "project": "webshop", "sessions": []any{
		map[string]any{"session_id": "11111111-1111-4111-8111-111111111111", "title": "Checkout page", "seen": "2026-12-09T08:00:00Z", "running": false},
	}}
	agent.mu.Lock()
	agent.replies = map[string]map[string]any{
		"projects": {"ok": true, "projects": []any{project}},
		"start":    {"ok": true, "session_id": "22222222-2222-4222-8222-222222222222"},
	}
	agent.mu.Unlock()
	// The link is up once the hub has it registered.
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		registryMu.Lock()
		n := len(agents)
		registryMu.Unlock()
		if n > 0 {
			break
		}
	}
	paired := map[string]any{"token": "start-token", "key": key}

	if status, _ := postPhone(server, "/projects", map[string]any{"token": "start-token", "key": strings.Repeat("0", 64)}); status != 401 {
		t.Errorf("without the phone's key: %d", status)
	}
	status, answer := postPhone(server, "/projects", paired)
	macs, _ := answer["macs"].([]any)
	if status != 200 || len(macs) != 1 {
		t.Fatalf("projects: %d %v", status, answer)
	}
	mac := macs[0].(map[string]any)
	if mac["name"] != "render-mac" || !strings.Contains(jsonOf(mac["projects"]), `"Checkout page"`) {
		t.Fatalf("the Mac's projects: %v", mac)
	}

	start := map[string]any{"token": "start-token", "key": key, "mac": "render-mac", "project_id": "a1b2c3d4e5f6"}
	if status, _ := postPhone(server, "/start", map[string]any{"token": "start-token", "key": strings.Repeat("0", 64), "mac": "render-mac", "project_id": "x"}); status != 401 {
		t.Errorf("starting without the phone's key: %d", status)
	}
	if status, answer := postPhone(server, "/start", map[string]any{"token": "start-token", "key": key, "mac": "asleep", "project_id": "x"}); status != 404 {
		t.Errorf("a Mac that isn't linked: %d %v", status, answer)
	}
	status, answer = postPhone(server, "/start", start)
	if status != 200 || answer["session_id"] != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("starting: %d %v", status, answer)
	}
	asked := agent.waitFor("start", nil, time.Second)
	if asked["project_id"] != "a1b2c3d4e5f6" || asked["session_id"] != nil {
		t.Errorf("what the agent was asked: %v", asked)
	}

	// The agent's refusal reaches the phone as it gave it.
	agent.mu.Lock()
	agent.replies["start"] = map[string]any{"ok": false, "status": 409, "error": "it's already running"}
	agent.mu.Unlock()
	start["session_id"] = "11111111-1111-4111-8111-111111111111"
	status, answer = postPhone(server, "/start", start)
	if status != 409 || answer["error"] != "it's already running" {
		t.Errorf("a refusal: %d %v", status, answer)
	}
	resumed := agent.waitFor("start", func(m map[string]any) bool { return m["session_id"] != nil }, time.Second)

	// Switching ringback in a running session goes to its Mac as asked.
	agent.mu.Lock()
	agent.replies["ringback"] = map[string]any{"ok": true}
	agent.mu.Unlock()
	off := map[string]any{"token": "start-token", "key": key, "mac": "render-mac", "session_id": "11111111-1111-4111-8111-111111111111", "on": false}
	if status, answer := postPhone(server, "/ringback", off); status != 200 {
		t.Errorf("off: %d %v", status, answer)
	}
	switched := agent.waitFor("ringback", nil, time.Second)
	if switched["on"] != false || switched["session_id"] != "11111111-1111-4111-8111-111111111111" {
		t.Errorf("the agent was asked: %v", switched)
	}
	if status, _ := postPhone(server, "/ringback", map[string]any{"token": "start-token", "key": key, "mac": "render-mac", "session_id": "x"}); status != 400 {
		t.Errorf("without on: %d", status)
	}

	// The sessions running with ringback off reach the Sessions tab, each with its Mac.
	agent.write(map[string]any{"type": "sessions", "sessions": []any{}, "off": []any{
		map[string]any{"session_id": "33333333-3333-4333-8333-333333333333", "project": "blog · Fix the RSS feed"},
	}})
	var listed map[string]any
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		stateMu.Lock()
		listed, _ = contacts(paired)
		stateMu.Unlock()
		if off, _ := listed["off"].([]map[string]string); len(off) == 1 {
			break
		}
	}
	running, _ := listed["off"].([]map[string]string)
	if len(running) != 1 || running[0]["mac"] != "render-mac" || running[0]["project"] != "blog · Fix the RSS feed" {
		t.Fatalf("ringback off on the Sessions tab: %v", listed)
	}
	if resumed["session_id"] != "11111111-1111-4111-8111-111111111111" {
		t.Errorf("resuming asked: %v", resumed)
	}
}
