package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// What a part was built as, in words, and the Setup page's install lines, which only a hub
// built as a release shows, from that release.
func TestReleaseWords(t *testing.T) {
	for r, want := range map[string]string{"": "", "v0.2.0": "release v0.2.0", "1a2b3c4": "built from 1a2b3c4",
		"1a2b3c4+changes": "built from 1a2b3c4+changes"} {
		if got := releaseWords(r); got != want {
			t.Errorf("releaseWords(%q) = %q, want %q", r, got, want)
		}
	}
}

func TestSetupInstallLines(t *testing.T) {
	makeAccount(t)
	server := httptest.NewServer(http.HandlerFunc(portal))
	defer server.Close()
	b := newBrowser(t, server)
	b.signIn()
	defer func(v, r string) { version, releaseRepo = v, r }(version, releaseRepo)

	version, releaseRepo = "", ""
	_, _, page := b.get("/portal/setup")
	if strings.Contains(page, "install.sh | sh -s --") || !strings.Contains(page, "speech/build.sh") ||
		!strings.Contains(page, "go build -o ~/.local/bin/ringback-agent") {
		t.Fatalf("a hub built from the repository: the build steps, no install lines\n%s", page)
	}
	version, releaseRepo = "v1.2.3", "example/ringback"
	_, _, page = b.get("/portal/setup")
	for _, part := range []string{"speech", "agent"} {
		line := "curl -fsSL https://github.com/example/ringback/releases/download/v1.2.3/install.sh | sh -s -- " + part
		if !strings.Contains(page, line) {
			t.Errorf("a release's hub: no install line for %s\n%s", part, page)
		}
	}
	if strings.Contains(page, "speech/build.sh") || strings.Contains(page, "CLAUDE_CODE_PLUGIN_DIRS") {
		t.Errorf("a release's hub still shows the build steps\n%s", page)
	}
}

// An agent's hello says what it was built as, and the Status page shows it beside the agent.
func TestStatusShowsRelease(t *testing.T) {
	makeAccount(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent" {
			acceptLink(w, r, "agent", agentOpened, fromAgent, func(*link, []byte) {}, agentClosed)
			return
		}
		portal(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/agent",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer agent-secret-5678"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	hello, _ := json.Marshal(map[string]any{"type": "hello", "version": 1, "name": "release-mac", "release": "v9.8.7"})
	if err := ws.Write(ctx, websocket.MessageText, hello); err != nil {
		t.Fatal(err)
	}
	if _, data, err := ws.Read(ctx); err != nil || !strings.Contains(string(data), "welcome") {
		t.Fatalf("the agent's welcome: %s, %v", data, err)
	}
	b := newBrowser(t, server)
	b.signIn()
	if _, _, page := b.get("/portal/"); !strings.Contains(page, "with the hub&#39;s token; release v9.8.7") {
		t.Errorf("the agent's release isn't on the Status page\n%s", page)
	}
}
