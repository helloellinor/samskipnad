# Layout: tiles on a grid

Every picked screen is a set of tiles on one CSS grid. The tiles are
the same at every width and come in the same order in the page; only
where they sit changes. Sheets 6–8 draw them at 390, 768 and 1280 px.
CSS only: grid, media queries, `position`. No script moves anything.

## Widths

| width          | columns | gap between tiles   |
|----------------|---------|---------------------|
| below 48rem    | 1       | 2rem                |
| 48rem to 80rem | 2       | 2.5rem down, 2rem across |
| 80rem and up   | 3       | 2.5rem down, 2rem across |

The page inset is the house's own (`--sidefyll`).

The page is at most 90rem wide, centred. A column is never narrower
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
  - Group: New event and Invite; wider, the end of the head tile.
  - Run the group, the board: Save, Subscribe; wider, the head tile.
  - You: Save; wider, the end of the Texts tile (what it saves).
- Actions that work at once (Copy, Make a passkey, New link) keep
  their outlined button in their own tile at every width.
- Week: picking a row fills the Answer tile (htmx). Below 48rem that
  tile is a sheet fixed to the bottom, hidden until a row is picked;
  from 48rem it is a normal tile beside the list.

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

The Posters view is one tile with its own grid:
`repeat(auto-fill, minmax(9.375rem, 1fr))`, rows of .5rem, and each
poster spanning as many rows as its shape needs (the server knows its
width and height). That gives 2 columns on a phone, 4 at 768 px and 7
at 1280 px. No poster is cropped.

## Templates

Each line is one `grid-template-areas` row; `.` is an empty cell.
These are where the tiles sit; when a screen is built, they become
column boxes as described under Tiles.

Week B

    390:  head / week / groups
    768:  "head head" "week answer" "week groups"
    1280: "head head head" "week answer groups"

Event A, built (cmd/samskipnad/product.html, "event"). The answer is
the foot on a phone; the organizer's tiles follow the chat there.

    390:  head / who / place / papers / form / chat / organizer…
          / answer
    768:  a: head, place, papers, form, organizer…
          b: answer, who, then c: chat, below b
    1280: a | b | c side by side

Group (D's week and E's board)

    390:  head / week / chat / board / people / run
    768:  "head head" "week chat" "board chat" "people run"
    1280: "head head chat" "week board chat" "people run chat"

Run the group (F)

    390:  head / about / taking / invite / board / reminders
    768:  "head head" "about taking" "about invite" "reminders board"
    1280: "head head head" "about taking invite"
          "about reminders board"

You A+C

    390:  head / texts / calendar / passkeys / codes / children
    768:  "head head" "texts calendar" "texts passkeys"
          "children codes"
    1280: "head head head" "texts calendar passkeys"
          "texts children codes"

Board, List

    390:  head / view / d1 / d2 / d3 (one tile a day)
    768:  "head head" "view view" "d1 d2" "d3 ."
    1280: "head head view" "d1 d2 d3"

Board, Posters

    390:  head / view / wall
    768:  "head head" "view view" "wall wall"
    1280: "head head view" "wall wall wall"

The list's day tiles are as many as there are days, so their areas
are not named: from 48rem they flow two, then three, to a row.
