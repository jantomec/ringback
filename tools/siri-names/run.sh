#!/bin/sh
# Tries how the app matches a name said to Siri to a session. See README.md.
set -eu
cd "$(dirname "$0")"
out=$(mktemp -d)
swiftc -O ../../app/Intents/SpokenName.swift main.swift -o "$out/siri-names"
"$out/siri-names"
