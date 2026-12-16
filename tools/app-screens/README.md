# App screens

Screenshots the iPhone app in a simulator, with sample calls, in light and dark, to review how
it looks (`docs/design.md`, "When calls ring" and "The Sessions tab": the app as the Phone app,
with Recents, Sessions and its settings, from the gear). A simulator is fine for this:
it's SwiftUI's drawing, not ringing, push or audio.

The project is the app's own sources (`app/Ringback`, `app/Shared`), built for a
simulator without signing, and a UI test. The app shows the samples only in a debug build,
when launched with `-RingbackSeed calls`, `problem`, `paired`, `speech`, `update`,
`updating` or `setup`
(`app/Ringback/Seed.swift`); then it doesn't reach a hub and asks for no permissions. The
test saves, for each appearance:
- `recents`: waiting calls (one with a question, one without, and one you declined) under Waiting, and under
  Calls, calls answered, missed, declined, called back, called from Sessions, one that
  didn't connect, one on another call, from today, yesterday, this week and earlier; and the
  hold switch beside the tabs, on hold until tomorrow's work hours;
- `settings` and `settings-more`: the app's settings, from the gear: the hub and whether it
  answers, work hours, the model, listening, On-device Voice and the permissions;
  `model-setting`, Model for Conversation: the models, one not on a Mac, and a Mac asleep;
- `recents-swipe`: the waiting call with a question swiped open to its "Claude App" action;
- `call-details`, `call-details-outgoing`, `waiting-details`: a call's details from its ⓘ;
- `shown-all`, what sessions showed you, by day, from Recents' Shown shelf; `shown-image`,
  an image, then `shown-image-zoomed`, pinched to zoom (it checks the zoom changes, a zoomed
  image pans, and a double tap zooms it back out); `shown-pdf`; `shown-model`, a model's live
  view, which finds no computer to render it here; `shown-text`, text a session sent, with a
  list, code and a table; `shown-link`, a link alone;
- with a made-up call (`-RingbackSeed oncall`): `call`, the call screen; `call-minimised`,
  Recents with the call's pill and the call rows dimmed; `call-shown`, an image opened during
  the call, with the pill; `call-over-shown`, the pill tapped, the call screen over it; then a
  swipe down and Done, with the pill staying;
- `sessions`, cards with two sessions in one project, both kinds of waiting call, and a count
  of what each showed you that you haven't opened; `session-shown`, what a card opens: what
  its session showed; `session-menu`, a card held, and `session-details`, from its Details;
- `banner`: Recents while the hub can't be reached, with Try Again, and the hold
  switch taking calls until 19:00; `sessions-banner`, Sessions then, with the same banner;
- `speech-banner`: no speech computer linked, a call waiting for it, and the microphone off:
  the speech banner with "1 More Problem", then `speech-banner-all` with both;
- `update`: the card when the hub has a newer build of the app, and `updating`, the card while
  iOS downloads it;
- `paired`: the sheet a phone shows once it has paired from the hub's portal;
- `setup`: a phone that isn't set up, then `setup-settings`, the app's settings from the
  banner's Open Settings, and `setup-hub`, its Hub page, where you enter the address.

Needs Xcode, XcodeGen and an iOS simulator. Run from the repo root (about 3 min):

    tools/app-screens/run.sh ["iPhone 17 Pro"] [OUT_DIR]

The first argument is the simulator's name, as `xcrun simctl list devices available` lists
it. The project is generated in `OUT_DIR` (a temporary folder by default), outside the repo,
with the build, the logs and the screenshots (`light-recents.png`, `dark-recents.png`…). It
boots the simulator, sets its appearance for each run, and leaves it light. It prints one line
per screen, saying whether what the test looked for was shown. It reuses the WebRTC package
from `app/build` if the app was built there.

Result on 2026-10-30, Xcode 27.1, iPhone 17 Pro on iOS 26.5, three runs (a light and a dark
each, 2.5–3 min): every screen was shown in the last two; in the first, Ringback's page in
Settings wasn't reached (below) and the simulator's own notification covered Recents' title.
In the simulator, the banner's Open Settings opened the Settings app on its first page, not on
Ringback's, so the test goes on through Apps → Ringback; on the phone it should open
Ringback's page (not checked). A simulator that has just
booted shows a notification of its own over the top for a few seconds, so the test waits 8 s
before the first screenshot.

2026-10-31, with Recents' Waiting and Calls headers (one run, 2 min 26 s): every screen was
shown, the headers in both appearances, and the Claude App swipe under Waiting.

2026-11-02, with the hold switch (one run, 2 min 23 s): every screen was shown; the bar was on
hold in `recents` and taking calls in `banner`, in both appearances. The Control Center
control can't be shown here: it's for the phone. Then with the switch as a pill beside the
tabs, which are pills too, instead of the system tab bar (one run, 2 min 18 s): every screen
was shown, the test now finding the Sessions tab among the buttons; the pill was on hold
with its badge in `recents` and `sessions`, and taking calls in `banner`.

Result on 2026-10-30, after Contacts became Sessions, with cards: one run, 2 min 20 s, every
screen shown in light and dark, the cards, a card held with its Call and Details, and the
session's details from it included (Open Settings again opened Settings' first page).

2026-11-09, with text and a link a session sent (two runs, about 3 min each): every screen was
shown in both appearances. The first showed a link tile breaking its site's name at a hyphen
and a text tile's lines under its mark; both fixed for the second.

2026-11-09, with the app during a call (three runs, about 3 min each): every screen was shown
in both appearances once the test tapped the pill on top (the first run found two, the app's
behind the image's); the second showed the pill over the image's Share button, so it has a row
of its own since.

2026-12-09, with the settings moved from the Settings app into the app (four runs; the last,
both appearances, 5 min 24 s). Xcode 27.1's iOS 27.1 runtime runs only the iPhone Duo, whose
toolbar is a rail at the side, so the test finds a page's back button there too. Every screen
was shown in both appearances but `call-details` and `call-details-outgoing`: the test opens a
row's ⓘ by position, and the rows' order has changed since it was written, so it opened the
outgoing call where it looked for an answered one (not fixed). The first run found the app
aborting when its settings asked iOS about Siri, as a build without the Siri entitlement does:
the samples don't ask since.

2026-12-16, Xcode 27.3, iPhone 18 Pro on iOS 27.2 (two runs of both appearances, 5 min 51 s with
the build and 5 min 22 s): in the first, every screen was shown but the same two. The samples have
had a third waiting call since declined calls wait, so the test now counts three before the calls,
and in the second run every screen was shown, 70 of 70. `update` and `updating`, not seen before,
look right in light and dark.

## The breathing light

`breath_check.py` measures the hold's breathing light, after `run.sh` has installed the
screenshot build in a booted simulator: it launches the app on hold, in dark mode, records the
screen, and reads the blue channel just above the pill, mid-screen and in the far corner of
every frame. It prints each one's range and period, and how far the background lags the pill,
their correlation and its share of the pill's swing (the wash should beat with the pill, at the
same period and phase, faintly). Needs the tools' Python environment (`uv run --project tools`):

    uv run --project tools tools/app-screens/breath_check.py [SECONDS] [--keep VIDEO]

Result on 2026-11-02 (iPhone 17 Pro simulator, 12 s, 20 s in all): above the pill, blue 0–76,
period 4.47 s; mid-screen 2–31, 4.50 s, 0.00 s behind, correlation 0.99, 37% of the swing; the
far corner 13–24, 4.57 s, 0.00 s behind, correlation 0.99, 14%. The set period is 4.6 s; 12 s
holds only about 2.6 breaths.
