package main

// Texts, for people with an ordinary phone. Samskipnad keeps an
// outbox; a gateway (smsgateway.go) carries it to the phone network
// and brings texts back. Today the gateway is a spare Android phone
// that fetches from the outbox over HTTPS (docs/sms-gateway.md).
//
// What goes out:
//
//   - one request for consent, when someone puts a number on /you and
//     wants texts. Nothing else goes to that number for that person
//     until the phone answers JA (or START), so nobody can sign up a
//     number they cannot read, as with Matrix accounts (link.go).
//   - each sitting's question, as the bot asks it in Matrix: to the
//     people asked, and to the guardians of children asked, with a
//     short code for the event (T1). At bookings and drop-ins only
//     those who said yes to the series before are asked, as only
//     they are in its Matrix room.
//   - a short answer to each text that came in, and to STOPP and
//     START.
//
// What comes in:
//
//   - STOPP or STOP: no more texts to that number, whoever it belongs
//     to; START turns them back on. One confirmation each, as SMS
//     services in Norway do.
//   - JA, NEI or KANSKJE (or yes, no, maybe: the words a Matrix reply
//     uses, parseAnswer), with the event's code when several are
//     open and a child's name when it is for one of them: an RSVP.
//   - anything else: the event's chat (or the group's), marked SMS.
//   - from a number nobody confirmed: nothing back, nothing changed.
//
// Numbers, consent, opt-outs and every text in and out are kept in a
// journal of their own beside the log (<log>.sms.jsonl), never in
// the log, which is copied to Matrix. Replaying the journal gives
// the same state, so a restart forgets nothing: not who said STOPP,
// not which texts the phone already has.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// smsJournal is the journal's ending, beside the log.
const smsJournal = ".sms.jsonl"

// How a person wants to hear about events.
const (
	chanMatrix = "matrix"
	chanSMS    = "sms"
	chanBoth   = "both"
)

// What a text is for. It is also its place in line: an answer to
// STOPP goes before a reply, a reply before a question.
const (
	whyStop    = "stop"    // the confirmation of STOPP or START
	whyReply   = "reply"   // the answer to a text that came in
	whyConsent = "consent" // asking a number whether it wants texts
	whyInvite  = "invite"  // a sitting's question
)

var whyOrder = map[string]int{whyStop: 0, whyReply: 1, whyConsent: 2,
	whyInvite: 3}

// What becomes of a text going out. A gateway reports the last three
// of the first five.
const (
	smsQueued    = "queued"
	smsSending   = "sending" // handed to a gateway, no word back yet
	smsSent      = "sent"    // the phone network took it
	smsDelivered = "delivered"
	smsFailed    = "failed"
	smsExpired   = "expired"   // too late to matter; never handed out
	smsCancelled = "cancelled" // the number said STOPP first
)

// statusRank orders the statuses, so an old report coming late (sent
// after delivered) changes nothing.
var statusRank = map[string]int{smsQueued: 0, smsSending: 1,
	smsSent: 2, smsDelivered: 3, smsFailed: 3, smsExpired: 3,
	smsCancelled: 3}

// leaseFor is how long a gateway has to say what became of a text
// before it is handed out again, with the same id.
const leaseFor = 10 * time.Minute

// askAgainAfter: a number that has not answered the request for
// consent is asked again no sooner than this.
const askAgainAfter = time.Hour

// replyLasts: a reply nobody could send within this is no use.
const replyLasts = 24 * time.Hour

// openFor: a text that is not an answer goes to the chat of the
// event the number was last asked about, if that was this recent.
const openFor = 14 * 24 * time.Hour

// smsRec is one line of the journal. Kind says which fields count:
//
//	number   By set Person's Phone ("" takes it away) and Channel
//	consent  Phone said yes to texts for Person (ID: the text)
//	stop     Phone said STOPP (ID: the text)
//	start    Phone said START (ID: the text)
//	out      a text queued: ID, Phone, Person, Why, Text, Event, Occ,
//	         Parts, Until
//	status   what became of text ID; Device, Text (the gateway's word)
//	in       a text came in: ID (device/its id), Phone, Person and
//	         Text if the number is known; Status says what it became
//	device   a gateway phone, Device, with its token's Hash
//	code     Event's short code
type smsRec struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	By      string    `json:"by,omitempty"`
	Person  string    `json:"person,omitempty"`
	Phone   string    `json:"phone,omitempty"`
	Channel string    `json:"channel,omitempty"`
	ID      string    `json:"id,omitempty"`
	Device  string    `json:"device,omitempty"`
	Status  string    `json:"status,omitempty"`
	Why     string    `json:"why,omitempty"`
	Text    string    `json:"text,omitempty"`
	Event   string    `json:"event,omitempty"`
	Occ     string    `json:"occ,omitempty"`
	Code    string    `json:"code,omitempty"`
	Parts   int       `json:"parts,omitempty"`
	Until   time.Time `json:"until,omitzero"`
	Hash    string    `json:"hash,omitempty"`
}

