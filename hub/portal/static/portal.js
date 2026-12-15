// The portal's one script. It refreshes a page's content in place every few seconds (main's
// data-refresh), keeping open details, and the hold and Setup's dot in its bar; it turns
// ringback on and off on Sessions, with the button showing how it goes; and it shows or copies
// a token. The setup page doesn't refresh, so its tokens are fetched once, or again when what
// it has for you changed while you were away. Its refreshes say so (X-Portal-Refresh), so they
// don't count as use: a page left open still signs you out after 12 hours. Without it, the
// pages work as they are, and show what was so when they loaded.
(() => {
  "use strict";

  const main = document.querySelector("main[data-refresh]");
  const chip = () => document.getElementById("hold-chip");
  const parse = (html) => new DOMParser().parseFromString(html, "text/html");

  // A form that asks first (data-confirm): cancelling a call whose session waits for an answer,
  // or turning ringback off in one with a call waiting. Before what sends a form itself, below.
  document.addEventListener("submit", (event) => {
    const form = event.target.closest("form[data-confirm]");
    if (form && !window.confirm(form.dataset.confirm)) event.preventDefault();
  });

  if (main) {
    // Sessions is brought up to date in place: a button you pressed stays itself, with the focus
    // and its ring turning, until it's the new state's, and its row stays where it is.
    const inPlace = location.pathname === "/portal/sessions";
    const pending = () => inPlace && main.querySelector("[data-pending]") !== null;
    const every = Math.max(2, Number(main.dataset.refresh) || 5) * 1000;
    let busy = false, timer = 0;
    const next = () => { clearTimeout(timer); timer = setTimeout(refresh, pending() ? 1000 : every); };

    // The switches you pressed here, by their row's ID: when, in ms since the page loaded (at);
    // whether the form is still on its way (sending); how many pages had been asked for when the
    // hub was known to have it (known), as those may be from before it; and why it failed, if
    // the hub doesn't know (failed).
    const presses = new Map();
    let asked = 0;

    const signedOut = (response) =>
      response.status === 401 || (response.ok && new URL(response.url).pathname !== location.pathname);

    // Puts a page the hub gave on this one: the one asked for as number n.
    const apply = (page, n) => {
      const freshChip = page.getElementById("hold-chip");
      if (chip() && freshChip && !chip().isEqualNode(freshChip)) chip().replaceWith(freshChip);
      else if (chip() && !freshChip) chip().remove();
      else if (!chip() && freshChip) document.querySelector(".tabs").after(freshChip);
      const tab = document.getElementById("setup-tab"), freshTab = page.getElementById("setup-tab");
      if (tab && freshTab && !tab.isEqualNode(freshTab)) tab.replaceWith(freshTab);
      const fresh = page.querySelector("main");
      if (!fresh) return;
      if (inPlace) {
        // A page from before the hub had a press doesn't know of it: that row stays as it is.
        const holds = (element) => [...presses].some(([id, press]) =>
          (press.sending || press.known > n) && element.contains(document.getElementById(id)));
        const settled = settle(fresh, holds);
        update(main, fresh, holds);
        if (settled.length) say(settled.join(" "));
        return;
      }
      const open = new Set([...main.querySelectorAll("details[open][id]")].map((d) => d.id));
      fresh.querySelectorAll("details[id]").forEach((d) => { d.open = open.has(d.id); });
      // A part that hasn't changed stays as it is, so the map's live calls flow on.
      const before = new Map([...main.children].filter((c) => c.id).map((c) => [c.id, c]));
      const after = [...fresh.children].map((c) => {
        const kept = c.id && before.get(c.id);
        return kept && kept.isEqualNode(c) ? kept : c;
      });
      main.replaceChildren(...after);
    };

    const refresh = async () => {
      if (busy) return;
      // Not while you select text or type in a form on it, unless a button there is turning.
      const selection = window.getSelection();
      const selecting = selection && !selection.isCollapsed && main.contains(selection.anchorNode);
      const focused = document.activeElement;
      const typing = focused && main.contains(focused) && focused.matches("input, textarea, select");
      if (document.hidden || (!pending() && (selecting || typing))) { next(); return; }
      busy = true;
      const n = ++asked;
      try {
        const response = await fetch(location.pathname, {
          headers: { "X-Portal-Refresh": "1" }, cache: "no-store", credentials: "same-origin",
          signal: AbortSignal.timeout?.(10000),
        });
        if (signedOut(response)) {
          location.reload(); // signed out, or the account is new: the page itself says what's next
          return;
        }
        if (!response.ok) throw new Error(`the hub answered ${response.status}`);
        apply(parse(await response.text()), n);
      } catch {
        // The hub didn't answer this time; the next refresh tries again.
        overdue();
      } finally {
        busy = false;
        next();
      }
    };
    next();
    document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(); });

    const say = (text) => { document.getElementById("said").textContent = text; };

    // Shows a row as being switched, or as it was, with why the switch failed.
    const show = (row, pending, state) => {
      const button = row.querySelector("button.switch"), line = row.querySelector(".state");
      row.toggleAttribute("data-pending", pending);
      button.type = pending ? "button" : "submit"; // it can't be pressed twice, but keeps the focus
      if (pending) button.setAttribute("aria-disabled", "true"); else button.removeAttribute("aria-disabled");
      line.textContent = state;
      line.classList.toggle("bad", !pending);
    };
    const wants = (row) => row.querySelector("[name=ringback]").value;

    const fail = (row, why) => {
      const press = presses.get(row.id) || { at: 0, known: 0 };
      presses.set(row.id, Object.assign(press, { sending: false, failed: why }));
      show(row, false, why);
      say(`${row.querySelector(".doing").textContent} ${why}`);
    };

    // The hub can't be reached: a switch isn't left turning for longer than the hub itself would
    // wait for it (offPatience).
    const overdue = () => {
      for (const row of main.querySelectorAll(".row[data-pending]")) {
        const press = presses.get(row.id) || { at: 0 };
        if (!press.sending && performance.now() - press.at > 45000) fail(row, "The hub doesn't answer. Try again once it does.");
      }
    };

    // What became of the switches pending here, by the fresh page: what to say of each. One that
    // failed before the hub knew of it still says so there, until the hub has news of it.
    const settle = (fresh, holds) => {
      const settled = [];
      for (const id of [...presses.keys()]) if (!document.getElementById(id)) presses.delete(id); // it ended
      for (const row of fresh.querySelectorAll(".row[id]")) {
        const old = document.getElementById(row.id), press = presses.get(row.id);
        if (!old || holds(old)) continue;
        if (old.hasAttribute("data-pending") && !row.hasAttribute("data-pending")) settled.push(row.dataset.say);
        if (!press) continue;
        const news = row.hasAttribute("data-pending") || row.querySelector(".state.bad") || wants(row) !== wants(old);
        if (press.failed && !news) show(row, false, press.failed);
        else press.failed = "";
      }
      return settled;
    };

    // Makes a part of this page what the fresh one is, keeping the elements there are. Children
    // are matched by their ID, or else by their tag and order. Those that are there stay where
    // they are; a new one goes after the one it follows in the fresh page.
    const keyed = (parent) => {
      const counts = {}, children = new Map();
      for (const child of parent.children) {
        const tag = child.localName;
        children.set(child.id || `${tag} ${counts[tag] = (counts[tag] || 0) + 1}`, child);
      }
      return children;
    };
    const hasText = (element) => [...element.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.data.trim());
    const update = (old, fresh, holds) => {
      if ((old.matches(".row[id]") && holds(old)) || old.isEqualNode(fresh)) return;
      for (const { name } of [...old.attributes]) if (!fresh.hasAttribute(name)) old.removeAttribute(name);
      for (const { name, value } of fresh.attributes) if (old.getAttribute(name) !== value) old.setAttribute(name, value);
      if (hasText(old) || hasText(fresh)) {
        old.replaceChildren(...fresh.childNodes);
        return;
      }
      const there = keyed(old);
      let last = null;
      for (const [key, child] of keyed(fresh)) {
        const kept = there.get(key);
        if (kept) update(kept, child, holds);
        else if (last) last.after(child);
        else old.prepend(child);
        there.delete(key);
        last = kept || child;
      }
      for (const gone of there.values()) if (!holds(gone)) gone.remove();
    };

    // Turn On and Turn Off: the button shows its progress at once, for at least 400 ms, so it's
    // seen, and then as the hub's pages say. The form goes as it would without the script, and
    // its answer is the page after it.
    const turn = async (form) => {
      const row = form.closest(".row");
      const n = ++asked, press = { at: performance.now(), sending: true, known: 0, failed: "" };
      presses.set(row.id, press);
      const body = new URLSearchParams(new FormData(form));
      show(row, true, `Turning ringback ${wants(row)}…`);
      say(row.querySelector(".doing").textContent);
      const seen = new Promise((done) => { setTimeout(done, 400); });
      let page, why = "";
      try {
        // The hub gives the session's computer 8 s to answer.
        const response = await fetch(form.action, {
          method: "POST", body, cache: "no-store", credentials: "same-origin", signal: AbortSignal.timeout?.(15000),
        });
        if (signedOut(response)) {
          location.reload();
          return;
        }
        page = parse(await response.text());
        if (!response.ok) why = `${page.querySelector("h1")?.textContent || "The hub refused it"}.`;
      } catch {
        why = "The hub didn't answer. Try again.";
      }
      await seen;
      press.sending = false;
      if (why) fail(row, why); else apply(page, n);
      press.known = ++asked;
      next();
    };
    if (inPlace) {
      document.addEventListener("submit", (event) => {
        const form = event.target.closest('form[action="/portal/ringback"]');
        if (!form || event.defaultPrevented) return;
        event.preventDefault();
        turn(form);
      });
    }
  }

  // Setup doesn't refresh, but when you come back to it, as after installing the app's update,
  // it loads again if what it has for you changed. Not a page with a pairing code just made,
  // which has another address.
  if (location.pathname === "/portal/setup") {
    document.addEventListener("visibilitychange", async () => {
      if (document.hidden) return;
      try {
        const response = await fetch(location.pathname, {
          headers: { "X-Portal-Refresh": "1" }, cache: "no-store", credentials: "same-origin",
        });
        if (!response.ok || response.redirected) return;
        const page = new DOMParser().parseFromString(await response.text(), "text/html");
        const tab = document.getElementById("setup-tab"), fresh = page.getElementById("setup-tab");
        if (tab && fresh && !tab.isEqualNode(fresh)) location.reload();
      } catch {
        // The hub didn't answer; the page stays as it is.
      }
    });
  }

  // Tokens show as dots until you ask; Copy copies the config with the token either way.
  const copyText = (text) => {
    if (navigator.clipboard && window.isSecureContext) return navigator.clipboard.writeText(text);
    // Plain HTTP inside Nebula isn't a secure context, which the clipboard API needs.
    return new Promise((resolve, reject) => {
      const area = document.createElement("textarea");
      area.value = text;
      area.readOnly = true;
      area.className = "offscreen";
      document.body.append(area);
      area.select();
      const copied = document.execCommand("copy");
      area.remove();
      if (copied) resolve(); else reject(new Error("can't copy"));
    });
  };
  const flash = (button, text) => {
    const before = button.dataset.label || button.textContent;
    button.dataset.label = before;
    button.textContent = text;
    setTimeout(() => { button.textContent = before; }, 1500);
  };
  document.addEventListener("click", (event) => {
    const reveal = event.target.closest("[data-reveal]");
    if (reveal) {
      const box = reveal.closest(".snippet");
      const shown = box.classList.toggle("revealed");
      box.querySelectorAll(".secret").forEach((s) => {
        s.textContent = shown ? s.dataset.secret : "•".repeat(16);
      });
      reveal.textContent = shown ? "Hide token" : "Show token";
      return;
    }
    const copy = event.target.closest("[data-copy]");
    if (copy) {
      const pre = copy.closest(".snippet").querySelector("pre").cloneNode(true);
      pre.querySelectorAll(".secret").forEach((s) => { s.textContent = s.dataset.secret; });
      copyText(pre.textContent + "\n").then(() => flash(copy, "Copied"), () => flash(copy, "Can't copy"));
    }
  });
})();

