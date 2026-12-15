#!/usr/bin/env python3
"""Presses Turn Off and Turn On on the portal's Sessions page in WebKit, and measures it.

    python portal_switch.py OUT [PART,PART]

The README says what it checks. It takes the hub and the stand-in computer from
tools/portal-screens, and leaves its screenshots in OUT.
"""
import asyncio, json, os, sys, time, types, secrets
from datetime import timedelta
from pathlib import Path
REPO = Path(__file__).resolve().parents[2]
sys.dont_write_bytecode = True
sys.modules["stand_in_phone"] = types.ModuleType("stand_in_phone")
# The harness's hub and links, without running it: it has no main guard.
source = (REPO / "tools/portal-screens/portal_screens.py").read_text()
assert source.rstrip().endswith("asyncio.run(main())")
ps = types.ModuleType("portal_screens"); ps.__file__ = str(REPO / "tools/portal-screens/portal_screens.py")
exec(compile(source.rstrip().removesuffix("asyncio.run(main())"), ps.__file__, "exec"), ps.__dict__)
Hub, Link, iso, local_iso = ps.Hub, ps.Link, ps.iso, ps.local_iso
from playwright.async_api import async_playwright
OUT = Path(sys.argv[1]); OUT.mkdir(parents=True, exist_ok=True)
ONLY = set(sys.argv[2].split(",")) if len(sys.argv) > 2 else None
H = timedelta(hours=1)
fails = []
def check(name, ok, detail=""):
    print(f"{'ok  ' if ok else 'FAIL'} {name}{': ' + str(detail) if detail != '' else ''}", flush=True)
    if not ok: fails.append(name)

DOCS, SHOP, PARSER, NOTES = ("aaaa0001-0000-4000-8000-000000000001", "bbbb0002-0000-4000-8000-000000000002",
                             "cccc0003-0000-4000-8000-000000000003", "dddd0004-0000-4000-8000-000000000004")
ABOUT = {DOCS: ("docs · Release notes", "Release notes written"), SHOP: ("webshop · Refactor cart", "Cart refactored, two tests still fail and need a look"),
         PARSER: ("parser", None), NOTES: ("notes", None)}

class Studio(Link):
    """The computer: answers a switch as mode says, and does it after `takes` s (None: never)."""
    mode, takes, reply_after = "ok", 2.0, 0.0
    async def _read(self):
        self.on = {DOCS, SHOP}
        async for message in self.ws:
            if message.type != ps.aiohttp.WSMsgType.TEXT: continue
            m = json.loads(message.data)
            if m.get("type") == "ringback": asyncio.create_task(self.switch(m))
            elif "id" in m and m.get("type") != "reply": await self.ws.send_json({"type": "reply", "id": m["id"], "ok": True})
    async def switch(self, m):
        self.asked = getattr(self, "asked", []) + [m]
        await asyncio.sleep(self.reply_after)
        if self.mode == "refuse":
            await self.ws.send_json({"type": "reply", "id": m["id"], "ok": False, "status": 409, "error": "that session can't be switched from the phone until it reloads ringback"})
            return
        await self.ws.send_json({"type": "reply", "id": m["id"], "ok": True})
        if self.takes is None: return
        await asyncio.sleep(self.takes)
        (self.on.add if m["on"] else self.on.discard)(m["session_id"])
        await self.tell()
        if not m["on"] and m["session_id"] == DOCS:  # its waiting call won't ring
            await self.send({"type": "drop", "call_id": self.hub.call})
    async def tell(self):
        on, off = [], []
        for i, (id, (project, subject)) in enumerate(ABOUT.items()):
            if id in self.on:
                e = {"session_id": id, "project": project, "since": local_iso(-(4 - i) * H)}
                if subject: e["subject"] = subject
                on.append(e)
            else: off.append({"session_id": id, "project": project})
        await self.send({"type": "sessions", "sessions": on, "off": off})

