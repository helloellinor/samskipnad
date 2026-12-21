# Layout: tiles on a grid

Every picked screen is a set of tiles on one CSS grid. The tiles are
the same at every width and come in the same order in the page; only
where they sit changes. Sheets 6–8 draw them at 390, 768 and 1280 px.
CSS only: grid, media queries, `position`. No script moves anything.

## Widths

| width          | columns | page inset | gap  |
|----------------|---------|------------|------|
| below 48rem    | 1       | 1rem       | .75rem |
| 48rem to 80rem | 2       | 1.5rem     | 1rem |
| 80rem and up   | 3       | 2rem       | 1rem |

The page is at most 90rem wide, centred. A column is never narrower
than a phone's tile (22rem), which is why two columns start at 48rem
and three at 80rem. Text, controls and posters keep their phone sizes
at every width: a tile gets wider or spans more, its contents never
get smaller.

## Tiles

- A tile is a grey panel: corner 1.5rem, inset 1rem. Controls inside
  are 2.75rem (44 px) tall with a .5rem corner, so corners are
  concentric (1.5 = .5 + 1).
- Its name sits top left, in the reading font, dim, normal case. The
  name's ink starts 1rem down, as far as it starts in from the left.
- The page's order is the phone's order, which is the order of
  importance. Wider templates only place tiles; tab order and reading
  order stay the page's order.
- Rows are as tall as their tallest tile; tiles in a row stretch to
  it (`align-items: stretch`).
- The head tile names the page and spans the full width, unless the
  template gives it a neighbour.

## Actions

- One filled button per screen, at most.
- On a phone a screen's main action is a fixed foot. It is the same
  element as on wider screens, not a copy: below 48rem it is
  `position: fixed` at the bottom, and `main` gets bottom padding as
  tall as it; from 48rem it is `position: static` in its tile.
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

Week B

    390:  head / week / groups
    768:  "head head" "week answer" "week groups"
    1280: "head head head" "week answer groups"

Event A (answer is the fixed foot on a phone)

    390:  head / who / place / chat
    768:  "head answer" "who chat" "place chat"
    1280: "head answer chat" "who place chat"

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
