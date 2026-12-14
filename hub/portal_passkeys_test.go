package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// A passkey added on the Setup page, signed in, then signing in with it instead of the password
// and a passcode; and what's refused: a replayed answer, another origin, a passkey the hub
// doesn't know.
func TestPortalPasskeys(t *testing.T) {
	const origin, rpID = "https://ringback.example.dev:8787", "ringback.example.dev"
	testParty = origin
	defer func() { testParty = "" }()
	os.Remove(passkeysPath)
	defer os.Remove(passkeysPath)
	makeAccount(t)
	advance(5 * time.Minute)
	server := httptest.NewServer(http.HandlerFunc(portal))
	defer server.Close()
	b := newBrowser(t, server)

	_, _, page := b.get("/portal/login")
	if strings.Contains(page, "data-passkey-signin") || !strings.Contains(page, `href="/portal/passkey/help"`) {
		t.Fatalf("before there's a passkey, the sign-in page's passkey button should say how to add one:\n%s", page)
	}
	csrf := b.signIn()
	if _, _, page := b.get("/portal/setup"); !strings.Contains(page, "Add a passkey") || !strings.Contains(page, "data-passkey-add") {
		t.Fatalf("Setup doesn't offer to add a passkey:\n%s", page)
	}
	options := func(path, csrf string) map[string]any {
		t.Helper()
		status, _, body := b.post(path, url.Values{"csrf": {csrf}})
		var answer struct{ PublicKey map[string]any }
		if status != http.StatusOK || json.Unmarshal([]byte(body), &answer) != nil {
			t.Fatalf("%s: %d %s", path, status, body)
		}
		return answer.PublicKey
	}
	challengeOf := func(o map[string]any) []byte {
		c, err := unb64url(o["challenge"].(string))
		if err != nil || len(c) != 32 {
			t.Fatalf("a challenge: %v", o["challenge"])
		}
		return c
	}

	// Adding one.
	created := options("/portal/passkeys/options", csrf)
	if rp := created["rp"].(map[string]any); rp["id"] != rpID {
		t.Fatalf("its relying party: %v", rp)
	}
	selection := created["authenticatorSelection"].(map[string]any)
	if selection["userVerification"] != "required" || selection["residentKey"] != "required" {
		t.Errorf("what it asks of the passkey: %v", selection)
	}
	phone := newTestAuthenticator(t, coseES256)
	client, object := phone.create(challengeOf(created), origin, rpID)
	add := url.Values{"csrf": {csrf}, "id": {b64url(phone.id)}, "name": {"iPhone"},
		"clientDataJSON": {b64url(client)}, "attestationObject": {b64url(object)}}
	if status, _, body := b.post("/portal/passkeys/add", add); status != http.StatusOK {
		t.Fatalf("adding it: %d %s", status, body)
	}
	if status, _, _ := b.post("/portal/passkeys/add", add); status != http.StatusForbidden {
		t.Errorf("the same answer twice: %d, want 403 (its challenge is spent)", status)
	}
	if _, _, page := b.get("/portal/setup"); !strings.Contains(page, ">iPhone<") || !strings.Contains(page, "not used yet") {
		t.Errorf("Setup doesn't list it")
	}

	// Signing in with it.
	b.post("/portal/logout", url.Values{"csrf": {csrf}})
	_, _, page = b.get("/portal/login?next=/portal/sessions")
	if !strings.Contains(page, "data-passkey-signin") || strings.Contains(page, "/portal/passkey/help") {
		t.Fatal("the sign-in page doesn't offer the passkey")
	}
	if status, to, _ := b.get("/portal/passkey/help?next=/portal/sessions"); status != http.StatusSeeOther || to != "/portal/login?next=%2Fportal%2Fsessions" {
		t.Errorf("with a passkey, how to add one: %d → %q, want the sign-in page", status, to)
	}
	form := csrfOf(t, page)
	signIn := func(phone *testAuthenticator, origin string) (int, string) {
		t.Helper()
		challenge := challengeOf(options("/portal/passkey/options", form))
		client, auth, signature := phone.get(challenge, origin, rpID)
		status, _, body := b.post("/portal/passkey/signin", url.Values{"csrf": {form}, "next": {"/portal/sessions"},
			"id": {b64url(phone.id)}, "clientDataJSON": {b64url(client)}, "authenticatorData": {b64url(auth)}, "signature": {b64url(signature)}})
		return status, body
	}
	if status, body := signIn(newTestAuthenticator(t, coseES256), origin); status != http.StatusUnauthorized {
		t.Errorf("a passkey the hub doesn't know: %d %s", status, body)
	}
	if status, body := signIn(phone, "https://evil.example.dev:8787"); status != http.StatusUnauthorized {
		t.Errorf("another origin: %d %s", status, body)
	}
	status, body := signIn(phone, origin)
	if status != http.StatusOK || !strings.Contains(body, `"next":"/portal/sessions"`) {
		t.Fatalf("signing in with the passkey: %d %s", status, body)
	}
	if status, _, _ := b.get("/portal/"); status != http.StatusOK {
		t.Fatalf("signed in, the status page: %d", status)
	}
	if _, _, page := b.get("/portal/setup"); !strings.Contains(page, "last used") {
		t.Error("Setup doesn't say it was used")
	}

	// Signed out, a passkey can't be added.
	other := newBrowser(t, server)
	if status, to, _ := other.post("/portal/passkeys/options", url.Values{"csrf": {"x"}}); status != http.StatusSeeOther || !strings.HasPrefix(to, "/portal/login") {
		t.Errorf("adding one signed out: %d → %q", status, to)
	}
}

