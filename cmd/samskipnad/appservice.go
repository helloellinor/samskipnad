package main

// The homeserver's side of the application service: what members
// write in Matrix comes back into the log here. The homeserver pushes
// every event in Samskipnad's rooms as a transaction,
// PUT /_matrix/app/v1/transactions/{txn}, and sends it again until we
// answer 200.
//
// Three rules keep it safe:
//
//   - Only a linked account counts (link.go). An event from anyone
//     else (a stranger in a federated room, a visitor at the café)
//     stays in Matrix. Then Store.check decides, as for the web:
//     Ola's account answers for Ola and his children, nobody else.
//   - Our own events come back too (the bot's questions, each
//     person's puppet). They are dropped: the log has them already.
//     The mirror in turn never sends back what came from Matrix.
//   - Each Matrix event id goes into the log with the entry it made,
//     so a transaction sent twice, or one event in two transactions,
//     changes nothing (errSeen).
//
// What becomes what:
//
//   - A text message in an event's room, or in a group's chat, is a
//     message.post in that chat.
//   - A reply to the bot's question whose first word is yes, no or
//     maybe (or ja, nei, kanskje; see answerWords) is an RSVP for the
//     sitting the question was about. Names after it pick children:
//     "yes Emil". A longer reply is chat.
//   - A reaction to the question, 👍 👎 or 🤔, is the same answer.
//   - In a board's queue room, a ✓ on a submission's post or a reply
//     "approve" or "decline" answers it (queueroom.go).
//
// These paths are for the homeserver on the same machine. On heim the
// public /_matrix goes to Zendrite, never here.

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
)

func (m *Mirror) appRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /_matrix/app/v1/transactions/{txn}",
		m.transaction)
	mux.HandleFunc("POST /_matrix/app/v1/ping", func(w W, r R) {
		if !m.fromHomeserver(r) {
			forbidden(w)
			return
		}
		writeJSON(w, "", struct{}{})
	})
}

func forbidden(w W) {
	w.WriteHeader(http.StatusForbidden)
	writeJSON(w, "", map[string]string{
		"errcode": "M_FORBIDDEN",
		"error":   "wrong hs_token",
	})
}

func (m *Mirror) fromHomeserver(r R) bool {
	got, found := strings.CutPrefix(r.Header.Get("Authorization"),
		"Bearer ")
	if !found || m.hsToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got),
		[]byte(m.hsToken)) == 1
}

// mxEvent is a Matrix event as a transaction carries it.
type mxEvent struct {
	Type     string          `json:"type"`
	RoomID   string          `json:"room_id"`
	Sender   string          `json:"sender"`
	EventID  string          `json:"event_id"`
	StateKey *string         `json:"state_key"`
	Content  json.RawMessage `json:"content"`
	Redacts  string          `json:"redacts"` // rooms before v11
}

// mxContent is the part of a message or reaction we read.
type mxContent struct {
	MsgType   string `json:"msgtype"`
	Body      string `json:"body"`
	Redacts   string `json:"redacts"` // rooms from v11
	RelatesTo struct {
		RelType   string `json:"rel_type"`
		EventID   string `json:"event_id"`
		Key       string `json:"key"`
		InReplyTo struct {
			EventID string `json:"event_id"`
		} `json:"m.in_reply_to"`
	} `json:"m.relates_to"`
}

// keptTxns is how many transaction ids are remembered. Only a
// shortcut: the log itself refuses a Matrix event twice.
const keptTxns = 1000

func (m *Mirror) transaction(w W, r R) {
	if !m.fromHomeserver(r) {
		forbidden(w)
		return
	}
	var body struct {
		Events []mxEvent `json:"events"`
	}
	in := http.MaxBytesReader(w, r.Body, 32<<20)
	if err := json.NewDecoder(in).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, "", map[string]string{
			"errcode": "M_NOT_JSON", "error": err.Error()})
		return
	}
	txn := r.PathValue("txn")
	m.inMu.Lock()
	defer m.inMu.Unlock()
	if m.txns[txn] {
		writeJSON(w, "", struct{}{})
		return
	}
	for _, ev := range body.Events {
		if err := m.take(ev); err != nil {
			// Not now: the homeserver sends the whole
			// transaction again later, and what was taken
			// already is not taken twice.
			log.Printf("matrix: transaction %s: %v", txn, err)
			w.WriteHeader(http.StatusServiceUnavailable)
			writeJSON(w, "", map[string]string{
				"errcode": "M_UNKNOWN", "error": "try again"})
			return
		}
	}
	m.txns[txn] = true
	m.txnList = append(m.txnList, txn)
	if len(m.txnList) > keptTxns {
		delete(m.txns, m.txnList[0])
		m.txnList = m.txnList[1:]
	}
	writeJSON(w, "", struct{}{})
}

