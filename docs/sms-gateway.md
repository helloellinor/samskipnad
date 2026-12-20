# SMS gateway API, v1

What a gateway app on an Android phone needs to know to carry
Samskipnad's texts. The phone has a SIM card; Samskipnad runs on a
server somewhere else. **The phone always dials out.** It never
listens for connections, so it can sit on mobile data behind any NAT.

```
 phone                                        Samskipnad
 ─────                                        ──────────
 GET  /api/sms/v1/outbox?wait=30   ───────▶   (holds the request until
                                   ◀───────    there is a text, or 30 s)
 SmsManager.sendMultipartTextMessage(...)
 POST /api/sms/v1/outbox/{id}/status  ─────▶  sent / delivered / failed
 SMS_RECEIVED
 POST /api/sms/v1/inbox            ───────▶   a text came in
```

The app that does this is Sendebod, in `gateway/android/` (its
README says how to pair a phone and set it up).

Server side: `cmd/samskipnad/smsgateway.go` (the HTTP part) and
`cmd/samskipnad/sms.go` (what the texts mean). A test that walks the
whole API is `TestGatewayAPI` in `cmd/samskipnad/sms_test.go`.

## Setting up a phone

1. On the server, make a token for the device (once per phone):

       samskipnad -log /path/to/groups.jsonl -sms-add-device pixel

   It prints a token like `sgw_Zx4…` once. Only its SHA-256 is kept.
   A lost phone's token is taken away by removing its `device` line
   from `<log>.sms.jsonl` and restarting (no page for that yet).