// Passkeys (portal_passkeys.go): signing in with one from the sign-in page, and adding one on
// the Setup page, through navigator.credentials. The hub's challenges and IDs travel as
// base64url, which navigator.credentials takes and gives as bytes.
(() => {
  const toB64 = (buffer) =>
    btoa(String.fromCharCode(...new Uint8Array(buffer))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const fromB64 = (text) =>
    Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((text.length + 3) % 4)), (c) => c.charCodeAt(0));
  const post = async (path, fields) => {
    const response = await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams(fields),
      credentials: "same-origin",
    });
    let answer = {};
    try { answer = await response.json(); } catch (_) { /* a page, not JSON */ }
    if (!response.ok) throw new Error(answer.error || `The hub answered ${response.status}.`);
    return answer;
  };
  const say = (button, text) => {
    const status = button.closest("form, .row, .card")?.querySelector("[data-passkey-status]");
    if (status) { status.textContent = text; status.hidden = !text; }
  };
  const device = () => /iPhone/.test(navigator.userAgent) ? "iPhone"
    : /iPad/.test(navigator.userAgent) ? "iPad" : /Mac/.test(navigator.userAgent) ? "Mac" : "Browser";

  document.addEventListener("click", async (event) => {
    const button = event.target.closest("[data-passkey-signin], [data-passkey-add]");
    if (!button) return;
    event.preventDefault();
    if (!window.PublicKeyCredential) { say(button, "This browser can't use passkeys."); return; }
    button.disabled = true;
    say(button, "");
    const csrf = button.dataset.csrf;
    try {
      if (button.hasAttribute("data-passkey-signin")) {
        const options = (await post("/portal/passkey/options", { csrf })).publicKey;
        options.challenge = fromB64(options.challenge);
        const credential = await navigator.credentials.get({ publicKey: options });
        const done = await post("/portal/passkey/signin", {
          csrf, next: button.dataset.next || "", id: credential.id,
          clientDataJSON: toB64(credential.response.clientDataJSON),
          authenticatorData: toB64(credential.response.authenticatorData),
          signature: toB64(credential.response.signature),
        });
        location.assign(done.next || "/portal/");
      } else {
        const options = (await post("/portal/passkeys/options", { csrf })).publicKey;
        options.challenge = fromB64(options.challenge);
        options.user.id = fromB64(options.user.id);
        options.excludeCredentials = (options.excludeCredentials || []).map((c) => ({ ...c, id: fromB64(c.id) }));
        const credential = await navigator.credentials.create({ publicKey: options });
        await post("/portal/passkeys/add", {
          csrf, id: credential.id, name: device(),
          clientDataJSON: toB64(credential.response.clientDataJSON),
          attestationObject: toB64(credential.response.attestationObject),
        });
        location.reload();
      }
    } catch (error) {
      say(button, error.name === "NotAllowedError" ? "Cancelled, or not allowed." : error.message);
    } finally {
      button.disabled = false;
    }
  });
})();

// A link to a part of Setup (setup#passkeys, as the status map's) opens it if it's closed, as
// Safari from 26.2 does by itself.
(() => {
  "use strict";
  const reveal = () => {
    const target = location.hash.length > 1 && document.getElementById(decodeURIComponent(location.hash.slice(1)));
    const part = target && target.closest("details");
    if (part && !part.open) {
      part.open = true;
      target.scrollIntoView();
    }
  };
  reveal();
  addEventListener("hashchange", reveal);
})();
