// While a request is on its way. htmx shuts the buttons
// (hx-disabled-elt) and marks what waits (.htmx-request); this adds
// what it has no attribute for:
//
//   - The button you pressed says so at once ([data-ventar] in
//     ruter.css), before the server has answered.
//   - The keyboard stays where it was: a button that is shut and
//     opened again, or drawn anew, loses the focus in some browsers.
//   - A file on its way fills the form's <progress>.
(() => {
  const waits = "data-ventar";
  let focus = "";

  document.addEventListener("htmx:beforeRequest", (e) => {
    const by = e.detail.requestConfig.triggeringEvent?.submitter;
    if (!by) return;
    by.setAttribute(waits, "");
    focus = document.activeElement === by ? by.id : "";
  });
  document.addEventListener("htmx:afterRequest", () => {
    document.querySelectorAll(`[${waits}]`)
      .forEach((b) => b.removeAttribute(waits));
    document.querySelectorAll("progress.sending")
      .forEach((p) => { p.hidden = true; p.value = 0; });
  });
  function refocus() {
    const id = focus;
    focus = "";
    if (!id || document.activeElement !== document.body) return;
    document.getElementById(id)?.focus({ preventScroll: true });
  }
  document.addEventListener("htmx:afterSettle", refocus);
  document.addEventListener("htmx:responseError", refocus);
  document.addEventListener("htmx:sendError", refocus);

  // The answer coming back has a progress too, far smaller; the line
  // only ever grows.
  document.addEventListener("htmx:xhr:progress", (e) => {
    const p = e.target.querySelector?.("progress.sending");
    if (!p || !e.detail.lengthComputable) return;
    p.hidden = false;
    p.value = Math.max(p.value, e.detail.loaded / e.detail.total);
  });
})();