2. Run the server with `-sms phone`. Optional: `-sms-number +47…`
   (the phone's own number, shown to members on `/you`),
   `-sms-rate 30/30m`, `-sms-day-cap 200`.
3. In the app, the user enters the **base URL** (for example
   `https://samskipnad.example.org`) and the **token**. Keep the token
   in `EncryptedSharedPreferences` or the Android Keystore. Never log
   it.
4. Android asks the user before an app sends its 31st text within 30
   minutes (`SmsUsageMonitor`). Raise that once over adb:

       adb shell settings put global sms_outgoing_check_max_count 1000
       adb shell settings put global sms_outgoing_check_interval_ms 60000

   The server keeps its own limit as well (`-sms-rate`, 30 per 30
   minutes by default), so the phone never meets the prompt unless
   both are raised.

## Common rules

- **HTTPS only.** Base URL plus the paths below.
- **Authentication:** every request carries
  `Authorization: Bearer <token>`. A missing or wrong token gets
  `401` with `WWW-Authenticate: Bearer realm="sms"`. On 401, stop and
  show the user; retrying will not help.
- **Bodies** are JSON, `Content-Type: application/json`, UTF-8.
- **Errors** are `{"error": "words for a person"}` with a 4xx or 5xx
  status.
  - `400`: the request is wrong. Do not send it again unchanged; log it.
  - `401`: the token is wrong (above).
  - `404`: no such text (status reports only). Drop the report.
  - `5xx`, a timeout, or no network: **retry the same request** with
    backoff (1 s, 2 s, 4 s, … at most 5 min). Every call is safe to
    repeat (see "Retries").
- **Times** are RFC 3339 (`2026-12-19T18:00:00+01:00`).
- **Phone numbers** are E.164 (`+4791234567`). On the way in, the
  server also accepts what Android gives (`91234567`, `+47 912 34 567`).

## 1. Fetch texts to send (long poll)

```
GET /api/sms/v1/outbox?wait=30&max=10
```

| Parameter | Meaning | Default | Range |
|---|---|---|---|
| `wait` | seconds to hold the request open when there is nothing to send | 30 | 0–60 |
| `max` | most texts in one answer | 10 | 1–50 |

The server answers at once when there is something to send, and
otherwise after `wait` seconds with an empty list. Set the HTTP
client's read timeout above `wait` (for example `wait + 15` s).

```
200 OK
Cache-Control: no-store

{
  "messages": [
    {
      "id": "m3f9a1c2e7b04d6a8",
      "to": "+4791234567",
      "text": "Training, Tue 22.12. 17:30. Emil: coming? Reply JA, NEI or KANSKJE T2.",
      "parts": 1
    }
  ]
}
```

- `id`: the server's, stable. Use it for the status report, and to
  avoid sending a text twice.
- `to`: E.164.
- `text`: send as is, with `SmsManager.divideMessage` and
  `sendMultipartTextMessage`.
- `parts`: how many SMS the server thinks it takes (160 GSM-7
  characters, 153 each when split; 70/67 when a character is outside
  GSM-7). For information; Android's own split decides.

Then poll again at once. The loop is: poll → send what came → poll.
With no network, wait and try again with backoff.

**Leases.** A text handed out is the phone's for 10 minutes. If no
status comes in that time, the server hands it out again, with the
same `id`. So the app **must remember the ids it has sent** (for a
day is plenty) and, when an id comes back, not send it again, only
report its status again.

**Limits.** The server hands out no more than `-sms-rate` texts in
any window, and no more SMS parts in a day (Oslo time) than
`-sms-day-cap`. Over a limit, the texts wait on the server and the
poll simply answers later. The app needs no limits of its own beyond
Android's.

**Order.** Replies to STOPP/START first, then other replies, then
requests for consent, then reminders to those coming, nudges to those
who have not answered, and event questions; oldest first within
each. A question, nudge or reminder about an event that has started
by the time it could go is never handed out.

## 2. Report what became of a text

```
POST /api/sms/v1/outbox/{id}/status

{"status": "sent"}
{"status": "delivered"}
{"status": "failed", "error": "RESULT_ERROR_NO_SERVICE"}
```

| `status` | When |
|---|---|
| `sent` | every part's `sentIntent` came back `Activity.RESULT_OK` |
| `delivered` | every part's `deliveryIntent` reported delivered |
| `failed` | a part's `sentIntent` gave an error, after the app's own retries |

`error` is optional, at most 200 characters; the `SmsManager` result
code's name is the most useful.

Answer: `200 {}`. A report that is older than what the server already
knows (`sent` after `delivered`), or the same one again, also gets
`200` and changes nothing. Unknown id: `404`. Status not one of the
three: `400`.

Not every network sends delivery reports; `sent` alone is fine.
`failed` is final: the server does not hand the text out again. For a
short outage (no service), retry inside the app before reporting
`failed`.

## 3. Pass on a text that came in

```
POST /api/sms/v1/inbox

{
  "id": "content-sms-1842",
  "from": "+4791234567",
  "text": "ja T2 Emil",
  "receivedAt": "2026-12-19T18:04:11+01:00"
}
```

- `id` (required, at most 200 characters): the app's own id for this
  text, **the same every time it sends this text**. Good choices: the
  `_id` of the row in `content://sms/inbox`, or a UUID made when the
  text arrives and stored with it before the first try.
- `from`: the sender's number as Android gives it.
- `text`: the whole text. Join the parts of a long text first
  (`Telephony.Sms.Intents.getMessagesFromIntent`, all PDUs).
- `receivedAt`: optional.

Answer:

```
200 OK
{"duplicate": false}
```

`"duplicate": true` means the server had this `id` from this device
already, and did nothing more. Both are success: mark the text as
passed on. Bad JSON or no `id`: `400`.

The answer says nothing about what the text meant. The server may
queue a reply (it then comes through the outbox) or none: a number
nobody confirmed gets nothing back.

**Catching up.** Texts that arrive while the phone is offline wait in
its own inbox. On start and on reconnect, read `content://sms/inbox`
for texts not yet passed on and send them, oldest first. Ids make
this safe to overdo.

## Retries, all in one place

| Call | Same request twice |
|---|---|
| `GET outbox` | a text not yet reported comes again only after its 10-minute lease; recognise it by `id` |
| `POST …/status` | changes nothing the second time |
| `POST inbox` | `{"duplicate": true}`, nothing more happens |

The server keeps all of it in a journal beside its log, so the same
holds across a server restart.

## What the server does with texts (for testing the app)

- `STOPP`, `STOP`, `AVSLUTT`, `UNSUBSCRIBE` (the whole text, any
  case): no more texts to that number. One confirmation goes back.
- `START`: texts on again; one confirmation.
- `JA`, `NEI`, `KANSKJE` (or yes, no, maybe), with an event code
  (`T2`) where several questions are open, and a child's first name
  (`ja T2 Emil`): an answer to that event. A short confirmation goes
  back. A question, a nudge ("No answer yet: …") and a reminder
  ("Reminder: …") can each be answered this way.
- Anything else from a member: posted in the event's chat, marked
  SMS.
- From an unknown number: nothing, and no reply.

Without a phone, run the server with `-dev` (the fake gateway): every
text is "sent" at once, and `/dev/sms` shows the outbox and has a form
to send a text in from any number.

## Not in v1

No MMS, no pictures. No per-device routing: with two phones, either
may take any text. No sending from a particular SIM on dual-SIM
phones (use the default SMS subscription). No push to wake the phone:
it polls. A Twilio or aggregator gateway would not use this API; it
plugs into the same `Gateway` interface on the server.
