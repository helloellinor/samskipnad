# The protocol

This began as a sketch on 2026-12-18 (in `demos/protocol`) and
became Samskipnad on 2026-12-19. Three groups with little in common,
kept as one log of changes:

| Group | How its events are joined | Size |
|---|---|---|
| Children's football team | everyone is asked; parents answer | 4 + parents |
| Yoga studio | members book a place in a class | 150 members |
| Language society | anyone may drop in on the weekly café | 4 + visitors |

The same log is read out as iCalendar, ActivityPub and Matrix. The web
page is one more reader of it, with no special rights.

The questions it tries to answer: can a group leave Spond (or a
studio system) without asking everyone to install a new app, without
anyone owning the group's data, and without the design assuming the
group is a sports team?

## Run it

    go run ./cmd/samskipnad -dev -addr localhost:8101
    go run ./cmd/samskipnad -dev -log /tmp/groups.jsonl

Standard library only. Without `-log` it lives in memory and starts
from the seed each time. Open it at `localhost`, since passkeys refuse
a bare IP address.

`-dev` turns on the developer page and the shortcuts below (be
anyone, read the whole log). Leave it off on any server others can
reach. `-origin` is the address people use, e.g.
`https://example.org`; passkeys belong to its host name.

### On Heim

Live at https://samskipnad.tail3b07b9.ts.net, with its own Matrix
homeserver on the same name. How it runs, ships and upgrades is in
`deploy/heim/README.md`. The first copy at
https://matrix.tail3b07b9.ts.net:10000 was stopped on 2026-12-19.

The stylesheet on heim is `~/utplassering/samskipnad/stil/static`,
a copy of kjernekraft's `static`, so the studio's own deploy can
change without changing this. Shipping a new Samskipnad refreshes it
(`deploy/heim/README.md`, "Ship a new Samskipnad").

### Passkeys

`passkey.go` and `passkey.js`, cut down from Gehør's
(`gehoer/cmd/server`, `gehoer/web/account.js`). Nobody is remembered
until they ask to be: the cookie is set when you make a passkey
(joining or starting a group) or sign in with one, and at no other
time. The keychain on the phone or computer keeps the passkey and
brings it to the person's other devices. A browser without passkeys
still gets in, by cookie alone, and the week page then offers to
make one.

The public keys sit beside the log (`<log>.passkeys.json`), never in
it: the log is copied to Matrix and the fediverse.

**Passkeys and moving.** A passkey belongs to one site name. A group
that moves from a Pi to the hackerspace keeps its passkeys only if it
keeps its name, e.g. `maallaget.no` pointed at whichever machine
holds it. Under someone else's name (`bitraf.no/maallaget`) people
would make new passkeys after a move. That is one more reason for
the readable group addresses in "Not done".

This happened on 2026-12-19: the only passkey was made at
`matrix.tail3b07b9.ts.net:10000`, and at the new address the
browser had none to offer. "Sign in" in the header then said
nothing at all. Now every sign-in failure is written in plain words
under the button that was pressed (`passkey.js`, `say`), the server
logs each refused sign-in with its reason, each passkey is kept
with the site name it was made for, and the app says at start how
many it keeps for another name (`sayElsewhere`). The tests are in
`signin_test.go`.

### Safe enough for strangers (2026-12-19)

