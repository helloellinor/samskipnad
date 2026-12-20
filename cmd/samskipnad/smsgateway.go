package main

// The ways a text reaches a phone. Each is a Gateway; nothing else in
// Samskipnad knows which one runs. All of them talk to the outbox
// the same way (sms.go):
//
//	SMS.Next     texts to send, within the rate limit and the cap
//	SMS.Report   what became of one: sent, delivered, failed
//	SMS.Receive  a text that came in
//
// phoneGateway is the spare Android phone, which dials out to us
// over HTTPS (docs/sms-gateway.md is its whole contract). fakeGateway
// is for tests and -dev: it "sends" everything at once and keeps it
// for the outbox page. Twilio or a Norwegian aggregator would be a
// third: Run posts each text to its API, and Routes adds the
// webhooks it calls with replies and delivery reports.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Gateway interface {
	// Routes adds the gateway's own HTTP endpoints, if it has any.
	Routes(mux *http.ServeMux)
	// Run carries texts until ctx is done. A gateway that is
	// fetched from has nothing to do here but wait.
	Run(ctx context.Context)
}

// smsAPIPrefix is where the phone talks to us. The guard lets it
// through without a form token: the phone has no cookie, only its
// own token, which a browser cannot send to another site unasked.
const smsAPIPrefix = "/api/sms/v1/"

// The long poll: how long the phone may ask us to wait, and how
// many texts it gets at once.
const (
	pollDefault = 30 * time.Second
	pollMax     = 60 * time.Second
	takeDefault = 10
	takeMax     = 50
)

// ---------- device tokens ----------

// tokenHash is how a device token is kept: never the token itself.
func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// AddDevice makes a token for a gateway phone called name. The token
// is shown once; only its hash is kept.
func (x *SMS) AddDevice(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/ ") {
		return "", errors.New("a device needs a name without " +
			"spaces or slashes")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := "sgw_" + base64.RawURLEncoding.EncodeToString(b)
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, d := range x.devices {
		if d == name {
			return "", errors.New("there is a device " + name +
				" already")
		}
	}
	return tok, x.write(smsRec{Kind: "device", Device: name,
		Hash: tokenHash(tok)})
}

// device is the gateway phone a request is from, by its token.
func (x *SMS) device(r R) (string, bool) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"),
		"Bearer ")
	if !ok || tok == "" {
		return "", false
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	name, ok := x.devices[tokenHash(tok)]
	return name, ok
}

// Seen is when each device last asked for texts.
func (x *SMS) Seen() map[string]time.Time {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]time.Time{}
	for _, d := range x.devices {
		out[d] = x.seen[d]
	}
	return out
}

// ---------- the phone ----------

type phoneGateway struct{ x *SMS }

func (g phoneGateway) Run(ctx context.Context) { <-ctx.Done() }

func (g phoneGateway) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+smsAPIPrefix+"outbox", g.outbox)
	mux.HandleFunc("POST "+smsAPIPrefix+"outbox/{id}/status", g.status)
	mux.HandleFunc("POST "+smsAPIPrefix+"inbox", g.inbox)
}

