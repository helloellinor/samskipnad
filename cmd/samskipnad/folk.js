// A list of people that was opened stays open when its part of the
// page is drawn again: an answer given, or the next tab (folk.go).
(() => {
  const lists = "details.folkefald";
  let open = false;
  document.addEventListener("htmx:beforeSwap", (e) => {
    open = !!e.detail.target?.querySelector?.(`#lister ${lists}[open]`) ||
      !!e.detail.target?.closest?.("#lister")
        ?.querySelector(`${lists}[open]`);
  });
  document.addEventListener("htmx:afterSwap", () => {
    if (!open) return;
    open = false;
    document.querySelectorAll(`#lister ${lists}`)
      .forEach((d) => { d.open = true; });
  });
})();