- **Forged requests** (`guard.go`). Every POST passes a guard in
  front of all routes. The browser's own word (`Sec-Fetch-Site`, or
  `Origin` from older browsers) must say it came from this site, and
  the form must carry a token: a hidden `csrf` field, or the
  `X-CSRF-Token` header that `passkey.js` sends from
  `<meta name="csrf">`. The token is the sign-in cookie signed once
  more. Someone not signed in has nothing kept about them, so their
  forms (joining, starting a group, signing in) rest on the
  browser's word. Every answer also says `X-Frame-Options:
  SAMEORIGIN`, `Referrer-Policy: same-origin` (calendar and invite
  links hold secrets) and `nosniff`.
- **Calendar links** (`feeds.go`). `/ical/{secret}.ics` (the word is
  iCalendar's, RFC 5545, chosen 2026-12-19). The page's button is
  the same address as `webcal://`, so one tap subscribes; the
  `https://` address sits under it to copy (Google Calendar's "From
  URL" wants https). One for each
  person (on `/you`: everything they and their children are on) and
  one for each group (on the group page, for its members: all its
  events, private ones too). "New link" (`POST /you/ical`,
  `/g/{gid}/ical`) makes another and kills the old; for a group,
  only an organizer can. `/calendar.ics?who=` is
  left for `-dev` only.
- **The public face** (`public.go`), with or without `-dev`: a
  group's open timetable `/g/{gid}/calendar.ics`, WebFinger, and
  ActivityPub's `/ap/g/{gid}`, its outbox and `/ap/events/…`. Public
  events only. Until 2026-12-20 these were registered behind `-dev`
  by mistake, so the live site answered 404.
- **Public boards** (`board.go`). An organizer opens the board under
  Run the group (`Group.Board`, `POST /g/{gid}/run`). Then
  `/board/{gid}` shows the public events of the next seven days to
  anyone, and `/e/{key}` shows a visitor what, when and where,
  without the names of people coming. A signed-out `/g/{gid}` goes
  to the board. A group without a board shows a visitor nothing.
- **Posters** (`poster.go`). An organizer puts one picture on an
  event (`POST /poster/{key}`), always with words for anyone who
  cannot see it; the log refuses a poster without them. JPEG, PNG
  or GIF, up to 10 MB and 10000 pixels a side (read from the
  header, before anything is unpacked). The picture is not kept as
  it came: `resize.go` turns it the way its EXIF says, makes copies
  600 and 1200 wide (a narrower one stays at its own width) by
  averaging pixels, and encodes them again, JPEG as JPEG and the
  rest as PNG. Only pixels survive; place, camera and date do not.
  WebP is refused with a plain message (the standard library has
  no WebP decoder), and a GIF that moves keeps its first picture.
  Each copy is kept beside the log like a paper; the event holds a
  JSCalendar Link for each, with `rel: "icon"`, `display:
  "graphic"`, the words as its `title`, and its `width` and
  `height`. Pages offer them as a `srcset`.
- **The board's two views** (`/board/{gid}`). The list has a tile a
  day, events in time order with a small poster beside each.
  `?view=posters` is the wall: every poster at its lane's width and
  its own height, never cropped, filtered or tinted (a test reads
  the sheets for that). `?day=2026-12-24` shows one day in either
  view. The wall is laid with CSS grid lanes, and with columns where
  a browser has no lanes yet. An event without a poster is a plain
  card of words, the same width. `board.css` turns kjernekraft's
  accents to ink and hairlines, so the posters carry the colour; it
  is linked inside `<main>` and leaves with the page. The poster is
  in the feeds too:
  iCalendar `IMAGE;DISPLAY=GRAPHIC` (RFC 7986; public events only,
  since a calendar has no cookie), ActivityPub `image` with the
  words as `name`, and `og:image` with `og:image:alt` on the board
  and on a visitor's event page.
- **Submissions** (`submit.go`, `submitpage.go`). Anyone signed in
  who has a passkey can send an event, with a poster if they like,
  to an open board (`/board/{gid}/submit`). It waits in
  `<log>.submissions.jsonl`, beside the log and never in it, so
  nothing unapproved reaches the mirror, the feeds or ActivityPub.
  Three may wait per person. The board's organizers answer on
  `/board/{gid}/queue`: approve puts the event in the log in the
  approver's name (an event needs an organizer); decline takes a
  reason if they like. The sender sees each one and how it stands
  under "Events you sent" on `/you`. A waiting poster is served
  only to its sender and the board's organizers.
- **The queue in Matrix** (`queueroom.go`). Each board with
  submissions gets a private room, `#samskipnad_g_<group>_queue`,
  outside the group's Space. Only the organizers' own linked
  accounts are asked in; when organizers change, the bot (which
  holds power there) asks the new ones in and takes former ones out.
  Each submission is posted once by the bot: an `m.image` of the
  poster (uploaded to the homeserver's media store) with the event
  in words as its caption, or the words alone. A ✓ or ✅ reaction
  approves, ❌ declines; a reply starting "approve" or "decline"
  does the same, and words after "decline" are the reason. The
  answer goes through the same `decide` as the web queue (only an
  organizer, only once), and however it was answered, the bot says
  so under the post. Tried against a real Zendrite on 2026-12-21.
- **Recovery codes** (`recover.go`). On `/you`, "Make codes"
  (`POST /you/recovery-codes`) shows
  eight codes once (`Cache-Control: no-store`); making new ones kills
  the old. The recovery page takes one: each works once, any case,
  with or without dashes, thirty tries a minute. It has a name in
  each language, chosen 2026-12-19: "Account recovery" at
  `/account-recovery` and "Gjenoppretting" at `/gjenoppretting`,
  one page under both (the title follows the address; both share the
  form token and the limit). Using a code signs that person
  out on every other browser, so a lost phone's cookie stops working.
- **Backup** (`backup.go`). `-backup DIR` copies the log (from
  memory, never half an entry), the key, the passkeys and the secrets
  to `DIR/<date>/` at start and once a day, and papers to
  `DIR/files/`; the last 14 days are kept. Same disk is no backup
  against the disk: point it elsewhere, or copy it off.

The secret parts sit in `<log>.secrets.json` beside the log, never in
it: calendar secrets, the sha256 of each unused recovery code, and a
count of how often each person was signed out everywhere. The cookie
signs that count once it is above zero, so cookies made before this
change still work. Copy this file with the log when a group moves.

### The screens

`product.go` and `product.html`. What a coach, a parent or a studio
member sees. Every page is built like a kjernekraft page, from
kjernekraft's parts, on all widths (`-style ~/kjernekraft`, read only:
the CSS parts and a subset of the scripts are joined per request).
The screens are tiles in one, two or three columns (`ruter.css`);
`docs/wireframes/LAYOUT.md` says what sits where.

- `/`: your week. A greeting (`h1`) and one briefing sentence ("Next
  is Training, Sat 19 Dec at 18:00. You have 3 answers to give."),
  then "This week" by time, each row saying how you stand, and "Free
  places". Your groups in the third column.
- Picking a row fills the Answer tile (`/?vald={key}`): a switch
  for you and one for each child. On a phone the tile is a sheet
  along the bottom, shut until a row is picked.
- `/create`: a new event. Its title is the page's heading, grey "New
  event" until you write over it; the rest is a sentence under it:
  "On [day] at [time] [for an hour] in [the hall], [once]. [Everyone
  is asked], room for [any] people." Picking "until" as the length
  shows the last day and its time (CSS `:has()`), for a camp or a
  tournament weekend.
- `/e/{key}`: one event: your answers, who's coming as kjernekraft's
  tabs (`.faner`), where (name, address, the coordinates to copy,
  OpenStreetMap and the phone's own map app through `geo:`), the
  papers, a form for you and each child, and the chat. "Add to
  calendar" gives the event alone as `.ics`. Whoever runs the group
  writes over the title where it stands, changes place, papers and
  form in sentences under these and reads the answers there
  (`eventpage.go`). A visitor who may answer gets
  kjernekraft's dock instead (`/dokk/{key}`).
- `/groups` and `/g/{gid}`: your groups; one group: what's coming
  up, the chat, the next posters, the people, the calendar link. `?chat` is the chat alone, for a phone.
- `/g/{gid}/run` (`rungroup.go`), for whoever runs the group: name
  and description, how people take part, the invite, the public
  board, the reminders. One form with one Save, one `group.put` in
  the log, none when nothing changed. A new name reaches the
  group's Matrix rooms too (`named` in `mirror.go`).
- `/` for someone not signed in: what Samskipnad is, the three ways
  to take part drawn as real rows, "Start a group" as a sentence, and
  signing in with a passkey
- `/join/{invite}`: the group's name and who invited you, then a
  sentence: "I'm [name], and [I take part myself]. Children I answer
  for: [ ] [ ]. Join with a passkey"
- `/you`: your numbers for texts and your children's, in one form;
  your calendar link, passkeys, recovery codes, the children you
  answer for, signing out

A heading never stands over a field for the same thing: the title is
the field (`tittelfelt`, `tittel.js`), after the name in Gehør's
greeting. It is a dotted line under a title; Enter is done, Escape
puts back what was there. An event's saves when you leave it, and its
Matrix room is renamed. In a tile, the tile's heading is the label.

People are names in two columns. More than eight fold into a row of
faces and "Ada, Aurora, Eline and 45 more", which opens the whole
list there (`folk.go`).

A group's colour is the wing down the left edge of its rows, as a
kind of class has in kjernekraft (`.slag-*`). Rows are kjernekraft's
`.timerad` with its clock mark (dagmerke). `merkeform.go` is a copy
of kjernekraft's, and the mark's templates are copied into
`product.html`; change them there first.

The header and `<main>` boost what is in them: a link or a form swaps
`<main>` and moves the address, and the header stays. What asks for
something smaller names its own target. Signing in and out, files and
calendar addresses are left to the browser (`hx-boost="false"`). A
link in the header or a list of groups is fetched while the pointer
rests on it (`preload`), and kept three seconds, only as long as
nothing changes (`nytt.js`).

A page's tiles are one region (`#vike`, `#hending`, `#gruppe`). A row picked (`/?vald={key}`), an answer or any
form on the page brings the whole region back as it now stands, and
idiomorph changes only what differs. So one request updates every
count and list, and scroll and keyboard stay put. What you have typed
and not sent is kept, and so are lists you opened (`utkast.js`). A
new line in the chat takes the phone's chat row along
(`hx-swap-oob`). A new event that fails comes back as the form with the
reason under the title; one that works moves you to the group with `HX-Location`. No
`<script>` in the templates. Names people typed carry `lang="no"`,
so the titles hyphenate long words the way kjernekraft's do.

A form shuts its buttons while it is sent (`hx-disabled-elt`), and the
one pressed shows it at once (`ventar.js`), so two presses are one.
Rows picked quickly queue up and the last one wins (`hx-sync`). What
cannot be undone has `hx-confirm`, and the button itself asks instead
of a dialog (`stadfest.js`). A file on its way fills a line.

When a request fails, the page stays as it was and `melding.js` says
why at the foot of the window. A sign-in that has run out is met in
one place, `signedout.go` (`HX-Redirect`). What a page fetches by
itself is marked `data-stille`: it fails quietly, and never moves the
page. The browser keeps no pages (`historyCacheSize` 0), so Back asks
the server. htmx is our own copy, in `lib/`. The patterns, with
snippets to copy into other projects, are in `docs/htmx.md`.

An open page hears when something changes: one stream, `/live`
(server-sent events, `live.go`), opened by `<body>` while you are
signed in. It carries names and never content. The region that listens
for a name (`hx-trigger="sse:…"`) then asks for itself again, with your
own rights. The region knows which log entry it was drawn after
(`#nr`), so news of your own press does not fetch twice, and a page
that is old when it lands asks again (`nytt.js`). A line that breaks
is caught up from there. The chat shows fifty lines, and older ones as
you scroll up or by the link "Older" (`?n=100`). A proxy in front must pass the stream
on unbuffered. Over plain HTTP/1.1 a browser holds six connections to
one address, so the seventh tab waits; HTTP/2 (Tailscale's) has room.

The header is kjernekraft's without the studio's ring mark; the word
alone is Samskipnad's.

### Places, papers, forms, long events

A place is three fields on the event: `location` (what people call
it), `address`, and `coordinates` as a `geo:` URI (RFC 5870). An
organizer pastes a pin: two numbers, or a link from Google Maps,
Apple Maps or OpenStreetMap; `place.go` reads the numbers out of it.
Nothing asks a map service. The pin goes out as iCalendar `GEO` and
as an ActivityPub `Place` with `latitude` and `longitude`.

A paper is a file kept in `<log>.files/`, named by its sha256, and
linked from the event as a JSCalendar `link` (`rel: enclosure`;
iCalendar `ATTACH`, ActivityPub `attachment`). Moving a group is
copying the log and that folder. Only people who may see the event
get the file; only PDFs and pictures open in the tab, everything
else is downloaded, and all of it is served with
`Content-Security-Policy: sandbox`. Up to 10 MB.

A form is a list of questions on the event, yes-or-no or in words,
asked "before" or "on the day" (`during`, which opens an hour before
the start). Answers are a new op, `form.answer`, per occurrence and
person; a parent answers for a child. They stay on the group's own
server: the Matrix mirror leaves them out, as it leaves out money.

An event that runs over several days is a longer `duration`. Lists
show it on every week it touches; the row says "3 days", the clock
mark is full, and the page says "Fri 25 Dec at 17:00 until Sun 27
Dec at 15:00".

With `-dev`, the old developer page (pick who you are, see the log)
is at `/dev`. Two shortcuts for trying things, for a demo only:
`/dev/signin?as=ola&to=/` and `/dev/phone?p=/` (any page in a
390 px frame). Signing in is a signed cookie, key in `<log>.key`.

### With a real Matrix server

[Zendrite](https://codefloe.com/pat-s/zendrite) is a Matrix
homeserver written in Go (a 2026 fork of Element's Dendrite). Built
from source at v4.0.0, with SQLite and federation off:

    go build -o bin/ ./cmd/zendrite ./cmd/generate-config ./cmd/generate-keys
    bin/generate-keys --private-key data/matrix_key.pem
    bin/generate-config -dir ./data -appservices ./appservices > zendrite.yaml
    bin/zendrite -config zendrite.yaml -http-bind-address 127.0.0.1:8102

`appservices/samskipnad.yaml` registers Samskipnad as an
*application service*: a `url` where the app listens (the
homeserver pushes events there), an `as_token` and `hs_token`, and
an exclusive user and alias namespace `@samskipnad_.*:localhost`,
`#samskipnad_.*:localhost`. `deploy/heim` has the real one. Then:

    go run ./cmd/samskipnad -log /tmp/groups.jsonl \
      -matrix http://127.0.0.1:8102 -matrix-server localhost \
      -matrix-registration path/to/appservices/samskipnad.yaml

At start, the whole log is replayed into Matrix. That takes about 25
seconds for the demo's 221 entries, mostly waiting out the
homeserver's rate limit. Each step is safe to repeat, so a restart
just checks everything again. After that, every click is sent within
a second. The page footer shows how many requests went through and
any failure.

## One model, no "kind of group"

Nothing in the model knows whether a group is a team, a studio or a
society. The difference lives in three places, all borrowed from
existing standards:

- **`joinMode` on each event** (FEP-8a8e's values): `invite` means
  every member is asked and expected to answer. `restricted` means
  members book a place. `free` means anyone may come. A group can mix
  them: the language society has a free café and an invite-only
  annual meeting.
- **`recurrenceRules`** (JSCalendar): a weekly class is one event,
  and an answer names the week it is for (`recurrenceId`).
- **`guardians` on a person** (Spond's field): who may answer for
  whom. Only the team uses it, and the others never notice.

A person exists once across all groups. Ola is a football parent and
a member of the language society; Nora is a football parent and does
yoga. Each gets one personal calendar covering everything they and
their children are on.

What a viewer sees follows the join mode as well. At a team event,
everyone in the group sees the whole roster, which is how Spond
works. At a booking or a drop-in, members see a count and their own
place; only organizers see names. A studio member has no business
knowing who else booked Monday's class.

## What to try

1. **Studio, as Nora.** Monday's Vinyasa is full (20 of 20) with
   people waiting. Cancel, and the first in line gets the place. The
   order comes from the log, so every server holding the log agrees
   on who is next.
2. **Language society, as Amir (visitor).** He is in no group, but
   the café is `free`, so he can say he is coming. He cannot see the
   annual meeting, which is private.
3. **Team, as Ola.** He answers for Emil and Aksel and nobody else.
4. **Try to break it.** Kari (the coach) cannot touch the studio.
   "Maybe" is refused for a booking: you have a mat or you don't.
   Torleiv cannot book a class without being a studio member.
5. **`/matrix`**: search for `refused` and `join_rule`.
6. **Calendars**: `/g/studio/calendar.ics` is the open timetable,
   with weekly classes as `RRULE`s. Nora's own, across all her
   groups, is the secret link on her `/you` page.

## The log

The operations, all in `model.go`: `person.put`, `group.put`,
`group.join`, `event.put`, `rsvp`, `form.answer`, `message.post`,
`payment.request` and `payment.settle`. Every
entry is checked against the state before it, including on replay, so
a log from another server is not trusted just because it is a log.

## What maps to what

| Here | iCalendar | ActivityPub | Matrix |
|---|---|---|---|
| Group | `X-WR-CALNAME` | `Group` actor | Space |
| Event | `VEVENT` | `Event` (FEP-8a8e) | own room + state event |
| Weekly series | `RRULE` | one Event per week | one room |
| `joinMode` | none | `joinMode` | `join_rules` |
| RSVP status | `PARTSTAT` | not settled | state event, key = user |
| Waiting | `TENTATIVE` (lossy) | none | derived from order |
| Guardian | none | none | none (see below) |
| Payment | none | none | state event in Space |
| Privacy | open feed / personal feed | public only | everything |

The join modes map onto Matrix closely. `invite` is the `invite` join
rule, `free` is `public`, and `restricted` is Matrix's own
`restricted` rule: "members of this Space may join this room". That
is a studio class exactly.

The vocabulary is borrowed. Event fields are JSCalendar (RFC 8984).
RSVP values (`needs-action`, `accepted`, `tentative`, `declined`)
are JSCalendar's `participationStatus` and iCalendar's `PARTSTAT` at
once.

## Research, 2026-12-18

**Spond earns on payments.** The app is free; the fee is per payment.
Third-party reviews give about 2.5% plus a small flat fee in
Europe and US$1 + 3.29% in the US ([Hiive][hiive],
[Play2Earn][p2e], [ZUI][zui]). Not checked against Spond's own pages.
So the thing to replace is the payment path, and a group that settles
by Vipps or bank transfer to its own account pays nothing to anyone.
Studio systems charge differently (monthly fees); kjernekraft's
`BLUEPRINT.md` compares five of them.

**Spond's data has a known shape.** The unofficial client
[Olen/Spond][olen] (Python, username and password) reads events whose
`responses` hold `acceptedIds`, `declinedIds`, `unansweredIds`,
`unconfirmedIds` and `waitinglistIds`; members carry a `guardians`
list. Its `ical.py` already exports to .ics. An importer in the
manner of kjernekraft's `yogo/` (read, convert, dry run first) is
realistic, and `yogo/` itself is the importer for studios.

**ActivityPub events: half a standard.** [FEP-8a8e][fep8a8e] (draft)
fixes the Event object: `name`, `startTime`, `endTime` required;
`timezone`, `eventStatus`, `joinMode` (`free`, `restricted`,
`external`, `none`, `invite`), `Place` or `VirtualLocation`. It
leaves RSVPs to FEP-1cbd, which I could not find in the FEP
repository. Implementations disagree: Mobilizon uses `Join`,
Friendica `Invite` with `Accept`/`Reject`/`TentativeAccept`, and
ActivityPub gives `TentativeAccept` no side effects
([Mobilizon #922][mob922]). Conclusion: use ActivityPub for the
public timetable only; do not put RSVPs through it yet.

**Matrix: calendars are being worked on.** A talk at the Matrix
Conference 2026 maps JSCalendar onto Matrix state events, with a
prototype in the Tammy client ([talk][mxcal]). No MSC yet. Custom
state events with a reverse-domain prefix are allowed today.

**Matrix auth rules decide two questions.** A state event whose
`state_key` starts with `@` is refused unless the sender is that user
([room v6 rules][v6]). Good: an RSVP keyed by your own ID can only be
written by you, enforced by every homeserver. Bad: Ola cannot write
Emil's. And the key must be exactly the user ID, so `@nora:…/week-3`
is refused too: one key has to hold all weeks of a series (the
sketch uses `recurrenceOverrides`, JSCalendar's word, inside it).
[MSC3757][msc3757] would allow `@user_suffix` keys and let a higher
power level overwrite them.

**PlatformOcean** ([arXiv 2507.01239][po]): one server per
community, one client that joins many. That is Spond's shape without
the company. It leaves out roles and money.

## Open questions

1. **Parents answering for children: solved, tried on Zendrite.**
   Samskipnad is an application service, which may act as any user in
   its namespace. It checks the guardian rule itself, then writes
   Emil's RSVP *as Emil*. Tested by hand against the running server:
   Ola writing Emil's key is refused
   (`sender "@demo_ola" is not allowed to modify the state belonging
   to "@demo_emil"`); the same write as Emil is accepted; Emil cannot
   overwrite Ola's. In the mirror, every answer a parent gave arrives
   with the child as sender. The catch: children's accounts must live
   in Samskipnad's namespace, on the group's own homeserver.
2. **One key per series** grows with every week, and two devices
   answering for different weeks at once can overwrite each other.
   A 12-week class is fine; a year-round one may not be.
3. **Room per event or one room per group.** Room per event gives each
   event its own chat and clean RSVP keys. A studio with twelve
   weekly classes gets twelve rooms (one per series), which is fine;
   a room per occurrence would not be.
4. **Who sees whom.** Rosters are hidden by join mode on the page,
   but in Matrix every room member can read every state event. A
   studio class room would show all bookings to everyone in it.
   Bookings may need to go to the organizer only, not into the room.
5. **The personal calendar feed** had no secret in its URL. Solved
   2026-12-19: `/ical/{secret}.ics`, renewable (above).
6. **Attendance** (came / did not come) is in kjernekraft's model but
   in none of the three protocols.
7. **Studio money** (memberships, punch cards) is far richer than a
   payment request. It stays local, in kjernekraft's ledger; only the
   booking needs to travel.

## Names to choose together

All names here are placeholders. The ones that end up on the wire:

- the reverse-domain prefix for Matrix event types: chosen
  2026-12-19 by Matrix's convention, the homeserver's name turned
  round, `net.ts.tail3b07b9.samskipnad`
- the application service's user and alias namespace: chosen the
  same day the way bridges do it, `samskipnad_`
- the six operation names in the log
- the folder name, and the word for "group" in the interface
- the screens' routes (`/create`, `/e/`, `/dokk/`,
  `/groups`, `/g/`, `/g/…/run`, `/join/`, `/answer`, `/dev/…`), and
  the cookie `who`. The classes of our own are in
  `ruter.css` and `board.css`; the rest are kjernekraft's
- the list names on an event ("Coming", "No answer", "Booked",
  "Waiting")
- the three ways to take part, in the interface: "Everyone is asked",
  "People book a place", "Anyone can come"

## How the Matrix copy works

`mirror.go`. Each group is a Space; each event (a weekly series
counts as one) is a room inside it, found again by its alias
(`#samskipnad_e_<uid>`). Join rules follow `joinMode`: a studio member
joins the studio's Space first, and Matrix's own `restricted` rule
then lets them into the class room.

One goroutine per group. A studio's 150 members booking at once do
not queue behind the football team, and order inside each group is
kept.

Each group also gets its own chat room in its Space
(`#samskipnad_g_<gid>_chat`), which anyone in the Space may join.

## Matrix both ways

Since 2026-12-19 what members write in Matrix comes back into the
log (`appservice.go`). The log is still the truth; Matrix is where
people talk.

**Linking.** On `/you` a member types their own Matrix ID (any
server: `@ola:matrix.org`, or an account on Samskipnad's own). The
bot, `@samskipnad:<server>`, opens a room with that account and
writes a six-digit code in it. The member types the code back on
`/you`. Now that account is theirs here: it is invited to the Space,
the group's chat and the events they are asked to, in every group
they belong to (`link.go`). Codes last 30 minutes, take five
guesses, and come at most once a minute. The links sit beside the
log in `<log>.matrix.json`, like passkeys, never in it.

**Only linked accounts count.** A message from any other account (a
stranger in a federated room, a café visitor in Element) stays in
Matrix. A linked account then has exactly its person's rights:
Store.check decides, as it does for the web.

**Chat.** A text message in an event's room or a group's chat is a
new op, `message.post`, in that chat. The event page and the group
page show the same chat (`chat.go`), and the list asks again when the
page's stream says there is a new line (`live.go`). What is said on
the web goes to Matrix as the person who said it.

**Answering from Element (or any client).** For each sitting of an
event the bot posts a question in the event's room, once: for a
single event at once, for a weekly one about a week ahead (the
scheduler, under "Reminders"). "Away match, Saturday 26.12. at
11:00. Coming? Reply yes, no or maybe to this, or react 👍, 👎 or
🤔." Nudges and reminders come later in the bot's own room with
each person, and are answered the same way.

- Reply to it (Element: hover, *Reply*) with `yes`, `no` or `maybe`;
  `ja`, `nei`, `kanskje` work too. A parent adds names: `yes Emil`,
  `no Aksel`, `ja Liv og Sofie`, `yes all`. With no name, the answer
  is for yourself if you take part, otherwise for all your children
  who do.
- Or react to it: 👍 yes, 👎 no, 🤔 maybe.
- The bot marks a reply it took with ✅. If the answer does not fit
  (`maybe` for a booking, a full class is a waiting place, not a
  refusal) it says why, as a reply.
- A reply of five words or more is talk, and goes in the chat.
- Taking back a reaction (or deleting the reply) takes back the
  answer it gave, unless a later answer has replaced it: back to
  "not answered" for an invitation, otherwise to "not coming".

**Leaving and unlinking.** Someone who leaves a room stays out: the
mirror asks the room before inviting, and invites again only when
they link their account anew. Unlinking on `/you` kicks the
account from the group's Space, its chat and its events' rooms.

Replies and reactions work in every client, which custom state
events do not; the RSVP state event (`…rsvp`, keyed by the member's
puppet) is still written, by the mirror, from the log. Reply words
are the same ones an SMS answer uses (below).

**No echo, no doubles.** Everything Samskipnad writes comes back to
it from the homeserver. Events from the bot or a puppet are dropped.
What came from Matrix carries its Matrix event id in the log entry
(`"matrix": "$…"`) and is never sent back; the same event id is
refused a second time, so a transaction sent twice changes nothing,
even after a restart. Going out, a message carries its log entry
number and a question the sitting it asks about; at start the
mirror reads a room's history once before writing in it, so a
replay says nothing twice.

**Homeserver away.** When the homeserver does not answer (it starts
after the app, or restarts), each group's copy waits on the entry it
got to and tries it again, after one second, then longer, up to a
minute apart; the group's later entries wait behind it. So the two
can start in any order. A refusal is no reason to wait: that entry
is written down as failed and the copy goes on.

## Texts (SMS)

Since 2026-12-19, for members with an ordinary phone (`sms.go`,
`smsgateway.go`, `smspage.go`). A spare Android phone with a prepaid
SIM (Telia's network) carries the texts. It runs a small gateway app
that dials out to Samskipnad over HTTPS; its whole contract is
`docs/sms-gateway.md`.

    go run ./cmd/samskipnad -dev        # a fake gateway; see /dev/sms
    samskipnad -log groups.jsonl -sms-add-device pixel   # a token
    samskipnad -log groups.jsonl -sms phone -sms-number +4791234567

**Numbers.** On `/you`, a member gives a mobile number (E.164; eight
digits alone are Norwegian) and how questions should come: Matrix
only, SMS, or both. A parent does the same for each child, and gets
the child's questions on their own phone anyway. Numbers stay out of
the log, which is copied to Matrix: they sit with everything else
about texts in `<log>.sms.jsonl`, a journal of its own.

**Consent.** A new number gets one text: "Ola asked for texts …
Reply JA to agree, or STOPP to never be asked again." Nothing else
goes to it for that person until the phone answers JA (or START), so
nobody can sign up a number they cannot read, as with Matrix
accounts. Asked again at most once an hour.

**STOPP and START.** STOPP (or STOP, AVSLUTT, UNSUBSCRIBE), the
whole text, stops all texts to that number, whoever it belongs to,
and takes back what was waiting to go. START turns them on again,
and questions not yet sent come. One confirmation each; a second
STOPP gets none. All of it is in the journal, with the text it came
from.

**Questions.** As the bot asks in Matrix: for each sitting not yet
begun, a single event at once and a weekly one about a week ahead.
Everyone asked gets one, guardians on behalf of their children, one
text per phone; people who have answered already are left out. At a
booking or a drop-in only those who said yes to the series before are
asked, as only they are in its Matrix room. Each event gets a short
code the first time (the title's first letter and a number: `T2`):

    Training, Tue 22.12. 17:30, Example Arena, pitch 1. Aksel and
    Emil: coming? Reply JA, NEI or KANSKJE T2.

The place goes, then the title is cut, to keep it to one text.

**Answers.** JA, NEI, KANSKJE (and yes, no, maybe: `parseAnswer`,
as in Matrix), with the code anywhere in the text, and a child's
first name (`ja T2 Emil`). Without a code, it is for the only
question open; with several open, a reply asks which. Without a
name, it is for those the text was about. The answer is
checked like any other (`answersFor`, Store.check), and a short
reply says what was written down: "OK: Emil, coming to Training,
Tue 22.12." or "Not taken: …".

**Talk.** Any other text from a member goes into the chat of the
event the number was last asked about (two weeks back at most), or
of the event whose code it starts with, or else of their group if
they have only one. It carries the gateway's id (`"sms"` in the log
entry, never the number), is marked SMS on the page, and goes to
Matrix as the person's puppet with "(SMS)" in front.

**Strangers.** A text from a number nobody confirmed changes nothing
and gets nothing back. Only the number and what was done are kept,
not the words.

**Limits.** At most `-sms-rate` texts to the gateway in any window
(30 per 30 minutes by default, Android's own limit) and
`-sms-day-cap` SMS parts a day (200), counted as the phone network
counts them: 160 characters, or 70 with a letter outside GSM-7
(æøå are in it). Over a limit, texts wait; a question, nudge or
reminder whose sitting has begun by then is dropped. Answers to
STOPP and START go first, then other answers, requests for consent,
reminders, nudges and questions.

**Twice is once.** A text that comes in is known by device and the
gateway's id, so sending it again changes nothing, even after a
restart; a chat line is refused by the log itself the second time.
A text handed to the phone and not reported within ten minutes is
handed out again with the same id, and the app sends an id once. A
late or repeated status report changes nothing.

One `Gateway` interface (Routes, Run) holds the phone, the fake, and
later Twilio or a Norwegian aggregator.

## Reminders

Since 2026-12-19 (`schedule.go`), as Spond's automatic reminders. For
each sitting of each event, three kinds of job:

| Job | When, by default | To whom |
|---|---|---|
| the question | when the event is published; a weekly one's a week and a day before each sitting | everyone asked who has not answered |
| a nudge | 3 days before, and the day before | those who have not answered, only where everyone is asked |
| a reminder | 3 hours before | those who said yes before it came due and have a place (not the waiting list) |

A guardian hears about each child of theirs: a nudge names only the
children still unanswered, a reminder only those coming.

    No answer yet: Away match, Sat 16.1. 11:00, Example Arena.
    Aksel: coming? Reply JA, NEI or KANSKJE A1.
    Reminder: Away match, Sat 16.1. 11:00, Example Arena. Aksel is
    coming. Not after all? Reply NEI A1.

**Which way.** As each person chose on `/you`: Matrix (the default),
SMS, or both. In Matrix the question goes in the event's room;
nudges and reminders come from the bot in the person's own room with
it (where their linking code came; made if it is missing), with the
place's address as well. Replying or reacting to one there is an
answer; with no name in it, for exactly whom it was about. Texts go
only to numbers that said JA and not STOPP, and count against the
rate and the day cap (above). A number due both the question and a
nudge gets only the nudge, which asks the same.

**When.** Steps that would fall between 22:00 and 08:00 (Oslo) come
at 21:00 the evening before. A step before the event was published
never was, and a nudge comes at least twelve hours after the
question. Dates are written the Norwegian way (`16.1.`, 24-hour
clock, Oslo time); every word sent is in `texts.go`, ready for
English, bokmål and Nynorsk.

**The organizer's say.** The same three lists on the event's page
and under Run the group: ask again [3 days before], and again [the
day before], and remind those coming [3 hours before]. The group's
is for every event without its own. In the log, on the event or the
group:

    "reminders": {"needs-action": ["P3D", "P1D"], "accepted": ["PT3H"]}

keyed by JSCalendar's participationStatus, each step an ISO 8601
duration before the start (as JSCalendar's `OffsetTrigger`). Absent:
the group's, then the default. `{}`: none. At most three of each, at
most 28 days ahead.

**Restarts.** Nothing about the schedule is kept: each minute, and on
each new log entry, it is worked out from the log again. What went
is kept where it went: each text names its job in the SMS journal,
and each Matrix message carries its job (`…job`), which the mirror
reads back from the room after a restart (`memo`). So nothing goes
twice, and a job that came due while Samskipnad was down goes late:
the latest due of each kind only, and nothing once the sitting has
begun. While the homeserver is away, a job waits on the group's
queue once, not once a minute.

## Not done

Nothing goes to the fediverse: no HTTP signatures, no inbox.
Cancelling a booking does not leave the room.

Reminders: an organizer cannot see who was nudged or reminded, nor
send one by hand. Moving an event after its reminder went does not
send it again. A plain "yes" in the bot's room, not a reply, is not
taken as an answer. The night (22–08) is the same for every group.
No reminders about payments.

Matrix both ways: pictures, files, edits and deletions of messages
in Matrix are not taken into the log. An RSVP state event written in
a client by hand (devtools) is not read; only replies and reactions
are.

Texts: the Android gateway app itself is not built. The texts are
English with the Norwegian keywords, waiting for English, bokmål and
Nynorsk. An organizer cannot add a member by number alone (a member
without a web browser still needs someone to sign them up). Chat
and payment requests do not go out as texts, and the
channel "SMS" does not yet keep the Matrix account out of rooms. No
page shows the gateway phone's health outside `-dev`, and a device
token is taken away by hand. A sender's number is trusted as the
network gives it.

The screens: passkeys have only been tested with a software key in
`passkey_test.go`, not yet with a real phone. A passkey cannot be
removed from `/you`, so one on a lost phone stays valid (the phone's
own lock guards it); a recovery code signs out its cookie only. No QR
code for the link. English only, with no translation keys. A visitor to an open
event (Amir and the café) has a screen only if the group has a
public board; otherwise they reach it through the open calendar.
Signed in, someone not in the group gets the same visitor page for
any public event (since 2026-12-21; before, it was the member page,
with the names of people coming), plus the dock if they may answer,
as Amir does for the café. That dock's height is a guess in CSS
where kjernekraft measures it; with three children it can cover the
last row on a phone. Invite links are
random; an address like `bitraf.no/maallaget` is the next step.

Places, papers and forms: two organizers changing one event at the
same moment can lose one change (each puts the whole event). A file
taken off an event stays in the folder. A form has no choice lists
and no file answers (a signed consent form comes back as a yes). No
map is drawn on the page; the links open one.

## Matrix homeservers in Go (2026-12-18)

No Python in Samskipnad, so no Synapse.

- **Dendrite** (Element): maintenance mode, security fixes only.
  ([repo](https://github.com/element-hq/dendrite))
- **Zendrite**: a Dendrite fork from February 2026, active, v4.0.0
  on 2026-12-13. Used here.
  ([repo](https://codefloe.com/pat-s/zendrite))
- **Venator**: written from scratch on mautrix-go; alpha, no
  federation when last documented.
  ([docs](https://matrix-venator.codeberg.page/venator/))

Because Samskipnad only talks to the homeserver through the standard
client-server API, any of them can replace another.

[hiive]: https://www.hiive.club/reviews/spond
[p2e]: https://play2earnsports.com/stories/80/is-spond-free-for-clubs
[zui]: https://www.zuitechnology.com/en/compare/free-sports-club-software-real-cost
[olen]: https://github.com/Olen/Spond
[fep8a8e]: https://fediverse.codeberg.page/fep/fep/8a8e/
[mob922]: https://framagit.org/framasoft/mobilizon/-/issues/922
[mxcal]: https://cfp.2026.matrix.org/matrix-conference-2026/talk/WWLM98/
[v6]: https://spec.matrix.org/v1.18/rooms/v6/
[msc3757]: https://github.com/matrix-org/matrix-spec-proposals/pull/3757
[po]: https://arxiv.org/abs/2507.01239