RECORD = """(id) => {
  const row = document.getElementById(id), button = row.querySelector('button');
  const r = window.rec = { frames: 0, changes: [], said: [], t0: performance.now(), button, row, spins: new Set(), shot: null };
  let last = '';
  const round = (b) => [b.left + scrollX, b.top + scrollY, b.width, b.height].map((v) => Math.round(v * 100) / 100).join(' ');
  const step = () => {
    r.frames++;
    const now = document.getElementById(id), b = now && now.querySelector('button');
    const ring = b && b.querySelector('.ring'), label = b && b.querySelector('.label');
    const spin = ring && ring.getAnimations()[0];
    if (spin) r.spins.add(spin);
    const s = JSON.stringify({ same: now === row && b === button, there: !!b && b.getBoundingClientRect().width > 0 && getComputedStyle(b).visibility === 'visible',
      button: b && round(b.getBoundingClientRect()), row: now && round(now.getBoundingClientRect()),
      focus: document.activeElement === button, label: label && getComputedStyle(label).visibility === 'visible' ? label.textContent : '',
      ring: !!ring && getComputedStyle(ring).display !== 'none', state: now && now.querySelector('.state').textContent,
      type: b && b.type, off: b && b.getAttribute('aria-disabled'), rows: [...document.querySelectorAll('.row[id]')].map((x) => x.id).join(' ') });
    if (s !== last) { last = s; r.changes.push({ at: Math.round(performance.now() - r.t0), ...JSON.parse(s) }); }
    r.raf = requestAnimationFrame(step);
  };
  step();
  const said = document.getElementById('said');
  r.seen = new MutationObserver(() => r.said.push([Math.round(performance.now() - r.t0), said.textContent]));
  r.seen.observe(said, { childList: true, characterData: true, subtree: true });
}"""
STOP = "() => { cancelAnimationFrame(rec.raf); rec.seen.disconnect(); return { frames: rec.frames, spins: rec.spins.size, changes: rec.changes, said: rec.said }; }"

async def open_page(browser, hub, state, width, dark, **more):
    c = await browser.new_context(viewport={"width": width, "height": 844 if width < 600 else 800}, device_scale_factor=2,
                                  is_mobile=width < 600, has_touch=width < 600, color_scheme="dark" if dark else "light", storage_state=state, **more)
    p = await c.new_page()
    p.errors = []
    p.on("pageerror", lambda e: p.errors.append(str(e)))
    p.on("console", lambda m: p.errors.append(m.text) if m.type == "error" else None)
    await p.goto(hub.base + "/portal/sessions")
    return p

async def sign_in(browser, hub):
    c = await browser.new_context(); p = await c.new_page()
    await p.goto(hub.base + "/portal/login")
    await p.fill("#name", ps.USER); await p.fill("#password", ps.PASSWORD); await p.press("#password", "Enter")
    await p.wait_for_selector("#code"); await p.fill("#code", hub.code()); await p.press("#code", "Enter")
    await p.wait_for_selector(".tabs")
    state = await c.storage_state(); await c.close()
    return state

async def make_hub(name, port):
    hub = Hub(OUT, name, port, None); hub.make_account()
    hub.call = secrets.token_hex(16)
    (hub.state / "waiting.json").write_text(json.dumps({hub.call: {"project": "docs · Release notes", "subject": "Release notes written",
        "voice": hub.base, "reason": "no speech", "refreshed": iso(), "notified": iso(timedelta(minutes=-3)), "session_id": DOCS}}))
    await hub.start()
    studio = await Studio(hub, "agent", "studio").open(); hub.links.append(studio)
    studio.on = {DOCS, SHOP}; await studio.tell(); await asyncio.sleep(0.3)
    return hub, studio

async def press(p, id, how="key"):
    await p.evaluate(RECORD, id)
    if how == "key":
        await p.focus(f"#{id} button"); await p.keyboard.press("Enter")
    else:
        await (p.tap if how == "tap" else p.click)(f"#{id} button")