// smsPerson is one person's number, as the journal leaves it.
type smsPerson struct {
	Phone   string
	Channel string
	Consent time.Time // when the phone said yes; zero: not yet
	Asked   time.Time // the last request for consent
}

// smsOut is a text going out.
type smsOut struct {
	ID, Phone, Person, Why, Text string
	Event, Occ                   string
	Parts                        int
	At, Until                    time.Time
	Status, Device, Detail       string
	Leased                       time.Time
	seq                          int
}

// OutSMS is a text as a gateway gets it.
type OutSMS struct {
	ID    string `json:"id"`
	To    string `json:"to"`
	Text  string `json:"text"`
	Parts int    `json:"parts"`
}

// InSMS is a text as a gateway brings it in. ID is the gateway's
// own, the same each time it sends this text again.
type InSMS struct {
	ID         string    `json:"id"`
	From       string    `json:"from"`
	Text       string    `json:"text"`
	ReceivedAt time.Time `json:"receivedAt,omitzero"`
}

var (
	errNoPhone = errors.New("That is not a phone number. A Norwegian " +
		"one has eight digits; others start with + and the " +
		"country code.")
	errNoText   = errors.New("no such text")
	errBadState = errors.New(
		"status is one of sent, delivered or failed")
	errNotYours = errors.New("You may only set your own number, " +
		"or a child's you answer for.")
	errChannel = errors.New("Pick Matrix, SMS or both.")
)

type SMS struct {
	store   *Store
	now     func() time.Time
	persist func(smsRec) error // nil: memory only

	// The limits on what is handed to gateways: at most Rate texts
	// in any Window, and DayCap parts in a day (Oslo's day). Zero is
	// no limit.
	Rate   int
	Window time.Duration
	DayCap int

	// Number is the gateway phone's own, for people to text; shown
	// on /you. May be "".
	Number string

	mu       sync.Mutex
	recs     []smsRec
	people   map[string]*smsPerson
	stopped  map[string]time.Time // number -> when it said STOPP
	outs     []*smsOut
	byID     map[string]*smsOut
	asked    map[string]bool // person + " " + occurrence
	inbox    map[string]bool // device + "/" + the gateway's id
	codes    map[string]string
	codeEv   map[string]string
	devices  map[string]string    // token hash -> device name
	seen     map[string]time.Time // device -> last asked
	handed   []time.Time          // hand-outs, oldest first
	dayParts map[string]int       // Oslo day -> parts handed out
	wake     chan struct{}        // closed when the outbox grows
	kick     chan struct{}        // the store changed; ask again
}

func newSMS(s *Store) *SMS {
	return &SMS{store: s, now: time.Now,
		people:   map[string]*smsPerson{},
		stopped:  map[string]time.Time{},
		byID:     map[string]*smsOut{},
		asked:    map[string]bool{},
		inbox:    map[string]bool{},
		codes:    map[string]string{},
		codeEv:   map[string]string{},
		devices:  map[string]string{},
		seen:     map[string]time.Time{},
		dayParts: map[string]int{},
		wake:     make(chan struct{}),
		kick:     make(chan struct{}, 1),
	}
}