// take turns one Matrix event into log entries, or into nothing. It
// returns an error only when trying again later may go better.
func (m *Mirror) take(ev mxEvent) error {
	if m.ours(ev.Sender) {
		m.Echoes.Add(1)
		return nil
	}
	if ev.StateKey != nil {
		// Joins, names, topics: Matrix's own business.
		return nil
	}
	switch ev.Type {
	case "m.room.message", "m.reaction", "m.room.redaction":
	default:
		return nil
	}
	person, ok := "", false
	if m.links != nil {
		person, ok = m.links.Who(ev.Sender)
	}
	if !ok {
		m.Strangers.Add(1)
		return nil
	}
	if dm := m.links.Of(person).DM; dm != "" && dm == ev.RoomID {
		return m.takeDM(ev, person)
	}
	if gid, ok, err := m.queueAt(ev.RoomID); err != nil || ok {
		if err != nil {
			return err
		}
		return m.takeQueue(ev, person, gid)
	}
	gid, uid, ok, err := m.placeOf(ev.RoomID)
	if err != nil || !ok {
		return err
	}
	var c mxContent
	json.Unmarshal(ev.Content, &c)
	rel := c.RelatesTo
	if ev.Type == "m.room.redaction" {
		gone := c.Redacts
		if gone == "" {
			gone = ev.Redacts
		}
		if gone != "" && uid != "" {
			m.takeBack(ev, person, gone)
		}
		return nil
	}
	if ev.Type == "m.reaction" {
		status, ok := reactionWords[plainEmoji(rel.Key)]
		if rel.RelType != "m.annotation" || !ok || uid == "" {
			return nil
		}
		occ, err := m.asked(ev.RoomID, rel.EventID)
		if err != nil || occ == "" {
			return err
		}
		m.takeAnswer(ev, person, occ, status, nil, false)
		return nil
	}
	if rel.RelType == "m.replace" || c.MsgType != "m.text" {
		// Edits, pictures, files: not yet.
		return nil
	}
	body := stripReply(c.Body)
	if to := rel.InReplyTo.EventID; to != "" && uid != "" {
		if status, names, ok := parseAnswer(body); ok {
			occ, err := m.asked(ev.RoomID, to)
			if err != nil {
				return err
			}
			if occ != "" {
				m.takeAnswer(ev, person, occ, status,
					names, true)
				return nil
			}
		}
	}
	err = m.store.Append(person, OpMessage,
		Message{Group: gid, Event: uid, Body: body, Matrix: ev.EventID})
	m.took(ev, err)
	return nil
}

// takeDM: in a person's own room with the bot, a reply or a reaction
// to a nudge or a reminder is an answer about its sitting, as it is
// to the question in the event's room. Anything else said there is
// nobody's chat, and stays in Matrix.
func (m *Mirror) takeDM(ev mxEvent, person string) error {
	var c mxContent
	json.Unmarshal(ev.Content, &c)
	rel := c.RelatesTo
	var status string
	var names []string
	var to string
	switch ev.Type {
	case "m.reaction":
		s, ok := reactionWords[plainEmoji(rel.Key)]
		if rel.RelType != "m.annotation" || !ok {
			return nil
		}
		status, to = s, rel.EventID
	case "m.room.message":
		if rel.RelType == "m.replace" || c.MsgType != "m.text" {
			return nil
		}
		s, n, ok := parseAnswer(stripReply(c.Body))
		if !ok || rel.InReplyTo.EventID == "" {
			return nil
		}
		status, names, to = s, n, rel.InReplyTo.EventID
	default:
		// Taking back an answer works in the event's room.
		return nil
	}
	occ, err := m.asked(ev.RoomID, to)
	if err != nil || occ == "" {
		return err
	}
	if len(names) == 0 {
		// A yes alone is for those the message was about.
		var q struct {
			Content map[string]any `json:"content"`
		}
		err := m.get("", "/rooms/"+esc1(ev.RoomID)+"/event/"+
			esc1(to), &q)
		if err != nil && !refused(err) {
			return err
		}
		about, _ := q.Content[matrixNS+".about"].([]any)
		var ids []string
		for _, a := range about {
			if s, ok := a.(string); ok {
				ids = append(ids, s)
			}
		}
		m.store.Read(func(st State, _ []Entry) {
			names = nameWords(st, ids)
		})
	}
	m.takeAnswer(ev, person, occ, status, names,
		ev.Type == "m.room.message")
	return nil
}

