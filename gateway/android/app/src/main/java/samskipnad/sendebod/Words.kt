package samskipnad.sendebod

/** Waits between tries: 1 s, 2 s, 4 s, … at most 5 minutes. */
object Backoff {
    const val MAX = 300_000L

    fun of(tries: Int): Long =
        if (tries <= 0) 0 else
            minOf(MAX, 1000L shl minOf(tries - 1, 20))
}

/** Errors in plain words, for the screen. */
object Words {
    /** SmsManager results worth trying again in a little while. */
    private val passing = setOf(
        "RESULT_ERROR_NO_SERVICE", "RESULT_ERROR_RADIO_OFF",
        "RESULT_RADIO_NOT_AVAILABLE", "RESULT_ERROR_GENERIC_FAILURE",
        "RESULT_NETWORK_ERROR", "RESULT_MODEM_ERROR",
        "RESULT_SYSTEM_ERROR", "RESULT_NO_RESOURCES",
        "RESULT_SMS_SEND_RETRY_FAILED", "RESULT_RIL_RADIO_NOT_AVAILABLE",
        "RESULT_RIL_NETWORK_ERR", "RESULT_RIL_SYSTEM_ERR",
        "RESULT_RIL_MODEM_ERR", "RESULT_RIL_NO_RESOURCES",
        "RESULT_ERROR_LIMIT_EXCEEDED")

    fun again(name: String) = name in passing

    fun sms(name: String): String = when (name) {
        "RESULT_ERROR_NO_SERVICE" -> "no mobile signal"
        "RESULT_ERROR_RADIO_OFF" -> "the radio is off (airplane mode?)"
        "RESULT_RADIO_NOT_AVAILABLE",
        "RESULT_RIL_RADIO_NOT_AVAILABLE" -> "the radio is not ready"
        "RESULT_ERROR_LIMIT_EXCEEDED" ->
            "Android's limit on texts was reached (see the README)"
        "RESULT_ERROR_SHORT_CODE_NOT_ALLOWED",
        "RESULT_ERROR_SHORT_CODE_NEVER_ALLOWED" ->
            "Android does not allow texts to short numbers"
        "RESULT_ERROR_FDN_CHECK_FAILURE" ->
            "the SIM only allows fixed numbers"
        "RESULT_INVALID_ARGUMENTS", "RESULT_ERROR_NULL_PDU" ->
            "the number or the words could not be sent"
        "RESULT_NETWORK_REJECT" -> "the network refused it"
        "RESULT_ERROR_GENERIC_FAILURE" ->
            "the phone could not send it (credit left on the SIM?)"
        "NO_PERMISSION" -> "the app may not send texts (permissions)"
        else -> name.removePrefix("RESULT_").lowercase()
            .replace('_', ' ')
    }

    /** A failed call to the server, as the screen says it. */
    fun api(why: String): String = when {
        why.startsWith("could not reach") ->
            "Cannot reach the server. Is there internet?"
        why.startsWith("5") -> "The server has trouble ($why)."
        else -> "Talking to the server failed: $why"
    }
}