def steady(name, rec, done, width, badge=False):
    ch = rec["changes"]
    check(f"{name}: the same row and button in all {rec['frames']} frames, always visible", all(c["same"] and c["there"] for c in ch))
    b = {c["button"] for c in ch}; r = {c["row"] for c in ch}
    check(f"{name}: the button's place and size never changed", len(b) == 1, b)
    if badge: check(f"{name}: the row lost only the line its Call waiting badge had wrapped to, at the end", len(r) == 2 and all(c["row"] == ch[0]["row"] for c in ch[:-1]), [(c["at"], c["row"]) for c in ch])
    else: check(f"{name}: the row's place and height never changed", len(r) == 1, r)
    check(f"{name}: the order of rows never changed", len({c["rows"] for c in ch}) == 1)
    after = [c for c in ch if c["ring"] or c["label"] == done]
    start = next(c["at"] for c in ch if c["ring"]); end = next(c["at"] for c in ch if c["at"] > start and not c["ring"])
    check(f"{name}: it became {done!r}, {end - start} ms after the ring came", ch[-1]["label"] == done and ch[-1]["type"] == "submit" and not ch[-1]["off"] and end - start >= 390)
    check(f"{name}: one ring, not restarted", rec["spins"] == 1, rec["spins"])
    return start, end

