package samskipnad.sendebod

import java.io.File
import java.nio.file.Files
import java.time.ZoneId
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class QueueTest {
    private lateinit var file: File
    private var now = 1_766_160_000_000L // 2025-12-19, noon in Oslo
    private val oslo = ZoneId.of("Europe/Oslo")

    private fun queue() = Queue(file, { now }, oslo)

    @Before
    fun setUp() {
        file = File(Files.createTempDirectory("q").toFile(), "q.json")
    }

    private fun text(id: String = "a", from: String = "+4791234567",
        words: String = "ja T2", sentAt: Long = now - 5000) =
        InText(id, from, words, now, sentAt)

    @Test
    fun aTextInIsQueuedOnce() {
        val q = queue()
        assertTrue(q.received(text()))
        assertFalse(q.received(text()))
        val c = q.next()!!
        assertEquals("/inbox", c.path)
        val b = JSONObject(c.body)
        assertEquals("a", b.getString("id"))
        assertEquals("+4791234567", b.getString("from"))
        assertEquals("ja T2", b.getString("text"))
        assertTrue(b.has("receivedAt"))
        assertEquals(1, q.today().received)
    }

    @Test
    fun catchingUpKnowsATextHeardByTheBroadcast() {
        val q = queue()
        assertTrue(q.received(text(id = "pdu")))
        // the SMS inbox has it under another id, stamped a moment
        // later: its twin, not passed on again, now or next time
        val row = InText("row", "+4791234567", "ja T2", now + 2000,
            now - 5000)
        assertFalse(q.received(row, fromInbox = true))
        assertFalse(q.received(row, fromInbox = true))
        assertEquals(1, q.today().received)
        // a second row just like it is a second text
        assertTrue(q.received(row.copy(id = "row2"), fromInbox = true))
    }

    @Test
    fun theBroadcastKnowsATextCaughtUpFirst() {
        val q = queue()
        assertTrue(q.received(text(id = "row"), fromInbox = true))
        assertFalse(q.received(text(id = "pdu")))
    }

    @Test
    fun theSameWordsTwiceAreTwoTexts() {
        val q = queue()
        assertTrue(q.received(text(id = "a", words = "JA")))
        // the emulator's +1 number and a local one share the last
        // eight digits; and the same person may well say JA twice
        assertTrue(q.received(InText("b", "91234567", "JA", now + 1000,
            now - 4000)))
        assertTrue(q.received(text(id = "c", words = "JA")))
        assertEquals(3, q.today().received)
        // and a row in the inbox from another number is not a twin
        assertTrue(q.received(InText("row", "+14791234567", "JA", now,
            now - 5000), fromInbox = true))
    }

    @Test
    fun theSameTextGetsTheSameIdByEitherRoad() {
        assertEquals(Queue.inId("+47 912 34 567", 42, "ja"),
            Queue.inId("+4791234567", 42, "ja"))
        assertTrue(Queue.inId("1", 42, "ja") != Queue.inId("1", 43, "ja"))
    }

    @Test
    fun aTextOutIsSentOnceAndReportedAgainWhenHandedOutAgain() {
        val q = queue()
        val o = Out("m1", "+4791234567", "Coming?", 1)
        assertTrue(q.take(o))
        q.parts("m1", 1, 2)
        q.partSent("m1", 1, 0, null)
        assertNull("one part of two is not sent", q.next())
        q.partSent("m1", 1, 1, null)
        val c = q.next()!!
        assertEquals("/outbox/m1/status", c.path)
        assertEquals("sent", JSONObject(c.body).getString("status"))
        q.done(c)
        assertNull(q.next())

        // the lease ran out before the report came: the server hands
        // it out again; we do not send it, we say again what we know
        assertFalse(q.take(o))
        assertEquals("sent", JSONObject(q.next()!!.body)
            .getString("status"))
        assertEquals(1, q.today().sent)
    }

    @Test
    fun aTextHandedOutWhileStillGoingIsLeftAlone() {
        val q = queue()
        val o = Out("m1", "+47", "x", 1)
        assertTrue(q.take(o))
        assertFalse(q.take(o))
        assertNull(q.next())
    }

    @Test
    fun noSignalIsTriedAgainThenReportedFailed() {
        val q = queue()
        q.take(Out("m1", "+4791234567", "x", 1))
        q.parts("m1", 1, 1)
        q.partSent("m1", 1, 0, "RESULT_ERROR_NO_SERVICE", again = true)
        assertNull(q.next())
        assertTrue(q.resendsDue().isEmpty())
        now += 30_000
        val r = q.resendsDue()
        assertEquals(listOf(2), r.map { it.attempt })
        // a late result from the first attempt changes nothing
        q.partSent("m1", 1, 0, null)
        assertNull(q.next())
        q.parts("m1", 2, 1)
        q.partSent("m1", 2, 0, "RESULT_ERROR_NO_SERVICE", again = true)
        now += 120_000
        q.parts("m1", q.resendsDue().single().attempt, 1)
        q.partSent("m1", 3, 0, "RESULT_ERROR_NO_SERVICE", again = true)
        val c = q.next()!!
        val b = JSONObject(c.body)
        assertEquals("failed", b.getString("status"))
        assertEquals("RESULT_ERROR_NO_SERVICE", b.getString("error"))
        assertEquals(1, q.today().failed)
        assertTrue(q.today().errors.first().second
            .contains("no mobile signal"))
    }

    @Test
    fun deliveredReplacesAReportNotYetMade() {
        val q = queue()
        q.take(Out("m1", "+47", "x", 1))
        q.parts("m1", 1, 1)
        q.partSent("m1", 1, 0, null)
        val inFlight = q.next()!!
        q.partDelivered("m1", 0, ok = true, final = true)
        // the "sent" call answered after "delivered" took its place:
        // "delivered" is still to be made
        q.done(inFlight)
        val c = q.next()!!
        assertEquals("delivered", JSONObject(c.body).getString("status"))
    }

    @Test
    fun aFailingCallWaitsWithBackoffAndKeepsItsPlace() {
        val q = queue()
        q.received(text(id = "a", words = "one"))
        q.received(text(id = "b", words = "two"))
        val a = q.next()!!
        q.later(a, "could not reach the server (IOException)")
        assertNull(q.next())
        assertEquals(now + 1000, q.nextAt())
        now += 1000
        q.later(q.next()!!, "503: busy")
        now += 1999
        assertNull(q.next())
        now += 1
        assertEquals(a.key, q.next()!!.key)
        q.done(q.next()!!)
        assertEquals("in:b", q.next()!!.key)
        q.hurry()
    }

    @Test
    fun aRefusedTokenStopsAllCalls() {
        val q = queue()
        q.received(text())
        q.refuse()
        assertNull(q.next())
        assertTrue(q.today().refused)
        q.contact()
        assertNotNull(q.next())
    }

    @Test
    fun aRejectedCallIsDropped() {
        val q = queue()
        q.received(text(id = "a", words = "one"))
        q.received(text(id = "b", words = "two"))
        q.drop(q.next()!!, 400, "bad json")
        assertEquals("in:b", q.next()!!.key)
    }

    @Test
    fun itAllSurvivesARestart() {
        val q = queue()
        q.received(text(id = "a"))
        q.take(Out("m1", "+47", "x", 1))
        q.parts("m1", 1, 1)
        q.later(q.next()!!, "503: busy")
        val r = queue()
        assertEquals(q.today(), r.today())
        now += 1000
        assertEquals("in:a", r.next()!!.key)
        assertFalse("m1 is known", r.take(Out("m1", "+47", "x", 1)))
        r.partSent("m1", 1, 0, null)
        assertEquals(1, r.today().sent)
    }

    @Test
    fun aBrokenFileStartsEmpty() {
        file.writeText("{not json")
        val q = queue()
        assertNull(q.next())
        assertTrue(File(file.path + ".broken").exists())
    }

    @Test
    fun countsAreForToday() {
        val q = queue()
        q.received(text())
        assertEquals(1, q.today().received)
        now += Queue.DAY
        assertEquals(0, q.today().received)
    }

    @Test
    fun oldOutsAreForgottenAfterADay() {
        val q = queue()
        q.take(Out("m1", "+47", "x", 1))
        q.parts("m1", 1, 1)
        q.partSent("m1", 1, 0, null)
        now += Queue.DAY + 1
        q.note("tick")
        assertNull(q.sending("m1"))
    }

    @Test
    fun backoffDoublesToFiveMinutes() {
        assertEquals(listOf(1000L, 2000, 4000, 8000),
            (1..4).map { Backoff.of(it) })
        assertEquals(256_000L, Backoff.of(9))
        assertEquals(Backoff.MAX, Backoff.of(10))
        assertEquals(Backoff.MAX, Backoff.of(1000))
    }
}
