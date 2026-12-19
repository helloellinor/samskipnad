# Samskipnad

## Status

2026-12-19: Not shared with anyone yet. Only the author tests it.
It runs at https://samskipnad.tail3b07b9.ts.net.

A way for a club, a team or a studio to leave Spond without asking
everyone to install a new app, and without anyone but the group
owning the group's data.

Everything a group does is one append-only log of changes: people,
groups, events, answers (coming, not coming, maybe, waiting list),
payment requests. Every entry is checked against the state before it,
also when a log is read back in. The web pages, iCalendar feeds,
ActivityPub and a Matrix mirror are all readers of the same log.

Written in Go, standard library only.

## Run it locally

You need Go 1.24 or newer.

    go run ./cmd/samskipnad -dev -addr localhost:8101

Then open http://localhost:8101/. Use `localhost`, since passkeys
refuse a bare IP address. It starts from demo data (a children's
football team, a yoga studio and a language society) and keeps
everything in memory. To keep a log between runs:

    go run ./cmd/samskipnad -dev -log /tmp/groups.jsonl

`-dev` adds a developer page at `/dev` and shortcuts to be anyone,
for example `/dev/signin?as=ola&to=/`. Leave it off on any server
other people can reach.

The pages borrow their stylesheet, fonts and scripts (htmx among
them) from a kjernekraft checkout, read from `~/kjernekraft` by
default (`-style` to point elsewhere). Without one the pages load,
but unstyled, and the answer panel along the bottom does not open.

## Check it

    go build ./...
    go vet ./...
    go test ./...

## More

`cmd/samskipnad/README.md` has the design, the mapping to iCalendar,
ActivityPub and Matrix, how it runs on heim, the research notes and
what is not done yet.

`deploy/heim/README.md` is how Samskipnad and its own Matrix
homeserver (Zendrite) run on heim at
https://samskipnad.tail3b07b9.ts.net: restart, upgrade, accounts.

The old studio booking app (Stripe, classes, punch cards) was retired
on 2026-12-19. It is in the history: `git checkout 3d3f5bd`.
