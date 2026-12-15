# Portal switch check

Does the portal's Turn On or Turn Off button show its own progress, and stay where it is? This
presses it in WebKit, which is what Safari on the iPhone runs, at 390 and 1100 px, light and
dark, with the hub as built and a stand-in computer whose sessions it switches.

It measures rather than looks: in every frame from the press to the new state, that it's the
same button, at the same place and width, with one ring that turns without starting over; that
the row keeps its place and height, and the button the focus, through the page's refreshes. Then
what can go wrong: a computer that's slow, refuses or never confirms, a hub that's gone, a page
that comes late, reduced motion, and the form without JavaScript.

    (cd hub && go build -o build/ringback-hub .)
    python tools/portal-switch/portal_switch.py OUT

It needs playwright with its WebKit, and what `tools/portal-screens` needs. It takes about a
minute and a half, and its screenshots are in OUT.

On 2026-12-15: all 171 checks passed. Not checked: an iPhone, VoiceOver, or a flaky connection.
