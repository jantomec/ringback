package main

// The iPhone app, built on a Mac and kept on the hub, so the phone installs it and its updates
// from wherever it reaches the hub ("Updating the app from the hub" in docs/design.md).
// app/publish.sh uploads a build with its Mac's agent key (/app/build). The app hears of it with
// the waiting calls (/waiting's "app"), and its Update asks for an install link (/app/install);
// so does the portal's Setup page. iOS installs from the link's manifest (/app/manifest.plist),
// which names the build (/app/Ringback.ipa). Its installer sends no key or cookie, so both carry
// a token instead, good for 30 minutes.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// appBuild is the build the hub keeps: what the app compares with its own, and what the
// manifest names.
type appBuild struct {
	// Version is CFBundleShortVersionString, Build is CFBundleVersion: a newer build has a
	// higher one.
	Version  string `json:"version"`
	Build    int    `json:"build"`
	BundleID string `json:"bundle_id"`
	// Commit is the one it was built from; Note, what changed for the app since the build before.
	Commit string `json:"commit,omitempty"`
	Note   string `json:"note,omitempty"`
	At     string `json:"at"`
	By     string `json:"by"`
	Size   int64  `json:"size"`
}

const (
	appMax         = 512 << 20
	appNoteMax     = 2000
	installFor     = 30 * time.Minute
	appPackageName = "Ringback.ipa"
)

func appDir() string { return filepath.Join(stateDir, "app") }

// install is one link given to install the build, named by its token, and how far iOS is with
// it, which the app can't see for itself: iOS fetches the build once you tap Install, and then
// waits for the app to close (/app/progress).
type install struct {
	until time.Time
	phone string // the push token of the phone whose app asked; "" for Setup's link
	build int
	state string // asked, read (the manifest), downloading or downloaded
}

var (
	appMu    sync.Mutex
	installs = map[string]*install{}
)

// reopenAfter is how long after the app closes to install its update the phone is told it can
// be opened: on the first update from the app, iOS had installed it and it was opened again
// 18 s after the download began, with the closing by hand in between (2026-12-15).
const reopenAfter = 12 * time.Second

// latestApp is the build kept, if there is one.
func latestApp() (appBuild, bool) {
	var b appBuild
	readJSON(filepath.Join(appDir(), "build.json"), &b)
	if b.Build <= 0 || b.BundleID == "" {
		return b, false
	}
	if _, err := os.Stat(filepath.Join(appDir(), appPackageName)); err != nil {
		return b, false
	}
	return b, true
}

// appForPhone is what /waiting tells the app of the build kept, so it can offer Update.
func appForPhone() map[string]any {
	b, ok := latestApp()
	if !ok {
		return nil
	}
	return map[string]any{"version": b.Version, "build": b.Build, "note": b.Note, "at": b.At}
}

// installable says why the phone can't install from this hub, or "": iOS installs only from
// HTTPS by a name its certificate is for.
func installable() string {
	u, err := url.Parse(hubURL())
	if err != nil || u.Scheme != "https" {
		return "iOS installs apps only from an HTTPS address: set url in hub.toml to the hub's https:// address"
	}
	return ""
}

// installLink is a link that has iOS install the build kept, good for installFor, with its
// token; for the phone whose app asks, or "" for Setup.
func installLink(phone string, build int) (link, t string) {
	token := make([]byte, 32)
	_, _ = rand.Read(token)
	t = hex.EncodeToString(token)
	appMu.Lock()
	for k, i := range installs {
		if now().After(i.until) {
			delete(installs, k)
		}
	}
	installs[t] = &install{until: now().Add(installFor), phone: phone, build: build, state: "asked"}
	appMu.Unlock()
	manifest := hubURL() + "/app/manifest.plist?t=" + t
	return "itms-services://?action=download-manifest&url=" + url.QueryEscape(manifest), t
}

func installTokenValid(t string) bool {
	appMu.Lock()
	defer appMu.Unlock()
	i, ok := installs[t]
	return ok && now().Before(i.until)
}

// installReached notes how far iOS is with an install; it never goes back, as iOS can fetch
// the build twice.
func installReached(t, state string) {
	order := []string{"asked", "read", "downloading", "downloaded"}
	appMu.Lock()
	defer appMu.Unlock()
	if i, ok := installs[t]; ok && slices.Index(order, state) > slices.Index(order, i.state) {
		i.state = state
	}
}

