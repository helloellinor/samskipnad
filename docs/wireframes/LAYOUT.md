# Layout: tiles on a grid

Every picked screen is a set of tiles on one CSS grid. The tiles are
the same at every width and come in the same order in the page; only
where they sit changes. Sheets 6–8 draw them at 390, 768 and 1280 px.
CSS only: grid, media queries, `position`. No script moves anything.
All of them are built (2026-12-22): `cmd/samskipnad/product.html` and
`ruter.css`.

## Widths

| width          | columns | gap between tiles   |
|----------------|---------|---------------------|
| below 48rem    | 1       | 2rem                |
| 48rem to 80rem | 2       | 2.5rem down, 2rem across |
| 80rem and up   | 3       | 2.5rem down, 2rem across |

The page inset is the house's own (`--sidefyll`).

The page is at most 90rem wide, centred, and so are the header, the
dock and the foot (`--breidd`): the logo stands over the page's left
edge on any screen. Check at 1800 px too. A column is never narrower
than a phone's tile (22rem), which is why two columns start at 48rem
and three at 80rem. Text, controls and posters keep their phone sizes
at every width: a tile gets wider or spans more, its contents never
get smaller.

## Tiles

- A tile is invisible: no panel, no border, no inset. The sheets draw
  tiles grey to show where they sit; on the page only the gaps group
  things.
- Everything inside a tile is the house's own (kjernekraft): the
  name is a `.section-title`, buttons are `.btn`, an answer switch is
  `.faner` with `.fane` buttons, fields are the house fields. The
  wireframes' square corners were only drawing.
- No heading over a field for the same thing: the page's title is the
  field, and a lone field in a tile has the tile's name for a label.
- A form is a sentence with its fields in it (`.setningsskjema`), and
  the button ends it. The button is tied to the last field (`.hale`),
  so it never stands alone on a line; under a big field (a poster's
  words) it stands on the left edge. This is the house's way and the
  user's wish: do not turn these into labels over fields.
- Settings with one Save for the whole page (Run the group, You) are
  labels over fields, and a yes or no there is a switch.
- A list of people is two columns of names; more than eight fold into
  a row of faces and one line that opens the list in the tile.
- No copy that explains. A tile shows state (a link, a number, what
  went wrong), never what a thing is for.
- Columns, not rows. A grid row is as tall as its tallest tile, and a
  short tile beside a tall one leaves a hole, so the tiles live in up
  to three column boxes (`.spalte-a`, `-b`, `-c`) that each run at
  their own pace. Below 48rem the boxes are `display: contents` and
  `order` puts the tiles in the phone's sequence.
- The phone's sequence is the order of importance. The page's own
  order is the columns', a, then b, then c.
- The head tile's title fits its column (`9cqi`, at most 4rem) and
  breaks inside a word only when one word is wider than the column.

## Actions

- One filled button per screen, at most.
- On a phone a screen's main action is the foot of the screen. It is
  the same element as on wider screens, not a copy: below 48rem it
  is last in the page and `position: sticky; bottom: 0`, so it needs
  no guessed padding; from 48rem it is `position: static` in its
  tile.
  - Event: the answer switches; wider, the Answer tile.
  - Group: New event; wider, the end of the head tile.
  - Run the group: Save changes; wider, the head tile.
  - The board: Subscribe and Send an event; wider, the head tile.
  - You: Save; wider, the end of the Texts tile (what it saves).
- Actions that work at once (Copy, Make a passkey, New link) keep
  their outlined button in their own tile at every width.
- Week: picking a row fills the Answer tile (htmx). Below 48rem that
  tile is a sheet fixed to the bottom, hidden until a row is picked;
  from 48rem it is a normal tile beside the list, and it stays in
  view (`position: sticky`) while the list scrolls.
- A sticky tile stops under the header, whose height the house
  measures (`--sidehovud-hogd`); the header is two rows below 80rem.
- A switch keeps every word on one line. In a tile narrower than
  20.5rem the name goes over its switch.

## Chat

- The chat is the one tile with a body, because it is the one thing
  that scrolls by itself. It is a screen, built like the house's
  clock: a raised casing, a sunken glass the lines slide under, the
  field in the casing below. Nothing else on a page gets a casing.

- Below 48rem the Chat tile is one row (last line, how many new) that
  opens the chat's own page (Chat B).
- From 48rem the tile is the whole chat: runs of lines, newest at the
  bottom, the field fixed at the tile's foot. The lines scroll inside
  the tile.
- At 80rem the chat is the right column over every row
  (`position: sticky`, at most the window's height less the bar).
- Polling stays as now (every 3 s, 204 until something is new).

## The board's wall

The Posters view is one tile laid with CSS grid lanes: each poster
keeps its shape and goes in the lane that is shortest. A browser
without lanes gets the same wall in CSS columns. That gives 2 lanes on
a phone, 4 at 768 px and 5 at 1280 px. No poster is cropped.

## Templates

Where the tiles sit, as built. `h` is the head over the columns; a, b
and c are the column boxes. The phone's list is its order of tiles.

Week B (`/`)

    390:  head / this week / free places / groups / passkey
          (answer: a sheet, once a row is picked)
    768:  h: head, then a: this week, free places | b: answer
          c: groups, passkey, under a, so the answer can stay in view
    1280: h, then a | b | c side by side

Event A (`/e/{key}`)

    390:  head / who / place / papers / form / chat / organizer…
          / answer
    768:  a: head, place, papers, form
          b: answer, who, then c: chat, below b
          under them, for an organizer:
          d: poster, place, papers | e: questions, reminders, answers
    1280: a | b, then d | e under them, and c: chat beside it all

Group (`/g/{gid}`: D's week and E's board)

    390:  head / coming up / chat / board / people / run / calendar
          / new event
    768:  h: head, then a: coming up, people
          c: chat, then b: board, run, calendar, below c
    1280: h over a | b, and c: chat beside the head too

New event (`/create`; its title is the heading)

    every width: the head, then one sentence that ends in Create

Run the group (F, `/g/{gid}/run`; its name is the heading)

    390:  head / what it is / taking part / invite / board
          / reminders / calendar / save
    768:  h: head, save, then a: what it is, calendar
          b: taking part, reminders, then c: invite, board, below b
    1280: h, then a | b | c side by side

You A+C (`/you`)

    390:  head / texts / calendar / passkeys / codes / children / save
    768:  h: head, then a: texts, save
          b: calendar, children, then c: passkeys, codes, below b
    1280: h, then a | b | c side by side

Board, List (`/board/{gid}`)

    390:  head / view / a tile a day / calendar / subscribe, send
    768:  h: head, then view across, then the days two to a row
    1280: h over two columns, view in the third, the days three to a
          row

Board, Posters (`?view=posters`): the same, with the wall across every
column where the days were.
