package main

// Starting a session from the phone ("Starting a session from the phone" in docs/design.md).
// The agent remembers each session that has run here with the mod, ringback on or off, with
// the folder it started in. On the phone's request it opens a Ghostty window in such a folder and types Claude Code's
// command into your shell there: a new session, or one of them resumed, with ringback on. The
// phone names a folder by an ID made here and a session by its ID, never a path or a command.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// pastSession is a session that has had ringback on here.
type pastSession struct {
	Folder string    `json:"folder"`
	Title  string    `json:"title,omitempty"`
	Seen   time.Time `json:"seen"`
}

const (
	// pastPerProject is how many of a project's sessions the phone is offered to resume, the
	// most recent first.
	pastPerProject = 8
	// launchWithin is how long opening the window may take: longer while macOS asks whether
	// the agent may control Ghostty.
	launchWithin = 10 * time.Second
	// activeFor is how long what Claude Code runs (`claude agents --json`) is trusted for.
	activeFor = 10 * time.Second
)

var sessionIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type projects struct {
	mu       sync.Mutex
	path     string // projects.json beside the socket; "" keeps them in memory only
	sessions map[string]*pastSession
	saved    time.Time
	log      func(string)
	// launch opens the window: ghosttyWindow, which tests replace.
	launch func(folder, typed string) error
	// running is what Claude Code runs now, interactive or in the background, by session ID.
	running       func() map[string]bool
	runningCache  map[string]bool
	runningCached time.Time
}

func newProjects(path string, log func(string)) *projects {
	p := &projects{path: path, sessions: map[string]*pastSession{}, log: log, launch: ghosttyWindow, running: claudeSessions}
	if path == "" {
		return p
	}
	data, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(data, &p.sessions) != nil {
			p.sessions = map[string]*pastSession{}
		}
		return p
	}
	// The first time: the sessions the mod remembers having had ringback on, the last 30 days.
	p.sessions = modRemembered()
	if len(p.sessions) > 0 {
		log(fmt.Sprintf("remembered %d sessions that had ringback on, to start from the phone", len(p.sessions)))
	}
	p.save()
	return p
}

// remember notes a session that listens, as its mod collects. Cheap: it runs every second
// for each.
func (p *projects) remember(session, folder, title string) {
	if folder == "" || !sessionIDPattern.MatchString(session) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	s := p.sessions[session]
	changed := s == nil || s.Folder != folder || (title != "" && s.Title != title)
	if s == nil {
		s = &pastSession{}
		p.sessions[session] = s
	}
	s.Folder, s.Seen = folder, now
	if title != "" {
		s.Title = title
	}
	if changed || now.Sub(p.saved) > 5*time.Minute {
		p.save()
	}
}

