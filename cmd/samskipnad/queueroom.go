package main

// A board's queue in Matrix: one private room per board, for its
// organizers' own accounts and nobody else. Each submission is posted
// there by the bot, its poster as an m.image with the event in words
// as the caption (no poster: the words alone). An organizer answers
// from any client:
//
//   - a ✓ or ✅ reaction to the post approves it, ❌ declines it;
//   - a reply to the post that starts "approve" approves it, and one
//     that starts "decline" declines it, the rest being the reason.
//
// The answer goes through Submissions.decide, as on the web, so the
// same rules hold: only an organizer of the board, only once. However
// it was answered, on the web or here, the bot says so under the
// post.
//
// The room is not in the group's Space, so members never see it. When
// organizers change, the room follows: a new organizer's account is
// asked in, a former one's is taken out.
//
// Room alias: #samskipnad_g_<group>_queue.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path"
	"strings"
	"unicode"
)

func queueAlias(gid string) string { return "g_" + gid + "_queue" }

// queueOf reads a group's id back out of queueAlias.
func queueOf(local string) (string, bool) {
	g, ok := strings.CutPrefix(local, "g_")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(g, "_queue")
}

// queueTopic tells organizers how to answer.
const queueTopic = "Events sent to the board wait here. React ✓ or " +
	"reply \"approve\" to put one on the board; reply \"decline\", " +
	"and why if you like, to say no."

// submitted puts a submission, new or just answered, on its group's
// queue, in line with the group's other work.
func (m *Mirror) submitted(s Submission) {
	m.self(opSub, map[string]string{"id": s.ID, "group": s.Group})
}

// queueRoom finds a board's queue room, or makes it (create), and
// sees that its organizers' accounts are in and nobody else's.
// Without create, a group with no board or no room yet has none: "".
func (m *Mirror) queueRoom(g Group, create bool) (string, error) {
	if m.subs == nil || len(g.Organizers) == 0 ||
		!create && !g.Board {
		return "", nil
	}
	owner := g.Organizers[0]
	var room string
	var err error
	if create {
		spec := map[string]any{
			"name":   queueName(g),
			"topic":  queueTopic,
			"preset": "private_chat",
		}
		// The bot keeps the door: it asks organizers in and takes
		// former ones out, whoever organizes now.
		power := m.power(g, nil)
		power["users"].(map[string]int)[m.bot] = 100
		spec["power_level_content_override"] = power
		room, err = m.room(owner, queueAlias(g.ID), spec)
	} else {
		room, err = m.find(queueAlias(g.ID))
		if refused(err) {
			return "", nil
		}
	}
	if err != nil {
		return "", err
	}
	if err := m.join(room, owner, ""); err != nil {
		return "", err
	}
	return room, m.queueMembers(room, g)
}

// queueMembers takes out every account that is not one of the
// group's organizers' own, then asks those in. The bot does both.
func (m *Mirror) queueMembers(room string, g Group) error {
	if m.links == nil {
		return nil
	}
	want := map[string]bool{}
	for _, o := range g.Organizers {
		if u := m.links.Of(o).MXID; u != "" {
			want[u] = true
		}
	}
	var res struct {
		Chunk []struct {
			User    string `json:"state_key"`
			Content struct {
				Membership string `json:"membership"`
			} `json:"content"`
		} `json:"chunk"`
	}
	err := m.get("", "/rooms/"+esc1(room)+"/members", &res)
	if unreachable(err) {
		return err
	}
	if err != nil {
		log.Printf("matrix: members of %s: %v", room, err)
	}
	for _, c := range res.Chunk {
		was := c.Content.Membership
		if m.ours(c.User) || want[c.User] ||
			was != "join" && was != "invite" {
			continue
		}
		err := m.call("POST", "", "/rooms/"+esc1(room)+"/kick",
			map[string]any{"user_id": c.User,
				"reason": "Not an organizer of " + g.Name}, nil)
		if unreachable(err) {
			return err
		}
		if err != nil {
			log.Printf("matrix: taking %s out of %s: %v",
				c.User, room, err)
		}
		m.mu.Lock()
		delete(m.invited, room+" "+c.User)
		m.mu.Unlock()
	}
	// A group that changes its name takes this room along.
	err = m.named("", room, queueName(g), queueTopic)
	if unreachable(err) {
		return err
	}
	if err != nil {
		log.Printf("matrix: the name of %s: %v", room, err)
	}
	return m.inviteLinked(room, "", g.Organizers...)
}

