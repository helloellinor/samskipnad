package samskipnad.sendebod

// What the phone must not forget, in one JSON file written whole
// after each change (write beside, then rename, so a crash leaves
// the old file or the new one):
//
//   calls    requests to the server not yet answered: texts that came
//            in, and status reports. Oldest first; on a failure the
//            first waits with backoff and the rest wait behind it.
//   outs     ids taken from the outbox, a day long, so a text handed
//            out again after its lease is reported, never sent twice.
//   ins      texts that came in, four days long, so catching up from
//            the SMS inbox does not pass one on twice.
//   today    counts for the screen, and the last few errors.
//
// Plain Kotlin and org.json; the tests run it on the JVM.

import java.io.File
import java.security.MessageDigest
import java.time.Instant
import java.time.ZoneId
import org.json.JSONArray
import org.json.JSONObject

/** A text that came in. [sentAt] is the network's stamp, if any. */
data class InText(val id: String, val from: String, val text: String,
    val receivedAt: Long, val sentAt: Long = 0)

/** A request waiting to be made: a path and a body. */
data class Call(val key: String, val path: String, val body: String,
    val seq: Long, val tries: Int = 0, val notBefore: Long = 0)

/** One text taken from the outbox, and how far it has come. */
data class Sending(val id: String, val to: String, val text: String,
    val attempt: Int, val parts: Int, val state: String,
    val sent: Set<Int> = emptySet(),
    val delivered: Set<Int> = emptySet(), val at: Long = 0,
    val retryAt: Long = 0, val err: String? = null)

/** What the screen shows. */
data class Today(val day: String, val sent: Int, val failed: Int,
    val received: Int, val lastContact: Long, val refused: Boolean,
    val waiting: Int, val errors: List<Pair<Long, String>>)