// took counts and writes down what became of an event.
func (m *Mirror) took(ev mxEvent, err error) {
	switch {
	case err == nil:
		m.Taken.Add(1)
	case !errors.Is(err, errSeen):
		log.Printf("matrix: %s from %s refused: %v",
			ev.EventID, ev.Sender, err)
	}
}

// takeAnswer writes the answer for each person it is for. The bot
// marks a reply that went in with ✅, and answers one that did not.
func (m *Mirror) takeAnswer(ev mxEvent, by, occ, status string,
	names []string, reply bool) {
	uid, rid, _ := strings.Cut(occ, "/")
	var whom []string
	var why error
	m.store.Read(func(st State, _ []Entry) {
		whom, why = answersFor(st, st.Events[uid], by, names)
	})
	took := 0
	for _, p := range whom {
		err := m.store.Append(by, OpRSVP, RSVP{Event: uid,
			RecurrenceID: rid, For: p, Status: status,
			Matrix: ev.EventID})
		m.took(ev, err)
		switch {
		case err == nil:
			took++
		case !errors.Is(err, errSeen):
			why = err
		}
	}
	if reply && took > 0 {
		m.send("", ev.RoomID, "m.reaction", "ok."+ev.EventID,
			map[string]any{"m.relates_to": map[string]any{
				"rel_type": "m.annotation",
				"event_id": ev.EventID, "key": "✅"}})
	}
	if why != nil {
		m.send("", ev.RoomID, "m.room.message", "no."+ev.EventID,
			map[string]any{"msgtype": "m.notice",
				"body": textNotTaken(why.Error()),
				"m.relates_to": map[string]any{
					"m.in_reply_to": map[string]any{
						"event_id": ev.EventID}}})
	}
}

// takeBack: a reaction removed, or a reply deleted, takes back the
// answers it gave, where each is still the newest and was given by
// the same person. A moderator tidying a room changes nobody's
// answer. Taken back is "no answer" where everyone is asked, and
// "not coming" at a booking or a drop-in, which have no "no answer".
func (m *Mirror) takeBack(ev mxEvent, by, gone string) {
	var undo []RSVP
	m.store.Read(func(st State, _ []Entry) {
		for k, people := range st.Replies {
			uid, rid, _ := strings.Cut(k, "/")
			status := "declined"
			if st.Events[uid].JoinMode == JoinInvite {
				status = "needs-action"
			}
			for p, r := range people {
				if r.Matrix != gone || r.By != by ||
					r.Status == status {
					continue
				}
				undo = append(undo, RSVP{Event: uid,
					RecurrenceID: rid, For: p,
					Status: status, Matrix: ev.EventID})
			}
		}
	})
	slices.SortFunc(undo, func(a, b RSVP) int {
		return strings.Compare(a.For, b.For)
	})
	for _, r := range undo {
		m.took(ev, m.store.Append(by, OpRSVP, r))
	}
}

// answersFor says whom one answer from `by` is for. With no names:
// themselves if they take part, otherwise every child of theirs who
// does. Names pick among those; words that name nobody are ignored
// ("yes, see you there").
func answersFor(st State, ev Event, by string, names []string) (
	[]string, error) {
	takesPart := func(id string) bool {
		return ev.JoinMode == JoinFree || st.isMember(ev.Group, id)
	}
	var can []string
	if takesPart(by) {
		can = append(can, by)
	}
	for _, c := range st.Children(by) {
		if takesPart(c) {
			can = append(can, c)
		}
	}
	if len(can) == 0 {
		return nil, errors.New("nobody you answer for is in " +
			st.Groups[ev.Group].Name)
	}
	var picked []string
	for _, n := range names {
		if n == "all" || n == "alle" {
			return can, nil
		}
		for _, id := range can {
			first := strings.ToLower(firstName(st.People[id].Name))
			if first == n && !slices.Contains(picked, id) {
				picked = append(picked, id)
			}
		}
	}
	switch {
	case len(picked) > 0:
		return picked, nil
	case takesPart(by):
		return []string{by}, nil
	}
	return can, nil
}

// nameWords are people's first names, as parseAnswer gives them: to
// answer for exactly them.
func nameWords(st State, people []string) []string {
	var out []string
	for _, p := range people {
		out = append(out,
			strings.ToLower(firstName(st.People[p].Name)))
	}
	return out
}

// answerWords are the first words that make a reply an answer. A
// text from a phone uses the same ones (sms.go): JA, NEI, KANSKJE.
var answerWords = map[string]string{
	"yes": "accepted", "y": "accepted", "ja": "accepted",
	"j": "accepted", "jo": "accepted", "ok": "accepted",
	"1": "accepted", "👍": "accepted", "✅": "accepted",
	"no": "declined", "n": "declined", "nei": "declined",
	"0": "declined", "👎": "declined", "❌": "declined",
	"maybe": "tentative", "kanskje": "tentative",
	"?": "tentative", "🤔": "tentative",
}