func queueName(g Group) string { return g.Name + ": sent to the board" }

// queueAt says whether a room is a board's queue room, and whose.
func (m *Mirror) queueAt(room string) (string, bool, error) {
	if m.subs == nil {
		return "", false, nil
	}
	local, known := m.localOf(room)
	if !known {
		var err error
		if local, known, err = m.lookFor(room); !known {
			return "", false, err
		}
	}
	gid, ok := queueOf(local)
	return gid, ok, nil
}

// submission posts a submission to its board's queue room, once, and
// says under the post how it was answered, once. One answered before
// it was ever posted is let be.
func (m *Mirror) submission(id string) error {
	sub, ok := m.subs.get(id)
	if !ok {
		return nil
	}
	var g Group
	var from, decider string
	m.store.Read(func(st State, _ []Entry) {
		g = st.Groups[sub.Group]
		from = st.People[sub.By].Name
		decider = st.People[sub.DecidedBy].Name
	})
	room, err := m.queueRoom(g, true)
	if err != nil || room == "" {
		return err
	}
	said, err := m.memo(room)
	if err != nil {
		return err
	}
	post := said.posts[id]
	if post == "" {
		if sub.Status != subWaiting {
			return nil
		}
		if post, err = m.post(room, sub, from); err != nil {
			return err
		}
		said.posts[id] = post
	}
	if sub.Status == subWaiting || said.answered[id] {
		return nil
	}
	err = m.send("", room, "m.room.message", "a."+id, map[string]any{
		"msgtype":                "m.notice",
		"body":                   answerText(sub, decider),
		matrixNS + ".submission": id,
		matrixNS + ".answer":     sub.Status,
		"m.relates_to": map[string]any{
			"m.in_reply_to": map[string]any{"event_id": post}},
	})
	if err == nil {
		said.answered[id] = true
	}
	return err
}

// post puts one submission in the queue room and gives its event ID.
func (m *Mirror) post(room string, sub Submission, from string) (
	string, error) {
	c := map[string]any{"msgtype": "m.text",
		"body":                   postText(sub, from),
		matrixNS + ".submission": sub.ID}
	if p, ok := posterOf(sub.Event); ok && m.files != nil {
		b, err := os.ReadFile(m.files.path(path.Base(p.Src)))
		if err != nil {
			return "", err
		}
		name := "poster" + extOf(p.Type)
		uri, err := m.upload(name, p.Type, b)
		if err != nil {
			return "", err
		}
		c["msgtype"], c["url"], c["filename"] = "m.image", uri, name
		c["info"] = map[string]any{"mimetype": p.Type,
			"w": p.Width, "h": p.Height, "size": len(b)}
	}
	var out struct {
		EventID string `json:"event_id"`
	}
	err := m.call("PUT", "", "/rooms/"+esc1(room)+
		"/send/m.room.message/"+esc1("s."+sub.ID), c, &out)
	if err == nil {
		m.mu.Lock()
		m.posts[out.EventID] = sub.ID
		m.mu.Unlock()
	}
	return out.EventID, err
}

func extOf(typ string) string {
	switch typ {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	}
	return ".png"
}

// postText is a submission in words: who sent it, the event, and how
// to answer. With a poster it is the picture's caption, so the
// poster's own words for those who cannot see it come first.
func postText(sub Submission, from string) string {
	ev := sub.Event
	var b strings.Builder
	if p, ok := posterOf(ev); ok {
		fmt.Fprintf(&b, "[Poster: %s]\n\n", p.Alt)
	}
	fmt.Fprintf(&b, "%s sent this to the board:\n\n%s\n%s",
		from, ev.Title, whenWords(ev))
	if ev.Location != "" {
		b.WriteString(", " + ev.Location)
	}
	if ev.Description != "" {
		b.WriteString("\n\n" + ev.Description)
	}
	b.WriteString("\n\nReact ✓ or reply \"approve\" to put it on " +
		"the board. Reply \"decline\", and why if you like, to say no.")
	return b.String()
}

// answerText says how a submission was answered, and by whom.
func answerText(sub Submission, by string) string {
	if sub.Status == subApproved {
		return "Approved by " + by + ". It is on the board now."
	}
	s := "Declined by " + by + "."
	if sub.Reason != "" {
		s += " Why: " + sub.Reason
	}
	return s
}

