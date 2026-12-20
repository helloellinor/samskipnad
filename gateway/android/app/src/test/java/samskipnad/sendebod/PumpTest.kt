package samskipnad.sendebod

// The pump against a fake Samskipnad that keeps the contract of
// docs/sms-gateway.md: leases, duplicate ids, a token, and a bad
// moment now and then.

import java.io.File
import java.nio.file.Files
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONArray
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class PumpTest {
    /** Samskipnad, small. */
    private class Fake : Dispatcher() {
        val outbox = ArrayList<Out>()
        val status = LinkedHashMap<String, MutableList<String>>()
        val inbox = LinkedHashMap<String, String>()
        var busy = 0 // answer 503 this many times
        var token = "sgw_good"

        @Synchronized
        override fun dispatch(r: RecordedRequest): MockResponse {
            if (r.getHeader("Authorization") != "Bearer $token") {
                return json(401, """{"error":"no such token"}""")
            }
            if (busy > 0) {
                busy--
                return json(503, """{"error":"busy"}""")
            }
            val path = r.path!!.substringBefore('?')
            val body = r.body.readUtf8()
            return when {
                path == "/api/sms/v1/outbox" -> {
                    // no report yet: handed out again, as after a lease
                    val a = JSONArray()
                    for (o in outbox) {
                        if (status[o.id] == null) a.put(JSONObject()
                            .put("id", o.id).put("to", o.to)
                            .put("text", o.text).put("parts", o.parts))
                    }
                    json(200, JSONObject().put("messages", a).toString())
                }
                path.endsWith("/status") -> {
                    val id = path.split('/')[5]
                    if (outbox.none { it.id == id }) {
                        return json(404, """{"error":"no such text"}""")
                    }
                    status.getOrPut(id) { mutableListOf() }
                        .add(JSONObject(body).getString("status"))
                    json(200, "{}")
                }
                path == "/api/sms/v1/inbox" -> {
                    val o = JSONObject(body)
                    val dup = o.getString("id") in inbox
                    inbox[o.getString("id")] = o.getString("text")
                    json(200, """{"duplicate":$dup}""")
                }
                else -> json(404, """{"error":"no"}""")
            }
        }

        private fun json(code: Int, s: String) = MockResponse()
            .setResponseCode(code)
            .setHeader("Content-Type", "application/json").setBody(s)
    }

    /** A radio that answers at once, as the phone does later. */
    private inner class FakeRadio : Radio {
        val sent = ArrayList<Pair<String, String>>()
        var result: String? = null

        override fun split(text: String) = text.chunked(160)

        override fun send(id: String, attempt: Int, to: String,
            parts: List<String>) {
            sent.add(to to parts.joinToString(""))
            parts.indices.forEach {
                queue.partSent(id, attempt, it, result,
                    result?.let(Words::again) ?: false)
            }
        }
    }

    private val fake = Fake()
    private lateinit var server: MockWebServer
    private lateinit var queue: Queue
    private lateinit var radio: FakeRadio
    private lateinit var pump: Pump
    private lateinit var api: Api
    private var now = 1_766_160_000_000L

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = fake
        server.start()
        val dir = Files.createTempDirectory("p").toFile()
        queue = Queue(File(dir, "q.json"), { now })
        radio = FakeRadio()
        pump = Pump(queue, radio)
        api = Api(server.url("/").toString(), "sgw_good")
    }

    @After
    fun tearDown() = server.shutdown()

    @Test
    fun aTextGoesOutOnceAndIsReported() {
        fake.outbox.add(Out("m1", "+4791234567", "Coming? Reply JA", 1))
        assertEquals(1, pump.poll(api, wait = 0))
        pump.drain(api)
        assertEquals(listOf("+4791234567" to "Coming? Reply JA"),
            radio.sent)
        assertEquals(mapOf("m1" to listOf("sent")), fake.status)
        assertTrue(queue.today().lastContact > 0)
    }

    @Test
    fun aTextHandedOutAgainIsNotSentAgain() {
        fake.outbox.add(Out("m1", "+4791234567", "Coming?", 1))
        pump.poll(api, wait = 0)
        // the report did not get through before the lease ran out
        fake.busy = 1
        pump.drain(api)
        assertNull(fake.status["m1"])
        pump.poll(api, wait = 0) // m1 again
        now += Backoff.of(1)
        pump.drain(api)
        assertEquals(1, radio.sent.size)
        assertEquals(listOf("sent"), fake.status["m1"])
    }

    @Test
    fun aLongTextGoesInParts() {
        val long = "x".repeat(400)
        fake.outbox.add(Out("m1", "+4791234567", long, 3))
        pump.poll(api, wait = 0)
        pump.drain(api)
        assertEquals(long, radio.sent.single().second)
        assertEquals(listOf("sent"), fake.status["m1"])
    }

    @Test
    fun aTextThatWillNotGoIsReportedFailedAfterTries() {
        radio.result = "RESULT_ERROR_NO_SERVICE"
        fake.outbox.add(Out("m1", "+4791234567", "Coming?", 1))
        pump.poll(api, wait = 0)
        for (wait in Queue.RETRY_AFTER) {
            now += wait
            pump.resend()
        }
        pump.drain(api)
        assertEquals(3, radio.sent.size)
        assertEquals(listOf("failed"), fake.status["m1"])
    }

    @Test
    fun textsInGetThroughInOrderOnceTheServerIsBack() {
        queue.received(InText("a", "91234567", "ja T2", now))
        queue.received(InText("b", "91234567", "nei T3", now))
        fake.busy = 3
        for (i in 1..3) {
            pump.drain(api)
            now += Backoff.of(i)
        }
        assertTrue(fake.inbox.isEmpty())
        pump.drain(api)
        assertEquals(listOf("a", "b"), fake.inbox.keys.toList())
        assertEquals(0, queue.today().waiting)
        // sending one again is safe: the server says duplicate
        queue.received(InText("a", "91234567", "ja T2", now + 1))
        pump.drain(api)
        assertEquals(2, fake.inbox.size)
    }

    @Test
    fun aWrongTokenStopsEverythingUntilPairedAgain() {
        fake.token = "sgw_new"
        queue.received(InText("a", "91234567", "ja", now))
        try {
            pump.poll(api, wait = 0)
        } catch (e: ApiError.Unauthorized) {
        }
        assertTrue(queue.today().refused)
        pump.drain(api)
        assertTrue(fake.inbox.isEmpty())
        assertEquals(1, queue.today().waiting)
    }

    @Test
    fun aReportForATextTheServerForgotIsDropped() {
        queue.take(Out("gone", "+47", "x", 1))
        queue.parts("gone", 1, 1)
        queue.partSent("gone", 1, 0, null)
        queue.received(InText("a", "91234567", "ja", now))
        pump.drain(api)
        assertEquals(setOf("a"), fake.inbox.keys)
        assertEquals(0, queue.today().waiting)
    }
}
