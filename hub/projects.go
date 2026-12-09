package main

// Starting a session from the phone ("Starting a session from the phone" in docs/design.md):
// /projects asks each linked agent what it can start, the folders where sessions have had
// ringback on and their past sessions, and /start has one of them open a Ghostty window
// there, with a new session or one resumed. Only a paired phone may: it starts Claude Code on
// your Mac. The phone names a folder by the ID its agent made, never a path.

import (
	"context"
	"net/http"
	"sort"
	"time"
)

// projectsList: {"token", "key"} → {"macs": [{"name", "projects": [...]}]}, each linked Mac's
// projects as its agent lists them (projects.go in the agent), the most recently used first.
// A Mac that doesn't answer in time is listed with "error" and no projects; a Mac that
// isn't linked, asleep or off, isn't listed.
func projectsList(w http.ResponseWriter, r *http.Request) {
	body, valid := readBody(r)
	if !valid {
		phoneJSON(w, http.StatusBadRequest, map[string]any{"error": "needs token and key"})
		return
	}
	stateMu.Lock()
	_, _, err := pairedPhone(body)
	stateMu.Unlock()
	if err != nil {
		phoneJSON(w, http.StatusUnauthorized, map[string]any{"error": "not paired"})
		return
	}
	registryMu.Lock()
	var linked []*link
	for a := range agents {
		linked = append(linked, a)
	}
	registryMu.Unlock()
	answers := make(chan map[string]any, len(linked))
	for _, a := range linked {
		go func(a *link) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			mac := map[string]any{"name": a.name, "projects": []any{}}
			answer, err := a.request(ctx, map[string]any{"type": "projects"})
			if listed, ok := answer["projects"].([]any); err == nil && answer["ok"] == true && ok {
				mac["projects"] = listed
			} else {
				mac["error"] = "didn't answer"
			}
			answers <- mac
		}(a)
	}
	macs := []map[string]any{}
	for range linked {
		macs = append(macs, <-answers)
	}
	sort.Slice(macs, func(i, j int) bool { return str(macs[i], "name") < str(macs[j], "name") })
	phoneJSON(w, http.StatusOK, map[string]any{"macs": macs})
}

// startSession: {"token", "key", "mac", "project_id", "session_id"?} has that Mac's agent
// open a Ghostty window in the project's folder, resuming the session if one's named.
// Answers {"ok": true, "session_id"}, the session's ID, or the agent's refusal: 404 unknown
// project or session, 409 already running or Ghostty can't be opened, 410 the folder is gone.
func startSession(w http.ResponseWriter, r *http.Request) {
	body, valid := readBody(r)
	mac, project := str(body, "mac"), str(body, "project_id")
	if !valid || mac == "" || project == "" {
		phoneJSON(w, http.StatusBadRequest, map[string]any{"error": "needs mac and project_id"})
		return
	}
	stateMu.Lock()
	_, _, err := pairedPhone(body)
	stateMu.Unlock()
	if err != nil {
		phoneJSON(w, http.StatusUnauthorized, map[string]any{"error": "not paired"})
		return
	}
	registryMu.Lock()
	var agent *link
	for a := range agents {
		if a.name == mac {
			agent = a
		}
	}
	registryMu.Unlock()
	if agent == nil {
		phoneJSON(w, http.StatusNotFound, map[string]any{"error": "the Mac isn't linked"})
		return
	}
	message := map[string]any{"type": "start", "project_id": project}
	if session := str(body, "session_id"); session != "" {
		message["session_id"] = session
	}
	// Opening the window takes a second, or up to 10 while macOS asks on the Mac.
	ctx, cancel := context.WithTimeout(context.Background(), 13*time.Second)
	defer cancel()
	answer, err := agent.request(ctx, message)
	if err != nil {
		phoneJSON(w, http.StatusGatewayTimeout, map[string]any{"error": "the Mac didn't answer"})
		return
	}
	if answer["ok"] != true {
		refused(w, answer)
		return
	}
	log("started a session on " + mac + " from the phone")
	phoneJSON(w, http.StatusOK, map[string]any{"ok": true, "session_id": str(answer, "session_id")})
}
