package samskipnad.sendebod

// What the service, the receivers, the worker and the screen share:
// one queue, one pairing, one HTTP client, and the bells that wake
// the service's two loops.

import android.app.Application
import android.content.Context
import java.io.File
import kotlinx.coroutines.channels.Channel
import okhttp3.OkHttpClient

class App : Application() {
    lateinit var queue: Queue
        private set
    lateinit var pairing: Pairing
        private set
    lateinit var pump: Pump
        private set
    val http = OkHttpClient()

    /** Rung when a call is queued: the drain loop goes at once. */
    val drainBell = Channel<Unit>(Channel.CONFLATED)

    /** Rung on a new network or a new pairing: poll at once. */
    val pollBell = Channel<Unit>(Channel.CONFLATED)

    @Volatile private var api: Api? = null
    @Volatile private var apiFor = ""

    override fun onCreate() {
        super.onCreate()
        queue = Queue(File(filesDir, "queue.json"))
        pairing = Pairing(this)
        pump = Pump(queue, SmsRadio(this))
    }

    /** The client for the paired server, or null when not paired. */
    fun api(): Api? {
        val b = pairing.base ?: return null
        val t = pairing.token ?: return null
        val key = b + "\n" + t
        if (key != apiFor) {
            api = Api(b, t, http)
            apiFor = key
        }
        return api
    }

    /** Something waits to go to the server. */
    fun kickDrain(c: Context) {
        drainBell.trySend(Unit)
        if (!GatewayService.running) Watchdog.drainSoon(c)
    }

    fun kickPoll() {
        api?.cancelPoll()
        queue.hurry()
        pollBell.trySend(Unit)
        drainBell.trySend(Unit)
    }

    companion object {
        fun of(c: Context) = c.applicationContext as App
    }
}
