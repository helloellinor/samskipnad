package samskipnad.sms

import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.json.JSONObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

class ApiTest {
    private lateinit var server: MockWebServer
    private lateinit var api: Api

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        api = Api(server.url("/").toString(), "sgw_secret")
    }

    @After
    fun tearDown() = server.shutdown()

    private fun answer(code: Int, body: String) =
        server.enqueue(MockResponse().setResponseCode(code)
            .setHeader("Content-Type", "application/json")
            .setBody(body))

    @Test
    fun outboxAsksWithTheTokenAndReadsTheTexts() {
        answer(200, """{"messages":[{"id":"m1","to":"+4791234567",
            "text":"Coming? Reply JA","parts":1}]}""")
        val got = api.outbox(wait = 30, max = 10)
        assertEquals(listOf(Out("m1", "+4791234567", "Coming? Reply JA",
            1)), got)
        val r = server.takeRequest()
        assertEquals("GET", r.method)
        assertEquals("/api/sms/v1/outbox?wait=30&max=10", r.path)
        assertEquals("Bearer sgw_secret", r.getHeader("Authorization"))
    }

    @Test
    fun anEmptyOutboxIsAnEmptyList() {
        answer(200, """{"messages":[]}""")
        assertTrue(api.outbox(wait = 0).isEmpty())
    }

    @Test
    fun statusPostsJson() {
        answer(200, "{}")
        api.status("m 1", "failed", "RESULT_ERROR_NO_SERVICE")
        val r = server.takeRequest()
        assertEquals("POST", r.method)
        assertEquals("/api/sms/v1/outbox/m%201/status", r.path)
        assertTrue(r.getHeader("Content-Type")!!
            .startsWith("application/json"))
        val b = JSONObject(r.body.readUtf8())
        assertEquals("failed", b.getString("status"))
        assertEquals("RESULT_ERROR_NO_SERVICE", b.getString("error"))
    }

    @Test
    fun inboxSaysWhetherTheServerHadIt() {
        answer(200, """{"duplicate":false}""")
        answer(200, """{"duplicate":true}""")
        val t = InText("content-sms-1", "91234567", "ja T2 Emil",
            1_766_163_851_000)
        assertFalse(api.inbox(t))
        assertTrue(api.inbox(t))
        val b = JSONObject(server.takeRequest().body.readUtf8())
        assertEquals("content-sms-1", b.getString("id"))
        assertEquals("91234567", b.getString("from"))
        assertEquals("ja T2 Emil", b.getString("text"))
        // RFC 3339, with seconds
        assertTrue(b.getString("receivedAt"),
            b.getString("receivedAt").matches(Regex(
                """\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(Z|[+-]\d\d:\d\d)""")))
    }

    @Test
    fun errorsAreSortedByWhatToDo() {
        answer(401, """{"error":"no such token"}""")
        answer(400, """{"error":"status is sent, delivered or failed"}""")
        answer(404, """{"error":"no such text"}""")
        answer(503, "")
        answer(429, "")
        expect<ApiError.Unauthorized> { api.status("m1", "sent") }
        val e = expect<ApiError.Rejected> { api.status("m1", "x") }
        assertEquals(400, e.code)
        assertEquals("status is sent, delivered or failed", e.message)
        assertEquals(404, expect<ApiError.Rejected> {
            api.status("m1", "sent")
        }.code)
        expect<ApiError.Later> { api.status("m1", "sent") }
        expect<ApiError.Later> { api.status("m1", "sent") }
    }

    @Test
    fun noServerIsLater() {
        server.enqueue(MockResponse()
            .setSocketPolicy(SocketPolicy.DISCONNECT_AT_START))
        expect<ApiError.Later> { api.status("m1", "sent") }
        server.shutdown()
        expect<ApiError.Later> { api.outbox(wait = 0) }
    }

    @Test
    fun nonsenseIsLater() {
        answer(200, """{"messages":[{"id":1}]}""")
        expect<ApiError.Later> { api.outbox(wait = 0) }
    }

    @Test
    fun httpsOnlyButForTheEmulatorsWayHome() {
        assertTrue(Api.goodBase("https://samskipnad.example.org"))
        assertTrue(Api.goodBase("http://10.0.2.2:8101"))
        assertTrue(Api.goodBase("http://localhost:8101/"))
        assertFalse(Api.goodBase("http://samskipnad.example.org"))
        assertFalse(Api.goodBase("samskipnad.example.org"))
        assertFalse(Api.goodBase("ftp://x"))
        assertFalse(Api.goodBase(""))
    }

    @Test
    fun pairingTextIsFoundInWhatWasPasted() {
        val printed = """
            https://samskipnad.example.org
            Token for pixel (shown once; type it into the gateway app):

            	sgw_Zx4-ab_C
        """
        assertEquals("https://samskipnad.example.org" to "sgw_Zx4-ab_C",
            Pairing.parse(printed))
        assertEquals("http://10.0.2.2:8101" to "sgw_x",
            Pairing.parse("samskipnad-sms://pair?url=" +
                "http%3A%2F%2F10.0.2.2%3A8101&token=sgw_x"))
        assertEquals(null to "sgw_y", Pairing.parse("sgw_y"))
    }

    private inline fun <reified E : Throwable> expect(f: () -> Unit): E {
        try {
            f()
        } catch (e: Throwable) {
            if (e is E) return e
            throw e
        }
        fail("expected ${E::class.simpleName}")
        throw AssertionError()
    }
}