class Queue(private val file: File,
    private val clock: () -> Long = System::currentTimeMillis,
    private val zone: ZoneId = ZoneId.systemDefault()) {

    private val calls = ArrayList<Call>()
    private val outs = LinkedHashMap<String, Sending>()
    private val ins = ArrayList<JSONObject>()
    private val errors = ArrayList<Pair<Long, String>>()
    private var seq = 0L
    private var day = ""
    private var sent = 0
    private var failed = 0
    private var received = 0
    private var lastContact = 0L
    private var refused = false

    /** Called after each change, outside the lock: the screen. */
    @Volatile var onChange: () -> Unit = {}

    init {
        load()
    }

    // ---------- texts coming in ----------

    /**
     * Keeps a text that came in and queues it for the server. False
     * when it is one already kept: by its id, or, between the two
     * roads, as its twin. A text heard by the broadcast ([fromInbox]
     * false) and the same text found in the SMS inbox when catching
     * up have the same number and words and nearly the same stamps;
     * each is the other's twin once. Two texts by the same road are
     * always two texts, however alike.
     */
    fun received(t: InText, fromInbox: Boolean = false): Boolean =
        change {
            val road = if (fromInbox) INBOX else AIR
            val num = digits(t.from)
            val hash = hash(t.text)
            if (ins.any { it.getString("id") == t.id }) {
                return@change false
            }
            val rec = JSONObject().put("id", t.id).put("num", num)
                .put("hash", hash).put("sentAt", t.sentAt)
                .put("at", t.receivedAt).put("kept", clock())
                .put("road", road)
            val twin = ins.firstOrNull { o ->
                o.optString("road") != road &&
                    !o.optBoolean("twinned") &&
                    o.optString("num") == num &&
                    o.optString("hash") == hash &&
                    near(o.optLong("sentAt"), t.sentAt, 2_000,
                        o.optLong("at"), t.receivedAt, 60_000)
            }
            if (twin != null) {
                twin.put("twinned", true)
                ins.add(rec.put("twinned", true))
                return@change false
            }
            ins.add(rec)
            queueIn(t)
            true
        }

    private fun queueIn(t: InText) {
        val body = JSONObject().put("id", t.id).put("from", t.from)
            .put("text", t.text)
        if (t.receivedAt > 0) {
            body.put("receivedAt", Api.rfc3339(t.receivedAt))
        }
        put("in:${t.id}", "/inbox", body)
        count { received++ }
    }

    // ---------- texts going out ----------

    /**
     * Takes a text from the outbox. True when it is new and should be
     * sent; false when it came back after its lease: then its last
     * status is reported again, and it is not sent.
     */
    fun take(o: Out): Boolean = change {
        val s = outs[o.id]
        if (s == null) {
            outs[o.id] = Sending(o.id, o.to, o.text, 1, 0, SENDING,
                at = clock())
            return@change true
        }
        when (s.state) {
            SENT, DELIVERED -> report(s.id, s.state, null)
            FAILED -> report(s.id, FAILED, s.err)
        }
        false
    }

    /** How many parts this attempt is in, known before it goes. */
    fun parts(id: String, attempt: Int, n: Int) = change {
        val s = outs[id] ?: return@change
        if (s.attempt == attempt) {
            outs[id] = s.copy(parts = n, sent = emptySet())
        }
    }

    /**
     * A part's sentIntent came back. [error] is null for
     * RESULT_OK, else the result's name; [again] says whether trying
     * once more could help (no signal, radio off).
     */
    fun partSent(id: String, attempt: Int, part: Int, error: String?,
        again: Boolean = false) = change {
        val s = outs[id] ?: return@change
        if (s.attempt != attempt || s.state != SENDING) return@change
        if (error == null) {
            val done = s.sent + part
            if (done.size >= s.parts) {
                outs[id] = s.copy(sent = done, state = SENT)
                report(id, SENT, null)
                count { sent++ }
            } else {
                outs[id] = s.copy(sent = done)
            }
            return@change
        }
        if (again && attempt < TRIES) {
            val wait = RETRY_AFTER[attempt - 1]
            outs[id] = s.copy(state = WAITING, retryAt = clock() + wait,
                err = error)
            noteIn("A text to ${s.to} did not go: ${Words.sms(error)}. " +
                "Trying again in ${wait / 1000} s.")
            return@change
        }
        outs[id] = s.copy(state = FAILED, err = error)
        report(id, FAILED, error)
        count { failed++ }
        noteIn("A text to ${s.to} failed: ${Words.sms(error)}.")
    }

    /**
     * A part's deliveryIntent came back. [ok] when the far phone has
     * it; [final] when the network gave up on it.
     */
    fun partDelivered(id: String, part: Int, ok: Boolean,
        final: Boolean, error: String = "") = change {
        val s = outs[id] ?: return@change
        if (s.state == FAILED || s.state == DELIVERED) return@change
        if (!ok) {
            if (final) {
                outs[id] = s.copy(state = FAILED, err = error)
                report(id, FAILED, error)
                count { failed++ }
                noteIn("A text to ${s.to} was not delivered.")
            }
            return@change
        }
        val done = s.delivered + part
        outs[id] = if (done.size >= s.parts && s.parts > 0) {
            report(id, DELIVERED, null)
            s.copy(delivered = done, state = DELIVERED)
        } else {
            s.copy(delivered = done)
        }
    }

    /** Texts whose wait to be tried again is over; now sending. */
    fun resendsDue(): List<Sending> = change {
        val now = clock()
        val due = outs.values.filter {
            it.state == WAITING && it.retryAt <= now
        }
        for (s in due) {
            outs[s.id] = s.copy(state = SENDING, attempt = s.attempt + 1,
                sent = emptySet(), retryAt = 0)
        }
        due.map { outs.getValue(it.id) }
    }

    fun sending(id: String): Sending? = synchronized(this) { outs[id] }

    // ---------- calls to the server ----------

    /** The first call due now, if any, and none waiting before it. */
    fun next(): Call? = synchronized(this) {
        if (refused) return null
        val c = calls.firstOrNull() ?: return null
        if (c.notBefore > clock()) null else c
    }

    /** When the first call may be tried; null when none waits. */
    fun nextAt(): Long? = synchronized(this) {
        if (refused) null else calls.firstOrNull()?.notBefore
    }

    /** A new network: the first call need not wait out its backoff. */
    fun hurry() = change {
        if (calls.isNotEmpty()) calls[0] = calls[0].copy(notBefore = 0)
    }

    /** The call went through. */
    fun done(c: Call) = change {
        calls.removeAll { it.key == c.key && it.seq == c.seq }
        lastContact = clock()
    }

    /** The call failed for now; it and all behind it wait. */
    fun later(c: Call, why: String) = change {
        val i = calls.indexOfFirst { it.key == c.key }
        if (i < 0) return@change
        val tries = calls[i].tries + 1
        calls[i] = calls[i].copy(tries = tries,
            notBefore = clock() + Backoff.of(tries))
        if (tries == 1 || tries % 5 == 0) noteIn(Words.api(why))
    }

    /** The server will never take this call (400, 404). */
    fun drop(c: Call, code: Int, why: String) = change {
        calls.removeAll { it.key == c.key && it.seq == c.seq }
        lastContact = clock()
        // 404 for a status: the server forgot the text; nothing lost
        if (code != 404) noteIn("The server refused a message: $why")
    }

    /** 401: stop all calls until the phone is paired again. */
    fun refuse() = change {
        if (!refused) {
            noteIn("The server refused the token. Pair the phone again " +
                "with a new token.")
        }
        refused = true
    }

    /** The server answered something; remembers when. */
    fun contact() = change {
        lastContact = clock()
        refused = false
    }

    fun note(words: String) = change { noteIn(words) }

    private fun noteIn(words: String) {
        errors.add(0, clock() to words)
        while (errors.size > 8) errors.removeAt(errors.size - 1)
    }

    fun today(): Today = synchronized(this) {
        roll()
        Today(day, sent, failed, received, lastContact, refused,
            calls.size, errors.toList())
    }

    /** Forgets everything: a new pairing starts clean. */
    fun clear() = change {
        calls.clear(); outs.clear(); ins.clear(); errors.clear()
        sent = 0; failed = 0; received = 0
        lastContact = 0; refused = false
    }

    // ---------- inside ----------

    private fun report(id: String, status: String, error: String?) {
        val body = JSONObject().put("status", status)
        if (!error.isNullOrEmpty()) body.put("error", error.take(200))
        put("status:$id", "/outbox/${Api.enc(id)}/status", body)
    }

    /** Queues a call; one with the same key is replaced in place. */
    private fun put(key: String, path: String, body: JSONObject) {
        val i = calls.indexOfFirst { it.key == key }
        if (i >= 0) {
            // a new seq, so done() for the one in flight leaves it
            calls[i] = calls[i].copy(body = body.toString(),
                seq = ++seq)
        } else {
            calls.add(Call(key, path, body.toString(), ++seq))
        }
    }

    private fun count(f: () -> Unit) {
        roll()
        f()
    }

    private fun roll() {
        val d = Instant.ofEpochMilli(clock()).atZone(zone)
            .toLocalDate().toString()
        if (d != day) {
            day = d; sent = 0; failed = 0; received = 0
        }
    }

    private fun prune() {
        val now = clock()
        outs.values.removeAll {
            now - it.at > DAY && it.state != SENDING &&
                it.state != WAITING
        }
        ins.removeAll { now - it.getLong("kept") > 4 * DAY }
    }

    private inline fun <T> change(f: () -> T): T {
        val r = synchronized(this) {
            val r = f()
            prune()
            save()
            r
        }
        onChange()
        return r
    }

    private fun save() {
        val o = JSONObject().put("v", 1).put("seq", seq).put("day", day)
            .put("sent", sent).put("failed", failed)
            .put("received", received).put("lastContact", lastContact)
            .put("refused", refused)
        o.put("calls", JSONArray(calls.map {
            JSONObject().put("key", it.key).put("path", it.path)
                .put("body", it.body).put("seq", it.seq)
                .put("tries", it.tries).put("notBefore", it.notBefore)
        }))
        o.put("outs", JSONArray(outs.values.map {
            JSONObject().put("id", it.id).put("to", it.to)
                .put("text", it.text).put("attempt", it.attempt)
                .put("parts", it.parts).put("state", it.state)
                .put("sent", JSONArray(it.sent.toList()))
                .put("delivered", JSONArray(it.delivered.toList()))
                .put("at", it.at).put("retryAt", it.retryAt)
                .put("err", it.err ?: "")
        }))
        o.put("ins", JSONArray(ins))
        o.put("errors", JSONArray(errors.map {
            JSONObject().put("at", it.first).put("words", it.second)
        }))
        val tmp = File(file.path + ".new")
        tmp.writeText(o.toString())
        if (!tmp.renameTo(file)) {
            file.delete()
            tmp.renameTo(file)
        }
    }

    private fun load() {
        if (!file.exists()) return
        val o = try {
            JSONObject(file.readText())
        } catch (e: Exception) {
            // keep the broken file to look at, and start empty
            file.renameTo(File(file.path + ".broken"))
            return
        }
        seq = o.optLong("seq")
        day = o.optString("day")
        sent = o.optInt("sent")
        failed = o.optInt("failed")
        received = o.optInt("received")
        lastContact = o.optLong("lastContact")
        refused = o.optBoolean("refused")
        o.optJSONArray("calls")?.objects()?.forEach {
            calls.add(Call(it.getString("key"), it.getString("path"),
                it.getString("body"), it.getLong("seq"),
                it.optInt("tries"), it.optLong("notBefore")))
        }
        o.optJSONArray("outs")?.objects()?.forEach {
            outs[it.getString("id")] = Sending(it.getString("id"),
                it.getString("to"), it.getString("text"),
                it.getInt("attempt"), it.getInt("parts"),
                it.getString("state"), ints(it, "sent"),
                ints(it, "delivered"), it.optLong("at"),
                it.optLong("retryAt"), it.optString("err").ifEmpty {
                    null
                })
        }
        o.optJSONArray("ins")?.objects()?.forEach { ins.add(it) }
        o.optJSONArray("errors")?.objects()?.forEach {
            errors.add(it.getLong("at") to it.getString("words"))
        }
    }

    companion object {
        const val SENDING = "sending"
        const val WAITING = "waiting" // to be tried again
        const val SENT = "sent"
        const val DELIVERED = "delivered"
        const val FAILED = "failed"

        /** Tries per text, and the waits between them: inside the
         * server's 10-minute lease. */
        const val TRIES = 3
        val RETRY_AFTER = longArrayOf(30_000, 120_000)

        const val DAY = 24 * 3600_000L

        // the roads a text comes in by
        private const val AIR = "air" // SMS_RECEIVED
        private const val INBOX = "inbox" // catching up

        /** A number's digits, without +, spaces or dashes. */
        fun digits(n: String) = n.filter { it.isDigit() }

        fun hash(s: String): String = MessageDigest
            .getInstance("SHA-256").digest(s.toByteArray())
            .joinToString("") { "%02x".format(it) }.take(16)

        /**
         * An id for a text that came in, the same by either road:
         * the broadcast, or the SMS inbox when catching up.
         */
        fun inId(from: String, sentAt: Long, text: String) =
            "sms-" + hash("${digits(from)}|$sentAt|$text")

        private fun near(a: Long, b: Long, d: Long, c: Long, e: Long,
            f: Long) = (a > 0 && b > 0 && Math.abs(a - b) < d) ||
            (c > 0 && e > 0 && Math.abs(c - e) < f)

        private fun JSONArray.objects() =
            List(length()) { getJSONObject(it) }

        private fun ints(o: JSONObject, k: String): Set<Int> {
            val a = o.optJSONArray(k) ?: return emptySet()
            return List(a.length()) { a.getInt(it) }.toSet()
        }
    }
}