func apiError(w W, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// auth finds the device, or answers 401.
func (g phoneGateway) auth(w W, r R) (string, bool) {
	d, ok := g.x.device(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="sms"`)
		apiError(w, http.StatusUnauthorized, "unknown device token")
	}
	return d, ok
}

// outbox: GET /api/sms/v1/outbox?wait=30&max=10. Waits until there
// is something to send, or `wait` seconds, then answers
// {"messages": [...]}, which may be empty.
func (g phoneGateway) outbox(w W, r R) {
	d, ok := g.auth(w, r)
	if !ok {
		return
	}
	wait := pollDefault
	if s := r.FormValue("wait"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest,
				"wait is whole seconds")
			return
		}
		wait = min(time.Duration(n)*time.Second, pollMax)
	}
	max := takeDefault
	if s := r.FormValue("max"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			apiError(w, http.StatusBadRequest,
				"max is a whole number from 1")
			return
		}
		max = min(n, takeMax)
	}
	out := g.x.Next(d, max, wait, r.Context().Done())
	if out == nil {
		out = []OutSMS{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, "", map[string]any{"messages": out})
}

// status: POST /api/sms/v1/outbox/{id}/status with
// {"status": "sent"|"delivered"|"failed", "error": "..."}.
func (g phoneGateway) status(w W, r R) {
	d, ok := g.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	in := http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(in).Decode(&body); err != nil {
		apiError(w, http.StatusBadRequest, "not JSON: "+err.Error())
		return
	}
	err := g.x.Report(d, r.PathValue("id"), body.Status, body.Error)
	switch {
	case errors.Is(err, errNoText):
		apiError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errBadState):
		apiError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		apiError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeJSON(w, "", struct{}{})
	}
}

// inbox: POST /api/sms/v1/inbox with
// {"id": "...", "from": "+47...", "text": "...", "receivedAt": "..."}.
// Answers {"duplicate": false}, or true when this id came before.
func (g phoneGateway) inbox(w W, r R) {
	d, ok := g.auth(w, r)
	if !ok {
		return
	}
	var in InSMS
	body := http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		apiError(w, http.StatusBadRequest, "not JSON: "+err.Error())
		return
	}
	if strings.TrimSpace(in.ID) == "" || len(in.ID) > 200 {
		apiError(w, http.StatusBadRequest,
			"id is needed, at most 200 characters")
		return
	}
	dup, err := g.x.Receive(d, in)
	if err != nil {
		apiError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, "", map[string]bool{"duplicate": dup})
}

// openTexts sets up texts for main: the journal beside the log, the
// limits, and the gateway mode names. With addDevice it only makes
// that device's token and prints it.
func openTexts(s *Store, logPath, mode, rate string, dayCap int,
	addDevice string) (*SMS, Gateway, error) {
	journal := ""
	if logPath != "" {
		journal = logPath + smsJournal
	}
	if addDevice != "" {
		if journal == "" {
			return nil, nil, errors.New(
				"-sms-add-device needs -log, to keep it")
		}
		x, err := openSMS(s, journal)
		if err != nil {
			return nil, nil, err
		}
		tok, err := x.AddDevice(addDevice)
		if err != nil {
			return nil, nil, err
		}
		fmt.Printf("Token for %s (shown once; type it into the "+
			"gateway app):\n\n\t%s\n", addDevice, tok)
		return nil, nil, nil
	}
	if mode == "" {
		return nil, nil, nil
	}
	x, err := openSMS(s, journal)
	if err != nil {
		return nil, nil, err
	}
	x.DayCap = dayCap
	if rate != "" {
		n, per, ok := strings.Cut(rate, "/")
		x.Rate, err = strconv.Atoi(n)
		if err == nil && ok {
			x.Window, err = time.ParseDuration(per)
		}
		if err != nil || !ok || x.Rate < 0 || x.Window <= 0 {
			return nil, nil, fmt.Errorf(
				"-sms-rate %q: give it as 30/30m", rate)
		}
	}
	switch mode {
	case "phone":
		return x, phoneGateway{x}, nil
	case "fake":
		return x, &fakeGateway{x: x}, nil
	}
	return nil, nil, fmt.Errorf("-sms %q: phone, fake or nothing", mode)
}

// ---------- the fake ----------

// fakeGateway sends every text the moment it may, and keeps it.
type fakeGateway struct {
	x    *SMS
	mu   sync.Mutex
	sent []OutSMS
}

const fakeDevice = "fake"

func (f *fakeGateway) Routes(*http.ServeMux) {}

func (f *fakeGateway) Run(ctx context.Context) {
	for ctx.Err() == nil {
		f.deliver(f.x.Next(fakeDevice, takeMax, pollMax, ctx.Done()))
	}
}

// step sends what may go now, without waiting: for tests.
func (f *fakeGateway) step() []OutSMS {
	out, _ := f.x.take(fakeDevice, takeMax)
	f.deliver(out)
	return out
}

func (f *fakeGateway) deliver(out []OutSMS) {
	for _, o := range out {
		f.x.Report(fakeDevice, o.ID, smsSent, "")
		f.x.Report(fakeDevice, o.ID, smsDelivered, "")
	}
	f.mu.Lock()
	f.sent = append(f.sent, out...)
	f.mu.Unlock()
}
