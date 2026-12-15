package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestOlderRelease(t *testing.T) {
	for _, c := range []struct {
		part, hub string
		older     bool
	}{
		{"v0.1.0", "v0.4.0", true}, {"v0.9.0", "v0.10.0", true}, {"v0.4.0", "v0.4.0", false},
		{"v1.0.0", "v0.9.9", false}, {"v0.4.0", "v0.4.1", true},
		// A part or a hub built from a commit can't be told older or newer; nor one that didn't say.
		{"1a2b3c4", "v0.4.0", false}, {"v0.1.0", "1a2b3c4", false}, {"", "v0.4.0", false}, {"v0.4", "v0.5.0", false},
	} {
		if got := olderRelease(c.part, c.hub); got != c.older {
			t.Errorf("olderRelease(%q, %q) = %v", c.part, c.hub, got)
		}
	}
}

// The phone says its build each time it checks in; Setup then marks an older one Update, with
// its button, and every page's Setup tab has a dot, until the phone says it has the hub's.
func TestSetupSaysWhatsOutOfDate(t *testing.T) {
	makeAccount(t)
	os.Remove(devicesPath)
	os.RemoveAll(appDir())
	defer os.Remove(devicesPath)
	defer os.Remove(pairingPath)
	defer os.RemoveAll(appDir())
	old, _ := os.ReadFile(configPath)
	defer os.WriteFile(configPath, old, 0o600)
	https := strings.Replace(string(old), "listen", "url = \"https://ringback.example.dev\"\nlisten", 1)
	os.WriteFile(configPath, []byte(https), 0o600)
	defer func(v string) { version = v }(version)
	version = "v0.5.0"

	key, err := pairWith(t, makeCode(t), "build-token")
	if err != nil {
		t.Fatal(err)
	}
	checks := func(build any) {
		t.Helper()
		body := map[string]any{"token": "build-token", "key": key}
		if build != nil {
			body["app_build"], body["app_version"] = build, "0.1"
		}
		if _, err := checkIn(body); err != nil {
			t.Fatal(err)
		}
	}
	meta := map[string]any{"version": "0.1", "build": 220, "bundle_id": "com.example.ringback"}
	if status, answer := postAppBuild(t, "agent-secret-5678", meta, []byte("PK\x03\x04app")); status != http.StatusOK {
		t.Fatalf("the upload: %d %v", status, answer)
	}

	server := httptest.NewServer(http.HandlerFunc(portal))
	defer server.Close()
	b := newBrowser(t, server)
	b.signIn()
	phonePart := func() (summary, body string) {
		t.Helper()
		_, _, page := b.get("/portal/setup")
		page = page[strings.Index(page, `id="phone"`):strings.Index(page, `id="node"`)]
		summary, body, _ = strings.Cut(page, "</summary>")
		return summary, body
	}
	tab := func(path string) string {
		t.Helper()
		_, _, page := b.get(path)
		_, rest, found := strings.Cut(page, `<a id="setup-tab"`)
		if !found {
			t.Fatalf("no Setup tab on %s", path)
		}
		link, _, _ := strings.Cut(rest, "</a>")
		return link
	}

	// An app from before it said so: not called older, and the page says it hasn't said.
	checks(nil)
	summary, body := phonePart()
	if !strings.Contains(summary, ">Done</span>") || !strings.Contains(body, "said which build it has") || !strings.Contains(body, ">Install Ringback</a>") {
		t.Errorf("a phone that hasn't said its build:\n%s\n%s", summary, body)
	}

	checks(float64(216))
	summary, body = phonePart()
	if !strings.Contains(summary, " open>") || !strings.Contains(summary, ">Update</span>") || strings.Contains(summary, "b-done") ||
		!strings.Contains(summary, "has build 216. This hub has build 220.") {
		t.Errorf("an older build, the summary:\n%s", summary)
	}
	if !strings.Contains(body, ">Update Ringback</a>") || strings.Contains(body, ">Install Ringback</a>") || strings.Contains(body, "said which build") {
		t.Errorf("an older build, the steps:\n%s", body)
	}
	for _, path := range []string{"/portal/", "/portal/calls", "/portal/sessions", "/portal/log", "/portal/setup"} {
		if link := tab(path); !strings.Contains(link, `class="tab-dot" aria-hidden="true"`) || !strings.Contains(link, "update for Phone</span>") {
			t.Errorf("the Setup tab on %s:\n%s", path, link)
		}
	}

	// From an http hub iOS can't install it, so there's nothing to press and no update to nag with.
	os.WriteFile(configPath, old, 0o600)
	summary, _ = phonePart()
	if strings.Contains(summary, ">Update</span>") || !strings.Contains(summary, "This hub has build 220.") || strings.Contains(tab("/portal/"), "update for") {
		t.Errorf("an older build, on an http hub:\n%s", summary)
	}
	os.WriteFile(configPath, []byte(https), 0o600)

	// Up to date, said with the waiting calls this time.
	if _, err := waiting(map[string]any{"token": "build-token", "key": key, "app_build": float64(220), "app_version": "0.1"}); err != nil {
		t.Fatal(err)
	}
	summary, _ = phonePart()
	if strings.Contains(summary, " open>") || !strings.Contains(summary, ">Done</span>") || !strings.Contains(summary, "with the latest build.") {
		t.Errorf("the hub's build:\n%s", summary)
	}
	if strings.Contains(tab("/portal/"), "update for") {
		t.Error("the Setup tab still has an update for the phone")
	}
	// A wrong key says nothing.
	if _, err := waiting(map[string]any{"token": "build-token", "key": "wrong", "app_build": float64(3)}); err == nil || loadDevices()["build-token"]["app_build"] != "220" {
		t.Error("a build taken with a wrong key")
	}
	// Registering again keeps it, and takes a new one.
	if _, err := register(map[string]any{"token": "build-token", "key": key, "device": "iPhone", "app_build": float64(221), "app_version": "0.1"}); err != nil || loadDevices()["build-token"]["app_build"] != "221" {
		t.Errorf("registering with a build: %v, %v", err, loadDevices()["build-token"])
	}

	// A linked computer or speech node on an older release; one built from a commit isn't.
	link := func(kind, name, release string) {
		l := &link{name: name, release: release}
		registryMu.Lock()
		if kind == "speech" {
			nodes[l] = true
		} else {
			agents[l] = nil
		}
		registryMu.Unlock()
		t.Cleanup(func() {
			registryMu.Lock()
			delete(nodes, l)
			delete(agents, l)
			registryMu.Unlock()
		})
	}
	link("agent", "commit-box", "1a2b3c4")
	if parts := partsSetUp(loadConfig()); parts.Mac.Update || parts.Node.Update {
		t.Errorf("built from a commit, called older: %+v", parts)
	}
	link("agent", "build-box", "v0.4.0")
	link("speech", "gpu-box", "v0.1.0")
	parts := partsSetUp(loadConfig())
	if !parts.Mac.Update || parts.Mac.Status != "build-box runs v0.4.0. This hub runs v0.5.0." || !parts.Node.Update || !parts.Mac.Done {
		t.Errorf("older releases: %+v", parts)
	}
	if needs := parts.needs(); needs != "to do: Apple push; update for Computers and Speech node" {
		t.Errorf("needs: %q", needs)
	}
	if v := setupData(nil); v.Progress != "2 of the 3 parts calls need are set up. A speech node and passkeys are optional. 2 parts have updates." {
		t.Errorf("the progress: %q", v.Progress)
	}
}

// What needs you is a part calls need that isn't set up, or an update; not an optional part you
// never set up.
func TestSetupNeeds(t *testing.T) {
	done := setupPart{Done: true}
	for want, v := range map[string]setupParts{
		"":                                    {Push: done, Mac: done, Phone: done},
		"to do: Phone":                        {Push: done, Mac: done},
		"to do: Apple push; update for Phone": {Mac: done, Phone: setupPart{Done: true, Update: true}},
	} {
		if got := v.needs(); got != want {
			t.Errorf("needs = %q, want %q", got, want)
		}
	}
}
