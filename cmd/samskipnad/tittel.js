// A title that is its own field (.tittelfelt in ruter.css), after the
// name in Gehør's greeting: you write over it where it stands.
//
//   <h1 class="page-title"><textarea class="tittelfelt" rows="1">
//
// It is a textarea so a long name wraps like any title, and so the
// form sends it. Enter is done, not a new line; Escape puts back what
// was there. Leaving the field is what saves, where a page saves by
// itself (hx-trigger="change").
(() => {
  const field = (e) => e.target.closest?.(".tittelfelt");

  document.addEventListener("keydown", (e) => {
    const f = field(e);
    if (!f || e.isComposing) return;
    if (e.key === "Enter") {
      e.preventDefault();
      f.blur();
    } else if (e.key === "Escape") {
      f.value = f.defaultValue;
      f.blur();
    }
  });

  // Where the browser cannot size a field by its text, this does.
  if (CSS.supports("field-sizing", "content")) return;
  const fit = (f) => {
    f.style.height = "auto";
    f.style.height = `${f.scrollHeight + 2}px`;
  };
  const all = () => document.querySelectorAll(".tittelfelt").forEach(fit);
  document.addEventListener("input", (e) => field(e) && fit(field(e)));
  document.addEventListener("htmx:afterSettle", all);
  addEventListener("resize", all);
  // The wide title font may come after the first measure, and breaks
  // the lines elsewhere.
  addEventListener("load", all);
  document.fonts.addEventListener("loadingdone", all);
  all();
})();