// The sign-in page's passkey button before there's a passkey: on a hub that can't use them, a
// page that says why; on one that can, how to add one, whose button signs in and lands on
// Setup's Passkeys.
func TestPasskeyHelp(t *testing.T) {
	os.Remove(passkeysPath)
	defer os.Remove(passkeysPath)
	makeAccount(t)
	advance(5 * time.Minute)
	server := httptest.NewServer(http.HandlerFunc(portal))
	defer server.Close()
	b := newBrowser(t, server)

	_, _, page := b.get("/portal/login?next=/portal/pair")
	if !strings.Contains(page, `href="/portal/passkey/help?next=%2fportal%2fpair"`) {
		t.Fatalf("the sign-in page's passkey button, with a page to go back to:\n%s", page)
	}
	status, _, page := b.get("/portal/passkey/help?next=/portal/pair")
	if status != http.StatusOK || !strings.Contains(page, "Passkeys need the hub on HTTPS by a name") ||
		strings.Contains(page, "Sign in to add one") || !strings.Contains(page, `href="/portal/login?next=%2fportal%2fpair"`) {
		t.Fatalf("how to add one, on a hub without HTTPS by a name: %d\n%s", status, page)
	}

	testParty = "https://ringback.example.dev"
	defer func() { testParty = "" }()
	status, _, page = b.get("/portal/passkey/help")
	const button = `href="/portal/login?next=%2Fportal%2Fsetup%23passkeys"`
	if status != http.StatusOK || !strings.Contains(page, "under Passkeys, choose Add") || !strings.Contains(page, button) {
		t.Fatalf("how to add one: %d\n%s", status, page)
	}
	_, _, page = b.get("/portal/login?next=%2Fportal%2Fsetup%23passkeys")
	if !strings.Contains(page, `name="next" value="/portal/setup#passkeys"`) {
		t.Fatalf("the sign-in page drops Setup's Passkeys:\n%s", page)
	}
	status, to, _ := b.post("/portal/login", url.Values{"csrf": {csrfOf(t, page)}, "name": {"ana"}, "password": {testPassword}, "next": {"/portal/setup#passkeys"}})
	if status != http.StatusSeeOther || to != "/portal/code" {
		t.Fatalf("the password: %d → %q", status, to)
	}
	_, _, page = b.get("/portal/code")
	if status, to, _ := b.post("/portal/code", url.Values{"csrf": {csrfOf(t, page)}, "code": {codeNow(t, 0)}}); status != http.StatusSeeOther || to != "/portal/setup#passkeys" {
		t.Fatalf("after the passcode: %d → %q, want Setup's Passkeys", status, to)
	}
	if status, to, _ := b.get("/portal/passkey/help"); status != http.StatusSeeOther || to != "/portal/setup#passkeys" {
		t.Errorf("signed in, how to add one: %d → %q, want Setup's Passkeys", status, to)
	}
}