// learn notes a session the agent knows from a call, unless it knows the session already.
func (p *projects) learn(session, folder string, at time.Time) bool {
	if folder == "" || !sessionIDPattern.MatchString(session) {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, known := p.sessions[session]; known {
		return false
	}
	title := ""
	if path := transcriptOf(session); path != "" {
		if info, err := os.Stat(path); err == nil {
			title, _ = readTitle(path, info.Size())
		}
	}
	p.sessions[session] = &pastSession{Folder: folder, Title: title, Seen: at}
	return true
}

// learnProjects adds the sessions of the calls the agent remembers, its own and those it
// keeps a day for calling back, to what the phone can start: at its start, as it restores
// them.
func (c *Calls) learnProjects() {
	c.mu.Lock()
	calls := c.calls.list()
	for _, past := range c.past.list() {
		calls = append(calls, past.call)
	}
	c.mu.Unlock()
	learned := 0
	for _, call := range calls {
		if c.projects.learn(call.Session, call.Cwd, time.Unix(int64(call.At), 0)) {
			learned++
		}
	}
	if learned > 0 {
		c.projects.mu.Lock()
		c.projects.save()
		c.projects.mu.Unlock()
		c.log(fmt.Sprintf("learned %d sessions from the calls it remembers, to start from the phone", learned))
	}
}

func (p *projects) save() {
	p.saved = time.Now()
	if p.path == "" {
		return
	}
	data, _ := json.MarshalIndent(p.sessions, "", "  ")
	// The first save, on a new Mac, comes before serve makes the state folder.
	err := os.MkdirAll(filepath.Dir(p.path), 0o755)
	if err == nil {
		err = os.WriteFile(p.path, data, 0o600)
	}
	if err != nil {
		p.log("can't keep the sessions you can start from the phone: " + err.Error())
	}
}

// folderID names a folder to the phone.
func folderID(folder string) string {
	sum := sha256.Sum256([]byte(folder))
	return hex.EncodeToString(sum[:6])
}

// list is what the phone offers: each folder that's still there, the most recently used
// first, with its sessions: those that had ringback on, and those running now (live, the
// agent's own view), each with whether it runs and whether ringback is on in it.
func (p *projects) list(live map[string]liveSession) []map[string]any {
	active := p.active()
	p.mu.Lock()
	sessions := map[string]*pastSession{}
	for id, s := range p.sessions {
		sessions[id] = s
	}
	now := time.Now()
	for id, s := range live {
		if known, ok := sessions[id]; ok {
			copied := *known
			copied.Seen = now
			if s.title != "" {
				copied.Title = s.title
			}
			sessions[id] = &copied
		} else {
			sessions[id] = &pastSession{Folder: s.folder, Title: s.title, Seen: now}
		}
	}
	byFolder := map[string][]string{}
	for id, s := range sessions {
		byFolder[s.Folder] = append(byFolder[s.Folder], id)
	}
	type project struct {
		entry map[string]any
		seen  time.Time
	}
	var found []project
	for folder, ids := range byFolder {
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			continue
		}
		// Running ones first, then the most recent.
		sort.Slice(ids, func(i, j int) bool {
			_, a := live[ids[i]]
			_, b := live[ids[j]]
			if a != b {
				return a
			}
			return sessions[ids[i]].Seen.After(sessions[ids[j]].Seen)
		})
		if len(ids) > pastPerProject {
			ids = ids[:pastPerProject]
		}
		listed := []map[string]any{}
		for _, id := range ids {
			s := sessions[id]
			running, isLive := live[id]
			listed = append(listed, map[string]any{
				"session_id": id, "title": s.Title, "seen": s.Seen.UTC().Format(time.RFC3339),
				"running": isLive || active[id], "ringback": isLive && running.ringback,
			})
		}
		found = append(found, project{map[string]any{
			"id": folderID(folder), "project": filepath.Base(folder), "sessions": listed,
		}, sessions[ids[0]].Seen})
	}
	p.mu.Unlock()
	sort.Slice(found, func(i, j int) bool { return found[i].seen.After(found[j].seen) })
	listed := []map[string]any{}
	for _, f := range found {
		listed = append(listed, f.entry)
	}
	return listed
}

// start opens a Ghostty window in the project's folder, with a new session, or resuming the
// session named. Returns the session's ID, a new one's made here so the phone knows its card
// when it comes; or the HTTP status and why for the phone. A session that runs already isn't
// started again (Calls.start switches ringback on in it instead).
func (p *projects) start(projectID, session string, live map[string]liveSession) (string, int, string) {
	p.mu.Lock()
	folder := ""
	for _, s := range p.sessions {
		if folderID(s.Folder) == projectID {
			folder = s.Folder
			break
		}
	}
	for _, s := range live {
		if folder == "" && folderID(s.folder) == projectID {
			folder = s.folder
		}
	}
	past := p.sessions[session]
	p.mu.Unlock()
	if folder == "" {
		return "", 404, "unknown project"
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return "", 410, "its folder is gone"
	}
	// `/ringback on` rather than `/ringback`, which a resumed session that had it on would
	// switch off.
	resumed := session != ""
	if !resumed {
		session = newSessionID()
	}
	typed := `claude --session-id ` + session + ` "/ringback on"`
	if resumed {
		if past == nil || past.Folder != folder || !sessionIDPattern.MatchString(session) {
			return "", 404, "unknown session"
		}
		if _, running := live[session]; running || p.active()[session] {
			return "", 409, "it's already running"
		}
		typed = `claude --resume ` + session + ` "/ringback on"`
	}
	what := "a new session"
	if resumed {
		what = "session " + prefix(session, 8)
	}
	if err := p.launch(folder, typed); err != nil {
		p.log("can't start " + what + " in " + filepath.Base(folder) + ": " + err.Error())
		status, why := launchRefusal(err)
		return "", status, why
	}
	p.log("started " + what + " in " + filepath.Base(folder) + ", in a Ghostty window, as the phone asked")
	// It runs now, as far as the next list goes, until Claude Code says otherwise.
	p.mu.Lock()
	p.runningCached = time.Time{}
	p.mu.Unlock()
	return session, 0, ""
}