// appInstall: the app's Update. Answers {"url": "itms-services://…", "install": "…"}, the
// install's name for /app/progress, or why it can't.
func appInstall(body map[string]any) (map[string]any, error) {
	phone, _, err := pairedPhone(body)
	if err != nil {
		return nil, err
	}
	b, ok := latestApp()
	if !ok {
		return map[string]any{"ok": false, "error": "no build of the app on the hub"}, nil
	}
	if why := installable(); why != "" {
		return map[string]any{"ok": false, "error": why}, nil
	}
	link, t := installLink(phone, b.Build)
	return map[string]any{"ok": true, "url": link, "install": t}, nil
}

// appProgress tells the app how far iOS is with its update ({"state"}), so its card says so and
// it closes once the build is downloaded, which iOS waits for. With "closing", the app is
// about to: the phone gets a notification to open it again, since iOS doesn't. The caller
// holds stateMu.
func appProgress(body map[string]any) (map[string]any, error) {
	phone, _, err := pairedPhone(body)
	if err != nil {
		return nil, err
	}
	appMu.Lock()
	i, known := installs[str(body, "install")]
	var at install
	if known {
		at = *i
	}
	appMu.Unlock()
	if !known || at.phone != phone || now().After(at.until) {
		return map[string]any{"ok": false, "error": "no such install"}, nil
	}
	if closing, _ := body["closing"].(bool); closing {
		log("app build " + strconv.Itoa(at.build) + ": the app closes, for iOS to install it")
		time.AfterFunc(reopenAfter, func() { tellReopen(phone, at.build) })
	}
	return map[string]any{"ok": true, "state": at.state}, nil
}

// reopenDue is the phone to tell that its app can be opened again: not if it's open already,
// as it then said it runs the build.
func reopenDue(phone string, build int) (map[string]string, bool) {
	stateMu.Lock()
	defer stateMu.Unlock()
	device, known := pairedDevices()[phone]
	if !known || device["notification_token"] == "" {
		return nil, false
	}
	runs, _ := strconv.Atoi(device["app_build"])
	return device, runs < build
}

