#!/bin/sh
# Builds the iPhone app and uploads it to your hub, so the phone installs it from there, from
# wherever it reaches the hub, and the app offers it with Update ("Updating the app from the
# hub" in docs/design.md). Run it on the Mac that builds the app (Xcode, Config/Local.xcconfig)
# once it's paired with the hub as a computer with sessions: it uploads with that agent's key,
# from ~/.config/ringback/agent.toml.
#
#   app/publish.sh           # build the app as committed, and upload it
#   app/publish.sh --force   # also when nothing in app/ changed since the hub's build
#
# A build is of a commit, so app/ must have no changes left to commit. Its build number counts
# the repository's commits, so each is higher than the one before. It's a development build,
# as Xcode installs: signed for the phones on your Apple developer account, with its pushes
# from Apple's sandbox. The phone gets the first install from Xcode (docs/setup.md, step 7).
set -eu
cd "$(dirname "$0")"

force=false
case "${1:-}" in
  --force) force=true ;;
  "") ;;
  *) sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac

config="${RINGBACK_AGENT_CONFIG:-$HOME/.config/ringback/agent.toml}"
value() { sed -n "s/^$1 *= *\"\(.*\)\" *$/\1/p" "$config" 2>/dev/null | head -1; }
hub=$(value hub)
key=$(value key)
if [ -z "$hub" ] || [ -z "$key" ]; then
  echo "This Mac isn't paired with your hub ($config has no hub or key): pair it first, as docs/setup.md says." >&2
  exit 1
fi
case "$hub" in
  https://*) ;;
  *) echo "Your hub is at $hub: iOS installs apps only from an https:// address (url in hub.toml)." >&2; exit 1 ;;
esac

if [ -n "$(git status --porcelain -- .)" ]; then
  echo "app/ has changes not committed: commit them first, so the build is of a commit." >&2
  git status --short -- . >&2
  exit 1
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/ringback-publish.XXXXXX")
trap 'rm -rf "$work"' EXIT
printf 'Authorization: Bearer %s\n' "$key" > "$work/auth"  # not on the command line, where ps shows it
chmod 600 "$work/auth"

# What changed in the app since the hub's build: the subjects of the commits that touched app/,
# other than this script.
kept=$(curl -fsS --max-time 20 -H "@$work/auth" "$hub/app/build") || {
  echo "Can't reach your hub at $hub, or it refused this Mac's key." >&2
  exit 1
}
previous=$(printf '%s' "$kept" | sed -n 's/.*"commit":"\([0-9a-f]*\)".*/\1/p')
if [ -n "$previous" ] && git cat-file -e "$previous^{commit}" 2>/dev/null; then
  note=$(git log --no-merges --format='%s' "$previous..HEAD" -- . ':(exclude)publish.sh' | head -8)
  if [ -z "$note" ] && [ "$force" = false ]; then
    echo "Nothing in app/ changed since the hub's build (of $previous): nothing to upload. --force uploads anyway."
    exit 0
  fi
else
  note=$(git log -1 --no-merges --format='%s' -- . ':(exclude)publish.sh')
fi

build=$(git rev-list --count HEAD)
commit=$(git rev-parse --short HEAD)
team=$(sed -n 's/^RINGBACK_TEAM_ID *= *\([A-Z0-9]*\).*/\1/p' Config/Local.xcconfig | head -1)

echo "Building build $build, of ${commit}…"
xcodegen generate --quiet
# Debug, as the checks and Xcode build it: its pushes come from Apple's sandbox, which the app
# tells the hub (Switchboard.environment), as its development signing has them.
if ! xcodebuild -project Ringback.xcodeproj -scheme Ringback -configuration Debug \
  -destination 'generic/platform=iOS' -archivePath "$work/Ringback.xcarchive" \
  -allowProvisioningUpdates CURRENT_PROJECT_VERSION="$build" archive > "$work/archive.log" 2>&1; then
  grep -E "error:|BUILD FAILED|ARCHIVE FAILED" "$work/archive.log" | head -20 >&2
  echo "The build failed." >&2
  exit 1
fi
cat > "$work/export.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>method</key>
	<string>debugging</string>
	<key>signingStyle</key>
	<string>automatic</string>
	<key>teamID</key>
	<string>$team</string>
	<key>thinning</key>
	<string>&lt;none&gt;</string>
</dict>
</plist>
EOF
if ! xcodebuild -exportArchive -archivePath "$work/Ringback.xcarchive" -exportPath "$work/export" \
  -exportOptionsPlist "$work/export.plist" -allowProvisioningUpdates > "$work/export.log" 2>&1; then
  grep -E "error:|EXPORT FAILED" "$work/export.log" | head -20 >&2
  echo "Exporting the build failed." >&2
  exit 1
fi
ipa=$(ls "$work/export/"*.ipa | head -1)
info="$work/Ringback.xcarchive/Products/Applications/Ringback.app/Info.plist"
version=$(/usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' "$info")
bundle=$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$info")
built=$(/usr/libexec/PlistBuddy -c 'Print CFBundleVersion' "$info")
if [ "$built" != "$build" ]; then
  echo "The build came out as build $built, not $build." >&2
  exit 1
fi

# What the hub keeps with it, as JSON: plutil writes the note with whatever it holds.
plutil -create xml1 "$work/build.plist"
plutil -insert version -string "$version" "$work/build.plist"
plutil -insert build -integer "$build" "$work/build.plist"
plutil -insert bundle_id -string "$bundle" "$work/build.plist"
plutil -insert commit -string "$commit" "$work/build.plist"
plutil -insert note -string "$note" "$work/build.plist"
plutil -convert json -o "$work/build.json" "$work/build.plist"

size=$(du -m "$ipa" | cut -f1)
echo "Uploading it to $hub ($size MB)…"
if ! curl -sS --fail-with-body --max-time 600 -H "@$work/auth" \
  -F "build=<$work/build.json;type=application/json" -F "ipa=@$ipa;type=application/octet-stream" \
  "$hub/app/build" > "$work/answer" 2>&1; then
  cat "$work/answer" >&2
  echo >&2
  echo "The upload failed." >&2
  exit 1
fi
echo "Build $build ($version) is on your hub. The app offers it with Update; the portal's Setup page has it too."
