// Drafts. A region is drawn again by changing what differs in it
// (idiomorph, hx-swap="morph:outerHTML"), so scroll and keyboard stay
// where they are. The server does not know what you have typed and
// not sent, or which lists you opened. This keeps both:
//
//   - A field you changed keeps what you wrote, whatever the server
//     drew in it.
//   - Fields you have just sent are the server's again: a message sent
//     empties its field. What you typed after you pressed is a draft.
//   - A list of people you opened stays open (folk.go).
(() => {
  const isField = (n) =>
    n.matches?.("input, textarea, select") && n.type !== "hidden";

  // What the server drew in a field, and what is in it now.
  const now = (f) => f.type === "checkbox" || f.type === "radio"
    ? String(f.checked) : f.value;
  function drawn(f) {
    if (f.type === "checkbox" || f.type === "radio") {
      return String(f.defaultChecked);
    }
    if (f.tagName !== "SELECT") return f.defaultValue;
    const o = [...f.options].find((o) => o.defaultSelected) ??
      f.options[0];
    return o?.value ?? "";
  }

  const sent = new WeakMap(); // field -> what was in it when sent
  const keep = new WeakSet(); // fields being drawn that hold a draft

  document.addEventListener("htmx:beforeRequest", (e) => {
    const form = e.detail.elt;
    if (form.tagName !== "FORM") return;
    for (const f of form.elements) if (isField(f)) sent.set(f, now(f));
  });
  // Refused or lost: then nothing was sent, and it is a draft still.
  for (const lost of ["htmx:responseError", "htmx:sendError",
    "htmx:sendAbort", "htmx:timeout"]) {
    document.addEventListener(lost, (e) => {
      for (const f of e.detail.elt?.elements ?? []) sent.delete(f);
    });
  }

  // Drawn because the page asked by itself (live.go), while you may be
  // in the middle of sending: what is sent is a draft until its own
  // answer comes, and a button that asks or waits is left alone.
  let byItself = false;
  document.addEventListener("htmx:beforeSwap", (e) => {
    byItself = !!e.detail.requestConfig?.elt.matches("[data-stille]");
  });
  const busy = "[data-spor], [data-ventar], [data-disabled-by-htmx]";

  const draws = Idiomorph.defaults.callbacks;
  draws.beforeNodeMorphed = (old, next) => {
    if (byItself && old.matches?.(busy)) return false;
    if (!isField(old)) return;
    if (byItself) {
      keep.delete(old);
      if (now(old) !== drawn(old) && now(old) !== now(next)) keep.add(old);
      return;
    }
    keep.delete(old);
    if (old.type === "file") {
      if (sent.has(old)) old.value = "";
    } else if (now(old) !== drawn(old) && now(old) !== now(next) &&
        sent.get(old) !== now(old)) {
      keep.add(old);
    }
    sent.delete(old);
  };
  draws.beforeAttributeUpdated = (name, el) => {
    if (name === "open" && el.matches("details")) return false;
    if (name === "value" || name === "checked") return !keep.has(el);
    if (name === "selected") return !keep.has(el.closest("select"));
  };
})();