// upload puts a file in the homeserver's media store and gives its
// mxc:// address.
func (m *Mirror) upload(name, typ string, b []byte) (string, error) {
	u := m.base + "/_matrix/media/v3/upload?filename=" +
		url.QueryEscape(name)
	code, body, err := m.once("POST", u, typ, b)
	if err != nil {
		return "", err
	}
	if code >= 300 {
		return "", &mxError{"POST", "/upload", code, body}
	}
	var out struct {
		URI string `json:"content_uri"`
	}
	json.Unmarshal(body, &out)
	if out.URI == "" {
		return "", fmt.Errorf("upload: no content_uri in %q", body)
	}
	m.Sent.Add(1)
	return out.URI, nil
}

// queueReactions are the reactions that answer a post.
var queueReactions = map[string]string{
	"✓": "approve", "✔": "approve", "✅": "approve", "☑": "approve",
	"❌": "decline", "✗": "decline", "✘": "decline",
}

// verdictOf reads a reply to a post: "approve", or "decline" and the
// reason after it. Anything else is talk.
func verdictOf(s string) (answer, reason string) {
	s = strings.TrimSpace(s)
	first, rest := s, ""
	if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
		first, rest = s[:i], s[i+1:]
	}
	first = plainEmoji(strings.ToLower(strings.TrimRightFunc(first,
		unicode.IsPunct)))
	switch first {
	case "approve", "approved", "godkjenn", "✓", "✔", "✅":
		return "approve", ""
	case "decline", "declined", "avslå", "❌":
		return "decline", strings.TrimLeft(strings.TrimSpace(rest),
			":,-–— ")
	}
	return "", ""
}

// takeQueue: in a queue room, a reaction to a post or a reply to it
// may be an answer. The bot marks a reply it took with ✅, and
// answers one it could not take. Everything else said there stays in
// Matrix.
func (m *Mirror) takeQueue(ev mxEvent, person, gid string) error {
	var c mxContent
	json.Unmarshal(ev.Content, &c)
	rel := c.RelatesTo
	var answer, reason, to string
	switch ev.Type {
	case "m.reaction":
		if rel.RelType != "m.annotation" {
			return nil
		}
		answer, to = queueReactions[plainEmoji(rel.Key)], rel.EventID
	case "m.room.message":
		if rel.RelType == "m.replace" || c.MsgType != "m.text" {
			return nil
		}
		answer, reason = verdictOf(stripReply(c.Body))
		to = rel.InReplyTo.EventID
	}
	if answer == "" || to == "" {
		return nil
	}
	id, err := m.postedAt(ev.RoomID, to)
	if err != nil || id == "" {
		return err
	}
	if sub, ok := m.subs.get(id); !ok || sub.Group != gid {
		return nil
	}
	err = m.subs.decide(m.store, id, person, answer, reason)
	switch {
	case err == nil:
		m.Taken.Add(1)
		if ev.Type == "m.room.message" {
			m.send("", ev.RoomID, "m.reaction", "ok."+ev.EventID,
				map[string]any{"m.relates_to": map[string]any{
					"rel_type": "m.annotation",
					"event_id": ev.EventID, "key": "✅"}})
		}
	case errors.Is(err, errDecided):
		// Answered already, here or on the web; the bot said so
		// under the post.
	default:
		m.send("", ev.RoomID, "m.room.message", "no."+ev.EventID,
			map[string]any{"msgtype": "m.notice",
				"body": "Not taken: " + err.Error(),
				"m.relates_to": map[string]any{
					"m.in_reply_to": map[string]any{
						"event_id": ev.EventID}}})
	}
	return nil
}

// postedAt finds the submission a post in a queue room is about, or
// "" when the event is no post of the bot's.
func (m *Mirror) postedAt(room, eventID string) (string, error) {
	m.mu.Lock()
	id, ok := m.posts[eventID]
	m.mu.Unlock()
	if ok {
		return id, nil
	}
	var ev struct {
		Sender  string         `json:"sender"`
		Content map[string]any `json:"content"`
	}
	err := m.get("", "/rooms/"+esc1(room)+"/event/"+esc1(eventID), &ev)
	if refused(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, answer := ev.Content[matrixNS+".answer"]
	if ev.Sender == m.bot && !answer {
		id, _ = ev.Content[matrixNS+".submission"].(string)
	}
	m.mu.Lock()
	m.posts[eventID] = id
	m.mu.Unlock()
	return id, nil
}
