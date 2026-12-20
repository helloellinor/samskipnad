# Sendebod

Nynorsk for "messenger" (*senda*, to send, and Old Norse *boð*, a
message). The Android app that makes a spare phone Samskipnad's SMS gateway.
Members with an ordinary phone get texts about events and answer by
SMS; this phone, with a prepaid SIM, carries both ways. It always
dials out to the server over HTTPS and never listens, so it works on
mobile data behind any NAT. The server's side and the whole contract
are in [docs/sms-gateway.md](../../docs/sms-gateway.md).

```
 phone (this app)                               Samskipnad
 GET  /api/sms/v1/outbox?wait=30   ──────▶   held until a text waits
 SmsManager.sendMultipartTextMessage
 POST /api/sms/v1/outbox/{id}/status ────▶   sent / delivered / failed
 SMS_RECEIVED
 POST /api/sms/v1/inbox            ──────▶   a text came in
```

## Pairing a phone

1. On the server: `samskipnad -log /path/to/groups.jsonl
   -sms-add-device pixel`. It prints a token, `sgw_…`, once.
2. On the phone, open Sendebod. Type the server's address
   (`https://…`) and the token, or copy both in one go and tap
   **Paste**; it finds them in whatever was copied. A link
   `sendebod://pair?url=…&token=…` opened on the phone fills them
   in too.
3. Tap **Pair**, then **Allow texts** and **Allow running in the
   background**. The screen says *Paired*, and *Last contact* starts
   counting within half a minute.

For heim the address is `https://samskipnad.tail3b07b9.ts.net`. It is
a Tailscale Funnel, public HTTPS, so the phone needs no Tailscale app
(checked from outside the tailnet on 2026-12-20). Turning texts on
there: `deploy/heim/README.md`, "Texts (SMS)".

The token is sealed with a key in the Android Keystore; the app never
logs it. To take a lost phone's token away, see the server's doc.

## The spare phone

- A prepaid SIM with texts on it, and mobile data or Wi-Fi.
- Keep it on a charger: a charging phone never dozes.
- Settings → Apps → Sendebod → Battery → **Unrestricted** (the
  app's own button asks for the same).
- Android asks before any app sends its 31st text in 30 minutes. Lift
  that once, from a Mac with `adb` and USB debugging on:

      adb shell settings put global sms_outgoing_check_max_count 1000

  The server keeps its own limit (`-sms-rate`, 30 per 30 minutes by
  default), so raise that too when the club needs more.
- On Android 13 and later, if **Allow texts** does nothing, open the
  app's page in Settings, tap ⋮ → **Allow restricted settings**, and
  try again. Android does that to apps installed outside the Play
  Store.

## Why it is not the default SMS app

Android does not require it. `SMS_RECEIVED` goes to every app that
holds `RECEIVE_SMS`, the default app or not, even when the app is not
running; `SmsManager` sends for any app with `SEND_SMS`, and the
system keeps what it sent in the phone's SMS store. The default app
only gets `SMS_DELIVER` and the right to write that store. So the
phone's own Messages app stays the default: someone holding the phone
still sees every text, and this app stays small. (The Play Store
would want the default role for these permissions; the app is not
meant for the Play Store.)

## How it stays up

- A foreground service (type `remoteMessaging`) runs two loops: the
  long poll, and the queue of calls to the server. Its notification
  says *Sendebod carries texts for Samskipnad*.
- Texts that come in are written to the phone's queue before anything
  else, then sent with backoff (1 s, 2 s, 4 s, … 5 min), oldest first,
  until the server has them. The queue is a file, so a restart loses
  nothing.
- Each text out is remembered by its id for a day: when the server
  hands it out again after its lease, it is reported, not sent twice.
  A part that fails for want of signal is tried again after 30 s and
  2 min before it is reported failed.
- On start and on every new network, the SMS inbox is read for texts
  that came while the app could not hear them (from pairing on, at
  most three days back).
- Boot and app updates start the service again; WorkManager looks in
  every 15 minutes and makes the calls itself if the service is down.

## Building and testing

Needs JDK 17 or later (Android Studio's own will do) and the Android
SDK.

    cd gateway/android
    ./gradlew testDebugUnitTest assembleDebug

The unit tests run the queue, the API client and the whole
poll-send-report loop against a fake server on the JVM.

### In an emulator, against Samskipnad on the Mac

    go build -o /tmp/samskipnad ./cmd/samskipnad
    /tmp/samskipnad -log /tmp/e2e/groups.jsonl -sms-add-device emu
    /tmp/samskipnad -dev -sms phone -log /tmp/e2e/groups.jsonl

    adb install app/build/outputs/apk/debug/app-debug.apk

Pair with `http://10.0.2.2:8101` (the emulator's way to the Mac;
plain HTTP is allowed only there and for `localhost`). Give a member
a number on `/you`, then answer as that phone:

    adb emu sms send 4791234567 JA

`/dev/sms` on the server shows every text in and out.

## Files

| | |
|---|---|
| `Api.kt` | the contract's three calls, and what each failure means |
| `Queue.kt` | what the phone must not forget, in one file |
| `Pump.kt` | poll, send, report, drain: the work without Android |
| `SmsRadio.kt` | `SmsManager`, and each part's sent/delivered result |
| `SmsIn.kt` | `SMS_RECEIVED`, and catching up from the SMS inbox |
| `GatewayService.kt` | the foreground service and its two loops |
| `Watchdog.kt` | boot, updates, and WorkManager |
| `Pairing.kt` | the server and the sealed token |
| `MainActivity.kt` | the one screen |
