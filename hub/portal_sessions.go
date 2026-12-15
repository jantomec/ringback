package main

// The portal's Sessions page ("The hub's portal" and "Starting a session from the phone" in
// docs/design.md): what the app's Sessions tab has, but calling. Every Claude Code session
// running on a linked Mac, ringback on or off, with Turn Off and Turn On; and a page that
// starts one, new or resumed, in a project where sessions have run, in a Ghostty window on
// its Mac. The pages name a session by the start of its ID, as they do a call, and the hub
// finds the whole one in what the Mac last said.

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// Turning ringback on or off takes up to about 5 s, as the session checks in. Its row shows
	// it as pending meanwhile; after switchSlow, that it still waits for the computer; and after
	// onPatience or offPatience, that the computer didn't confirm. Off gets longer: an agent
	// from before 2026-12-15 lists a session as on for 30 s after it's off.
	switchSlow  = 10 * time.Second
	onPatience  = 15 * time.Second
	offPatience = 40 * time.Second
	// switchTold is how long the row says a switch failed, unless it's tried again or happens
	// after all.
	switchTold = 10 * time.Minute
	// startPatience is how long a started session shows as starting before the page says it
	// may be waiting at the Mac (StartingSession.patience in the app).
	startPatience = 30 * time.Second
	// startingFor is how long it shows at all.
	startingFor = 10 * time.Minute
)

type sessionsPage struct {
	Macs     []macSessions
	Starting []startingRow
	Any      bool
	Pending  bool // a session is being switched
}

type macSessions struct {
	Name, ID string // ID is the name as its section's id, which can't have a space
	Rows     []sessionRow
}

type sessionRow struct {
	Short, Project, Subject string
	On                      bool
	// State is the line that says whether ringback is on, or how switching it goes: Pending, or
	// Failed and why. Say is what a screen reader hears of it once it's settled.
	State, Say      string
	Pending, Failed bool
	// A call of its waits, and whether it asks something: turning ringback off drops it.
	Waiting, Question bool
}

type startingRow struct {
	Project, Title, Mac string
	Late                bool
}

// What the portal has asked the Macs, until the sessions' state shows it.
var (
	sessionsMu      sync.Mutex
	portalSwitching = map[string]portalSwitch{} // session ID → switched
	portalStarting  = map[string]portalStart{}  // session ID → started
	// What each running session's row last said it was about while ringback was on: its row
	// still says so once it's off, as the agent gives no subject then.
	lastAbout = map[string]string{}
	// The whole session IDs and project IDs the start page offered, by Mac and the start of
	// the session's ID, kept a while for its forms.
	startOffered   = map[string]map[string]string{}
	startOfferedAt time.Time
)

type portalSwitch struct {
	on      bool
	at      time.Time
	refused string // why its Mac didn't take it, in words for the portal
}

