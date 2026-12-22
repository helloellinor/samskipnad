// Passkeys for Samskipnad, made and used the way Gehør does it
// (gehoer/web/account.js). The server side is passkey.go.
//
// Three things on a page use it, by attribute, so the templates carry
// no script:
//
//   <form data-passkey="new">       joining or starting a group: the
//                                   form's "name" becomes a person
//                                   with a passkey, then the form is
//                                   sent as usual
//   <button data-passkey="signin">  sign in with a passkey you have
//   <button data-passkey="add">     one more passkey for you
//
// What went wrong is written in plain words in the nearest .fylgja (the
// form's, or the header's), or in #passkeysvar (say, below).
// A browser without passkeys sends the form as it is, and is then known
// by its cookie alone.
(() => {
  const b64 = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf)))
    .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const fromB64 = (s) => Uint8Array.from(
    atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
  const text = new TextEncoder(), untext = new TextDecoder();

  const supported = () =>
    !!window.PublicKeyCredential && !!navigator.credentials?.create;

  // The page's form token (guard.go), sent with every post. Signing in
  // changes it: the server hands the new one back, and it goes into
  // the page's forms too, so a form sent right after still counts.
  const meta = () => document.querySelector('meta[name="csrf"]');
  function newToken(t) {
    if (!t) return;
    if (meta()) meta().content = t;
    for (const f of document.querySelectorAll('input[name="csrf"]')) {
      f.value = t;
    }
  }

  // htmx sends the token as a header too, so the guard finds it
  // without reading a form's body: a file that is too large then
  // reaches the page that says so, and not "too old".
  document.addEventListener("htmx:configRequest", (e) => {
    const t = meta()?.content;
    if (t) e.detail.headers["X-CSRF-Token"] = t;
  });

  async function post(path, body) {
    const res = await fetch(path, { method: "POST",
      headers: { "Content-Type": "application/json",
        "X-CSRF-Token": meta()?.content ?? "" },
      body: JSON.stringify(body ?? {}), credentials: "same-origin" });
    if (!res.ok) {
      // the server's own words are written for people (passkey.go)
      const err = new Error((await res.text()).trim());
      err.plain = true;
      throw err;
    }
    newToken(res.headers.get("X-CSRF-Token"));
    return res.status === 204 ? null : res.json();
  }

  // make makes a passkey: for a new person by this name, or, signed in,
  // one more for you.
  async function make(name) {
    const c = await post("/passkey/challenge");
    name = name || c.name;
    const cred = await navigator.credentials.create({ publicKey: {
      challenge: fromB64(c.challenge),
      rp: { id: c.rp, name: "Samskipnad" },
      user: { id: text.encode(c.user), name, displayName: name },
      pubKeyCredParams: [-7, -8, -257].map((alg) =>
        ({ type: "public-key", alg })),
      authenticatorSelection: { residentKey: "required",
        requireResidentKey: true, userVerification: "preferred" },
      timeout: 120000,
    } });
    const r = cred?.response;
    if (!r?.getPublicKey || !r.getPublicKey()) {
      throw Object.assign(
        new Error("This browser can't hand over a passkey."),
        { plain: true });
    }
    await post("/passkey/new", { name, user: c.user, id: cred.id,
      key: b64(r.getPublicKey()), alg: r.getPublicKeyAlgorithm(),
      clientDataJSON: b64(r.clientDataJSON) });
  }

  async function signIn() {
    const c = await post("/passkey/challenge");
    const cred = await navigator.credentials.get({ publicKey: {
      challenge: fromB64(c.challenge), rpId: c.rp,
      userVerification: "preferred", timeout: 120000 } });
    const r = cred.response;
    await post("/passkey/signin", { id: cred.id,
      user: r.userHandle ? untext.decode(r.userHandle) : "",
      clientDataJSON: b64(r.clientDataJSON),
      authenticatorData: b64(r.authenticatorData),
      signature: b64(r.signature) });
  }

  // say writes msg where the person is looking: under the sentence of
  // the form, under the header's button, or in #passkeysvar. A page
  // with none of those gets one after the button, never silence.
  function say(el, msg) {
    let out = el.closest("form, .auth-controls")?.querySelector(".fylgja")
      ?? document.getElementById("passkeysvar");
    if (!out) {
      out = document.createElement("p");
      out.className = "fylgja";
      out.setAttribute("role", "status");
      el.insertAdjacentElement("afterend", out);
    }
    out.textContent = msg;
    out.classList.toggle("gale", !!msg);
  }

  // What the browser's refusals mean to a person. A browser offers a
  // passkey only at the address it was made at, and says the same
  // ("not allowed") when there is none here as when the person
  // stopped; so signing in says both.
  function words(err, doing) {
    if (err.name === "NotAllowedError") {
      if (doing !== "chosen") return "No passkey was " + doing + ".";
      return "No passkey for this site was found, or none was " +
        "chosen. A passkey works only at the address where it was " +
        "made. If you made yours somewhere else, make a new one here.";
    }
    if (err.name === "SecurityError") {
      return "Passkeys need this site's own name, over HTTPS.";
    }
    if (err.name === "InvalidStateError") {
      return "This device already has a passkey for you.";
    }
    if (err.plain && err.message) return err.message;
    return "That did not work. Check your connection and try again.";
  }

  async function run(el, work, doing) {
    const button = el.matches("button") ? el
      : el.querySelector("button:not([type=button])");
    if (button?.disabled) return;
    if (button) button.disabled = true;
    say(el, "");
    try {
      await work();
      return true;
    } catch (err) {
      say(el, words(err, doing));
      return false;
    } finally {
      if (button) button.disabled = false;
    }
  }

  document.addEventListener("submit", async (e) => {
    const form = e.target;
    if (form.dataset.passkey !== "new" || !supported()) return;
    e.preventDefault();
    const name = form.elements.name?.value.trim() ?? "";
    if (await run(form, () => make(name), "made")) form.submit();
  });

  document.addEventListener("click", async (e) => {
    const el = e.target.closest("[data-passkey]");
    if (!el || el.matches("form")) return;
    if (!supported()) {
      say(el, "This browser has no passkeys.");
      return;
    }
    if (el.dataset.passkey === "signin") {
      if (await run(el, signIn, "chosen")) location.href = "/";
    } else if (el.dataset.passkey === "add") {
      if (await run(el, () => make(""), "made")) location.reload();
    }
  });
})();
