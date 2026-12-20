package samskipnad.sendebod

// The server's side of the conversation, as docs/sms-gateway.md
// gives it: fetch texts to send, say what became of them, pass on
// texts that came in. Plain Kotlin and OkHttp, so the tests run it
// against a fake server on the JVM.

import java.io.IOException
import java.net.URI
import java.util.concurrent.TimeUnit
import okhttp3.Call
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONException
import org.json.JSONObject

/** A text the server wants sent. */
data class Out(val id: String, val to: String, val text: String,
    val parts: Int)

/** What went wrong with a call, sorted by what to do about it. */
sealed class ApiError(msg: String) : Exception(msg) {
    /** 401: the token is wrong. Stop and tell the person. */
    class Unauthorized : ApiError("the server refused the token")

    /** 400 or 404: never send this request again. */
    class Rejected(val code: Int, msg: String) : ApiError(msg)

    /** 5xx, a timeout, no network: the same request later. */
    class Later(msg: String) : ApiError(msg)
}

class Api(base: String, private val token: String,
    client: OkHttpClient = OkHttpClient()) {
    private val base = base.trimEnd('/') + "/api/sms/v1"
    private val json = "application/json; charset=utf-8".toMediaType()
    private val client = client.newBuilder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .writeTimeout(15, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .build()

    @Volatile private var polling: Call? = null

    init {
        require(goodBase(base)) { "not a server address: $base" }
    }

    /**
     * The long poll: answers at once when there is something to
     * send, otherwise after [wait] seconds with nothing.
     */
    fun outbox(wait: Int = 30, max: Int = 10): List<Out> {
        val long = client.newBuilder()
            .readTimeout(wait + 15L, TimeUnit.SECONDS).build()
        val req = request("/outbox?wait=$wait&max=$max").get().build()
        val call = long.newCall(req)
        polling = call
        try {
            val o = run(call)
            val a = o.optJSONArray("messages") ?: return emptyList()
            return List(a.length()) { i ->
                val m = a.getJSONObject(i)
                Out(m.getString("id"), m.getString("to"),
                    m.getString("text"), m.optInt("parts", 1))
            }
        } catch (e: JSONException) {
            throw ApiError.Later("the server's answer made no sense")
        } finally {
            polling = null
        }
    }

    /** Ends a long poll at once, as when the network changes. */
    fun cancelPoll() {
        polling?.cancel()
    }

    /** Reports `sent`, `delivered` or `failed` for a text. */
    fun status(id: String, status: String, error: String? = null) {
        val body = JSONObject().put("status", status)
        if (!error.isNullOrEmpty()) body.put("error", error.take(200))
        post("/outbox/${enc(id)}/status", body)
    }

    /** Passes on a text that came in; true when the server had it. */
    fun inbox(t: InText): Boolean {
        val body = JSONObject().put("id", t.id).put("from", t.from)
            .put("text", t.text)
        if (t.receivedAt > 0) {
            body.put("receivedAt", rfc3339(t.receivedAt))
        }
        return post("/inbox", body).optBoolean("duplicate", false)
    }

    /** One call kind of the queue: its path and body, as stored. */
    fun post(path: String, body: JSONObject): JSONObject {
        val req = request(path)
            .post(body.toString().toRequestBody(json)).build()
        return run(client.newCall(req))
    }

    private fun request(path: String) = Request.Builder()
        .url(base + path)
        .header("Authorization", "Bearer $token")
        .header("Accept", "application/json")

    private fun run(call: Call): JSONObject {
        val res = try {
            call.execute()
        } catch (e: IOException) {
            throw ApiError.Later(
                if (call.isCanceled()) "cancelled" else
                    "could not reach the server (${e.javaClass
                        .simpleName})")
        }
        res.use {
            val text = try {
                it.body?.string() ?: ""
            } catch (e: IOException) {
                throw ApiError.Later("the answer broke off")
            }
            val o = try {
                if (text.isBlank()) JSONObject() else JSONObject(text)
            } catch (e: JSONException) {
                JSONObject()
            }
            val why = o.optString("error", "").ifEmpty {
                "HTTP ${it.code}"
            }
            when {
                it.isSuccessful -> return o
                it.code == 401 -> throw ApiError.Unauthorized()
                it.code == 400 || it.code == 404 ->
                    throw ApiError.Rejected(it.code, why)
                // 408, 429 and 5xx: the same request, later
                else -> throw ApiError.Later("${it.code}: $why")
            }
        }
    }

    companion object {
        private val hereOnly = setOf("localhost", "127.0.0.1",
            "10.0.2.2", "[::1]", "::1")

        /**
         * HTTPS only, as the contract says. Plain HTTP only for this
         * machine and the emulator's way to the Mac (10.0.2.2), for
         * testing.
         */
        fun goodBase(s: String): Boolean {
            val u = try {
                URI(s.trim())
            } catch (e: Exception) {
                return false
            }
            val host = u.host ?: return false
            return when (u.scheme?.lowercase()) {
                "https" -> true
                "http" -> host.lowercase() in hereOnly
                else -> false
            }
        }

        fun enc(s: String): String =
            java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

        // always with seconds, which OffsetDateTime.toString drops
        // on the minute
        private val stamp = java.time.format.DateTimeFormatter
            .ofPattern("yyyy-MM-dd'T'HH:mm:ssXXX")

        fun rfc3339(ms: Long): String = stamp.format(
            java.time.Instant.ofEpochMilli(ms)
                .atZone(java.time.ZoneId.systemDefault()))
    }
}
