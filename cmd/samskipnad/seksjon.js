// Which header link you are under, for pages below a section.
//
// kjernekraft's sideskift.js marks the header link whose address is
// exactly the page's, after every htmx page change, and ljosband.js
// lays the glow under that link. kjernekraft's pages are flat, so that
// is enough there. Here a group (/g/…) belongs under "Groups" and an
// event (/e/…) under your week: no link has those addresses, so the
// mark went, and the glow with it.
//
// A header link names the addresses that belong to it:
//
//   <a href="/groups" data-seksjon="/g/">
//
// and this marks it when the page is one of them. It runs after
// sideskift.js (that one listens on <body>, this on the document, so
// this comes later in the same event), and before ljosband.js measures,
// which waits a frame.
(() => {
  function mark() {
    const here = location.pathname;
    for (const a of document.querySelectorAll(".header [data-seksjon]")) {
      const mine = a.dataset.seksjon.split(" ")
        .some((p) => p && here.startsWith(p));
      if (mine) a.setAttribute("aria-current", "page");
      else if (a.getAttribute("href") !== here) {
        a.removeAttribute("aria-current");
      }
    }
  }
  document.addEventListener("htmx:afterSwap", (e) => {
    if (e.detail?.boosted !== false) mark();
  });
  document.addEventListener("htmx:historyRestore", mark);
})();
