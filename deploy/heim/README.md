# Samskipnad's homeserver on heim

Status, 2026-12-19: Not shared with anyone yet. Only the author tests
it.

Samskipnad has its own Matrix homeserver, apart from the private
Synapse in `~/matrix`. Both it and the web app live at one address:

    https://samskipnad.tail3b07b9.ts.net

- `/` is Samskipnad (the web app). Passkeys belong to this host name.
- `/_matrix` and `/.well-known/matrix` are Zendrite, for Matrix
  clients and for other homeservers (federation).
- Matrix IDs end in `:samskipnad.tail3b07b9.ts.net`. That name is
  permanent: changing it means a new, empty server.

The address is a second Tailscale node on heim, called `samskipnad`,
with its own Funnel on port 443. It does not touch the `matrix` node
or its ports (443 Gehør, 8443 Kjernekraft).

## What runs where

All on heim, as the normal user (no root, no Docker), in tmux:

| tmux           | what                              | port      |
|----------------|-----------------------------------|-----------|
| `sk-tailscale` | `tailscaled`, node `samskipnad`   | (Funnel)  |
| `sk-zendrite`  | Zendrite v4.0.0, SQLite           | 8103      |
| `sk-nett`      | Samskipnad, mirroring to Zendrite | 8104      |

Folders, under `~/utplassering/samskipnad/`:

- `heimtenar/bin/`: `zendrite`, `create-account`, `generate-keys`,
  `generate-config`, and a copy of `tailscale` and `tailscaled`.
- `heimtenar/zendrite.yaml`: made from `zendrite.yaml.tmpl` here.
  Holds the registration secret.
- `heimtenar/matrix_key.pem`: the server's signing key. Back it up.
  Lose it and other servers stop trusting this one.
- `heimtenar/appservices/samskipnad.yaml`: made from
  `samskipnad-appservice.yaml.tmpl`. Holds `as_token` and
  `hs_token`. Zendrite and Samskipnad both read it.
- `heimtenar/data/`: Zendrite's SQLite files, media and its own
  log (`data/log*`). `heimtenar/zendrite.logg` is its console.
- `heimtenar/tailscale/`: the node's state and `tailscaled.logg`.
- `heimtenar/oppsett/`: a copy of this folder.
- `nett/`: the web app: `samskipnad`, the log `grupper.jsonl` with
  its `.key`, `.passkeys.json` and `.files/`, and `samskipnad.logg`.
  It borrows the stylesheet from `../stil`.

`~/vakt.sh` (cron, every five minutes) has one block for all of it,
`samskipnad-heimtenar`; `vakt-block.sh` here is a copy. It asks each
part "do you answer?" and starts the ones that don't. It also puts
the Funnel back when the node is logged in but the address does not
answer. Tilstand on heim has a light for Zendrite, the app and the
public address.