async def look(browser, width, dark, port):
    name = f"{width}-{'dark' if dark else 'light'}"
    hub, studio = await make_hub(name, port)
    try:
        state = await sign_in(browser, hub)
        p = await open_page(browser, hub, state, width, dark)
        async def shot(what):
            n = len(p.errors)  # Playwright's own screenshot style, which the page's policy refuses
            await p.screenshot(path=str(OUT / f"{name}-{what}.png")); await asyncio.sleep(0.05)
            p.shots = getattr(p, "shots", 0) + len(p.errors) - n; del p.errors[n:]
        shop = f"s-{SHOP[:8]}"; parser = f"s-{PARSER[:8]}"
        await shot("1-before")
        # Turn Off, done after 3.2 s: past two or three refreshes.
        studio.takes = 3.2
        await press(p, shop); await asyncio.sleep(0.1)
        first = await p.evaluate("() => rec.changes.at(-1)")
        check(f"{name}: at once: ring, no label, its line says so", first["ring"] and not first["label"] and first["state"] == "Turning ringback off…" and first["off"] == "true" and first["type"] == "button", first["state"])
        tree = await p.evaluate("() => { const b = rec.button; return [b.innerText, document.getElementById('said').textContent, document.querySelector('main').contains(document.getElementById('said'))]; }")
        check(f"{name}: a screen reader's words", tree[1] == "Turning ringback off in webshop · Refactor cart…" and tree[2] is False, tree)
        await p.keyboard.press("Enter")  # pressed again: nothing
        await asyncio.sleep(1.2); await shot("2-pending")
        await asyncio.sleep(3.5); await shot("3-off")
        rec = await p.evaluate(STOP)
        steady(f"{name} off", rec, "Turn On", width)
        pressed = [c for c in rec["changes"] if c["focus"]]
        check(f"{name}: the focus stayed on the button from the press", all(c["focus"] for c in rec["changes"][rec["changes"].index(pressed[0]):]))
        check(f"{name}: pressed again while pending asks nothing", len(studio.asked) == 1, len(studio.asked))
        check(f"{name}: what it said", [s[1] for s in rec["said"]] == ["Turning ringback off in webshop · Refactor cart…", "Ringback is off in webshop · Refactor cart."], rec["said"])
        check(f"{name}: the line at the end", rec["changes"][-1]["state"] == "Ringback off", rec["changes"][-1]["state"])
        # On, one whose subject the hub never heard, at 0.1 s: at least 400 ms all the same.
        studio.takes = 0.05
        await press(p, parser, "tap" if width < 600 else "click"); await asyncio.sleep(2.5)
        rec = await p.evaluate(STOP); steady(f"{name} on", rec, "Turn Off", width)
        check(f"{name}: the line at the end", rec["changes"][-1]["state"].startswith("Ringback on since"), rec["changes"][-1]["state"])
        # Refused.
        studio.mode = "refuse"
        await press(p, shop); await asyncio.sleep(2.0); await shot("4-refused")
        rec = await p.evaluate(STOP); end = rec["changes"][-1]
        check(f"{name}: refused, in the row", end["state"] == "That session can't be switched from the phone until it reloads ringback." and end["label"] == "Turn On" and end["type"] == "submit", end["state"])
        check(f"{name}: refused, the button kept its place and the focus", len({c["button"] for c in rec["changes"]}) == 1 and end["focus"] and all(c["same"] for c in rec["changes"]), {c["button"] for c in rec["changes"]})
        check(f"{name}: refused, said", rec["said"][-1][1] == "Ringback is still off in webshop · Refactor cart. " + end["state"], rec["said"][-1])
        # Never confirmed: on after 15 s; then off after 40 s.
        studio.mode, studio.takes = "ok", None
        for target, start, done, patience in ((shop, "on", "Turn On", 15), (parser, "off", "Turn Off", 40)):
            await press(p, target); await asyncio.sleep(11.3); await shot(f"5-{start}-waiting")
            await asyncio.sleep(patience - 11.3 + 2); await shot(f"6-{start}-gave-up")
            rec = await p.evaluate(STOP); ch = rec["changes"]; end = ch[-1]
            slow = next((c["at"] for c in ch if c["state"] == "Still waiting for studio…"), None)
            back = next((c["at"] for c in ch if c["state"].startswith("studio didn't confirm")), None)
            check(f"{name}: {start}, never confirmed: still waiting at {slow} ms, gave up at {back} ms", slow and back and 9900 < slow < 12000 and patience * 1000 - 100 < back < patience * 1000 + 2000)
            check(f"{name}: {start}, then the old button, with why, in the error colour", end["label"] == done and end["type"] == "submit" and end["state"] == "studio didn't confirm. Try again, or check the session on its computer.", end["state"])
            check(f"{name}: {start}, same button, place, width and focus throughout, one ring", len({c["button"] for c in ch}) == 1 and all(c["same"] and c["there"] for c in ch) and end["focus"] and rec["spins"] == 1, (sorted({c["row"] for c in ch}), rec["spins"]))
            check(f"{name}: {start}, said", "studio didn't confirm" in rec["said"][-1][1], rec["said"])
        seen = await p.evaluate("""() => { const lum = (c) => { const [r, g, b] = c.map((v) => { v /= 255; return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4; }); return .2126 * r + .7152 * g + .0722 * b; };
          const rgb = (s) => s.match(/[\\d.]+/g).slice(0, 3).map(Number); const out = {};
          for (const e of document.querySelectorAll('.state')) { const card = getComputedStyle(e.closest('.group')).backgroundColor, a = lum(rgb(getComputedStyle(e).color)), b = lum(rgb(card));
            out[e.className] = Math.round((Math.max(a, b) + .05) / (Math.min(a, b) + .05) * 100) / 100; } return [out, document.documentElement.scrollWidth - innerWidth]; }""")
        check(f"{name}: contrast of the line of state, at least 4.5", min(seen[0].values()) >= 4.5, seen[0])
        check(f"{name}: no wider than the window", seen[1] <= 0, seen[1])
        # Loaded anew: those on first.
        await p.reload(); await shot("7-reloaded")
        order = await p.evaluate("() => [...document.querySelectorAll('.row[id]')].map((r) => r.querySelector('.label').textContent)")
        check(f"{name}: loaded anew, those with it on first", order == sorted(order), order)
        check(f"{name}: nothing on the console", not p.errors, (p.errors, f"{p.shots} from taking the screenshots"))
    finally:
        await hub.stop()

