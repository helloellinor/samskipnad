# Wireframes

Grey boxes and real words for the key screens, at phone width (390),
before any template or stylesheet changes. Each sheet puts the
alternatives for one or two screens side by side.

    go run ./docs/wireframes -out docs/wireframes/sheets
    for f in docs/wireframes/sheets/*.svg; do
        rsvg-convert -o "${f%.svg}.png" "$f"
    done

Only the PNGs are kept; the SVGs are made again from the Go.

1. `1-week-event`: the week and an event, with the answer controls.
2. `2-you-group`: your page with its forms, and a group you run.
3. `3-board-chat`: the public board, and the chat.
4. `4-round-two`: after the first pick (Week B, Event A, Chat B):
   You A+C and Board B+C merged, and the group page drawn again.
5. `5-board-views`: the board keeps both views, the list (B+C) and
   the grid of posters in their own sizes (C), with a switch.
6. `6-bento-week-event`, `7-bento-group-you`, `8-bento-board`: every
   pick as tiles at 390, 768 and 1280 px. The group page is D and E
   merged. The rules the code follows are in `LAYOUT.md`.

The same measures hold on every screen: one edge inset of 16 px,
controls 44 px tall with 8 px corners, cards 20 px corners with a
12 px inset (concentric), headings in normal case. Filled is the one
primary on a screen, outlined is secondary, a bold word in dashes is
a quiet button with its tap area.

What is wrong with the pages now is in `AUDIT.md`.
