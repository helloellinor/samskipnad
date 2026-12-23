// What cannot be undone takes two presses, after kjernekraft's
// stadfest.js. The words are htmx's own attribute, on the form:
//
//   <form hx-post="…" hx-confirm="Take it off?">
//
// htmx would open the browser's dialog. Here the button itself asks:
// the first press turns its words into the question, the second goes
// through. A press anywhere else, Escape, or leaving the button puts
// the words back.
(() => {
  let open = null; // { button, words, label }

  function close() {
    if (!open) return;
    const { button, words, label } = open;
    open = null;
    button.textContent = words;
    if (label === null) button.removeAttribute("aria-label");
    else button.setAttribute("aria-label", label);
    button.removeAttribute("data-spor");
  }

  function ask(button, question) {
    close();
    open = { button, words: button.textContent,
      label: button.getAttribute("aria-label") };
    button.textContent = question;
    button.setAttribute("aria-label", question);
    button.setAttribute("data-spor", "");
  }

  document.addEventListener("htmx:confirm", (e) => {
    const question = e.detail.question;
    if (!question) return;
    const elt = e.detail.elt; // a form, or a button that posts itself
    const button = elt.matches("button") ? elt
      : e.detail.triggeringEvent?.submitter;
    if (!button) return; // then the browser asks
    e.preventDefault();
    if (open?.button === button) {
      close();
      e.detail.issueRequest(true);
    } else {
      ask(button, question);
    }
  });
  document.addEventListener("pointerdown", (e) => {
    if (open && !open.button.contains(e.target)) close();
  });
  document.addEventListener("focusout", (e) => {
    if (open?.button === e.target) close();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") close();
  });
})();
