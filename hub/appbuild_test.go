package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func postAppBuild(t *testing.T, secret string, meta map[string]any, ipa []byte) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if meta != nil {
		data, _ := json.Marshal(meta)
		part, _ := writer.CreateFormField("build")
		part.Write(data)
	}
	if ipa != nil {
		part, _ := writer.CreateFormFile("ipa", "Ringback.ipa")
		part.Write(ipa)
	}
	writer.Close()
	r := httptest.NewRequest(http.MethodPost, "/app/build", &body)
	r.Header.Set("Content-Type", writer.FormDataContentType())
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	w := httptest.NewRecorder()
	appBuildRoute(w, r)
	var answer map[string]any
	json.Unmarshal(w.Body.Bytes(), &answer)
	return w.Code, answer
}

// A Mac uploads a build with its agent's key; the app hears of it with the waiting calls, and
// its Update gets a link whose manifest names the build and whose token fetches it, for 30
// minutes. Nothing without the agent's key, the phone's key, or the token.
func TestAppBuildAndInstall(t *testing.T) {
	os.Remove(devicesPath)
	os.RemoveAll(appDir())
	defer os.Remove(devicesPath)
	defer os.Remove(pairingPath)
	defer os.RemoveAll(appDir())
	old, _ := os.ReadFile(configPath)
	defer os.WriteFile(configPath, old, 0o600)
	key, err := pairWith(t, makeCode(t), "app-token")
	if err != nil {
		t.Fatal(err)
	}
	phone := map[string]any{"token": "app-token", "key": key}

	answer, _ := waiting(phone)
	if _, has := answer["app"]; has {
		t.Errorf("no build yet, but /waiting says %v", answer["app"])
	}

	ipa := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("app bytes "), 1000)...)
	meta := map[string]any{"version": "0.1", "build": 212, "bundle_id": "com.example.ringback", "commit": "abc1234", "note": "Turn On shows the card"}
	if status, _ := postAppBuild(t, "", meta, ipa); status != http.StatusUnauthorized {
		t.Errorf("without the agent's key: %d", status)
	}
	if status, _ := postAppBuild(t, "wrong", meta, ipa); status != http.StatusUnauthorized {
		t.Errorf("with a wrong key: %d", status)
	}
	for what, bad := range map[string]struct {
		meta map[string]any
		ipa  []byte
	}{
		"no build":           {nil, ipa},
		"no ipa":             {meta, nil},
		"build 0":            {map[string]any{"version": "0.1", "build": 0, "bundle_id": "b"}, ipa},
		"no bundle ID":       {map[string]any{"version": "0.1", "build": 3}, ipa},
		"an ipa that's text": {meta, []byte("not a zip")},
	} {
		if status, answer := postAppBuild(t, "agent-secret-5678", bad.meta, bad.ipa); status != http.StatusBadRequest {
			t.Errorf("%s: %d %v", what, status, answer)
		}
	}
	if _, ok := latestApp(); ok {
		t.Fatal("a refused upload was kept")
	}
	status, answer := postAppBuild(t, "agent-secret-5678", meta, ipa)
	if status != http.StatusOK {
		t.Fatalf("the upload: %d %v", status, answer)
	}

	answer, _ = waiting(phone)
	app, _ := answer["app"].(map[string]any)
	if app["build"] != 212 || app["version"] != "0.1" || app["note"] != "Turn On shows the card" {
		t.Errorf("/waiting's app: %v", answer["app"])
	}

	// An http hub: iOS won't install from it, and the app says why.
	install, err := appInstall(phone)
	if err != nil || install["ok"] != false || !strings.Contains(str(install, "error"), "HTTPS") {
		t.Errorf("from an http hub: %v %v", install, err)
	}
	config := strings.Replace(string(old), "listen", "url = \"https://ringback.example.dev\"\nlisten", 1)
	os.WriteFile(configPath, []byte(config), 0o600)
	if _, err := appInstall(map[string]any{"token": "app-token", "key": "wrong"}); err == nil {
		t.Error("an install link for a wrong key")
	}
	install, err = appInstall(phone)
	link := str(install, "url")
	if err != nil || !strings.HasPrefix(link, "itms-services://?action=download-manifest&url=") {
		t.Fatalf("the install link: %v %v", install, err)
	}
	manifestURL, _ := url.QueryUnescape(strings.TrimPrefix(link, "itms-services://?action=download-manifest&url="))
	if !strings.HasPrefix(manifestURL, "https://ringback.example.dev/app/manifest.plist?t=") {
		t.Fatalf("the manifest's address: %s", manifestURL)
	}
	token := strings.TrimPrefix(manifestURL, "https://ringback.example.dev/app/manifest.plist?t=")

	get := func(path string, handler http.HandlerFunc) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	for _, t2 := range []string{"", "wrong", token + "x"} {
		if w := get("/app/manifest.plist?t="+t2, appManifest); w.Code != http.StatusForbidden {
			t.Errorf("the manifest with token %q: %d", t2, w.Code)
		}
		if w := get("/app/Ringback.ipa?t="+t2, appPackage); w.Code != http.StatusForbidden {
			t.Errorf("the build with token %q: %d", t2, w.Code)
		}
	}
	w := get("/app/manifest.plist?t="+token, appManifest)
	manifest := w.Body.String()
	for _, want := range []string{
		"<string>https://ringback.example.dev/app/Ringback.ipa?t=" + token + "</string>",
		"<string>com.example.ringback</string>", "<string>software-package</string>", "<key>bundle-version</key>\n\t\t\t\t<string>0.1</string>",
	} {
		if w.Code != http.StatusOK || !strings.Contains(manifest, want) {
			t.Errorf("the manifest (%d) lacks %q:\n%s", w.Code, want, manifest)
		}
	}
	if w := get("/app/Ringback.ipa?t="+token, appPackage); w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), ipa) {
		t.Errorf("the build: %d, %d bytes of %d", w.Code, w.Body.Len(), len(ipa))
	}

	// The portal's Setup page has the same link, as a link html/template lets through.
	var setup strings.Builder
	if err := portalPages["setup"].ExecuteTemplate(&setup, "base", page{CSRF: "c", User: "ana", Data: setupData(nil)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(setup.String(), `<a class="primary" href="itms-services://?action=download-manifest&amp;url=https%3A%2F%2Fringback.example.dev%2Fapp%2Fmanifest.plist%3Ft%3D`) ||
		!strings.Contains(setup.String(), "the build on this hub, build 212 (0.1), from ") {
		start := strings.Index(setup.String(), `id="phone"`)
		t.Errorf("Setup's phone part:\n%s", setup.String()[start:start+1800])
	}

	// A newer build takes its place; the token still fetches, until its 30 minutes are up.
	meta["build"], meta["note"] = 215, "Another change"
	newer := append([]byte("PK\x03\x04"), []byte("newer")...)
	if status, answer := postAppBuild(t, "agent-secret-5678", meta, newer); status != http.StatusOK {
		t.Fatalf("a newer build: %d %v", status, answer)
	}
	if w := get("/app/Ringback.ipa?t="+token, appPackage); !bytes.Equal(w.Body.Bytes(), newer) {
		t.Errorf("the newer build: %d %q", w.Code, w.Body.String())
	}
	r := httptest.NewRequest(http.MethodGet, "/app/build", nil)
	r.Header.Set("Authorization", "Bearer agent-secret-5678")
	rec := httptest.NewRecorder()
	appBuildRoute(rec, r)
	if !strings.Contains(rec.Body.String(), `"build":215`) || !strings.Contains(rec.Body.String(), `"commit":"abc1234"`) {
		t.Errorf("GET /app/build: %s", rec.Body.String())
	}
	advance(installFor + time.Second)
	if w := get("/app/Ringback.ipa?t="+token, appPackage); w.Code != http.StatusForbidden {
		t.Errorf("after 30 minutes: %d", w.Code)
	}
}

// How far iOS is with an install, which the app closes on: the link given, the manifest read,
// the build downloading once Install is tapped, and all of it fetched. Only for the phone that
// asked.
func TestAppProgress(t *testing.T) {
	os.Remove(devicesPath)
	os.RemoveAll(appDir())
	defer os.Remove(devicesPath)
	defer os.Remove(pairingPath)
	defer os.RemoveAll(appDir())
	old, _ := os.ReadFile(configPath)
	defer os.WriteFile(configPath, old, 0o600)
	os.WriteFile(configPath, []byte(strings.Replace(string(old), "listen", "url = \"https://ringback.example.dev\"\nlisten", 1)), 0o600)
	phone := map[string]any{"token": "progress-token"}
	var err error
	if phone["key"], err = pairWith(t, makeCode(t), "progress-token"); err != nil {
		t.Fatal(err)
	}
	ipa := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("app bytes "), 1000)...)
	if status, answer := postAppBuild(t, "agent-secret-5678", map[string]any{"version": "0.1", "build": 230, "bundle_id": "b"}, ipa); status != http.StatusOK {
		t.Fatalf("the upload: %d %v", status, answer)
	}
	given, err := appInstall(phone)
	if err != nil || str(given, "install") == "" {
		t.Fatalf("the install: %v %v", given, err)
	}
	id := str(given, "install")
	state := func() string {
		t.Helper()
		answer, err := appProgress(map[string]any{"token": phone["token"], "key": phone["key"], "install": id})
		if err != nil {
			t.Fatal(err)
		}
		return str(answer, "state")
	}
	fetch := func(method, span string) int {
		r := httptest.NewRequest(method, "/app/Ringback.ipa?t="+id, nil)
		if span != "" {
			r.Header.Set("Range", span)
		}
		w := httptest.NewRecorder()
		appPackage(w, r)
		return w.Code
	}
	if s := state(); s != "asked" {
		t.Errorf("a new link: %q", s)
	}
	appManifest(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/app/manifest.plist?t="+id, nil))
	if s := state(); s != "read" {
		t.Errorf("the manifest read: %q", s)
	}
	if fetch(http.MethodHead, ""); state() != "read" {
		t.Errorf("a HEAD counted as a download: %q", state())
	}
	if code := fetch(http.MethodGet, "bytes=0-99"); code != http.StatusPartialContent || state() != "downloading" {
		t.Errorf("its start fetched: %d %q", code, state())
	}
	if code := fetch(http.MethodGet, "bytes=100-"); code != http.StatusPartialContent || state() != "downloaded" {
		t.Errorf("the rest fetched: %d %q", code, state())
	}
	appManifest(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/app/manifest.plist?t="+id, nil))
	if s := state(); s != "downloaded" {
		t.Errorf("the manifest read again: %q", s)
	}
	// In one go.
	given, _ = appInstall(phone)
	if id = str(given, "install"); fetch(http.MethodGet, "") != http.StatusOK || state() != "downloaded" {
		t.Errorf("fetched whole: %q", state())
	}

	if answer, err := appProgress(map[string]any{"token": phone["token"], "key": "wrong", "install": id}); err == nil {
		t.Errorf("with a wrong key: %v", answer)
	}
	_, setups := installLink("", 230)
	for what, other := range map[string]string{"an unknown install": "x", "Setup's link": setups} {
		if answer, err := appProgress(map[string]any{"token": phone["token"], "key": phone["key"], "install": other}); err != nil || answer["ok"] != false {
			t.Errorf("%s: %v %v", what, answer, err)
		}
	}

	// Told to open it again unless it says it runs the build by then, as it does on opening.
	devices := loadDevices()
	devices["progress-token"]["notification_token"], devices["progress-token"]["app_build"] = "n", "229"
	saveDevices(devices)
	if _, due := reopenDue("progress-token", 230); !due {
		t.Error("the app closed and not opened since: no notification due")
	}
	if err := keepAppRuns("progress-token", map[string]any{"app_build": float64(230), "app_version": "0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, due := reopenDue("progress-token", 230); due {
		t.Error("opened already, yet a notification is due")
	}
}
