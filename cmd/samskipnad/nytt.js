// News that came while a page was on its way. A page fetched ahead
// (preload), or asked for just before something changed, is old when it
// arrives, and the news of it was told to the page before.
//
// The stream gives every round of news a number (live.go), and a
// region says which it was drawn after (#nr). If it is behind when it
// lands, it asks for itself again.
(() => {
  let newest = 0;
  // How things stood when a page was asked for: the news heard and the
  // forms sent. The browser uses a page fetched ahead only while that
  // is the same (Vary, in render), so nothing you just changed shows
  // as it was. A form counts before it goes, for the redirect after it.
  let sent = 0;
  document.addEventListener("htmx:configRequest", (e) => {
    if (e.detail.verb !== "get") sent++;
    e.detail.headers["X-Nytt"] = `${newest}.${sent}`;
  });

  document.addEventListener("htmx:sseMessage", (e) => {
    if (e.target.id !== "nytt") return;
    newest = Math.max(newest, Number(e.detail.lastEventId));
  });
  // Asked once per landing: a chat line drawn alone leaves #nr as is.
  // A page loaded whole hears what it missed from the stream itself.
  let seen = document.getElementById("nr");
  let value = seen?.value;
  document.addEventListener("htmx:afterSettle", () => {
    const nr = document.getElementById("nr");
    if (!nr || (nr === seen && nr.value === value)) return;
    [seen, value] = [nr, nr.value];
    if (Number(value) < newest) htmx.trigger("#live", "igjen");
  });
})();
