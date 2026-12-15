// The portal's one script. It refreshes a page's content in place every few seconds (main's
// data-refresh), keeping open details, and the hold and Setup's dot in its bar; and it shows
// or copies a token. The setup page doesn't refresh, so its tokens are fetched once, or again
// when what it has for you changed while you were away. Its refreshes say so
// (X-Portal-Refresh), so they don't count as use: a page left open still signs you out after
// 12 hours. Without it, the pages work as they are, and show what was so when they loaded.
(() => {
  "use strict";

  const main = document.querySelector("main[data-refresh]");
  const chip = () => document.getElementById("hold-chip");

  if (main) {
    const every = Math.max(2, Number(main.dataset.refresh) || 5) * 1000;
    let busy = false;
    const refresh = async () => {
      if (busy || document.hidden) return;
      // Not while you select text or type in a form on it.
      const selection = window.getSelection();
      if (selection && !selection.isCollapsed && main.contains(selection.anchorNode)) return;
      const focused = document.activeElement;
      if (focused && main.contains(focused) && focused.matches("input, textarea, select")) return;
      busy = true;
      try {
        const response = await fetch(location.pathname, {
          headers: { "X-Portal-Refresh": "1" }, cache: "no-store", credentials: "same-origin",
        });
        if (response.status === 401 || response.redirected) {
          location.reload(); // signed out, or the account is new: the page itself says what's next
          return;
        }
        if (!response.ok) return;
        const page = new DOMParser().parseFromString(await response.text(), "text/html");
        const freshChip = page.getElementById("hold-chip");
        if (chip() && freshChip && !chip().isEqualNode(freshChip)) chip().replaceWith(freshChip);
        else if (chip() && !freshChip) chip().remove();
        else if (!chip() && freshChip) document.querySelector(".tabs").after(freshChip);
        const tab = document.getElementById("setup-tab"), freshTab = page.getElementById("setup-tab");
        if (tab && freshTab && !tab.isEqualNode(freshTab)) tab.replaceWith(freshTab);
        const fresh = page.querySelector("main");
        if (!fresh) return;
        const open = new Set([...main.querySelectorAll("details[open][id]")].map((d) => d.id));
        fresh.querySelectorAll("details[id]").forEach((d) => { d.open = open.has(d.id); });
        // A part that hasn't changed stays as it is, so the map's live calls flow on.
        const before = new Map([...main.children].filter((c) => c.id).map((c) => [c.id, c]));
        const after = [...fresh.children].map((c) => {
          const kept = c.id && before.get(c.id);
          return kept && kept.isEqualNode(c) ? kept : c;
        });
        main.replaceChildren(...after);
      } catch {
        // The hub didn't answer this time; the next refresh tries again.
      } finally {
        busy = false;
      }
    };
    setInterval(refresh, every);
    document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(); });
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
  // A form that asks first (data-confirm): cancelling a call whose session waits for an answer.
  document.addEventListener("submit", (event) => {
    const form = event.target.closest("form[data-confirm]");
    if (form && !window.confirm(form.dataset.confirm)) event.preventDefault();
  });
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
