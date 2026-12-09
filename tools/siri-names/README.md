# Siri names

Checks how the app finds the session you named to Siri ("Call webshop on Ringback"):
`SpokenName` in `app/Intents/SpokenName.swift`, which matches what Siri heard against each
session's name, "project · title" ("Calling a session by Siri" in `docs/design.md`). It tries
19 things you might say against six made-up sessions, two of them in one project, and prints
what each finds.

Needs Xcode's command-line tools. Run from anywhere (a few seconds):

    tools/siri-names/run.sh

It compiles `SpokenName.swift` with `main.swift` into a temporary folder, runs it, and exits
non-zero if anything finds other than expected.

Result on 2026-12-09, Xcode 27.2: 19 of 19 as expected. Saying the project ("webshop", "web
shop", "the webshop session") finds both of that project's sessions, for Siri to ask which;
the title ("checkout page redesign", "checkout") finds the one; "Ring back" finds "ringback";
"cafe menu" finds "Café menu"; "mom", "session" and nothing find nothing.

What it doesn't check: how Siri itself writes down a session's name, which only the phone
shows.
