package main

// Passkeys for the portal ("The hub's portal" in docs/design.md): signing in with Face ID or
// Touch ID instead of the password and a passcode, which stay. Passkeys need the hub on HTTPS
// by a name (`url` and [tls] in hub.toml), whose host is their relying party: a passkey made
// for it works nowhere else. You add one on the Setup page, signed in; the sign-in page then
// offers it. They're kept in passkeys.json with the account they belong to: a new account
// forgets them, as it ends its sessions. The checks are in webauthn.go.

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var passkeysPath = filepath.Join(stateDir, "passkeys.json")

// passkeyWithin is how long a ceremony may take, from its options to its answer.
const passkeyWithin = 5 * time.Minute

// passkeyCookie names a sign-in with a passkey, from its options to its answer.
const passkeyCookie = "ringback_passkey"

type passkeyFile struct {
	// The WebAuthn user handle for the account: random, so it says nothing of the name.
	UserID   string          `json:"user_id"`
	Account  string          `json:"account"` // the account's salt: a new account forgets them
	Passkeys []storedPasskey `json:"passkeys"`
}

type storedPasskey struct {
	ID      string `json:"id"` // base64url, as the browser names it
	Alg     int    `json:"alg"`
	Key     string `json:"key"` // base64url
	Count   uint32 `json:"count"`
	Name    string `json:"name"`
	Created string `json:"created"`
	Used    string `json:"used,omitempty"`
}

var (
	passkeysMu      sync.Mutex
	pendingPasskeys = map[string]pendingPasskey{} // sign-ins, by their cookie's hash
	// testParty stands in for the hub's https url in tests.
	testParty string
)

type pendingPasskey struct {
	challenge []byte
	until     time.Time
}

// passkeyParty is the portal's origin and relying party, from the hub's url: passkeys need
// it on https by a name, not an address, served by the hub or a reverse proxy in front of it;
// "" and why not otherwise.
func passkeyParty() (webauthnExpect, string) {
	raw := testParty
	if raw == "" {
		raw = loadConfig()["url"]
	}
	u, err := url.Parse(raw)
	switch {
	case raw == "" || err != nil || u.Scheme != "https":
		return webauthnExpect{}, "Passkeys need the hub on HTTPS by a name: url in its hub.toml, with [tls] or a reverse proxy."
	case net.ParseIP(u.Hostname()) != nil:
		return webauthnExpect{}, "Passkeys need the hub by a name, not an address: url in its hub.toml."
	}
	return webauthnExpect{origin: "https://" + u.Host, rpID: u.Hostname()}, ""
}

// loadPasskeys is the account's passkeys; the caller holds passkeysMu.
func loadPasskeys(a *portalAccount) passkeyFile {
	var f passkeyFile
	readJSON(passkeysPath, &f)
	if f.Account != a.Salt {
		f = passkeyFile{Account: a.Salt}
	}
	if f.UserID == "" {
		f.UserID = b64url(randomBytes(16))
	}
	return f
}

func (f *passkeyFile) find(id string) *storedPasskey {
	for i := range f.Passkeys {
		if f.Passkeys[i].ID == id {
			return &f.Passkeys[i]
		}
	}
	return nil
}

func jsonAnswer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	data, _ := json.Marshal(body)
	_, _ = w.Write(data)
}

func jsonRefusal(w http.ResponseWriter, status int, why string) {
	jsonAnswer(w, status, map[string]any{"ok": false, "error": why})
}

// hasPasskeys says whether the sign-in page offers a passkey.
func hasPasskeys(a *portalAccount) bool {
	if _, why := passkeyParty(); why != "" {
		return false
	}
	passkeysMu.Lock()
	defer passkeysMu.Unlock()
	return len(loadPasskeys(a).Passkeys) > 0
}