// show puts in the session's row how the switch goes.
func (sw portalSwitch) show(row *sessionRow, mac string) {
	waited, patience := now().Sub(sw.at), offPatience
	if sw.on {
		patience = onPatience
	}
	switch {
	case sw.refused != "":
		row.State, row.Failed = sw.refused, true
	case waited >= patience:
		row.State, row.Failed = mac+" didn't confirm. Try again, or check the session on its computer.", true
	case waited >= switchSlow:
		row.State, row.Pending = "Still waiting for "+mac+"…", true
	default:
		row.State, row.Pending = "Turning ringback "+onOff(sw.on)+"…", true
	}
	if row.Failed {
		row.Say = "Ringback is still " + onOff(row.On) + " in " + row.Project + ". " + row.State
	}
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

type portalStart struct {
	project, title, mac string
	at                  time.Time
}

// agentNamed is the linked agent of the Mac named; nil if it isn't linked.
func agentNamed(mac string) *link {
	registryMu.Lock()
	defer registryMu.Unlock()
	for a := range agents {
		if a.name == mac {
			return a
		}
	}
	return nil
}

func sessionsData() sessionsPage {
	waiting := map[string]bool{}
	questions := map[string]bool{}
	stateMu.Lock()
	for _, call := range freshWaiting() {
		if session := call["session_id"]; session != "" && call["reason"] != cancelled {
			waiting[session] = true
			if call["question"] != "" {
				questions[session] = true
			}
		}
	}
	stateMu.Unlock()

	registryMu.Lock()
	sessionsMu.Lock()
	for id, sw := range portalSwitching {
		if now().Sub(sw.at) > switchTold {
			delete(portalSwitching, id)
		}
	}
	byMac := map[string]*macSessions{}
	listening := map[string]bool{}
	running := map[string]bool{}
	add := func(m *macSessions, id string, row sessionRow) {
		running[id] = true
		row.Short, row.Say = prefix(id, 8), "Ringback is "+onOff(row.On)+" in "+row.Project+"."
		if sw, switching := portalSwitching[id]; switching && sw.on == row.On {
			delete(portalSwitching, id)
		} else if switching {
			sw.show(&row, m.Name)
		}
		m.Rows = append(m.Rows, row)
	}
	for l, sessions := range agents {
		m := &macSessions{Name: l.name, ID: url.QueryEscape(l.name)}
		byMac[l.name] = m
		for _, s := range sessions {
			id := s["session_id"]
			listening[id] = true
			lastAbout[id] = orDefault(s["subject"], "No briefing yet")
			row := sessionRow{Project: s["project"], Subject: lastAbout[id], On: true, State: "Ringback on",
				Waiting: waiting[id], Question: questions[id]}
			if since, ok := parseISO8601(s["since"]); ok {
				row.State = "Ringback on since " + clockTime(since)
			}
			add(m, id, row)
		}
		for _, s := range offSessions[l] {
			id := s["session_id"]
			add(m, id, sessionRow{Project: s["project"], Subject: lastAbout[id], State: "Ringback off"})
		}
	}
	registryMu.Unlock()

	for id := range lastAbout {
		if !running[id] {
			delete(lastAbout, id)
		}
	}
	var page sessionsPage
	for _, m := range byMac {
		// Those with ringback on first. A page that's open keeps its rows where they are when
		// they're switched (portal.js), so you see the one you pressed change.
		sort.SliceStable(m.Rows, func(i, j int) bool {
			a, b := m.Rows[i], m.Rows[j]
			if a.On != b.On {
				return a.On
			}
			return strings.ToLower(a.Project) < strings.ToLower(b.Project)
		})
		for _, row := range m.Rows {
			page.Pending = page.Pending || row.Pending
		}
		page.Macs = append(page.Macs, *m)
		page.Any = page.Any || len(m.Rows) > 0
	}
	for id, s := range portalStarting {
		if listening[id] || now().Sub(s.at) > startingFor {
			delete(portalStarting, id)
			continue
		}
		page.Starting = append(page.Starting, startingRow{s.project, s.title, s.mac, now().Sub(s.at) > startPatience})
	}
	sessionsMu.Unlock()
	sort.Slice(page.Macs, func(i, j int) bool { return page.Macs[i].Name < page.Macs[j].Name })
	sort.Slice(page.Starting, func(i, j int) bool { return page.Starting[i].Project < page.Starting[j].Project })
	return page
}

// fullSession finds a session the Mac lists, ringback on or off, by the start of its ID.
func fullSession(mac, short string) string {
	registryMu.Lock()
	defer registryMu.Unlock()
	found := ""
	for l, sessions := range agents {
		if l.name != mac {
			continue
		}
		for _, s := range append(append([]map[string]string{}, sessions...), offSessions[l]...) {
			if short != "" && prefix(s["session_id"], 8) == short {
				if found != "" && found != s["session_id"] {
					return ""
				}
				found = s["session_id"]
			}
		}
	}
	return found
}

// ringbackForm switches ringback on or off in a session the Mac lists, as the app's Turn On
// and Turn Off do; then back to Sessions, where the session's row says how it goes until the
// Mac has done it, or why it won't.
func ringbackForm(w http.ResponseWriter, r *http.Request, s *portalSession, base page) {
	mac, value := r.PostFormValue("mac"), r.PostFormValue("ringback")
	session := fullSession(mac, r.PostFormValue("session"))
	if (value != "on" && value != "off") || session == "" {
		base.Title, base.Data = "That session isn't running", "It may have ended, or its computer gone to sleep. Go back to Sessions and try again."
		render(w, http.StatusNotFound, "message", base)
		return
	}
	on := value == "on"
	// Pending from now, not once the Mac answers, for a page that's loaded meanwhile.
	sw := portalSwitch{on: on, at: now()}
	keep := func() {
		sessionsMu.Lock()
		defer sessionsMu.Unlock()
		portalSwitching[session] = sw
	}
	keep()
	where := " in session " + prefix(session, 8) + " on " + mac
	if sw.refused = askMac(mac, map[string]any{"type": "ringback", "session_id": session, "on": on}, 8*time.Second, nil); sw.refused != "" {
		keep()
		log("portal: " + s.name + " couldn't turn ringback " + value + where + ": " + sw.refused)
	} else {
		log("portal: " + s.name + " turned ringback " + value + where)
	}
	http.Redirect(w, r, "/portal/sessions", http.StatusSeeOther)
}

// askMac sends the Mac's agent a request and waits for its reply: "" once it's done, or why
// not, in words for the portal. The reply goes to answer if it's given.
func askMac(mac string, message map[string]any, within time.Duration, answer *map[string]any) string {
	agent := agentNamed(mac)
	if agent == nil {
		return mac + " isn't linked to the hub: it may be asleep or off."
	}
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	reply, err := agent.request(ctx, message)
	if err != nil {
		return mac + " didn't answer in time. It may be asleep."
	}
	if reply["ok"] != true {
		why := orDefault(str(reply, "error"), "it refused")
		return strings.ToUpper(why[:1]) + why[1:] + "."
	}
	if answer != nil {
		*answer = reply
	}
	return ""
}

type startPage struct {
	Projects []startProject
	Silent   []string
	Several  bool
	Empty    string
}

type startProject struct {
	ID, Name, Mac, LastUsed string
	Running, Resume         []startRow
}

type startRow struct {
	Short, Title, Seen string
	Ringback           bool
}

// startData asks each linked Mac what it can start (`projects`), as the app's + does.
func startData() startPage {
	registryMu.Lock()
	var linked []*link
	for a := range agents {
		linked = append(linked, a)
	}
	registryMu.Unlock()
	type answer struct {
		mac      string
		projects []any
		ok       bool
	}
	answers := make(chan answer, len(linked))
	for _, a := range linked {
		go func(a *link) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			reply, err := a.request(ctx, map[string]any{"type": "projects"})
			listed, ok := reply["projects"].([]any)
			answers <- answer{a.name, listed, err == nil && reply["ok"] == true && ok}
		}(a)
	}
	var page startPage
	type dated struct {
		project startProject
		last    time.Time
	}
	var found []dated
	ids := map[string]map[string]string{}
	for range linked {
		a := <-answers
		if !a.ok {
			page.Silent = append(page.Silent, a.mac)
			continue
		}
		ids[a.mac] = map[string]string{}
		for _, item := range a.projects {
			p, _ := item.(map[string]any)
			project := startProject{ID: str(p, "id"), Name: str(p, "project"), Mac: a.mac}
			var last time.Time
			sessions, _ := p["sessions"].([]any)
			for _, item := range sessions {
				s, _ := item.(map[string]any)
				id := str(s, "session_id")
				ids[a.mac][prefix(id, 8)] = id
				seen, _ := parseISO8601(str(s, "seen"))
				if seen.After(last) {
					last = seen
				}
				row := startRow{Short: prefix(id, 8), Title: orDefault(str(s, "title"), "Untitled session"), Seen: dayAndTime(seen)}
				if s["running"] == true {
					row.Ringback = s["ringback"] == true
					project.Running = append(project.Running, row)
				} else {
					project.Resume = append(project.Resume, row)
				}
			}
			if !last.IsZero() {
				project.LastUsed = dayAndTime(last)
			}
			found = append(found, dated{project, last})
		}
	}
	sessionsMu.Lock()
	startOffered, startOfferedAt = ids, now()
	sessionsMu.Unlock()
	sort.SliceStable(found, func(i, j int) bool { return found[i].last.After(found[j].last) })
	for _, f := range found {
		page.Projects = append(page.Projects, f.project)
	}
	page.Several = len(linked) > 1
	sort.Strings(page.Silent)
	switch {
	case len(linked) == 0:
		page.Empty = "No computer with sessions is awake and linked to the hub."
	case len(page.Projects) == 0 && len(page.Silent) == 0:
		page.Empty = "Projects show here once a Claude Code session has run in them."
	}
	return page
}

