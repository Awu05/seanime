package app.seanime.client

import android.content.Context
import android.net.Uri
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.HttpURLConnection
import java.net.URL

/** Stores the Seanime server the app points at. */
object ServerPrefs {
    private const val PREFS = "seanime"
    private const val KEY_URL = "server_url"

    fun get(context: Context): String? =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY_URL, null)

    fun set(context: Context, url: String) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY_URL, url).apply()
    }

    /**
     * Turns user input like "192.168.1.10:43211" or "https://anime.example.com/"
     * into "http://192.168.1.10:43211" / "https://anime.example.com".
     * Returns null when the input can't be a server address.
     */
    fun normalize(input: String): String? {
        var s = input.trim()
        if (s.isEmpty()) return null
        if (!s.contains("://")) s = "http://$s"
        val uri = Uri.parse(s)
        val scheme = uri.scheme?.lowercase()
        if (scheme != "http" && scheme != "https") return null
        if (uri.host.isNullOrBlank()) return null
        return s.trimEnd('/')
    }

    /** Same scheme, host and port as the configured server. */
    fun isSameOrigin(server: String, uri: Uri): Boolean {
        val s = Uri.parse(server)
        return s.scheme.equals(uri.scheme, ignoreCase = true) &&
            s.host.equals(uri.host, ignoreCase = true) &&
            effectivePort(s) == effectivePort(uri)
    }

    private fun effectivePort(uri: Uri): Int = when {
        uri.port != -1 -> uri.port
        uri.scheme.equals("https", ignoreCase = true) -> 443
        else -> 80
    }

    /**
     * Checks that a Seanime server answers at [server]. /api/v1/status is
     * public (it answers even when a server password is set), so a 200 with a
     * JSON "data" envelope is enough to know we found Seanime.
     */
    suspend fun probe(server: String): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val conn = URL("$server/api/v1/status").openConnection() as HttpURLConnection
            try {
                conn.connectTimeout = 5_000
                conn.readTimeout = 5_000
                conn.setRequestProperty("Accept", "application/json")
                val code = conn.responseCode
                if (code != HttpURLConnection.HTTP_OK) error("HTTP $code")
                val body = conn.inputStream.bufferedReader().use { it.readText() }
                if (!body.contains("\"data\"")) error("not a Seanime server")
            } finally {
                conn.disconnect()
            }
        }
    }
}
