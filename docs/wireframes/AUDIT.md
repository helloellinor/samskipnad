# Layout audit, 2026-12-21

Every page was shot at 390 and 1280 px, signed out and signed in with
`-dev` (Ola, a parent and member; Ragnhild, an organizer), on a local
log with the board open and a few chat lines. Paths are from the repo
root; kjernekraft's sheet is `~/kjernekraft/static/css/deler`.

## The five that matter most

1. **Sentence forms scatter their buttons.** Each Save, Send or Ask
   wraps to a line of its own and sits about 8 px in from the text's
   left edge. /you has three Saves for the texts alone; the
   organizer's column on an event is six forms with six buttons.
   `cmd/samskipnad/product.html:832-844`, `:554-617`, `:645-650`.
2. **The chat is a comments list.** One row per line with the name
   in a column, the field under the list instead of fixed at the
   bottom, nothing marks your own lines, and runs from one person
   are not grouped. `chatLine` carries no author id, so a page
   cannot tell yours apart. `product.html:642-657`,
   `cmd/samskipnad/chat.go:30-33`.
3. **The dock guesses its height.** `--dokkhogd` is a fixed 8 or
   14 rem; with three people to answer for, the dock covers the
   footer and the end of the page. The close cross sits only beside
   the first person's row. `product.html:49-52`, `:254-280`.
4. **Two left edges per section.** Margin notes have a coloured bar
   and text indented 16 px, while the buttons under them start flush;
   the notes also touch the buttons with no gap, and the calendar
   address field is cut off at the right.
   `product.html:806-808`, `:813-817`, `:945-947`, `:85`;
   kjernekraft `10-kortet.css:198-203`.
5. **The board's light is off, and the nav shouts.** `board.css`
   turns `--merke` into ink, so the header's light band and the
   filled button go flat grey; no link on the board is
   `aria-current`, so the band never shows there at all. The nav
   labels are all caps in a narrow face.
   `cmd/samskipnad/board.css:11-15`, kjernekraft
   `05-hovudet.css:55-75`, `:170`.

## The rest

- Filled buttons mean nothing in particular: "Subscribe in your
  calendar" is a filled link (`product.html:945`), so the group page
  has two filled buttons, Subscribe and Create.
- Links stand in for actions or places to go: the board address
  (`product.html:417`), "Who's coming" in the dock (`:277`), "Your
  group page" on the board (`:438`).
- The group page is about 3000 px tall on a phone: events, chat, a
  new-event form, calendar, reminders, board and people, stacked
  (`product.html:370-430`).
- A lone tab ("Coming 2") is drawn as a ringed button when the other
  lists are empty (`product.html:546-548`).
- The board's heading breaks "lan-guage" at desktop width
  (`product.html:437`, `lang="no"` with hyphens on).
- Prose that explains the UI: the notes under Calendar, Public board,
  Reminders and Texts (`product.html:396`, `:403`, `:416-418`,
  `:830`).
