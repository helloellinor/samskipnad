package samskipnad.sendebod

// Getting back up. Boot and app updates start the service again, as
// Kommunikator's StartMottakar does. WorkManager is the watchdog:
// every 15 minutes, and soon after a text comes in while the service
// is down, it starts the service and makes the queued calls itself,
// so nothing waits on a service Android has stopped.

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import java.util.concurrent.TimeUnit

class Watchdog(c: Context, p: WorkerParameters) : Worker(c, p) {
    override fun doWork(): Result {
        val app = App.of(applicationContext)
        if (!app.pairing.paired) return Result.success()
        if (!GatewayService.running) {
            GatewayService.start(applicationContext)
        }
        SmsIn.catchUp(applicationContext)
        app.pump.resend()
        app.api()?.let { app.pump.drain(it) }
        return Result.success()
    }

    companion object {
        private val online = Constraints.Builder()
            .setRequiredNetworkType(NetworkType.CONNECTED).build()

        fun every15(c: Context) {
            WorkManager.getInstance(c).enqueueUniquePeriodicWork("watch",
                ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequestBuilder<Watchdog>(15, TimeUnit.MINUTES)
                    .build())
        }

        fun drainSoon(c: Context) {
            WorkManager.getInstance(c).enqueueUniqueWork("drain",
                ExistingWorkPolicy.KEEP,
                OneTimeWorkRequestBuilder<Watchdog>()
                    .setConstraints(online).build())
        }

        fun stop(c: Context) {
            WorkManager.getInstance(c).cancelAllWork()
        }
    }
}

class Boot : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        when (i.action) {
            Intent.ACTION_BOOT_COMPLETED,
            Intent.ACTION_MY_PACKAGE_REPLACED -> {
                if (!App.of(c).pairing.paired) return
                GatewayService.start(c)
                Watchdog.every15(c)
            }
        }
    }
}
