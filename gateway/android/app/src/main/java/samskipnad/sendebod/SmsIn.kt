package samskipnad.sendebod

// Texts coming in. SMS_RECEIVED reaches every app holding
// RECEIVE_SMS, even when it is not running; the default SMS app gets
// SMS_DELIVER and keeps the text in content://sms as always. The
// receiver keeps the text in the queue before anything else, so it
// is not lost if the network or the process goes.
//
// Catching up: texts that came while the app could not hear them
// (not yet running after an update, force-stopped) are in the SMS
// inbox. On start and on each new network the inbox is read from
// the pairing on, as Kommunikator's SmsArkiv.lesNye reads it; the
// queue knows which it has.

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Telephony

class SmsIn : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        if (i.action != Telephony.Sms.Intents.SMS_RECEIVED_ACTION) return
        val app = App.of(c)
        if (!app.pairing.paired) return
        val parts = Telephony.Sms.Intents.getMessagesFromIntent(i)
            ?.filterNotNull().orEmpty()
        if (parts.isEmpty()) return
        // one intent is one text from one sender, in its parts
        val from = parts[0].displayOriginatingAddress
            ?: parts[0].originatingAddress ?: return
        val text = parts.joinToString("") { it.displayMessageBody ?: "" }
        val sentAt = parts[0].timestampMillis
        app.queue.received(InText(Queue.inId(from, sentAt, text), from,
            text, System.currentTimeMillis(), sentAt))
        app.kickDrain(c)
    }

    companion object {
        /** The longest a text may have waited in the inbox for us. */
        private const val BACK = 3 * Queue.DAY

        fun catchUp(c: Context) {
            val app = App.of(c)
            if (!app.pairing.paired) return
            if (c.checkSelfPermission(Manifest.permission.READ_SMS) !=
                PackageManager.PERMISSION_GRANTED) return
            val from = maxOf(app.pairing.since,
                System.currentTimeMillis() - BACK)
            var any = false
            runCatching {
                c.contentResolver.query(Uri.parse("content://sms/inbox"),
                    arrayOf("address", "body", "date", "date_sent"),
                    "date >= ?", arrayOf(from.toString()), "date ASC")
                    ?.use { k ->
                        while (k.moveToNext()) {
                            val a = k.getString(0) ?: continue
                            val body = k.getString(1) ?: ""
                            val sentAt = k.getLong(3)
                            any = app.queue.received(InText(
                                Queue.inId(a, sentAt, body), a, body,
                                k.getLong(2), sentAt),
                                fromInbox = true) || any
                        }
                    }
            }.onFailure {
                app.queue.note("Could not read the SMS inbox: " +
                    (it.message ?: it.javaClass.simpleName))
            }
            if (any) app.kickDrain(c)
        }
    }
}