Zendrite sends what happens in Samskipnad's rooms to the app at
`http://127.0.0.1:8104/_matrix/app/v1/...`. What a linked member
writes there (chat, and answers to the bot's questions) comes back
into the log; see `cmd/samskipnad/README.md`, "Matrix both ways".
Linked accounts are kept in `nett/grupper.jsonl.matrix.json`.

## The registration comes from the template

`install.sh` writes `heimtenar/appservices/samskipnad.yaml` from
`samskipnad-appservice.yaml.tmpl` on every run, keeping only the two
tokens it already has. Nobody edits it on heim; change the template
here, and ship (below). A test (`TestRegistrationTemplate`) checks
that the template's namespace is the one the code uses.

On 2026-12-19 the namespace went from `demo_` to `samskipnad_`. The
old `#demo_…` rooms stay on the server, with nobody writing in them.

## Restart

One part:

    ssh heim
    tmux kill-session -t =sk-zendrite     # or =sk-nett, =sk-tailscale
    ~/vakt.sh | tail -6

The `=` matters: without it tmux may match another session by its
first letters. Restarting `sk-tailscale` keeps the login and the
Funnel; they are stored in `heimtenar/tailscale/`.

The order does not matter. The app replays its whole log into Matrix
when it starts; while Zendrite does not answer, each group's copy
waits (one second, then longer, up to a minute between tries) and
goes on from the entry it got to. `samskipnad.logg` says
`entry N waits …` meanwhile, and `entry N went through` after.

## Ship a new Samskipnad

On the Mac, in this repo:

    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
      go build -o /tmp/samskipnad-linux ./cmd/samskipnad
    rsync -az /tmp/samskipnad-linux \
      heim:utplassering/samskipnad/nett/samskipnad
    rsync -az deploy/heim/ \
      heim:utplassering/samskipnad/heimtenar/oppsett/
    rsync -az --delete ~/kjernekraft/static/{css,js,fonts,img} \
      heim:utplassering/samskipnad/stil/static/
    ssh heim 'cd utplassering/samskipnad/heimtenar &&
      bash oppsett/install.sh'
    ssh heim 'tmux kill-session -t =sk-nett; ~/vakt.sh | tail -6'

The third command refreshes the borrowed stylesheet. `stil` is a plain
copy of kjernekraft's `static/`, so it goes stale by itself: a page
built on a newer kjernekraft looks wrong with an old copy. Pull
`~/kjernekraft` first, and run the `rsync` with `-n -i` to see what
it would change.

If `install.sh` says it wrote the registration, restart Zendrite too
(`=sk-zendrite`, see Restart): it reads the file only at start.

## Test leftovers in Matrix

An event taken out of the log by hand is still a room in Matrix, and
a message there stays too. In `heimtenar`, with the event's uid:

    bash oppsett/rydd-matrix.sh room ev1797692215452400176
    bash oppsett/rydd-matrix.sh message cafe '$the-message-id'

It refuses a room whose event is still in the log, and one where
anyone but Samskipnad's own accounts has joined.

## Texts (SMS): switching on

Not on yet. Members with an ordinary phone get texts through a spare
Android phone running Sendebod, the gateway app (`gateway/android/`,
contract in `docs/sms-gateway.md`). The phone dials out to the public
address above; Funnel is public HTTPS, so it needs no Tailscale.

1. Ship a Samskipnad with texts in it (from #26 on; see "Ship").
2. Make the phone's token, on heim, before the server knows `-sms`
   (a running server reads devices only when it starts):

       cd ~/utplassering/samskipnad/nett
       ./samskipnad -log grupper.jsonl -sms-add-device gateway

   It prints `sgw_…` once; only its hash is kept, in
   `grupper.jsonl.sms.jsonl`. Keep the token until step 5.
3. Turn it on. In `vakt-block.sh` here, after the `-matrix-server`
   line, add

       SKCMD+=" -sms phone -sms-number +47XXXXXXXX"

   (the phone's own number, shown on `/you`). Ship this folder, then
   put the new block in `~/vakt.sh` as in First install, step 4:
   copy aside, edit, `bash -n`, move in place.
4. Restart the app: `tmux kill-session -t =sk-nett; ~/vakt.sh | tail
   -6`. Check from outside the tailnet that the API answers:

       curl -s -o /dev/null -w '%{http_code}\n' \
         -H 'Authorization: Bearer sgw_wrong' \
         'https://samskipnad.tail3b07b9.ts.net/api/sms/v1/outbox?wait=0'

   `401` is right. `404` means `-sms phone` is not on.
5. Pair the phone: in Sendebod, the address
   `https://samskipnad.tail3b07b9.ts.net` and the token from step 2,
   then Pair, Allow texts, Allow running in the background. Within a
   minute it says *Last contact: … seconds ago*. The phone's setup
   (SIM, charger, the one adb command) is in `gateway/android/`.

The journal `nett/grupper.jsonl.sms.jsonl` holds numbers, consent,
STOPP and every text. To switch off: take the line out again and
restart; texts not yet sent wait in the journal.

## Upgrade Zendrite

The version in use is v4.0.0 (commit 18a4bf6). Upgrades change the
database and cannot be undone, so copy it first.

1. On the Mac, build the new tag:

       git clone https://codefloe.com/pat-s/zendrite /tmp/zendrite
       cd /tmp/zendrite && git checkout vX.Y.Z
       CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
         -o /tmp/zendrite-linux/ ./cmd/zendrite ./cmd/create-account \
         ./cmd/generate-keys ./cmd/generate-config

   `CGO_ENABLED=0` picks the pure-Go SQLite, so the binary runs on
   heim as it is.

2. On heim, stop it and keep a copy of the data:

       cd ~/utplassering/samskipnad/heimtenar
       tmux kill-session -t =sk-zendrite
       cp -a data "data.foer-$(date +%F)"
       cp -a bin "bin.foer-$(date +%F)"

3. Copy the new binaries over and start it:

       rsync -az /tmp/zendrite-linux/ \
         heim:utplassering/samskipnad/heimtenar/bin/
       ssh heim '~/vakt.sh | tail -6'

4. Check `curl -s http://127.0.0.1:8103/_matrix/client/versions`
   on heim, and the federation tester (below). Write the new version
   in this file.

To go back: stop it, put `bin.foer-…` and `data.foer-…` back.

## First install (steps 1–4 done 2026-12-19)

1. Build Zendrite (step 1 above) and Samskipnad (see "Ship").
2. Copy them and this folder to heim:

       ssh heim 'mkdir -p ~/utplassering/samskipnad/heimtenar/bin \
         ~/utplassering/samskipnad/nett'
       rsync -az /tmp/zendrite-linux/ \
         heim:utplassering/samskipnad/heimtenar/bin/
       rsync -az deploy/heim/ \
         heim:utplassering/samskipnad/heimtenar/oppsett/
       rsync -az /tmp/samskipnad-linux \
         heim:utplassering/samskipnad/nett/samskipnad

3. On heim:

       cd ~/utplassering/samskipnad/heimtenar
       cp ~/matrix/bin/tailscale ~/matrix/bin/tailscaled bin/
       bash oppsett/install.sh

   It makes the signing key, the secrets and both config files. It
   never overwrites one that exists.

4. Add `vakt-block.sh` to the end of `~/vakt.sh`: copy the file
   aside, append, run `bash -n` on the copy, then move it in place.
5. Log the node in to Tailscale, once. Run `~/vakt.sh | tail -2` on
   heim; the last line has a `https://login.tailscale.com/...` link
   while the node is not logged in. Open it in a browser signed in
   to the tailnet's Tailscale account and press Connect. Within five
   minutes `vakt.sh` sets up the Funnel.

## Accounts

Sign-up is closed. Members are made by Samskipnad itself
(`samskipnad_…` users). A person account, on heim:

    cd ~/utplassering/samskipnad/heimtenar
    bin/create-account -config zendrite.yaml \
      -url http://127.0.0.1:8103 -username NAME

It asks for the password. There is a test account `proeve`; its
password is in `heimtenar/proevekonto.pass` on heim.

To use it: open https://app.element.io, choose "Edit" next to the
homeserver, type `samskipnad.tail3b07b9.ts.net`, and sign in.

On a machine in the tailnet (the Mac, heim), the name resolves to a
100.x tailnet address, and Chrome refuses to let app.element.io reach
it ("local address space"); Element then says the server is not
valid. Allow "local network access" for app.element.io when Chrome
asks, or use the Element app. Everyone outside the tailnet gets the
public Funnel address and never meets this.

## Check it

- https://federationtester.matrix.org/#samskipnad.tail3b07b9.ts.net
  should say "Federation OK".
- https://samskipnad.tail3b07b9.ts.net/.well-known/matrix/server
  answers `{"m.server":"samskipnad.tail3b07b9.ts.net:443"}`.
- On heim, Zendrite asks the app if it is there:

      AS=$(grep ^as_token: appservices/samskipnad.yaml | cut -d' ' -f2)
      curl -s -X POST -H "Authorization: Bearer $AS" \
        -H 'Content-Type: application/json' -d '{}' \
        http://127.0.0.1:8103/_matrix/client/v1/appservice/samskipnad/ping

  `{"duration_ms":…}` means both ways work.

## The old address

Until 2026-12-19 a first copy ran at
https://matrix.tail3b07b9.ts.net:10000 (port 18110, tmux
`samskipnad`). It was stopped for good that day: its `~/vakt.sh`
block is now only a comment, and the Funnel on 10000 is off. Its log
had nothing newer than the copy `nett/` started from. The files are
still in `~/utplassering/samskipnad/` (`grupper.jsonl`, the old
binary); delete them when nobody needs them. Passkeys made there
belong to the old host name and do not work here.

## A way back in: recovery codes from the server

For someone with no passkey that works here and no codes of their
own. The app keeps codes in memory, so stop it while they are made:

    ssh heim
    cd ~/utplassering/samskipnad/nett
    tmux kill-session -t =sk-nett
    ./samskipnad -log grupper.jsonl -addr 127.0.0.1:8104 \
      -recovery-codes-for PERSON_ID
    ~/vakt.sh | tail -6

The person's id is `p` and ten hex digits, in `grupper.jsonl`
(`person.put`). It refuses while the app answers at `-addr`. The
codes are shown once; any old ones stop working. The person types
one at `/gjenoppretting` (or `/account-recovery`), and then makes a
new passkey on their own page.

## Backups

`heimtenar/matrix_key.pem`, `heimtenar/appservices/`,
`heimtenar/zendrite.yaml`, `heimtenar/data/` and `nett/` (the log,
its key, and the linked Matrix accounts). Copy the SQLite files
while Zendrite is stopped, or with `sqlite3 … .backup`.
