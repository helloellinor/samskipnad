package samskipnad.sms

// The foreground service that keeps the phone carrying texts, built
// like Kommunikator's VaktService: started on pairing, at boot and
// after an update, sticky, with a quiet notification. Two loops:
//
//   poll   GET outbox (held 30 s by the server), send what came,
//          again at once. Fails back off 1 s, 2 s, … 5 min.
//   drain  the queued calls (texts in, status reports) and texts
//          waiting to be sent again; wakes when one is queued.
//
// A new network ends a hanging poll and rings both loops, and the
// SMS inbox is read for texts we missed. A foreground service keeps
// its network in Doze; a phone on a charger does not doze at all.

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

class GatewayService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private lateinit var app: App
    private lateinit var wake: PowerManager.WakeLock
    private var net: Network? = null

    private val watch = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(n: Network) {
            val fresh = net != null && net != n
            net = n
            if (fresh) app.kickPoll() else app.drainBell.trySend(Unit)
            scope.launch { SmsIn.catchUp(this@GatewayService) }
        }

        override fun onLost(n: Network) {
            if (n == net) {
                net = null
                app.kickPoll()
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        app = App.of(this)
        wake = getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK,
                "samskipnad-sms:send")
            .apply { setReferenceCounted(false) }
        foreground()
        running = true
        getSystemService(ConnectivityManager::class.java)
            .registerDefaultNetworkCallback(watch)
        scope.launch { SmsIn.catchUp(this@GatewayService) }
        scope.launch { pollLoop() }
        scope.launch { drainLoop() }
    }

    override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
        if (!app.pairing.paired) {
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    override fun onDestroy() {
        running = false
        runCatching {
            getSystemService(ConnectivityManager::class.java)
                .unregisterNetworkCallback(watch)
        }
        scope.cancel()
        app.api()?.cancelPoll()
        super.onDestroy()
    }

    override fun onBind(i: Intent?): IBinder? = null

    private suspend fun pollLoop() {
        var fails = 0
        while (scope.isActive) {
            val api = app.api()
            if (api == null || app.queue.today().refused ||
                !may(Manifest.permission.SEND_SMS)) {
                wait(app.pollBell, 60_000)
                continue
            }
            try {
                val n = app.pump.poll(api)
                fails = 0
                if (n > 0) {
                    // hold the phone awake while the parts go out
                    wake.acquire(60_000)
                    app.drainBell.trySend(Unit)
                }
            } catch (e: ApiError.Unauthorized) {
                wait(app.pollBell, 60_000)
            } catch (e: ApiError) {
                fails++
                if (e.message != "cancelled" && (fails == 1 ||
                        fails % 10 == 0)) {
                    app.queue.note(Words.api(e.message ?: ""))
                }
                wait(app.pollBell, Backoff.of(fails))
            } catch (e: Exception) {
                fails++
                app.queue.note("Unexpected: $e")
                wait(app.pollBell, Backoff.of(fails))
            }
        }
    }

    private suspend fun drainLoop() {
        while (scope.isActive) {
            try {
                app.pump.resend()
                app.api()?.let { app.pump.drain(it) }
            } catch (e: Exception) {
                app.queue.note("Unexpected: $e")
            }
            val now = System.currentTimeMillis()
            val at = app.queue.nextAt()
            // texts waiting to be sent again are looked at every 15 s
            val ms = if (at == null) 15_000 else
                (at - now).coerceIn(0, 15_000)
            wait(app.drainBell, ms)
        }
    }

    private suspend fun wait(bell: Channel<Unit>, ms: Long) {
        if (ms <= 0) return
        withTimeoutOrNull(ms) { bell.receive() }
    }

    private fun may(p: String) =
        checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    private fun foreground() {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("gateway",
            getString(R.string.channel), NotificationManager.IMPORTANCE_LOW)
            .apply { setShowBadge(false) })
        val open = PendingIntent.getActivity(this, 0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE)
        val host = app.pairing.base?.substringAfter("://") ?: ""
        val n = Notification.Builder(this, "gateway")
            .setSmallIcon(R.drawable.ic_notify)
            .setContentTitle(getString(R.string.carrying))
            .setContentText(host).setContentIntent(open)
            .setOngoing(true).build()
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(1, n,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING)
        } else {
            startForeground(1, n)
        }
    }

    companion object {
        @Volatile var running = false
            private set

        /** Starts the service when the phone is paired. */
        fun start(c: Context) {
            if (!App.of(c).pairing.paired) return
            runCatching {
                c.startForegroundService(
                    Intent(c, GatewayService::class.java))
            }.onFailure {
                // Android 12+ refuses from the background unless the
                // app may ignore battery optimisation
                App.of(c).queue.note("Android did not let the app " +
                    "start in the background. Open it once, and allow " +
                    "it to run in the background.")
            }
        }

        fun stop(c: Context) {
            c.stopService(Intent(c, GatewayService::class.java))
        }
    }
}