// openSMS replays the journal at path, if any, and writes to it from
// then on. "" keeps it in memory.
func openSMS(s *Store, path string) (*SMS, error) {
	x := newSMS(s)
	if path == "" {
		return x, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND,
		0o600)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var r smsRec
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		x.apply(r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	enc := json.NewEncoder(f)
	x.persist = func(r smsRec) error { return enc.Encode(r) }
	return x, nil
}

// write puts a record in the journal and applies it. The caller
// holds mu.
func (x *SMS) write(r smsRec) error {
	if r.At.IsZero() {
		r.At = x.now().UTC()
	}
	if x.persist != nil {
		if err := x.persist(r); err != nil {
			return err
		}
	}
	x.apply(r)
	return nil
}

func (x *SMS) apply(r smsRec) {
	x.recs = append(x.recs, r)
	switch r.Kind {
	case "number":
		p := x.people[r.Person]
		if r.Phone == "" {
			delete(x.people, r.Person)
			return
		}
		if p == nil || p.Phone != r.Phone {
			p = &smsPerson{}
			x.people[r.Person] = p
		}
		p.Phone, p.Channel = r.Phone, r.Channel
	case "consent":
		if p := x.people[r.Person]; p != nil && p.Phone == r.Phone {
			p.Consent = r.At
		}
	case "stop":
		x.stopped[r.Phone] = r.At
		for _, o := range x.outs {
			if o.Phone == r.Phone && o.Status == smsQueued &&
				o.Why != whyStop {
				o.Status = smsCancelled
				// Never asked, so asked again after START.
				delete(x.asked, o.Person+" "+o.Occ)
			}
		}
	case "start":
		delete(x.stopped, r.Phone)
	case "out":
		o := &smsOut{ID: r.ID, Phone: r.Phone, Person: r.Person,
			Why: r.Why, Text: r.Text, Event: r.Event, Occ: r.Occ,
			Parts: r.Parts, At: r.At, Until: r.Until,
			Status: smsQueued, seq: len(x.outs)}
		x.outs = append(x.outs, o)
		x.byID[o.ID] = o
		switch r.Why {
		case whyInvite:
			x.asked[r.Person+" "+r.Occ] = true
		case whyConsent:
			if p := x.people[r.Person]; p != nil {
				p.Asked = r.At
			}
		}
	case "status":
		o := x.byID[r.ID]
		if o == nil {
			return
		}
		o.Status, o.Detail = r.Status, r.Text
		if r.Status == smsSending {
			o.Device, o.Leased = r.Device, r.At
			x.handed = append(x.handed, r.At)
			x.dayParts[osloDay(r.At)] += o.Parts
		}
	case "in":
		x.inbox[r.ID] = true
	case "device":
		x.devices[r.Hash] = r.Device
	case "code":
		x.codes[r.Event] = r.Code
		x.codeEv[r.Code] = r.Event
	}
}

func osloDay(t time.Time) string {
	oslo, _ := time.LoadLocation("Europe/Oslo")
	return t.In(oslo).Format("2006-01-02")
}

// ---------- numbers ----------

// normPhone writes a phone number as E.164: + and up to 15 digits.
// Eight digits alone are Norwegian (+47); 00 is the same as +.
func normPhone(s string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0:
			b.WriteRune(r)
		case strings.ContainsRune(" -.() ", r):
		default:
			return "", false
		}
	}
	n := b.String()
	switch {
	case strings.HasPrefix(n, "00"):
		n = "+" + n[2:]
	case len(n) == 8 && !strings.HasPrefix(n, "+"):
		n = "+47" + n
	case !strings.HasPrefix(n, "+"):
		return "", false
	}
	d := n[1:]
	switch {
	case len(d) < 8 || len(d) > 15 || d[0] == '0':
		return "", false
	case strings.HasPrefix(d, "47") && len(d) != 10:
		return "", false
	}
	return n, true
}

// showPhone is a number as people write it: +47 912 34 567.
func showPhone(n string) string {
	if d, ok := strings.CutPrefix(n, "+47"); ok && len(d) == 8 {
		return "+47 " + d[:3] + " " + d[3:5] + " " + d[5:]
	}
	return n
}

// smsView is what /you shows of one person's number.
type smsView struct {
	Person, Name, Phone, Channel string
	// State: "" (no number), "matrix" (a number, but no texts
	// wanted), "asked", "on" or "stopped".
	State string
	Since time.Time
}

// View is a person's number and what it is doing.
func (x *SMS) View(person string) smsView {
	x.mu.Lock()
	defer x.mu.Unlock()
	v := smsView{Person: person, Channel: chanMatrix}
	p := x.people[person]
	if p == nil {
		return v
	}
	v.Phone, v.Channel = showPhone(p.Phone), p.Channel
	_, stopped := x.stopped[p.Phone]
	switch {
	case stopped:
		v.State, v.Since = "stopped", x.stopped[p.Phone]
	case p.Channel == chanMatrix:
		v.State = chanMatrix
	case p.Consent.IsZero():
		v.State, v.Since = "asked", p.Asked
	default:
		v.State, v.Since = "on", p.Consent
	}
	return v
}

// texts says whether a person gets texts about events now. The
// caller holds mu.
func (x *SMS) texts(person string) (string, bool) {
	p := x.people[person]
	if p == nil || p.Channel == chanMatrix || p.Consent.IsZero() {
		return "", false
	}
	_, stopped := x.stopped[p.Phone]
	return p.Phone, !stopped
}

