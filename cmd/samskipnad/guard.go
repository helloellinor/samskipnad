package main

// The guard stands in front of every route. A form, or any request
// that changes something, is let through only if it was sent from one
// of this site's own pages (cross-site request forgery: another site
// cannot make your browser answer, join or sign out for you).
//
// Two checks, both needed:
//
//   - The browser's word. Browsers say where a request comes from
//     (Sec-Fetch-Site, and Origin before that); anything from another
//     site is refused. This is all someone not signed in has, since
//     nothing about them is kept.
//   - A token. Each page carries one (Sessions.Token): a hidden field
//     in every form, a <meta> for passkey.js, which sends it as a
//     header. It is the sign-in cookie signed once more, so another
//     site cannot know it, and it changes when the person is signed
//     out everywhere.
//
// The guard also sends a few headers on every answer: pages may only
// be framed by this site (a hidden frame cannot trick a click), links
// out say nothing of the page they came from (calendar and invite
// links hold secrets), and a file is never read as another type.

import (
	"crypto/hmac"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

// The token's names: the form field, the header and the <meta>.
const (
	tokenField  = "csrf"
	tokenHeader = "X-CSRF-Token"
)

// matrixAppPrefix is where the homeserver talks to the application
// service (Matrix's own paths, not ours to name).
const matrixAppPrefix = "/_matrix/app/"

const tooOld = "This page is too old to send from. " +
	"Load it again and try once more."

type Guard struct {
	ses    *Sessions
	origin string // the -origin flag; "" = the host asked for
	next   http.Handler
}

func (g *Guard) ServeHTTP(w W, r R) {
	h := w.Header()
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("Content-Security-Policy", "frame-ancestors 'self'")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get(backgroundHeader) != "" && g.ses.Who(r) == "" {
		// A page that asks for itself again. Some addresses have
		// something for a stranger too, and that is another page.
		toSignIn(w, r)
		return
	}
	switch {
	case r.Method == http.MethodGet, r.Method == http.MethodHead,
		r.Method == http.MethodOptions,
		// The homeserver's pushes (appservice.go): no browser and no
		// cookie, only its hs_token, which the handler checks. A
		// browser cannot send that header to another site unasked.
		strings.HasPrefix(r.URL.Path, matrixAppPrefix),
		// The SMS gateway phone (smsgateway.go): the same, with
		// its device token.
		strings.HasPrefix(r.URL.Path, smsAPIPrefix):
		g.next.ServeHTTP(w, r)
		return
	}
	// A file too large, from a form sent without script (no token
	// header): its token is in a body the guard will not read whole,
	// so say what is wrong here. Nothing is changed by saying it.
	// Pages with htmx send the header, and the handler says it on
	// the page itself.
	if r.Header.Get(tokenHeader) == "" && hasFile(r) &&
		r.ContentLength > maxUpload {
		http.Error(w, fileTooBig, http.StatusRequestEntityTooLarge)
		return
	}
	why := g.refuse(w, r)
	if why == wrongToken && hx(r) && g.ses.Who(r) == "" {
		// The page was drawn for someone signed in, and the sign-in
		// has run out since: the way in, not a page that is too old.
		toSignIn(w, r)
		return
	}
	if why != "" {
		log.Printf("refused %s %s: %s", r.Method, r.URL.Path, why)
		http.Error(w, tooOld, http.StatusForbidden)
		return
	}
	g.next.ServeHTTP(w, r)
}

// refuse says why a request may not change anything, or "".
func (g *Guard) refuse(w W, r R) string {
	if !g.sameSite(r) {
		return "sent from another site"
	}
	sent := r.Header.Get(tokenHeader)
	if sent == "" {
		if hasFile(r) {
			// A paper: read here with the handler's own limits
			// (eventpage.go); the handler then finds it read.
			r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
			r.ParseMultipartForm(1 << 20)
		}
		sent = r.PostFormValue(tokenField)
	}
	want := g.ses.Token(r)
	if !hmac.Equal([]byte(sent), []byte(want)) {
		return wrongToken
	}
	return ""
}

const wrongToken = "no token, or the wrong one"

// maxUpload is the largest body a form with a file may send: the file
// (a paper or a poster, 10 MB) and the form around it.
const maxUpload = maxPaper + 1<<20

const fileTooBig = "That file is bigger than 10 MB. " +
	"Go back and choose a smaller one."

// hasFile: the request is a form that may carry a file.
func hasFile(r R) bool {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return ct == "multipart/form-data"
}

// sameSite is the browser's word that a request came from this site.
// A browser too old to say either is let through here; the token
// still holds for anyone signed in.
func (g *Guard) sameSite(r R) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none": // "none": typed, or a bookmark
		return true
	case "":
	default: // cross-site, or same-site from a neighbouring host
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	if g.origin != "" {
		return o == g.origin
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}
