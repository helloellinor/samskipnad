// What to say when a request comes to nothing. htmx leaves the page as
// it was; this says why, in the line at the foot of the window
// (#melding), until the next thing you do.
//
// What a page fetches by itself is marked data-stille ("quiet"). It
// fails without a word and tries again, and it tells the server so
// (X-Background, signedout.go).
(() => {
  const line = () => document.getElementById("melding");
  const quiet = (e) => !!e.detail.elt?.matches?.("[data-stille]");

  function say(text) {
    const p = line();
    if (!p) return;
    p.textContent = text;
    p.hidden = !text;
  }

  // The server's own words, where it wrote some for people (guard.go).
  // A proxy in front of it may answer too, and is not worth quoting.
  function words(xhr) {
    if (xhr.status === 403 || xhr.status === 413) {
      const own = xhr.responseText.trim();
      if (own && own.length < 200 && !own.startsWith("<")) return own;
    }
    if (xhr.status === 404) return "That is not here any more.";
    return "That did not work. Try again in a moment.";
  }

  document.addEventListener("htmx:configRequest", (e) => {
    if (quiet(e)) e.detail.headers["X-Background"] = "1";
  });
  document.addEventListener("htmx:beforeSend", (e) => {
    if (!quiet(e)) say("");
  });
  document.addEventListener("htmx:responseError", (e) => {
    if (!quiet(e)) say(words(e.detail.xhr));
  });
  for (const lost of ["htmx:sendError", "htmx:timeout"]) {
    document.addEventListener(lost, (e) => {
      if (!quiet(e)) say("No answer. Check your connection and try again.");
    });
  }
  // Back and forward ask the server; if it cannot answer, the browser
  // says so better than an old page under a new address would.
  document.addEventListener("htmx:historyCacheMissLoadError",
    () => location.reload());

  // Nothing of a page is kept in the browser. htmx before 2.0.5 kept
  // whole pages, names and all, also after signing out.
  try {
    localStorage.removeItem("htmx-history-cache");
  } catch { /* storage is shut: then nothing was kept */ }
  // The browser itself may bring back a page it had in memory, from
  // before you signed out. Ask for it anew.
  addEventListener("pageshow", (e) => {
    if (e.persisted) location.reload();
  });
})();
