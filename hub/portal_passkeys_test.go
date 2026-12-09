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
	if strings.Contains(page, "Sign in with a passkey") {
		t.Fatal("the sign-in page offers a passkey before there is one")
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
	if !strings.Contains(page, "Sign in with a passkey") {
		t.Fatal("the sign-in page doesn't offer the passkey")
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
