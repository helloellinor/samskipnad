package samskipnad.sendebod

// Sending through the phone's own SmsManager, as Kommunikator's
// Telefonlogg.sendSms does, but with a sent and a delivery
// PendingIntent for every part, so the server hears what really
// happened. Each PendingIntent carries id/attempt/part in its data
// URI, which also keeps them apart.

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.telephony.SmsManager
import android.telephony.SmsMessage

class SmsRadio(private val c: Context) : Radio {
    private val sms: SmsManager
        get() = if (Build.VERSION.SDK_INT >= 31) {
            c.getSystemService(SmsManager::class.java)
        } else {
            @Suppress("DEPRECATION") SmsManager.getDefault()
        }

    override fun split(text: String): List<String> =
        sms.divideMessage(text)

    override fun send(id: String, attempt: Int, to: String,
        parts: List<String>) {
        val sent = ArrayList<PendingIntent>()
        val back = ArrayList<PendingIntent>()
        for (i in parts.indices) {
            sent.add(result(SmsResults.SENT, id, attempt, i))
            back.add(result(SmsResults.DELIVERED, id, attempt, i))
        }
        sms.sendMultipartTextMessage(to, null, ArrayList(parts), sent,
            back)
    }

    private fun result(kind: String, id: String, attempt: Int,
        part: Int): PendingIntent {
        val i = Intent(c, SmsResults::class.java).setAction(kind)
            .setData(Uri.Builder().scheme("sendebod")
                .authority(kind.substringAfterLast('.'))
                .appendPath(id).appendPath(attempt.toString())
                .appendPath(part.toString()).build())
        // mutable: the system adds the delivery report's PDU
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or
            if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE
            else 0
        return PendingIntent.getBroadcast(c, 0, i, flags)
    }
}

/** Where every part's sent and delivery results come back. */
class SmsResults : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        val seg = i.data?.pathSegments ?: return
        if (seg.size != 3) return
        val id = seg[0]
        val attempt = seg[1].toIntOrNull() ?: return
        val part = seg[2].toIntOrNull() ?: return
        val app = App.of(c)
        when (i.action) {
            SENT -> if (resultCode == Activity.RESULT_OK) {
                app.queue.partSent(id, attempt, part, null)
            } else {
                val name = name(resultCode)
                app.queue.partSent(id, attempt, part, name,
                    Words.again(name))
            }
            DELIVERED -> {
                val pdu = i.getByteArrayExtra("pdu") ?: return
                val m = SmsMessage.createFromPdu(pdu,
                    i.getStringExtra("format")) ?: return
                // TP-Status: below 0x20 done, 0x20-0x3f still trying,
                // 0x40 and up given up
                val st = m.status
                when {
                    st < 0x20 -> app.queue.partDelivered(id, part,
                        ok = true, final = true)
                    st >= 0x40 -> app.queue.partDelivered(id, part,
                        ok = false, final = true,
                        error = "DELIVERY_FAILED_0x%02x".format(st))
                }
            }
        }
        app.kickDrain(c)
    }

    companion object {
        const val SENT = "samskipnad.sendebod.SENT"
        const val DELIVERED = "samskipnad.sendebod.DELIVERED"

        /** The name of an SmsManager result, as the platform has it. */
        fun name(code: Int): String = SmsManager::class.java.fields
            .firstOrNull {
                it.name.startsWith("RESULT_") &&
                    it.type == Int::class.javaPrimitiveType &&
                    runCatching { it.getInt(null) }.getOrNull() == code
            }?.name ?: "RESULT_$code"
    }
}
