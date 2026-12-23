# htmx patterns

What we do with htmx 2 and Go's `html/template`, to copy into other
projects. The snippets are cut down and renamed, and have not been run
as they stand. The files named beside them have the real thing, in
`cmd/samskipnad/`.

Three rules hold the rest up:

1. The server draws every state. A page works as plain links and forms
   first, and htmx makes it smoother.
2. One region per page, and every answer is that region as it now
   stands. No bookkeeping about which small part changed.
3. What someone has typed is never lost.

The snippets share these helpers:

```go
func hx(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}
```

## 1. A form without JavaScript, then with

The same address takes both. A browser on its own gets a redirect;
htmx gets the page, and picks its region out of it with `hx-select`.

```go
func (a *App) answer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := a.save(id, r.FormValue("status"))
	if !hx(r) {
		to := "/event/" + url.PathEscape(id)
		if err != nil {
			to += "?err=" + url.QueryEscape(err.Error())
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	render(w, "event", a.eventPage(id, err))
}
```

```html
<div id="event">
<form method="post" action="/event/{{.ID}}"
  hx-post="/event/{{.ID}}" hx-target="#event" hx-select="#event"
  hx-swap="morph:outerHTML" hx-disabled-elt="find button">
  <button name="status" value="yes">Coming</button>
  <button name="status" value="no">Not coming</button>
  {{with .Err}}<p role="status">{{.}}</p>{{end}}
</form>
</div>
```

- Keep `method` and `action` on every form that has `hx-post`. A test
  that reads the templates can hold you to it (`htmx_test.go`).
- What is picked belongs in the address (`/?picked=7`), so a reload
  and a browser without JavaScript show the same.
- A refusal ("the event is full") is a page with status 200 and the
  reason beside the form. htmx does not swap 4xx and 5xx by default.

## 2. Boost

`<main>` boosts what is in it. Links and forms swap `<main>` and move
the address; the header stays.

```html
<main hx-boost="true" hx-target="main" hx-select="main"
  hx-swap="outerHTML show:window:top" hx-indicator=".header"
  hx-disabled-elt="find button">
```

- These attributes are inherited. Anything inside with its own
  `hx-get` or `hx-post` must name its own `hx-target` and
  `hx-select`, or it takes the place of `<main>`.
- Say `hx-boost="false"` on what is no page, or must load whole:
  downloads, `webcal:` links, signing in and out.
- A link to `/page#part` needs `hx-swap="outerHTML show:none"`, or
  `show:window:top` scrolls away from the part again.
- A redirect loses its `#part` under htmx. Send `HX-Location`
  instead (`moveTo` in `product.go`).
- A page shown straight from a POST needs `hx-push-url="false"`.

## 3. Morph, and keeping drafts

Idiomorph changes only what differs, so scroll and keyboard stay put.
It also writes the server's value into a field you are typing in. A
callback stops it: a field that differs from what the server drew is
a draft.

```js
Idiomorph.defaults.callbacks.beforeAttributeUpdated = (name, el) => {
  if (name === "value" && el.value !== el.defaultValue) return false;
};
```

The real rule has more to it: checkboxes, selects, files, and a field
that was just sent, which is no draft any more (`utkast.js`).

Give an `id` to anything that must keep its identity: buttons that
hold the keyboard, and lines in a list you scroll.

We began with `hx-preserve`, which keeps an element exactly as it is.
It suits a video player or a map. On a form it also keeps the old
error and the old buttons, so the draft rule took its place.

## 4. When a request fails

htmx leaves the page as it was on an error, and says nothing. We keep
the first half and add one line, outside every region.

```html
<p id="message" role="alert" hidden></p>
```

```js
const say = (text) => {
  const p = document.getElementById("message");
  p.textContent = text;
  p.hidden = !text;
};
document.addEventListener("htmx:beforeSend", () => say(""));
document.addEventListener("htmx:responseError",
  () => say("That did not work. Try again in a moment."));
for (const lost of ["htmx:sendError", "htmx:timeout"]) {
  document.addEventListener(lost,
    () => say("No answer. Check your connection."));
}
```

- We do not use `HX-Retarget`. The server can only send it when it
  answers, and the errors that hurt come from a proxy or a lost line.
- Set a `timeout` in `htmx-config`; the default waits for ever. Give
  forms with files a longer one with `hx-request`.
- Fetches the page makes by itself are marked `data-quiet`. They fail
  without a word and try again (`data-stille` in `melding.js`).

## 5. When the sign-in is gone

htmx follows a redirect by itself and would put the sign-in page
inside your page. Decide in one function what a stranger gets:

```go
func toSignIn(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("X-Background") != "":
		w.WriteHeader(http.StatusUnauthorized) // leave the page be
	case hx(r):
		w.Header().Set("HX-Redirect", "/signin")
	default:
		http.Redirect(w, r, "/signin", http.StatusSeeOther)
	}
}
```

`X-Background` is ours: set it in `htmx:configRequest` for `data-quiet`
elements. Check it before any page that strangers may see too, or a
background fetch swaps that page in (`signedout.go`, `guard.go`).

## 6. Buttons, order and waiting

```html
<form hx-post="/answer" hx-target="#week" hx-select="#week"
  hx-disabled-elt="find button" hx-sync="#week:queue last"
  hx-indicator="#week" hx-confirm="Sure?" method="post"
  action="/answer">
```

- `hx-disabled-elt`: two presses are one.
- `hx-sync="#region:queue last"`: press three rows quickly, and the
  last one wins. Everything that swaps a region syncs on it.
- `hx-indicator`: what gets the class `htmx-request` meanwhile. Fade
  it in with a delay (`transition: opacity .15s .2s`), so a quick
  answer does not flicker.