// SetNumber is the form on /you: `by` gives `person` a number (or
// none) and a channel. A number that wants texts and has not said
// yes is asked, once an hour at most.
func (x *SMS) SetNumber(by, person, phone, channel string) error {
	var byName string
	ok := false
	x.store.Read(func(st State, _ []Entry) {
		p, known := st.People[person]
		ok = known && (by == person ||
			slices.Contains(p.Guardians, by))
		byName = st.People[by].Name
	})
	if !ok {
		return errNotYours
	}
	switch channel {
	case chanMatrix, chanSMS, chanBoth:
	default:
		return errChannel
	}
	n := ""
	if strings.TrimSpace(phone) != "" {
		var good bool
		if n, good = normPhone(phone); !good {
			return errNoPhone
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	old := x.people[person]
	if old == nil && n == "" {
		return nil
	}
	if old == nil || old.Phone != n || old.Channel != channel {
		err := x.write(smsRec{Kind: "number", By: by, Person: person,
			Phone: n, Channel: channel})
		if err != nil {
			return err
		}
	}
	p := x.people[person]
	_, stopped := x.stopped[n]
	if p == nil || channel == chanMatrix || stopped ||
		!p.Consent.IsZero() ||
		x.now().Sub(p.Asked) < askAgainAfter {
		x.kickAsk()
		return nil
	}
	whose := "texts"
	if by != person {
		whose = "texts for " + x.name(person)
	}
	return x.queue(smsRec{Why: whyConsent, Person: person, Phone: n,
		Text: byName + " asked for " + whose + " about club " +
			"events from Samskipnad to this number. Reply JA " +
			"to agree, or STOPP to never be asked again.",
		Until: x.now().Add(replyLasts)})
}

func (x *SMS) name(person string) string {
	var n string
	x.store.Read(func(st State, _ []Entry) {
		n = firstName(st.People[person].Name)
	})
	return n
}

// queue puts a text in the outbox. The caller holds mu.
func (x *SMS) queue(r smsRec) error {
	r.Kind, r.ID = "out", newID("m", 8)
	r.Parts = smsParts(r.Text)
	if err := x.write(r); err != nil {
		return err
	}
	close(x.wake)
	x.wake = make(chan struct{})
	return nil
}

// reply queues a short answer to a number. The caller holds mu.
func (x *SMS) reply(phone, person, why, text string) {
	x.queue(smsRec{Why: why, Phone: phone, Person: person, Text: text,
		Until: x.now().Add(replyLasts)})
}

// ---------- parts ----------

// gsm7 is the GSM 03.38 alphabet, which a text uses unless one
// letter is missing from it; then the whole text is UCS-2, and holds
// less than half as much. Norwegian's æøå are in it.
const gsm7 = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./" +
	"0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿" +
	"abcdefghijklmnopqrstuvwxyzäöñüà"

// gsm7ext take two places each.
const gsm7ext = "^{}\\[~]|€\f"

// smsParts is how many texts the phone sends for s: one up to 160
// characters (70 in UCS-2), then 153 (67) each.
func smsParts(s string) int {
	n, gsm := 0, true
	for _, r := range s {
		switch {
		case strings.ContainsRune(gsm7, r):
			n++
		case strings.ContainsRune(gsm7ext, r):
			n += 2
		default:
			gsm = false
		}
	}
	one, many := 160, 153
	if !gsm {
		// UCS-2 counts UTF-16 units: an emoji takes two.
		n = 0
		for _, r := range s {
			n++
			if r >= 0x10000 {
				n++
			}
		}
		one, many = 70, 67
	}
	if n <= one {
		return 1
	}
	return (n + many - 1) / many
}

// ---------- the outbox, as gateways see it ----------

// take hands out up to max texts to device, within the limits. When
// none can go, wait says how long until one might (0: when one is
// queued).
func (x *SMS) take(device string, max int) (out []OutSMS,
	wait time.Duration) {
	x.mu.Lock()
	defer x.mu.Unlock()
	now := x.now()
	x.seen[device] = now
	var ready []*smsOut
	for _, o := range x.outs {
		switch {
		case o.Status == smsQueued && now.After(o.Until):
			x.write(smsRec{Kind: "status", ID: o.ID,
				Status: smsExpired})
		case o.Status == smsQueued:
			ready = append(ready, o)
		case o.Status == smsSending && now.Sub(o.Leased) > leaseFor:
			ready = append(ready, o)
		}
	}
	sort.SliceStable(ready, func(a, b int) bool {
		wa, wb := whyOrder[ready[a].Why], whyOrder[ready[b].Why]
		if wa != wb {
			return wa < wb
		}
		return ready[a].seq < ready[b].seq
	})
	for _, o := range ready {
		if len(out) >= max {
			break
		}
		if d := x.limited(now, o.Parts); d > 0 {
			wait = d
			break
		}
		x.write(smsRec{Kind: "status", ID: o.ID, Status: smsSending,
			Device: device})
		out = append(out, OutSMS{o.ID, o.Phone, o.Text, o.Parts})
	}
	if len(out) == 0 && wait == 0 {
		// Something leased comes due again.
		for _, o := range x.outs {
			if o.Status != smsSending {
				continue
			}
			d := o.Leased.Add(leaseFor).Sub(now) + time.Second
			if wait == 0 || d < wait {
				wait = d
			}
		}
	}
	return out, wait
}

// limited says how long until a text of `parts` may go: 0 now.
func (x *SMS) limited(now time.Time, parts int) time.Duration {
	if x.Rate > 0 && x.Window > 0 {
		from := now.Add(-x.Window)
		i := sort.Search(len(x.handed), func(i int) bool {
			return x.handed[i].After(from)
		})
		if inWindow := x.handed[i:]; len(inWindow) >= x.Rate {
			return inWindow[len(inWindow)-x.Rate].Add(x.Window).
				Sub(now) + time.Millisecond
		}
	}
	if x.DayCap > 0 && x.dayParts[osloDay(now)]+parts > x.DayCap {
		oslo, _ := time.LoadLocation("Europe/Oslo")
		t := now.In(oslo)
		midnight := time.Date(t.Year(), t.Month(), t.Day()+1,
			0, 0, 0, 0, oslo)
		return midnight.Sub(now)
	}
	return 0
}

// Next waits up to `wait` for texts for device, and hands them out.
func (x *SMS) Next(device string, max int, wait time.Duration,
	done <-chan struct{}) []OutSMS {
	end := time.NewTimer(wait)
	defer end.Stop()
	for {
		x.mu.Lock()
		grew := x.wake
		x.mu.Unlock()
		out, until := x.take(device, max)
		if len(out) > 0 {
			return out
		}
		later := time.NewTimer(until)
		if until <= 0 {
			later.Stop()
		}
		select {
		case <-grew:
		case <-later.C:
		case <-end.C:
			return nil
		case <-done:
			return nil
		}
		later.Stop()
	}
}

// Report is a gateway's word on a text: sent, delivered or failed.
// The same word twice, or an older one late, changes nothing.
func (x *SMS) Report(device, id, status, detail string) error {
	switch status {
	case smsSent, smsDelivered, smsFailed:
	default:
		return errBadState
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	o := x.byID[id]
	if o == nil {
		return errNoText
	}
	if statusRank[status] <= statusRank[o.Status] {
		return nil
	}
	if len(detail) > 200 {
		detail = detail[:200]
	}
	return x.write(smsRec{Kind: "status", ID: id, Status: status,
		Device: device, Text: detail})
}

// ---------- asking ----------

// onEntry is told of each new log entry, and asks again when it may
// matter. Never waits: the store may be called from inside x.
func (x *SMS) onEntry(e Entry) {
	switch e.Op {
	case OpEvent, OpJoin, OpPerson, OpGroup:
		x.kickAsk()
	}
}

func (x *SMS) kickAsk() {
	select {
	case x.kick <- struct{}{}:
	default:
	}
}

// Loop asks whenever the log changes, and each `every` (a weekly
// event's next sitting comes into reach).
func (x *SMS) Loop(every time.Duration) {
	t := time.NewTicker(every)
	for {
		x.AskAll()
		select {
		case <-x.kick:
		case <-t.C:
		}
	}
}

// asking is one text about to be queued: to whom, about whom.
type asking struct {
	to    string
	phone string
	about []string
}

// AskAll queues the questions that are due, as the bot asks them in
// Matrix (Mirror.ask): every sitting not yet begun, a single event at
// once, a weekly one about a week ahead. Each person is asked about
// a sitting once.
func (x *SMS) AskAll() {
	x.mu.Lock()
	defer x.mu.Unlock()
	now := x.now()
	type ask struct {
		o   Occurrence
		who []asking
	}
	var asks []ask
	x.store.Read(func(st State, _ []Entry) {
		uids := make([]string, 0, len(st.Events))
		for uid := range st.Events {
			uids = append(uids, uid)
		}
		sort.Strings(uids)
		for _, uid := range uids {
			ev := st.Events[uid]
			if ev.Status == "cancelled" {
				continue
			}
			weekly := len(ev.RecurrenceRules) > 0
			for _, o := range ev.all() {
				if weekly && o.Start.After(now.Add(askAhead)) {
					break
				}
				if !o.Start.After(now) {
					continue
				}
				who := x.askees(st, o)
				if len(who) > 0 {
					asks = append(asks, ask{o, who})
				}
			}
		}
	})
	for _, a := range asks {
		code := x.code(a.o.Event)
		for _, w := range a.who {
			x.queue(smsRec{Why: whyInvite, Person: w.to,
				Phone: w.phone, Event: a.o.Event.UID,
				Occ: a.o.Key(), Code: code,
				Text: x.invite(a.o, w, code), Until: a.o.Start})
		}
	}
}

// askees are the people to text about one sitting: those who take
// part and have not answered, and their guardians, one text per
// number. The caller holds mu, and the store's lock.
func (x *SMS) askees(st State, o Occurrence) []asking {
	ev := o.Event
	var part []string
	if ev.JoinMode == JoinInvite {
		part = st.Groups[ev.Group].Members
	} else {
		// Bookings and drop-ins: those who said yes before.
		for id := range st.People {
			if (ev.JoinMode == JoinFree ||
				st.isMember(ev.Group, id)) &&
				saidYes(st, ev, []string{id}) {
				part = append(part, id)
			}
		}
	}
	open := func(id string) bool {
		r, ok := st.Replies[o.Key()][id]
		return !ok || r.Status == "needs-action"
	}
	about := map[string][]string{}
	for _, p := range part {
		if !open(p) {
			continue
		}
		about[p] = append(about[p], p)
		for _, g := range st.People[p].Guardians {
			about[g] = append(about[g], p)
		}
	}
	// Grown-ups first, so a parent's text covers a child on the
	// same phone.
	to := make([]string, 0, len(about))
	for id := range about {
		to = append(to, id)
	}
	sort.Slice(to, func(a, b int) bool {
		ga := len(st.People[to[a]].Guardians)
		gb := len(st.People[to[b]].Guardians)
		if ga != gb {
			return ga < gb
		}
		return to[a] < to[b]
	})
	covered := map[string][]string{}
	var out []asking
	for _, id := range to {
		phone, ok := x.texts(id)
		if !ok || x.asked[id+" "+o.Key()] {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(about[id]),
			func(p string) bool {
				return slices.Contains(covered[phone], p)
			})
		if len(left) == 0 {
			continue
		}
		slices.Sort(about[id])
		covered[phone] = append(covered[phone], about[id]...)
		out = append(out, asking{id, phone, about[id]})
	}
	return out
}

// code is an event's short code, made the first time: the first
// letter of its title and a number (T1, T2, A1). Codes are never
// used twice. The caller holds mu.
func (x *SMS) code(ev Event) string {
	if c, ok := x.codes[ev.UID]; ok {
		return c
	}
	letter := "E"
	for _, r := range ev.Title {
		r = unicode.ToUpper(r)
		if r >= 'A' && r <= 'Z' {
			letter = string(r)
			break
		}
	}
	n := 1
	for x.codeEv[letter+strconv.Itoa(n)] != "" {
		n++
	}
	c := letter + strconv.Itoa(n)
	x.write(smsRec{Kind: "code", Event: ev.UID, Code: c})
	return c
}

// invite is the question, short enough for one text: what, when,
// where, for whom, and how to answer.
func (x *SMS) invite(o Occurrence, w asking, code string) string {
	var names []string
	x.store.Read(func(st State, _ []Entry) {
		for _, p := range w.about {
			if p != w.to {
				names = append(names,
					firstName(st.People[p].Name))
			}
		}
	})
	if slices.Contains(w.about, w.to) && len(names) > 0 {
		names = append([]string{"you"}, names...)
	}
	when := o.Start.Format("Mon 2 Jan 15:04")
	ask := "Coming? Reply JA, NEI or KANSKJE " + code + "."
	switch o.Event.JoinMode {
	case JoinRestricted:
		ask = "Book? Reply JA " + code + ", or NEI " + code +
			" to give your place back."
	case JoinFree:
		ask = "Coming? Reply JA or NEI " + code + "."
	}
	if len(names) > 0 {
		who := andList(names)
		ask = strings.ToUpper(who[:1]) + who[1:] + ": " +
			strings.ToLower(ask[:1]) + ask[1:]
	}
	title, place := []rune(o.Event.Title), o.Event.Location
	text := func() string {
		s := string(title) + ", " + when
		if place != "" {
			s += ", " + place
		}
		return s + ". " + ask
	}
	// Too long for one text: the place goes, then the title is cut.
	if smsParts(text()) > 1 {
		place = ""
	}
	for smsParts(text()) > 1 && len(title) > 12 {
		title = append(title[:len(title)-5:len(title)-5], '…')
	}
	return text()
}

func andList(ss []string) string {
	if len(ss) < 2 {
		return strings.Join(ss, "")
	}
	return strings.Join(ss[:len(ss)-1], ", ") + " and " + ss[len(ss)-1]
}

// ---------- texts coming in ----------

// stopWords and startWords are the keywords every SMS service in
// Norway answers to; the whole text is the word.
var (
	stopWords  = []string{"stopp", "stop", "avslutt", "unsubscribe"}
	startWords = []string{"start"}
	yesWords   = []string{"ja", "yes", "j", "y", "ok", "start"}
)

func keyword(text string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(text),
		".!,"))
}

// Receive takes a text a gateway brought in. dup: this text (by the
// gateway's id) was taken before, and nothing more happens. A text
// from a number nobody confirmed changes nothing and gets nothing.
func (x *SMS) Receive(device string, in InSMS) (dup bool, err error) {
	key := device + "/" + in.ID
	if strings.TrimSpace(in.ID) == "" {
		return false, errors.New("a text needs its id")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.inbox[key] {
		return true, nil
	}
	phone, ok := normPhone(in.From)
	rec := smsRec{Kind: "in", ID: key, Device: device, Phone: phone}
	if !ok {
		rec.Phone, rec.Status = "", "not a number"
		return false, x.write(rec)
	}
	what, person := x.take1(key, phone, strings.TrimSpace(in.Text))
	rec.Status, rec.Person = what, person
	if person != "" {
		rec.Text = in.Text
	}
	return false, x.write(rec)
}

// take1 does what a text says, and says what that was. The caller
// holds mu.
func (x *SMS) take1(key, phone, text string) (what, person string) {
	var mine, waiting []string
	for id, p := range x.people {
		switch {
		case p.Phone != phone:
		case p.Consent.IsZero():
			waiting = append(waiting, id)
		default:
			mine = append(mine, id)
		}
	}
	sort.Strings(mine)
	sort.Strings(waiting)
	if len(mine)+len(waiting) == 0 {
		return "unknown number", ""
	}
	kw := keyword(text)
	_, stopped := x.stopped[phone]
	switch {
	case slices.Contains(stopWords, kw):
		x.write(smsRec{Kind: "stop", Phone: phone, ID: key})
		if !stopped { // said once; a second STOPP gets nothing
			x.reply(phone, "", whyStop, "No more texts from "+
				"Samskipnad to this number. Reply START to "+
				"have them again.")
		}
		return "stop", ""
	case slices.Contains(startWords, kw) ||
		len(waiting) > 0 && slices.Contains(yesWords, kw):
		if stopped {
			x.write(smsRec{Kind: "start", Phone: phone, ID: key})
		}
		for _, id := range waiting {
			x.write(smsRec{Kind: "consent", Person: id,
				Phone: phone, ID: key})
		}
		x.reply(phone, "", whyStop, "Texts from Samskipnad are "+
			"on. Reply STOPP any time to stop them.")
		x.kickAsk()
		return "start", ""
	case len(mine) == 0:
		// Asked, never said yes: not proven to be theirs.
		return "unconfirmed number", ""
	}
	// Find the code, and what it is about.
	words := strings.Fields(text)
	code := ""
	for i, w := range words {
		c := strings.ToUpper(strings.Trim(w, ".,!:;"))
		if x.codeEv[c] != "" {
			code = c
			words = slices.Delete(words, i, i+1)
			break
		}
	}
	rest := strings.Join(words, " ")
	invites := x.invitesTo(phone, code)
	if status, names, ok := parseAnswer(rest); ok {
		return x.answer(phone, mine, invites, status, names, code,
			stopped)
	}
	// Talk: in the chat of what the number was last asked about.
	person = mine[0]
	var gid, uid string
	if code != "" {
		uid = x.codeEv[code]
	}
	if len(invites) > 0 {
		last := invites[len(invites)-1]
		if x.now().Sub(last.At) < openFor || code != "" {
			person, uid = last.Person, last.Event
		}
	}
	x.store.Read(func(st State, _ []Entry) {
		if uid != "" {
			gid = st.Events[uid].Group
			return
		}
		var gs []string
		for g := range st.Groups {
			if st.Related(g, person) {
				gs = append(gs, g)
			}
		}
		if len(gs) == 1 {
			gid = gs[0]
		}
	})
	if gid == "" {
		return "chat, nowhere to put it", person
	}
	err := x.store.Append(person, OpMessage, Message{Group: gid,
		Event: uid, Body: rest, SMS: key})
	if err != nil && !errors.Is(err, errSeen) {
		return "chat refused: " + err.Error(), person
	}
	return "chat", person
}

// invitesTo lists the questions texted to a number, oldest first,
// for one event's code or all. The caller holds mu.
func (x *SMS) invitesTo(phone, code string) []*smsOut {
	var out []*smsOut
	for _, o := range x.outs {
		if o.Why != whyInvite || o.Phone != phone ||
			o.Status == smsCancelled || o.Status == smsExpired {
			continue
		}
		if code != "" && x.codes[o.Event] != code {
			continue
		}
		out = append(out, o)
	}
	return out
}

// answer is a JA, NEI or KANSKJE: for the sitting the number was
// asked about (with the code, when several are open). The caller
// holds mu.
func (x *SMS) answer(phone string, mine []string, invites []*smsOut,
	status string, names []string, code string, stopped bool) (
	string, string) {
	now := x.now()
	var open []*smsOut
	events := map[string]bool{}
	for _, o := range invites {
		if o.Until.After(now) {
			open = append(open, o)
			events[o.Event] = true
		}
	}
	say := func(text string) {
		if !stopped {
			x.reply(phone, mine[0], whyReply, text)
		}
	}
	switch {
	case len(open) == 0 && code != "":
		say(code + " has nothing to answer now.")
		return "answer, nothing open", mine[0]
	case len(open) == 0:
		say("There is nothing to answer just now.")
		return "answer, nothing open", mine[0]
	case len(events) > 1:
		var cs []string
		for _, o := range open {
			if c := x.codes[o.Event]; !slices.Contains(cs, c) {
				cs = append(cs, c)
			}
		}
		say("Which one? Put the code after it: " +
			strings.ToUpper(firstWordOf(status)) + " " + cs[0] +
			". Open now: " + strings.Join(cs, ", ") + ".")
		return "answer, which one", mine[0]
	}
	o := open[len(open)-1]
	by := o.Person
	uid, rid, _ := strings.Cut(o.Occ, "/")
	var ev Event
	var whom []string
	var why error
	x.store.Read(func(st State, _ []Entry) {
		ev = st.Events[uid]
		whom, why = answersFor(st, ev, by, names)
	})
	var took []string
	for _, p := range whom {
		err := x.store.Append(by, OpRSVP, RSVP{Event: uid,
			RecurrenceID: rid, For: p, Status: status})
		if err != nil {
			why = err
			continue
		}
		took = append(took, p)
	}
	if len(took) > 0 {
		say(x.taken(o, took, status))
	}
	if why != nil {
		say("Not taken: " + why.Error() + ".")
	}
	if len(took) == 0 {
		return "answer refused", by
	}
	return "answer " + status, by
}

// firstWordOf is the word for a status, as a text would say it.
func firstWordOf(status string) string {
	switch status {
	case "declined":
		return "nei"
	case "tentative":
		return "kanskje"
	}
	return "ja"
}

// taken says back what was written down: "OK: Emil, coming to
// Training Tue 22 Dec." A booking past the last place says so.
func (x *SMS) taken(o *smsOut, people []string, status string) string {
	var names []string
	word := map[string]string{"accepted": "coming to",
		"declined":  "not coming to",
		"tentative": "maybe coming to"}[status]
	var when, title string
	x.store.Read(func(st State, _ []Entry) {
		ev := st.Events[o.Event]
		_, rid, _ := strings.Cut(o.Occ, "/")
		occ, _ := ev.occurrence(rid)
		when, title = occ.Start.Format("Mon 2 Jan"), ev.Title
		lines := st.Roster(occ)
		for _, p := range people {
			n := firstName(st.People[p].Name)
			for _, l := range lines {
				if l.Person.ID == p && l.Shown == "waiting" {
					n += fmt.Sprintf(" (waiting list, %d)",
						l.Waiting)
				}
			}
			names = append(names, n)
		}
		if ev.JoinMode == JoinRestricted && status == "accepted" {
			word = "booked for"
		}
	})
	return "OK: " + andList(names) + ", " + word + " " + title +
		", " + when + "."
}