// reactionWords are the reactions that answer. Element offers 👍
// and 👎 at one tap.
var reactionWords = map[string]string{
	"👍": "accepted", "✅": "accepted",
	"👎": "declined", "❌": "declined",
	"🤔": "tentative", "❓": "tentative",
}

// maxAnswerWords: longer than "yes Emil and Aksel" is talk ("no idea
// who is driving").
const maxAnswerWords = 4

// parseAnswer reads "yes", "nei", "yes Emil and Aksel". names are
// lower case, without "and", "og" or commas.
func parseAnswer(s string) (status string, names []string, ok bool) {
	words := strings.Fields(strings.ToLower(s))
	if len(words) == 0 || len(words) > maxAnswerWords {
		return "", nil, false
	}
	first := plainEmoji(strings.Trim(words[0], ".,!:;"))
	status, ok = answerWords[first]
	for _, w := range words[1:] {
		w = strings.Trim(w, ".,!:;&")
		if w != "" && w != "and" && w != "og" {
			names = append(names, w)
		}
	}
	return status, names, ok
}

// plainEmoji drops what only changes how an emoji looks: the
// variation selector, and skin tones.
func plainEmoji(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0xFE0F || (r >= 0x1F3FB && r <= 0x1F3FF) {
			return -1
		}
		return r
	}, s)
}

// stripReply drops the quote a client puts in front of a reply
// ("> <@kari:…> Training…" and an empty line), leaving what was said.
func stripReply(s string) string {
	lines := strings.Split(s, "\n")
	i := 0
	for i < len(lines) && strings.HasPrefix(lines[i], ">") {
		i++
	}
	if i == 0 || i == len(lines) || lines[i] != "" {
		return s
	}
	return strings.Join(lines[i+1:], "\n")
}

// asked finds the sitting a question of the bot's was about, or ""
// when the event is not such a question.
func (m *Mirror) asked(room, id string) (string, error) {
	m.mu.Lock()
	occ, ok := m.asks[id]
	m.mu.Unlock()
	if ok {
		return occ, nil
	}
	var ev struct {
		Sender  string         `json:"sender"`
		Content map[string]any `json:"content"`
	}
	err := m.get("", "/rooms/"+esc1(room)+"/event/"+esc1(id), &ev)
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if ev.Sender == m.bot {
		occ, _ = ev.Content[matrixNS+".occurrence"].(string)
	}
	m.mu.Lock()
	m.asks[id] = occ
	m.mu.Unlock()
	return occ, nil
}

// placeOf finds the chat a room is: an event's (uid set), or a
// group's own. Spaces and rooms we did not make are no chat.
func (m *Mirror) placeOf(room string) (gid, uid string, ok bool,
	err error) {
	local, known := m.localOf(room)
	if !known {
		if local, known, err = m.lookFor(room); !known {
			return "", "", false, err
		}
	}
	if g, ok := chatOf(local); ok {
		return g, "", true, nil
	}
	uid, ok = strings.CutPrefix(local, "e_")
	if !ok {
		return "", "", false, nil
	}
	m.store.Read(func(st State, _ []Entry) {
		gid = st.Events[uid].Group
	})
	return gid, uid, gid != "", nil
}

func (m *Mirror) localOf(room string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for local, id := range m.rooms {
		if id == room {
			return local, true
		}
	}
	return "", false
}

// lookFor finds an unknown room among ours by asking for each of our
// aliases: after a restart, before the replay has come to it.
func (m *Mirror) lookFor(room string) (string, bool, error) {
	m.mu.Lock()
	gone := m.notOurs[room]
	m.mu.Unlock()
	if gone {
		return "", false, nil
	}
	var locals []string
	m.store.Read(func(st State, _ []Entry) {
		for uid := range st.Events {
			locals = append(locals, "e_"+uid)
		}
		for gid, g := range st.Groups {
			locals = append(locals, chatAlias(gid))
			if g.Board {
				locals = append(locals, queueAlias(gid))
			}
		}
	})
	for _, local := range locals {
		id, err := m.find(local)
		if refused(err) {
			continue
		}
		if err != nil {
			return "", false, err
		}
		if id == room {
			return local, true, nil
		}
	}
	// Rooms we make are known from the moment they are made, so a
	// room that is none of ours now never will be.
	m.mu.Lock()
	m.notOurs[room] = true
	m.mu.Unlock()
	return "", false, nil
}