- `hx-confirm` opens the browser's dialog. Listen for `htmx:confirm`,
  call `preventDefault()`, and let the button itself ask; the second
  press calls `issueRequest(true)` (`stadfest.js`).

## 7. Out of band

When one answer must also change something outside its region, send
that along with `hx-swap-oob`. Draw it from the same template in both
places, with a flag.

```html
{{define "latest"}}<span id="latest"
  {{if .Along}}hx-swap-oob="true"{{end}}>{{.Last}}</span>{{end}}

{{define "lines"}}{{if .Along}}{{template "latest" .}}{{end}}
<div id="lines">{{range .Lines}}<p>{{.}}</p>{{end}}</div>{{end}}
```

```go
func (a *App) lines(w http.ResponseWriter, r *http.Request) {
	d := a.chat(r.PathValue("id"))
	d.Along = true // false when the whole page is drawn
	render(w, "lines", d)
}
```

We use it in one place, a phone's chat row. With several, make the
region bigger instead: then nothing can be forgotten.

## 8. Live: say that it changed, then fetch

One stream per page (server-sent events) carries names and numbers,
never content. The page then asks for its region again, with the
reader's own rights. There is one way to draw a thing, and nothing
private in the stream.

```go
func (a *App) live(w http.ResponseWriter, r *http.Request) {
	news, stop := a.store.Watch() // a channel that rings on change
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	out := http.NewResponseController(w)
	last := lastSeen(r) // Last-Event-ID, else ?after=
	for {
		names, newest := a.changedFor(r, last)
		last = newest
		for _, n := range names {
			fmt.Fprintf(w, "event: %s\nid: %d\ndata: \n\n", n, last)
		}
		if out.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-news:
		case <-time.After(25 * time.Second):
			fmt.Fprint(w, ":\n\n") // keeps proxies from hanging up
		}
	}
}
```

```html
<body hx-ext="morph, sse" sse-connect="/live?after={{.Seq}}">
...
<div id="week">
  <div hidden data-quiet hx-get="/" hx-trigger="sse:week delay:100ms"
    hx-target="#week" hx-select="#week" hx-swap="morph:outerHTML"
    hx-sync="#week:abort"></div>
  ...
</div>
```

- Put the trigger on a small element inside the region. On the region
  itself, its attributes are inherited by every link and form in it.
- `hx-sync="…:abort"`: someone pressing a button goes first.
- Number every change. The browser sends the last one it heard when
  it connects again, and the server says what it missed.
- Draw the number into the region too. A page can then ignore news it
  already shows, and notice when it was old on arrival (`nytt.js`).
- Check the sign-in again on every round; a stream outlives it.
- Wait a moment before sending, so ten changes are one fetch.
- Over HTTP/1.1 a browser has six connections per address, and each
  tab holds one. Use HTTP/2 in front.

The real one is `live.go`, with its tests in `live_test.go`.

## 9. Fetch ahead

The preload extension only helps if the browser may keep the answer.
Without `Cache-Control` it fetches everything twice.

```go
if r.Header.Get("HX-Preloaded") == "true" {
	w.Header().Set("Cache-Control", "private, max-age=3")
	w.Header().Set("Vary", "HX-Boosted, X-Background, X-State")
}
```

```js
let sent = 0;
document.addEventListener("htmx:configRequest", (e) => {
  if (e.detail.verb !== "get") sent++;
  e.detail.headers["X-State"] = String(sent);
});
```

`X-State` is ours, and changes with every form sent. Without it, a
page fetched just before you saved is shown just after, as it was. We
met that one: new recovery codes, and a page saying there were none.

Playwright's WebKit has no cache in its normal contexts. Use
`launchPersistentContext` to test this.

## 10. More as you scroll

```html
<a href="/chat?n=100" hx-get="/chat?n=100" hx-target="#chat"
  hx-select="#chat" hx-swap="morph:outerHTML"
  hx-trigger="click, intersect once root:.scroller">Older</a>
```

- It is a link first, so it works without JavaScript.
- Give the link and any headings above the lines
  `overflow-anchor: none`. Otherwise the browser holds on to them, the
  link stays in view, and it loads everything there is.

## 11. Nothing kept after sign-out

```html
<meta name="htmx-config" content='{"historyCacheSize":0,
  "historyRestoreAsHxRequest":false,"timeout":20000}'>
```

htmx keeps whole pages in the browser for the Back button, and they
stay there after signing out. With size 0, Back asks the server.

## Left out, and why

- **`HX-Retarget`, `HX-Reswap`, the response-targets extension:** a
  refusal is part of the region, and other errors get the line in 4.
- **`hx-preserve`:** the draft rule in 3 does it field by field.
- **`HX-Trigger` events from the server:** one region per answer
  leaves nothing to tell the rest of the page.
- **Polling (`every 3s`):** replaced by the stream. Still the right
  choice where a stream cannot get through a proxy.
- **`sse-swap`, HTML in the stream:** the server would have to draw
  for each reader, and check rights in a second place.
- **WebSockets:** forms already carry everything the other way.
- **View transitions:** not tried. Morph already makes small changes
  small, and a whole page should just be there.
- **`hx-vals='js:…'`, `hx-on`, hyperscript:** script belongs in a
  file. The one exception is a filter in `hx-trigger`.
- **Checking fields as you type:** the browser's own `required` and
  `type` do it, and the server says the rest once.
- **`hx-push-url` on every small swap:** only what is worth coming
  back to gets an address.

## Before you ship

- Turn JavaScript off, and send every form.
- Answer 502 to a fetch and to a form. Is the page still there, with
  what you had typed?
- Clear the cookie and press something. Then wait for a background
  fetch.
- Press three things quickly.
- Open two browsers, type in one and save in the other.
- Test in WebKit and Firefox. Scrolling and caching differ.
