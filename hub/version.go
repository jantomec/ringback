package main

import (
	"runtime/debug"
	"strings"
)

// version is the release the hub was built as, such as v0.2.0, which a release's build sets
// (-ldflags "-X main.version=v0.2.0"); releaseRepo is the GitHub repository it came from, as
// owner/name, which the portal's Setup builds its install commands from. Both are empty in a
// build from a copy of the repository.
var version, releaseRepo string

// release is what the hub was built as: the release, or else the commit Go recorded when it
// was built in a copy of the repository ("+changes" when that had changes not committed), or
// "" when it knows neither.
func release() string {
	if version != "" {
		return version
	}
	return builtFrom()
}

// builtFrom is the commit Go recorded in the binary, short, or "".
func builtFrom() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	commit, changes := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.modified":
			changes = s.Value == "true"
		}
	}
	if len(commit) > 7 {
		commit = commit[:7]
	}
	if commit != "" && changes {
		commit += "+changes"
	}
	return commit
}

// releaseWords says what a part was built as, for the portal: "release v0.2.0", "built from
// 1a2b3c4", or "" when it didn't say.
func releaseWords(r string) string {
	switch {
	case r == "":
		return ""
	case strings.HasPrefix(r, "v"):
		return "release " + r
	default:
		return "built from " + r
	}
}

// installCommand is the line that installs a part from the hub's own release, so it matches
// the hub, or "" for a hub that isn't a release's.
func installCommand(part string) string {
	if releaseRepo == "" || !strings.HasPrefix(version, "v") {
		return ""
	}
	return "curl -fsSL https://github.com/" + releaseRepo + "/releases/download/" + version +
		"/install.sh | sh -s -- " + part
}
