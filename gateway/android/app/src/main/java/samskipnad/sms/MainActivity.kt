package samskipnad.sms

// The one screen. Not paired: two fields, Paste and Pair. Paired:
// the last word from the server, today's counts, the last errors,
// and what Android still has to allow. Read once a second from the
// queue while the screen is up; the work goes on without it.

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.ClipboardManager
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.Settings
import android.text.format.DateUtils
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.TextView

class MainActivity : Activity() {
    private lateinit var app: App
    private val tick = Handler(Looper.getMainLooper())
    private val again = object : Runnable {
        override fun run() {
            show()
            tick.postDelayed(this, 1000)
        }
    }

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        app = App.of(this)
        setContentView(R.layout.main)
        button(R.id.paste).setOnClickListener { paste() }
        button(R.id.pair).setOnClickListener { pair() }
        button(R.id.unpair).setOnClickListener { unpair() }
        button(R.id.allow).setOnClickListener {
            requestPermissions(missing().toTypedArray(), 1)
        }
        button(R.id.battery).setOnClickListener { battery() }
        fill(intent)
        if (app.pairing.paired) {
            GatewayService.start(this)
            Watchdog.every15(this)
        }
    }

    override fun onNewIntent(i: Intent) {
        super.onNewIntent(i)
        fill(i)
    }

    override fun onResume() {
        super.onResume()
        again.run()
    }

    override fun onPause() {
        tick.removeCallbacks(again)
        super.onPause()
    }

    override fun onRequestPermissionsResult(code: Int,
        perms: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(code, perms, results)
        if (app.pairing.paired) {
            app.kickPoll()
            SmsIn.catchUp(this)
        }
        show()
    }

    /** A pairing link, samskipnad-sms://pair?url=…&token=…, fills in. */
    private fun fill(i: Intent?) {
        val data = i?.data?.toString() ?: return
        if (app.pairing.paired) return
        val (url, tok) = Pairing.parse(data)
        url?.let { field(R.id.url).setText(it) }
        tok?.let { field(R.id.token).setText(it) }
    }

    private fun paste() {
        val cb = getSystemService(ClipboardManager::class.java)
        val text = cb.primaryClip?.takeIf { it.itemCount > 0 }
            ?.getItemAt(0)?.coerceToText(this)?.toString() ?: return
        val (url, tok) = Pairing.parse(text)
        url?.let { field(R.id.url).setText(it) }
        tok?.let { field(R.id.token).setText(it) }
    }

    private fun pair() {
        val url = field(R.id.url).text.toString().trim()
        val tok = field(R.id.token).text.toString().trim()
        when {
            !Api.goodBase(url) -> {
                field(R.id.url).error = "An https:// address, please"
                return
            }
            !tok.startsWith("sgw_") -> {
                field(R.id.token).error = "The token starts with sgw_"
                return
            }
        }
        app.queue.clear()
        app.pairing.pair(url, tok)
        field(R.id.token).setText("")
        if (missing().isNotEmpty()) {
            requestPermissions(missing().toTypedArray(), 1)
        }
        GatewayService.start(this)
        Watchdog.every15(this)
        app.kickPoll()
        show()
    }

    private fun unpair() {
        GatewayService.stop(this)
        Watchdog.stop(this)
        app.pairing.unpair()
        app.queue.clear()
        show()
    }

    @SuppressLint("BatteryLife")
    private fun battery() {
        startActivity(Intent(
            Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
            Uri.parse("package:$packageName")))
    }

    private fun missing(): List<String> {
        val want = mutableListOf(Manifest.permission.SEND_SMS,
            Manifest.permission.RECEIVE_SMS, Manifest.permission.READ_SMS)
        if (Build.VERSION.SDK_INT >= 33) {
            want.add(Manifest.permission.POST_NOTIFICATIONS)
        }
        return want.filter {
            checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED
        }
    }

    private fun free() = getSystemService(PowerManager::class.java)
        .isIgnoringBatteryOptimizations(packageName)

    private fun show() {
        val paired = app.pairing.paired
        val t = app.queue.today()
        text(R.id.state).text = when {
            !paired -> "Not paired"
            t.refused -> "Token refused"
            !GatewayService.running -> "Paired, not running"
            else -> "Paired"
        }
        text(R.id.server).text = app.pairing.base ?: ""
        view(R.id.pairing).visibility = vis(!paired)
        view(R.id.paired).visibility = vis(paired)
        view(R.id.unpair).visibility = vis(paired)

        text(R.id.contact).text = "Last contact with the server: " +
            if (t.lastContact == 0L) "never" else ago(t.lastContact)
        text(R.id.today).text = "Today: ${t.sent} sent, " +
            "${t.failed} failed, ${t.received} received"
        text(R.id.waiting).text = if (t.waiting == 0) "" else
            "${t.waiting} waiting to reach the server"

        val miss = missing()
        val setup = mutableListOf<String>()
        if (miss.any { it != Manifest.permission.POST_NOTIFICATIONS }) {
            setup.add("The app may not send or read texts yet.")
        }
        if (!free()) {
            setup.add("Android may stop the app in the background.")
        }
        text(R.id.setup).text = setup.joinToString("\n")
        view(R.id.setup).visibility = vis(setup.isNotEmpty())
        view(R.id.allow).visibility = vis(miss.isNotEmpty())
        view(R.id.battery).visibility = vis(!free())

        text(R.id.errors).text = if (t.errors.isEmpty()) "None." else
            t.errors.take(5).joinToString("\n\n") { (at, words) ->
                ago(at) + ": " + words
            }
    }

    private fun ago(ms: Long): String = DateUtils.getRelativeTimeSpanString(
        ms, System.currentTimeMillis(), DateUtils.SECOND_IN_MILLIS)
        .toString()

    private fun vis(b: Boolean) = if (b) View.VISIBLE else View.GONE
    private fun view(id: Int) = findViewById<View>(id)
    private fun text(id: Int) = findViewById<TextView>(id)
    private fun field(id: Int) = findViewById<EditText>(id)
    private fun button(id: Int) = findViewById<Button>(id)
}
