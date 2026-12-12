package main

import "runtime/debug"

// version is the release the speech node was built as, such as v0.2.0, which a release's build sets
// (-ldflags "-X main.version=v0.2.0"); empty in a build from a copy of the repository.
var version string

// release is what the speech node was built as, for its hello and `version`: the release, or else
// the commit Go recorded when it was built in a copy of the repository ("+changes" when that
// had changes not committed), or "" when it knows neither.
func release() string {
	if version != "" {
		return version
	}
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
