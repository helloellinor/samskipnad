package samskipnad.sms

// Which server, and the token it gave this phone. The token is
// sealed with AES-GCM under a key that lives in the Android Keystore
// and never leaves it; the prefs file holds only the sealed bytes.
// (EncryptedSharedPreferences does the same and is deprecated.)

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class Pairing(c: Context) {
    private val prefs =
        c.getSharedPreferences("pairing", Context.MODE_PRIVATE)

    val base: String? get() = prefs.getString("base", null)

    /** When the phone was paired: catching up starts here. */
    val since: Long get() = prefs.getLong("since", 0)

    val token: String?
        get() {
            val s = prefs.getString("token", null) ?: return null
            return try {
                open(s)
            } catch (e: Exception) {
                null // the key is gone (a restore): pair again
            }
        }

    val paired: Boolean get() = base != null && token != null

    fun pair(base: String, token: String) {
        prefs.edit().putString("base", base.trim().trimEnd('/'))
            .putString("token", seal(token.trim()))
            .putLong("since", System.currentTimeMillis()).apply()
    }

    fun unpair() {
        prefs.edit().clear().apply()
        runCatching { keys().deleteEntry(ALIAS) }
    }

    private fun seal(s: String): String {
        val c = Cipher.getInstance(AES)
        c.init(Cipher.ENCRYPT_MODE, key())
        val iv = c.iv
        val out = c.doFinal(s.toByteArray())
        return Base64.encodeToString(iv + out, Base64.NO_WRAP)
    }

    private fun open(s: String): String {
        val b = Base64.decode(s, Base64.NO_WRAP)
        val c = Cipher.getInstance(AES)
        c.init(Cipher.DECRYPT_MODE, key(),
            GCMParameterSpec(128, b, 0, 12))
        return String(c.doFinal(b, 12, b.size - 12))
    }

    private fun keys() = KeyStore.getInstance(STORE).apply { load(null) }

    private fun key(): SecretKey {
        (keys().getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,
            STORE)
        g.init(KeyGenParameterSpec.Builder(ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256).build())
        return g.generateKey()
    }

    companion object {
        private const val STORE = "AndroidKeyStore"
        private const val ALIAS = "pairing"
        private const val AES = "AES/GCM/NoPadding"

        private val link = Regex("""https?://[^\s"'<>]+""")
        private val tok = Regex("""sgw_[A-Za-z0-9_-]+""")

        /**
         * Finds a server address and a token in pasted text: the
         * printout of `-sms-add-device` with the address beside it,
         * or a link samskipnad-sms://pair?url=…&token=….
         */
        fun parse(text: String): Pair<String?, String?> {
            val t = text.trim()
            if (t.startsWith("samskipnad-sms:")) {
                val q = t.substringAfter('?', "")
                val m = HashMap<String, String>()
                for (kv in q.split('&')) {
                    val p = kv.split('=', limit = 2)
                    if (p.size == 2) {
                        m[p[0]] = java.net.URLDecoder.decode(p[1], "UTF-8")
                    }
                }
                return m["url"] to m["token"]
            }
            return link.find(t)?.value?.trimEnd('.', ',', ')') to
                tok.find(t)?.value
        }
    }
}
