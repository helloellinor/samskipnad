package samskipnad.sendebod

// The work itself, without Android: poll the outbox and send what
// comes; make the calls the queue holds. GatewayService runs it in a
// loop; the tests run it against a fake server and a fake radio.

import org.json.JSONObject

/** The phone's SMS radio, or a fake one in the tests. */
interface Radio {
    /** The parts a text goes in, as the phone splits it. */
    fun split(text: String): List<String>

    /**
     * Hands the parts to the phone. Each part's result comes back
     * later to [Queue.partSent] and [Queue.partDelivered].
     */
    fun send(id: String, attempt: Int, to: String, parts: List<String>)
}

class Pump(private val queue: Queue, private val radio: Radio) {
    /**
     * One long poll, then sends what came. Returns how many texts
     * came. Throws [ApiError] when the poll fails.
     */
    fun poll(api: Api, wait: Int = 30): Int {
        val outs = try {
            api.outbox(wait)
        } catch (e: ApiError.Unauthorized) {
            queue.refuse()
            throw e
        }
        queue.contact()
        for (o in outs) {
            if (queue.take(o)) send(o.id, 1, o.to, o.text)
        }
        return outs.size
    }

    /** Sends again the texts whose wait is over. */
    fun resend() {
        for (s in queue.resendsDue()) send(s.id, s.attempt, s.to, s.text)
    }

    /**
     * Makes the queued calls, oldest first, until one must wait or
     * none is left.
     */
    fun drain(api: Api) {
        while (true) {
            val c = queue.next() ?: return
            try {
                api.post(c.path, JSONObject(c.body))
                queue.done(c)
            } catch (e: ApiError.Later) {
                queue.later(c, e.message ?: "")
                return
            } catch (e: ApiError.Rejected) {
                queue.drop(c, e.code, e.message ?: "")
            } catch (e: ApiError.Unauthorized) {
                queue.refuse()
                return
            }
        }
    }

    private fun send(id: String, attempt: Int, to: String, text: String) {
        try {
            val parts = radio.split(text)
            queue.parts(id, attempt, parts.size)
            radio.send(id, attempt, to, parts)
        } catch (e: SecurityException) {
            queue.partSent(id, attempt, 0, "NO_PERMISSION")
        } catch (e: IllegalArgumentException) {
            queue.partSent(id, attempt, 0, "RESULT_INVALID_ARGUMENTS")
        }
    }
}