// passkeySignInOptions starts a sign-in with a passkey, from the sign-in page: the challenge,
// for any passkey of this hub's (the phone or Mac offers the ones it has).
func passkeySignInOptions(w http.ResponseWriter, r *http.Request, a *portalAccount) {
	if r.Method != http.MethodPost {
		jsonRefusal(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	party, why := passkeyParty()
	switch {
	case why != "":
		jsonRefusal(w, http.StatusNotFound, why)
		return
	case !sameToken(r, cookie(r, formCookie)):
		jsonRefusal(w, http.StatusForbidden, "The page had expired. Reload it and try again.")
		return
	case addressRefused(address(r)):
		jsonRefusal(w, http.StatusTooManyRequests, "Too many failed attempts from your address. Try again in a minute.")
		return
	}
	challenge, id := randomBytes(32), newID()
	passkeysMu.Lock()
	for key, p := range pendingPasskeys {
		if now().After(p.until) {
			delete(pendingPasskeys, key)
		}
	}
	pendingPasskeys[keyOf(id)] = pendingPasskey{challenge, now().Add(passkeyWithin)}
	passkeysMu.Unlock()
	setCookie(w, passkeyCookie, id, int(passkeyWithin.Seconds()))
	jsonAnswer(w, http.StatusOK, map[string]any{"publicKey": map[string]any{
		"challenge": b64url(challenge), "rpId": party.rpID, "timeout": passkeyWithin.Milliseconds(),
		"userVerification": "required", "allowCredentials": []any{},
	}})
}

// passkeySignIn checks the passkey's answer and signs in, as the passcode would.
func passkeySignIn(w http.ResponseWriter, r *http.Request, a *portalAccount) {
	if r.Method != http.MethodPost {
		jsonRefusal(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	addr := address(r)
	party, why := passkeyParty()
	switch {
	case why != "":
		jsonRefusal(w, http.StatusNotFound, why)
		return
	case !sameToken(r, cookie(r, formCookie)):
		jsonRefusal(w, http.StatusForbidden, "The page had expired. Reload it and try again.")
		return
	case addressRefused(addr):
		jsonRefusal(w, http.StatusTooManyRequests, "Too many failed attempts from your address. Try again in a minute.")
		return
	}
	// The challenge works once, and only within passkeyWithin.
	passkeysMu.Lock()
	pending, ok := pendingPasskeys[keyOf(cookie(r, passkeyCookie))]
	delete(pendingPasskeys, keyOf(cookie(r, passkeyCookie)))
	passkeysMu.Unlock()
	clearCookie(w, passkeyCookie)
	if !ok || now().After(pending.until) {
		jsonRefusal(w, http.StatusForbidden, "That took too long. Try again.")
		return
	}
	party.challenge = pending.challenge
	fields := map[string][]byte{}
	for _, name := range []string{"clientDataJSON", "authenticatorData", "signature"} {
		value, err := unb64url(r.PostFormValue(name))
		if err != nil || len(value) == 0 {
			jsonRefusal(w, http.StatusBadRequest, "needs "+name)
			return
		}
		fields[name] = value
	}
	id := r.PostFormValue("id")
	passkeysMu.Lock()
	f := loadPasskeys(a)
	stored := f.find(id)
	var problem string
	if stored == nil {
		problem = "a passkey the hub doesn't know"
	} else {
		keyBytes, _ := unb64url(stored.Key)
		count, err := verifyAssertion(fields["clientDataJSON"], fields["authenticatorData"], fields["signature"],
			passkeyKey{Alg: stored.Alg, Key: keyBytes, Count: stored.Count}, party)
		if err != nil {
			problem = "a passkey that didn't verify: " + err.Error()
		} else {
			stored.Count, stored.Used = count, now().UTC().Format(time.RFC3339)
			if err := writeJSON(passkeysPath, f); err != nil {
				log("portal: can't keep the passkeys: " + err.Error())
			}
		}
	}
	name := ""
	if stored != nil {
		name = stored.Name
	}
	passkeysMu.Unlock()
	if problem != "" {
		failedLogin(addr, problem)
		jsonRefusal(w, http.StatusUnauthorized, "That passkey didn't work.")
		return
	}
	signInSession(w, a)
	loggedIn(addr)
	log("portal: " + a.Name + " signed in with a passkey (" + name + "), from " + addr)
	jsonAnswer(w, http.StatusOK, map[string]any{"ok": true, "next": orDefault(portalPath(r.PostFormValue("next")), "/portal/")})
}

// signInSession signs in: a new session, its cookie, and the login's cookies gone.
func signInSession(w http.ResponseWriter, a *portalAccount) {
	id := newID()
	portalMu.Lock()
	portalSessions[keyOf(id)] = &portalSession{name: a.Name, account: a.Salt, csrf: newID(), used: now()}
	portalMu.Unlock()
	clearCookie(w, loginCookie)
	clearCookie(w, formCookie)
	setCookie(w, sessionCookie, id, 0)
}

// passkeyAddOptions starts adding a passkey, signed in: the options navigator.credentials
// .create takes, for a passkey that stays on the device and needs Face ID or Touch ID.
func passkeyAddOptions(w http.ResponseWriter, s *portalSession, a *portalAccount) {
	party, why := passkeyParty()
	if why != "" {
		jsonRefusal(w, http.StatusNotFound, why)
		return
	}
	challenge := randomBytes(32)
	portalMu.Lock()
	s.passkeyChallenge, s.passkeyUntil = challenge, now().Add(passkeyWithin)
	portalMu.Unlock()
	passkeysMu.Lock()
	f := loadPasskeys(a)
	if err := writeJSON(passkeysPath, f); err != nil { // keeps the user handle
		passkeysMu.Unlock()
		jsonRefusal(w, http.StatusInternalServerError, "can't keep the passkeys")
		return
	}
	exclude := []any{}
	for _, p := range f.Passkeys {
		exclude = append(exclude, map[string]any{"type": "public-key", "id": p.ID})
	}
	passkeysMu.Unlock()
	jsonAnswer(w, http.StatusOK, map[string]any{"publicKey": map[string]any{
		"challenge": b64url(challenge),
		"rp":        map[string]any{"id": party.rpID, "name": "ringback hub"},
		"user":      map[string]any{"id": f.UserID, "name": a.Name, "displayName": a.Name},
		"pubKeyCredParams": []any{
			map[string]any{"type": "public-key", "alg": coseES256}, map[string]any{"type": "public-key", "alg": coseEdDSA},
		},
		"timeout": passkeyWithin.Milliseconds(), "attestation": "none", "excludeCredentials": exclude,
		"authenticatorSelection": map[string]any{"residentKey": "required", "requireResidentKey": true, "userVerification": "required"},
	}})
}

// passkeyAdd checks a new passkey's answer and keeps it.
func passkeyAdd(w http.ResponseWriter, r *http.Request, s *portalSession, a *portalAccount) {
	party, why := passkeyParty()
	if why != "" {
		jsonRefusal(w, http.StatusNotFound, why)
		return
	}
	portalMu.Lock()
	party.challenge, s.passkeyChallenge = s.passkeyChallenge, nil
	late := now().After(s.passkeyUntil)
	portalMu.Unlock()
	if party.challenge == nil || late {
		jsonRefusal(w, http.StatusForbidden, "That took too long. Try again.")
		return
	}
	id := r.PostFormValue("id")
	rawID, err1 := unb64url(id)
	clientData, err2 := unb64url(r.PostFormValue("clientDataJSON"))
	object, err3 := unb64url(r.PostFormValue("attestationObject"))
	if err1 != nil || err2 != nil || err3 != nil || len(rawID) == 0 {
		jsonRefusal(w, http.StatusBadRequest, "needs id, clientDataJSON and attestationObject")
		return
	}
	key, err := verifyRegistration(clientData, object, rawID, party)
	if err != nil {
		log("portal: a passkey refused: " + err.Error())
		jsonRefusal(w, http.StatusBadRequest, "That passkey couldn't be added: "+err.Error()+".")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" || len([]rune(name)) > 40 {
		name = "Passkey"
	}
	passkeysMu.Lock()
	f := loadPasskeys(a)
	if f.find(id) == nil {
		f.Passkeys = append(f.Passkeys, storedPasskey{ID: id, Alg: key.Alg, Key: b64url(key.Key), Count: key.Count,
			Name: name, Created: now().UTC().Format(time.RFC3339)})
	}
	err = writeJSON(passkeysPath, f)
	passkeysMu.Unlock()
	if err != nil {
		jsonRefusal(w, http.StatusInternalServerError, "can't keep the passkeys")
		return
	}
	log("portal: " + a.Name + " added a passkey (" + name + "), from " + address(r))
	jsonAnswer(w, http.StatusOK, map[string]any{"ok": true})
}

// passkeyRemove forgets a passkey; it can't sign in again (the phone keeps it till you delete
// it there too).
func passkeyRemove(w http.ResponseWriter, r *http.Request, a *portalAccount) {
	id := r.PostFormValue("id")
	passkeysMu.Lock()
	f := loadPasskeys(a)
	kept := f.Passkeys[:0]
	removed := ""
	for _, p := range f.Passkeys {
		if p.ID == id {
			removed = p.Name
			continue
		}
		kept = append(kept, p)
	}
	f.Passkeys = kept
	err := writeJSON(passkeysPath, f)
	passkeysMu.Unlock()
	if err != nil {
		http.Error(w, "can't keep the passkeys", http.StatusInternalServerError)
		return
	}
	if removed != "" {
		log("portal: " + a.Name + " removed a passkey (" + removed + "), from " + address(r))
	}
	http.Redirect(w, r, "/portal/setup#passkeys", http.StatusSeeOther)
}

type passkeyView struct{ ID, Name, Created, Used string }

// passkeysData is the Setup page's list, or why there can be none.
func passkeysData(a *portalAccount) ([]passkeyView, string) {
	if _, why := passkeyParty(); why != "" {
		return nil, why
	}
	passkeysMu.Lock()
	defer passkeysMu.Unlock()
	var views []passkeyView
	for _, p := range loadPasskeys(a).Passkeys {
		v := passkeyView{ID: p.ID, Name: p.Name}
		if t, ok := parseISO8601(p.Created); ok {
			v.Created = dayAndTime(t)
		}
		if t, ok := parseISO8601(p.Used); ok {
			v.Used = dayAndTime(t)
		}
		views = append(views, v)
	}
	return views, ""
}

// passkeyHelpPage is where the sign-in page's passkey button goes while there's no passkey to
// sign in with: how to add one, or why this hub can't use them. Signed in, it's Setup's
// Passkeys; with a passkey, the sign-in page, whose button then signs in.
func passkeyHelpPage(w http.ResponseWriter, r *http.Request, a *portalAccount) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	next := portalPath(r.URL.Query().Get("next"))
	switch {
	case signedIn(r, a) != nil:
		http.Redirect(w, r, "/portal/setup#passkeys", http.StatusSeeOther)
	case hasPasskeys(a):
		login := "/portal/login"
		if next != "" {
			login += "?next=" + url.QueryEscape(next)
		}
		http.Redirect(w, r, login, http.StatusSeeOther)
	default:
		_, why := passkeyParty()
		render(w, http.StatusOK, "passkey", page{Title: "Passkeys", Next: next, Data: why})
	}
}
