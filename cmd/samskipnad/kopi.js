// The Copy button beside a link you hand on (an invite, a calendar).
//
//   <input readonly value="https://…">
//   <button type="button" class="btn" data-kopi>Copy</button>
//
// It copies the field before it and says "Copied" for a moment. Where
// the browser keeps the clipboard shut (plain http), it selects the
// field instead, ready for the keyboard or the phone's own menu.
(() => {
  document.addEventListener("click", async (e) => {
    const b = e.target.closest?.("[data-kopi]");
    const field = b?.previousElementSibling;
    if (!field) return;
    try {
      await navigator.clipboard.writeText(field.value);
    } catch {
      field.focus();
      field.select();
      return;
    }
    // The width is held, so the row does not jump with the word.
    b.style.minWidth = `${b.offsetWidth}px`;
    b.textContent = "Copied";
    clearTimeout(b.kopitid);
    b.kopitid = setTimeout(() => {
      b.textContent = "Copy";
      b.style.minWidth = "";
    }, 1500);
  });
})();