// newSessionID is a random UUID, version 4, as Claude Code's `--session-id` takes.
func newSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// errStartNeedsMac: a window for a session opens only on macOS, with Ghostty, so far.
var errStartNeedsMac = errors.New("starting a session from the phone works only on a Mac so far: start it on this computer, and switch ringback on in it")

// launchRefusal says why the window didn't open, as osascript put it.
func launchRefusal(err error) (int, string) {
	why := err.Error()
	switch {
	case errors.Is(err, errStartNeedsMac):
		return 409, why
	case strings.Contains(why, "-1743") || strings.Contains(why, "Not authorized"):
		return 409, "this Mac doesn't let Ringback control Ghostty: allow it in System Settings, Privacy & Security, Automation"
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(why, "killed"):
		return 409, "Ghostty didn't open in time: macOS may be asking on the Mac whether Ringback may control Ghostty"
	case strings.Contains(why, "-1728") || strings.Contains(why, "-10814") || strings.Contains(why, "Can't get application"):
		return 409, "Ghostty isn't installed on this Mac"
	}
	return 500, "Ghostty couldn't open a window: " + why
}

// ghosttyScript opens a Ghostty window in the folder and types the command into your shell
// there, as you would, so your shell's settings apply and the shell stays when Claude Code
// exits. Ghostty 1.3 and later take AppleScript.
const ghosttyScript = `on run argv
	tell application "Ghostty"
		activate
		set cfg to new surface configuration
		set initial working directory of cfg to item 1 of argv
		set initial input of cfg to (item 2 of argv) & linefeed
		new window with configuration cfg
	end tell
end run`

func ghosttyWindow(folder, typed string) error {
	if runtime.GOOS != "darwin" {
		return errStartNeedsMac
	}
	ctx, cancel := context.WithTimeout(context.Background(), launchWithin)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", ghosttyScript, folder, typed).CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errors.New(strings.TrimSpace(string(out)) + " (" + err.Error() + ")")
	}
	return nil
}

// active is what Claude Code runs now, kept for activeFor.
func (p *projects) active() map[string]bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.runningCached) < activeFor && p.runningCache != nil {
		return p.runningCache
	}
	p.runningCache, p.runningCached = p.running(), time.Now()
	return p.runningCache
}

// claudeSessions asks Claude Code which sessions run now, interactive or in the background
// (`claude agents --json`, "the supported way to read session state from outside Claude
// Code"). Empty if it can't tell.
func claudeSessions() map[string]bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, claudeCommand, "agents", "--json").Output()
	running := map[string]bool{}
	if err != nil {
		return running
	}
	var listed []struct {
		SessionID string `json:"sessionId"`
		State     string `json:"state"`
	}
	if json.Unmarshal(out, &listed) != nil {
		return running
	}
	for _, s := range listed {
		if s.State != "stopped" && s.State != "done" && s.State != "failed" {
			running[s.SessionID] = true
		}
	}
	return running
}

// modRemembered is what the mod remembers: each session that had ringback on in the last 30
// days, under "on:<session ID>" in its store, with when (milliseconds since 1970). Each one's
// folder and title come from its transcript.
func modRemembered() map[string]*pastSession {
	found := map[string]*pastSession{}
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		config = filepath.Join(homeDir(), ".claude")
	}
	stores, _ := filepath.Glob(filepath.Join(config, "plugins", "store", "ringback*.json"))
	for _, store := range stores {
		data, err := os.ReadFile(store)
		if err != nil {
			continue
		}
		var keys map[string]any
		if json.Unmarshal(data, &keys) != nil {
			continue
		}
		for key, value := range keys {
			session, isOn := strings.CutPrefix(key, "on:")
			at, isTime := value.(float64)
			if !isOn || !isTime || !sessionIDPattern.MatchString(session) {
				continue
			}
			path := transcriptOf(session)
			folder := transcriptFolder(path)
			if folder == "" {
				continue
			}
			title := ""
			if info, err := os.Stat(path); err == nil {
				title, _ = readTitle(path, info.Size())
			}
			found[session] = &pastSession{Folder: folder, Title: title, Seen: time.UnixMilli(int64(at))}
		}
	}
	return found
}

// transcriptFolder is the folder a session ran in, from the first of its transcript's lines
// that says.
func transcriptFolder(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 16<<20)
	for lines := 0; scanner.Scan() && lines < 200; lines++ {
		var line struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(scanner.Bytes(), &line) == nil && line.Cwd != "" {
			return line.Cwd
		}
	}
	return ""
}