async def edge(browser, port):
    hub, studio = await make_hub("edge", port)
    shop, docs, parser = f"s-{SHOP[:8]}", f"s-{DOCS[:8]}", f"s-{PARSER[:8]}"
    try:
        state = await sign_in(browser, hub)
        # A call waits: it asks first, and No leaves it as it is.
        p = await open_page(browser, hub, state, 390, False)
        asked = []
        answers = [False, True]
        async def dialog(d): asked.append(d.message); await (d.accept() if answers.pop(0) else d.dismiss())
        p.on("dialog", dialog)
        await p.screenshot(path=str(OUT / "edge-waiting.png"))
        await press(p, docs); await asyncio.sleep(0.8)
        rec = await p.evaluate(STOP)
        check("confirm: No sends nothing and shows nothing", not any(c["ring"] for c in rec["changes"]) and not getattr(studio, "asked", []), asked)
        studio.takes = 1
        await press(p, docs); await asyncio.sleep(3)
        rec = await p.evaluate(STOP); steady("confirm: Yes", rec, "Turn On", 390, badge=True)
        # A refresh asked before the press, whose answer comes after it.
        studio.takes = 4
        held = asyncio.Event(); late = []
        async def slow(route):
            if route.request.method == "GET" and route.request.headers.get("x-portal-refresh") and not late:
                response = await route.fetch(); late.append(time.monotonic()); held.set(); await asyncio.sleep(1.5)
                await route.fulfill(response=response); return
            await route.continue_()
        await p.route("**/portal/sessions", slow)
        await asyncio.wait_for(held.wait(), 12)
        await press(p, shop); await asyncio.sleep(6.5)
        rec = await p.evaluate(STOP); s = [c["ring"] for c in rec["changes"]]
        steady("a late refresh from before the press", rec, "Turn On", 390)
        check("a late refresh: the ring never went before the end", "".join("x" if r else "." for r in s).strip(".").count(".") == 0, [(c["at"], c["state"]) for c in rec["changes"]])
        await p.unroute("**/portal/sessions")
        # A refresh asked while the form is on its way, from before the hub has it, that comes after its answer.
        back = {}
        async def cross(route):
            if route.request.method == "POST":
                await asyncio.sleep(0.6); back["sent"] = time.monotonic(); await route.continue_(); return
            if "old" not in back:
                response = await route.fetch(); back["old"] = time.monotonic(); await asyncio.sleep(2); back["came"] = time.monotonic()
                await route.fulfill(response=response); return
            await route.continue_()
        await p.route("**/portal/ringback", cross); await p.route("**/portal/sessions", cross)
        studio.takes = 0.05
        await press(p, shop); await p.evaluate("() => document.dispatchEvent(new Event('visibilitychange'))")
        await asyncio.sleep(5)
        rec = await p.evaluate(STOP); s = [c["label"] for c in rec["changes"]]
        steady("a refresh that crosses the form", rec, "Turn Off", 390)
        order = [k for k, _ in sorted(back.items(), key=lambda i: i[1])]
        check("a refresh that crosses the form: asked before the hub had it, came after, and changed nothing", order == ["old", "sent", "came"] and "Turn On" not in s[s.index(""):], (order, [(c["at"], c["state"]) for c in rec["changes"]]))
        await p.unroute("**/portal/ringback"); await p.unroute("**/portal/sessions")
        studio.takes = 1; await press(p, shop); await asyncio.sleep(3); await p.evaluate(STOP)
        # Two at once, and the computer slow to answer the first.
        studio.takes, studio.reply_after = 1.5, 2.5
        await press(p, parser); await asyncio.sleep(0.3)
        await p.click(f"#{docs} button"); await asyncio.sleep(0.3)
        both = await p.evaluate("() => document.querySelectorAll('[data-pending]').length")
        await asyncio.sleep(1.2); still = await p.evaluate("() => document.querySelectorAll('[data-pending]').length")
        await asyncio.sleep(4.5); rec = await p.evaluate(STOP)
        steady("two at once, before the computer answers", rec, "Turn Off", 390)
        check("two at once: both pending, then both on", (both, still) == (2, 2) and await p.inner_text(f"#{docs} .label") == "Turn Off", rec["said"])
        studio.reply_after = 0
        # A session that ends while its page is open.
        await p.evaluate("() => { document.getElementById('%s').querySelector('[name=session]').value = 'ffffffff'; }" % shop)
        await p.evaluate(RECORD, shop); await p.evaluate("id => document.querySelector('#' + id + ' form').requestSubmit()", shop); await asyncio.sleep(1)
        rec = await p.evaluate(STOP)
        check("a session that isn't there any more: in its row", rec["changes"][-1]["state"] == "That session isn't running." and rec["changes"][-1]["label"] == "Turn On", rec["said"])
        # Reduced motion.
        q = await open_page(browser, hub, state, 390, False, reduced_motion="reduce")
        studio.takes = 2
        await press(q, parser); await asyncio.sleep(0.5)
        moves = await q.evaluate("() => getComputedStyle(rec.button.querySelector('.ring')).animationName")
        check("reduced motion: the ring fades", moves == "fade", moves)
        await asyncio.sleep(3); await q.close()
        # Without JavaScript.
        n = await open_page(browser, hub, state, 390, False, java_script_enabled=False)
        for mode in ("ok", "refuse"):
            studio.mode, studio.takes = mode, 3
            before = await n.inner_text(f"#{shop} .label")
            await n.click(f"#{shop} button"); await asyncio.sleep(0.7)
            box = await n.locator(f"#{shop} button").bounding_box()
            text = await n.inner_text(f"#{shop} .state"); kind = await n.get_attribute(f"#{shop} button", "type")
            await n.screenshot(path=str(OUT / f"edge-nojs-{mode}.png"))
            if mode == "ok":
                check("no script: pending after the press, in the same button", text == f"Turning ringback {'on' if before == 'Turn On' else 'off'}…" and kind == "button" and box["width"] == 88, (text, kind, box))
                await asyncio.sleep(5.5)
                text, label = await n.inner_text(f"#{shop} .state"), await n.inner_text(f"#{shop} .label")
                check("no script: the page came back by itself with the new state", label != before and label and not text.startswith("Turning"), (before, label, text))
            else:
                check("no script: a refusal is in the row", text.startswith("That session can't be switched") and kind == "submit" and n.url.endswith("/portal/sessions"), (text, n.url))
        studio.mode = "ok"
        # The hub goes away: before a press, then while one is pending.
        studio.takes = None
        q = await open_page(browser, hub, state, 390, False)
        await press(q, parser); await asyncio.sleep(1)
        hub.process.kill(); hub.process.wait()
        other = await q.evaluate("() => { const b = document.querySelector('#%s button'); b.click(); return true; }" % docs)
        await asyncio.sleep(1.5)
        text = await q.inner_text(f"#{docs} .state"); still = await q.inner_text(f"#{parser} .state")
        check("the hub is gone: a press says so in its row; the one pending goes on", text == "The hub didn't answer. Try again." and still == "Turning ringback on…", (text, still))
        await asyncio.sleep(46)
        rec = await q.evaluate(STOP); end = rec["changes"][-1]
        check("the hub is gone: the one pending gives up, and says why", end["state"] == "The hub doesn't answer. Try again once it does." and end["type"] == "submit", [(c["at"], c["state"]) for c in rec["changes"]])
        await q.screenshot(path=str(OUT / "edge-hub-gone.png"))
    finally:
        hub.process = None
        await hub.stop()

async def main():
    t = time.monotonic()
    async with async_playwright() as pw:
        browser = await pw.webkit.launch()
        print("WebKit", browser.version)
        jobs = {f"{w}-{'dark' if d else 'light'}": look(browser, w, d, 18900 + i) for i, (w, d) in enumerate([(390, False), (390, True), (1100, False), (1100, True)])}
        jobs["edge"] = edge(browser, 18910)
        run = [j for n, j in jobs.items() if not ONLY or n in ONLY]
        for n, j in jobs.items():
            if ONLY and n not in ONLY: j.close()
        for r in await asyncio.gather(*run, return_exceptions=True):
            if isinstance(r, BaseException):
                import traceback; traceback.print_exception(r); fails.append(repr(r))
        await browser.close()
    print(f"{len(fails)} failed, {time.monotonic() - t:.0f} s"); sys.exit(bool(fails))
asyncio.run(main())