// startForm has the Mac open a Ghostty window in the project's folder with a new session, or
// the one named resumed (one that runs, with ringback off, has it switched on instead); then
// back to Sessions, where it shows as starting until it listens.
func startForm(w http.ResponseWriter, r *http.Request, s *portalSession, base page) {
	mac, project, short := r.PostFormValue("mac"), r.PostFormValue("project"), r.PostFormValue("session")
	name, title := r.PostFormValue("name"), r.PostFormValue("title")
	session := ""
	if short != "" {
		sessionsMu.Lock()
		if now().Sub(startOfferedAt) < 30*time.Minute {
			session = startOffered[mac][short]
		}
		sessionsMu.Unlock()
		if session == "" {
			base.Title, base.Data = "That session isn't offered any more", "Go back to Start a Session, which asks the computers again, and try again."
			render(w, http.StatusNotFound, "message", base)
			return
		}
	}
	if mac == "" || project == "" {
		http.Error(w, "needs mac and project", http.StatusBadRequest)
		return
	}
	message := map[string]any{"type": "start", "project_id": project}
	if session != "" {
		message["session_id"] = session
	}
	var reply map[string]any
	// Opening the window takes a second, or up to 10 while macOS asks on the Mac.
	if why := askMac(mac, message, 13*time.Second, &reply); why != "" {
		base.Title, base.Data = "Couldn't start a session in "+orDefault(name, "the project"), why
		render(w, http.StatusConflict, "message", base)
		return
	}
	started := str(reply, "session_id")
	sessionsMu.Lock()
	portalStarting[started] = portalStart{orDefault(name, "Session"), title, mac, now()}
	sessionsMu.Unlock()
	what := "a new session"
	if session != "" {
		what = "session " + prefix(session, 8)
	}
	log("portal: " + s.name + " started " + what + " in " + name + " on " + mac)
	http.Redirect(w, r, "/portal/sessions", http.StatusSeeOther)
}

// clockTime is "14:32" today, otherwise with the day.
func clockTime(t time.Time) string {
	local := t.Local()
	if y, m, d := local.Date(); y == now().Local().Year() && m == now().Local().Month() && d == now().Local().Day() {
		return local.Format("15:04")
	}
	return local.Format("Mon 15:04")
}

// dayAndTime is when a session last ran: "14:32" today, "Mon 14:32" this week, else the date.
func dayAndTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if now().Sub(t) < 6*24*time.Hour {
		return clockTime(t)
	}
	return t.Local().Format("2 Jan")
}
