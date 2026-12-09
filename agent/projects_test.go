package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	sessionA = "11111111-1111-4111-8111-111111111111"
	sessionB = "22222222-2222-4222-8222-222222222222"
	sessionC = "33333333-3333-4333-8333-333333333333"
)

// testProjects keeps its sessions in a temporary file, opens no window and runs no claude:
// launched records what would be typed where.
func testProjects(t *testing.T) (*projects, *[]string) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	p := newProjects(filepath.Join(t.TempDir(), "projects.json"), func(string) {})
	launched := &[]string{}
	p.launch = func(folder, typed string) error {
		*launched = append(*launched, filepath.Base(folder)+": "+typed)
		return nil
	}
	p.running = func() map[string]bool { return map[string]bool{} }
	return p, launched
}

func TestProjectsListsFoldersMostRecentFirst(t *testing.T) {
	p, _ := testProjects(t)
	root := t.TempDir()
	webshop, notes := filepath.Join(root, "webshop"), filepath.Join(root, "notes")
	os.Mkdir(webshop, 0o755)
	os.Mkdir(notes, 0o755)
	p.remember(sessionA, webshop, "Checkout page")
	p.remember(sessionB, notes, "")
	time.Sleep(10 * time.Millisecond)
	p.remember(sessionC, webshop, "Search results")
	p.remember("not-a-session", webshop, "ignored")

	listed := p.list(map[string]bool{sessionC: true})
	if len(listed) != 2 || listed[0]["project"] != "webshop" || listed[1]["project"] != "notes" {
		t.Fatalf("projects: %v", listed)
	}
	sessions := listed[0]["sessions"].([]map[string]any)
	if len(sessions) != 2 || sessions[0]["session_id"] != sessionC || sessions[1]["session_id"] != sessionA {
		t.Fatalf("webshop's sessions, newest first: %v", sessions)
	}
	if sessions[0]["running"] != true || sessions[1]["running"] != false || sessions[0]["title"] != "Search results" {
		t.Fatalf("running and titles: %v", sessions)
	}
	if listed[0]["id"] != folderID(webshop) || strings.Contains(listed[0]["id"].(string), "/") {
		t.Fatalf("the folder's ID: %v", listed[0]["id"])
	}

	// A folder that's gone isn't offered; what's kept survives a restart.
	os.Remove(notes)
	again := newProjects(p.path, func(string) {})
	again.running = p.running
	if listed := again.list(nil); len(listed) != 1 || listed[0]["project"] != "webshop" {
		t.Fatalf("after a restart, without the folder that's gone: %v", listed)
	}
}

func TestProjectsStart(t *testing.T) {
	p, launched := testProjects(t)
	webshop := filepath.Join(t.TempDir(), "webshop")
	os.Mkdir(webshop, 0o755)
	p.remember(sessionA, webshop, "Checkout page")
	p.remember(sessionB, webshop, "Search results")
	id := folderID(webshop)

	started, status, why := p.start(id, "", nil)
	if status != 0 || !sessionIDPattern.MatchString(started) {
		t.Fatalf("a new session: %q %d %s", started, status, why)
	}
	if resumed, status, why := p.start(id, sessionA, nil); status != 0 || resumed != sessionA {
		t.Fatalf("resuming: %q %d %s", resumed, status, why)
	}
	want := []string{`webshop: claude --session-id ` + started + ` "/ringback on"`, `webshop: claude --resume ` + sessionA + ` "/ringback on"`}
	if strings.Join(*launched, "\n") != strings.Join(want, "\n") {
		t.Fatalf("typed:\n%s\nwant:\n%s", strings.Join(*launched, "\n"), strings.Join(want, "\n"))
	}

	refusals := []struct {
		project, session string
		listening        map[string]bool
		status           int
	}{
		{"0123456789ab", "", nil, 404},                       // a project it doesn't know
		{id, sessionC, nil, 404},                             // a session it doesn't know
		{id, sessionB, map[string]bool{sessionB: true}, 409}, // listening now
		{id, `x"; rm -rf ~; echo "`, nil, 404},               // never typed
	}
	for _, r := range refusals {
		if _, status, _ := p.start(r.project, r.session, r.listening); status != r.status {
			t.Errorf("start(%q, %q): %d, want %d", r.project, r.session, status, r.status)
		}
	}
	p.running = func() map[string]bool { return map[string]bool{sessionB: true} }
	p.runningCached = time.Time{}
	if _, status, _ := p.start(id, sessionB, nil); status != 409 {
		t.Errorf("a session Claude Code runs without ringback: %d, want 409", status)
	}
	if len(*launched) != 2 {
		t.Fatalf("a refusal opened a window: %v", *launched)
	}

	os.Remove(webshop)
	if _, status, _ := p.start(id, "", nil); status != 410 {
		t.Errorf("a folder that's gone: %d, want 410", status)
	}
}

func TestProjectsStartSaysWhyGhosttyDidntOpen(t *testing.T) {
	p, _ := testProjects(t)
	webshop := filepath.Join(t.TempDir(), "webshop")
	os.Mkdir(webshop, 0o755)
	p.remember(sessionA, webshop, "")
	p.launch = func(string, string) error {
		return errors.New("execution error: Not authorized to send Apple events to Ghostty. (-1743) (exit status 1)")
	}
	_, status, why := p.start(folderID(webshop), "", nil)
	if status != 409 || !strings.Contains(why, "Automation") {
		t.Fatalf("not allowed to control Ghostty: %d %s", status, why)
	}
}

// The first time, the agent takes the sessions the mod remembers having had ringback on,
// each with the folder its transcript names.
func TestProjectsStartFromWhatTheModRemembers(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	folder := filepath.Join(t.TempDir(), "webshop")
	os.Mkdir(folder, 0o755)
	os.MkdirAll(filepath.Join(config, "plugins", "store"), 0o755)
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	store := `{"on:` + sessionA + `": ` + itoa(at.UnixMilli()) + `, "on:` + sessionB + `": 1, "other": 2}`
	os.WriteFile(filepath.Join(config, "plugins", "store", "ringback_inline-abc.json"), []byte(store), 0o600)
	kept := filepath.Join(config, "projects", "-somewhere-webshop")
	os.MkdirAll(kept, 0o755)
	transcript := `{"type":"permission-mode"}` + "\n" + `{"type":"user","cwd":"` + folder + `","sessionId":"` + sessionA + `"}` + "\n"
	os.WriteFile(filepath.Join(kept, sessionA+".jsonl"), []byte(transcript), 0o600)

	p := newProjects(filepath.Join(t.TempDir(), "projects.json"), func(string) {})
	p.running = func() map[string]bool { return nil }
	listed := p.list(nil)
	if len(listed) != 1 || listed[0]["project"] != "webshop" {
		t.Fatalf("from the mod's store (session B has no transcript): %v", listed)
	}
	sessions := listed[0]["sessions"].([]map[string]any)
	if len(sessions) != 1 || sessions[0]["session_id"] != sessionA || sessions[0]["seen"] != at.Format(time.RFC3339) {
		t.Fatalf("its session: %v", sessions)
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
