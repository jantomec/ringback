package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// What runs an older version than this hub has: each phone's build of the app, which it says
// when it checks in, next to the build the hub keeps (appbuild.go); and each linked speech
// node's and agent's release, from its hello, next to the hub's own. The portal's Setup marks
// those parts, and its tab has a badge for them ("What needs you, on Setup" in docs/design.md).

// keepAppRuns notes the build of the app a phone says it runs (app_build, app_version), when
// that changed. An app from before it said so leaves none. The caller holds stateMu.
func keepAppRuns(token string, body map[string]any) error {
	build, version := int(number(body["app_build"])), strings.TrimSpace(str(body, "app_version"))
	if build <= 0 || len(version) > 32 {
		return nil
	}
	devices := loadDevices()
	entry, known := devices[token]
	runs := strconv.Itoa(build)
	if !known || (entry["app_build"] == runs && entry["app_version"] == version) {
		return nil
	}
	was := ""
	if entry["app_build"] != "" {
		was = ", was build " + entry["app_build"]
	}
	entry["app_build"], entry["app_version"] = runs, version
	log(fmt.Sprintf("%s runs build %d of the app (%s)%s", orDefault(entry["device"], "a phone"), build, version, was))
	return saveDevices(devices)
}

// appBehind says whether a phone runs an older build than b. One that hasn't said which it
// runs isn't called older: the hub can't know.
func appBehind(device map[string]string, b appBuild) bool {
	build, err := strconv.Atoi(device["app_build"])
	return err == nil && build > 0 && build < b.Build
}

// olderRelease says whether a part's release is older than the hub's. Only releases compare
// (v0.4.0): a part or a hub built from a commit can't be told older or newer.
func olderRelease(part, hub string) bool {
	p, ok := releaseNumbers(part)
	h, okHub := releaseNumbers(hub)
	if !ok || !okHub {
		return false
	}
	for i := range p {
		if p[i] != h[i] {
			return p[i] < h[i]
		}
	}
	return false
}

func releaseNumbers(r string) (n [3]int, ok bool) {
	rest, isRelease := strings.CutPrefix(r, "v")
	parts := strings.Split(rest, ".")
	if !isRelease || len(parts) != 3 {
		return n, false
	}
	for i, part := range parts {
		v, err := strconv.Atoi(part)
		if err != nil || v < 0 {
			return n, false
		}
		n[i] = v
	}
	return n, true
}

// olderParts are the linked parts of a kind ("speech" or "agent") on an older release than the
// hub's, by name, as "gpu-box runs v0.1.0".
func olderParts(kind string) []string {
	registryMu.Lock()
	defer registryMu.Unlock()
	older := []string{}
	add := func(l *link) {
		if olderRelease(l.release, release()) {
			older = append(older, l.name+" runs "+l.release)
		}
	}
	if kind == "speech" {
		for l := range nodes {
			add(l)
		}
	} else {
		for l := range agents {
			add(l)
		}
	}
	slices.Sort(older)
	return older
}

// setupParts is how each part stands, for Setup's checklist and its tab's dot.
type setupParts struct {
	Push, Mac, Phone, Node setupPart
	PushProblem            string // what's wrong with a push key that's set up
	PhoneUnsaid            string // the phones whose app hasn't said which build it is
}

// partsSetUp looks at what's linked, paired and kept. A part that's set up and older than what
// this hub has is still Done, and Update.
func partsSetUp(config map[string]string) setupParts {
	var v setupParts
	stateMu.Lock()
	devices := loadDevices()
	stateMu.Unlock()
	seenMu.Lock()
	seen := loadSeen()
	seenMu.Unlock()
	nodeNames, macNames := linked()
	var macs []string
	for _, mac := range macNames {
		macs = append(macs, fmt.Sprint(mac["name"]))
	}
	v.Node = partSetUp(nodeNames, len(seen["speech"]), "speech node")
	v.Mac = partSetUp(macs, len(seen["agent"]), "computer")
	for kind, part := range map[string]*setupPart{"speech": &v.Node, "agent": &v.Mac} {
		if older := olderParts(kind); len(older) > 0 {
			part.Update, part.Status = true, andList(older)+". This hub runs "+release()+"."
		}
	}
	if !v.Node.Done {
		v.Node.Status = "Without one, the iPhone hears and speaks calls itself."
	}
	v.Phone, v.PhoneUnsaid = phoneSetUp(devices)
	push := checkPush(config, devices)
	switch {
	case !push.set:
		v.Push = setupPart{Status: "Not set up yet."}
	case push.problem != "":
		v.Push, v.PushProblem = setupPart{Status: "Set up, but " + push.problem + "."}, push.detail
	default:
		v.Push = setupPart{Done: true, Status: "Set up."}
	}
	return v
}

// phoneSetUp says which phones paired, and the build each runs next to the one this hub keeps.
// An older one is an update only if the phone can install from this hub. unsaid are the paired
// phones that haven't said which build they run, while the hub keeps one.
func phoneSetUp(devices map[string]map[string]string) (part setupPart, unsaid string) {
	kept, keeps := latestApp()
	var phones, unpaired, older, quiet []string
	latest := 0
	for _, d := range devicesByName(devices) {
		name := orDefault(d["device"], "A phone")
		switch {
		case d["key"] == "":
			unpaired = append(unpaired, name)
			continue
		case !keeps:
		case d["app_build"] == "":
			quiet = append(quiet, name)
		case appBehind(d, kept):
			older = append(older, name+" has build "+d["app_build"])
		default:
			latest++
		}
		phones = append(phones, name)
	}
	are := " is paired"
	if len(phones) > 1 {
		are = " are paired"
	}
	switch {
	case len(older) > 0:
		part = setupPart{Done: true, Status: andList(older) + ". This hub has build " + strconv.Itoa(kept.Build) + ".",
			Update: installable() == ""}
	case len(phones) > 0 && latest == len(phones):
		part = setupPart{Done: true, Status: andList(phones) + are + ", with the latest build."}
	case len(phones) > 0:
		part = setupPart{Done: true, Status: andList(phones) + are + "."}
	case len(unpaired) > 0:
		part = setupPart{Status: andList(unpaired) + " registered but hasn't paired yet."}
	default:
		part = setupPart{Status: "No phone is paired yet."}
	}
	return part, andList(quiet)
}

// needs is what Setup has for you, for its tab's dot, in words: parts calls need that aren't
// set up, and set-up parts with an update; "" for neither. An optional part never set up, and
// one that's only offline, aren't there.
func (v setupParts) needs() string {
	var todo, update []string
	for _, p := range []struct {
		name   string
		part   setupPart
		needed bool
	}{{"Apple push", v.Push, true}, {"Computers", v.Mac, true}, {"Phone", v.Phone, true}, {"Speech node", v.Node, false}} {
		if p.part.Update {
			update = append(update, p.name)
		} else if p.needed && !p.part.Done {
			todo = append(todo, p.name)
		}
	}
	var words []string
	if len(todo) > 0 {
		words = append(words, "to do: "+andList(todo))
	}
	if len(update) > 0 {
		words = append(words, "update for "+andList(update))
	}
	return strings.Join(words, "; ")
}