func tellReopen(phone string, build int) {
	device, due := reopenDue(phone, build)
	if !due {
		return
	}
	payload := map[string]any{"aps": map[string]any{
		"alert": map[string]string{"title": "Open Ringback again",
			"body": "It closed to install build " + strconv.Itoa(build) + "."},
		"interruption-level": "active",
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token := device["notification_token"]
	status, reason, err := push(ctx, loadConfig(), token, orDefault(device["environment"], "sandbox"), alert, now().Add(10*time.Minute), payload)
	recordPush(token, status, reason, err)
	log("app build " + strconv.Itoa(build) + ": to open it again → " + orDefault(device["device"], "a phone") + ": " + outcome(status, reason, err))
}

// appManifest: what iOS reads first, naming the build and where to fetch it.
func appManifest(w http.ResponseWriter, r *http.Request) {
	t := r.URL.Query().Get("t")
	b, ok := latestApp()
	if !installTokenValid(t) || !ok {
		http.Error(w, "not found", http.StatusForbidden)
		return
	}
	esc := func(s string) string {
		var out bytes.Buffer
		_ = xml.EscapeText(&out, []byte(s))
		return out.String()
	}
	pkg := hubURL() + "/app/" + appPackageName + "?t=" + t
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>items</key>
	<array>
		<dict>
			<key>assets</key>
			<array>
				<dict>
					<key>kind</key>
					<string>software-package</string>
					<key>url</key>
					<string>`+esc(pkg)+`</string>
				</dict>
			</array>
			<key>metadata</key>
			<dict>
				<key>bundle-identifier</key>
				<string>`+esc(b.BundleID)+`</string>
				<key>bundle-version</key>
				<string>`+esc(b.Version)+`</string>
				<key>kind</key>
				<string>software</string>
				<key>title</key>
				<string>Ringback</string>
			</dict>
		</dict>
	</array>
</dict>
</plist>
`)
	installReached(t, "read")
	log("app build " + strconv.Itoa(b.Build) + ": the phone reads its manifest")
}

// appPackage: the build itself, which iOS fetches after the manifest.
func appPackage(w http.ResponseWriter, r *http.Request) {
	t := r.URL.Query().Get("t")
	b, ok := latestApp()
	if !installTokenValid(t) || !ok {
		http.Error(w, "not found", http.StatusForbidden)
		return
	}
	f, err := os.Open(filepath.Join(appDir(), appPackageName))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	withDeadline(w, 10*time.Minute)
	w.Header().Set("Content-Type", "application/octet-stream")
	if r.Header.Get("Range") == "" {
		log("app build " + strconv.Itoa(b.Build) + ": the phone fetches it")
	}
	if r.Method != http.MethodGet {
		http.ServeContent(w, r, appPackageName, info.ModTime(), f)
		return
	}
	installReached(t, "downloading")
	sent := &countingWriter{ResponseWriter: w}
	http.ServeContent(sent, r, appPackageName, info.ModTime(), f)
	// All of it, or in ranges, the one with its end.
	from, to, size := int64(0), info.Size()-1, info.Size()
	if given := w.Header().Get("Content-Range"); given != "" {
		if n, err := fmt.Sscanf(given, "bytes %d-%d/%d", &from, &to, &size); n != 3 || err != nil {
			return
		}
	}
	if to == info.Size()-1 && sent.n == to-from+1 {
		installReached(t, "downloaded")
		log("app build " + strconv.Itoa(b.Build) + ": the phone has it")
	}
}

// countingWriter counts what was written of a response's body.
type countingWriter struct {
	http.ResponseWriter
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	return n, err
}

// appBuildRoute: GET is the build kept, for publish.sh to say what changed since; POST, with
// the parts "build" (JSON: version, build, bundle_id, commit, note) and "ipa", keeps a new one.
// Both with an agent's key.
func appBuildRoute(w http.ResponseWriter, r *http.Request) {
	by, _, allowed := partAllowed("agent", r)
	if !allowed {
		phoneJSON(w, http.StatusUnauthorized, map[string]any{"error": "not allowed"})
		return
	}
	if by == "" {
		by = "an agent"
	}
	switch r.Method {
	case http.MethodGet:
		b, ok := latestApp()
		if !ok {
			phoneJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		phoneJSON(w, http.StatusOK, map[string]any{"ok": true, "build": b})
	case http.MethodPost:
		withDeadline(w, 10*time.Minute)
		r.Body = http.MaxBytesReader(w, r.Body, appMax+1<<20)
		b, problem := keepAppBuild(r, by)
		if problem != "" {
			phoneJSON(w, http.StatusBadRequest, map[string]any{"error": problem})
			return
		}
		log("app build " + strconv.Itoa(b.Build) + " (" + b.Version + ", " + strconv.FormatInt(b.Size>>20, 10) + " MB) from " + by)
		phoneJSON(w, http.StatusOK, map[string]any{"ok": true, "build": b})
	default:
		phoneJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "needs GET or POST"})
	}
}

// keepAppBuild reads an upload and keeps it in place of the build before; or says what's wrong.
func keepAppBuild(r *http.Request, by string) (appBuild, string) {
	var b appBuild
	reader, err := r.MultipartReader()
	if err != nil {
		return b, "needs multipart"
	}
	if err := os.MkdirAll(appDir(), 0o700); err != nil {
		log("can't keep the app's build: " + err.Error())
		return b, "can't keep it"
	}
	upload := filepath.Join(appDir(), "upload-"+newUUID()+".ipa")
	defer os.Remove(upload)
	gotMeta, gotPackage := false, false
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return b, "the upload broke off"
		}
		switch part.FormName() {
		case "build":
			data, err := io.ReadAll(io.LimitReader(part, 16<<10))
			if err != nil || json.Unmarshal(data, &b) != nil {
				return b, "build isn't JSON"
			}
			gotMeta = true
		case "ipa":
			f, err := os.OpenFile(upload, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return b, "can't keep it"
			}
			n, err := io.Copy(f, io.LimitReader(part, appMax+1))
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				return b, "the upload broke off"
			}
			if n > appMax {
				return b, "it's over 512 MB"
			}
			b.Size, gotPackage = n, true
		}
		part.Close()
	}
	size := b.Size
	switch {
	case !gotMeta || !gotPackage:
		return b, "needs the parts build and ipa"
	case b.Build <= 0:
		return b, "build needs a build number above 0"
	case strings.TrimSpace(b.Version) == "" || strings.TrimSpace(b.BundleID) == "":
		return b, "build needs version and bundle_id"
	}
	if note := []rune(b.Note); len(note) > appNoteMax {
		b.Note = string(note[:appNoteMax])
	}
	head := make([]byte, 4)
	if f, err := os.Open(upload); err == nil {
		_, _ = io.ReadFull(f, head)
		f.Close()
	}
	if !bytes.Equal(head, []byte("PK\x03\x04")) {
		return b, "ipa isn't an .ipa (a zip)"
	}
	b.Size, b.At, b.By = size, isoNow(), by
	if err := os.Rename(upload, filepath.Join(appDir(), appPackageName)); err != nil {
		log("can't keep the app's build: " + err.Error())
		return b, "can't keep it"
	}
	if err := writeJSON(filepath.Join(appDir(), "build.json"), b); err != nil {
		log("can't keep the app's build: " + err.Error())
		return b, "can't keep it"
	}
	return b, ""
}
