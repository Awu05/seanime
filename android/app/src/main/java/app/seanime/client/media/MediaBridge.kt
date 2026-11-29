package app.seanime.client.media

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Looper
import android.util.Log
import android.webkit.WebView
import androidx.webkit.ScriptHandler
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import org.json.JSONObject

/**
 * Connects the web player's navigator.mediaSession to [WebMediaPlayer] and
 * [PlaybackService]: the page talks to us through a WebMessageListener (only
 * from the Seanime server's origin), and we answer by calling
 * window.__seanimeMediaSession.dispatch() in the page.
 */
object MediaBridge {
    private const val TAG = "MediaBridge"
    private const val JS_OBJECT = "SeanimeMediaBridge"

    private lateinit var appContext: Context
    private var player: WebMediaPlayer? = null
    private var webView: WebView? = null
    private var scriptHandler: ScriptHandler? = null
    private var serviceStarted = false

    /** True while the page's video is playing (used to keep the WebView running in the background). */
    val isPlaying: Boolean get() = player?.webPlaying == true

    /**
     * The chapter label ("Intro", "Ending", ...) while the web player offers its
     * "Skip ..." button, else null.
     */
    var skipLabel: String? = null
        private set

    private val skipListeners = mutableSetOf<(String?) -> Unit>()

    /** [listener] is called on the main thread whenever [skipLabel] changes. */
    fun addSkipListener(listener: (String?) -> Unit) {
        skipListeners += listener
    }

    fun removeSkipListener(listener: (String?) -> Unit) {
        skipListeners -= listener
    }

    /** Presses the web player's skip button (seeks to the end of the chapter). */
    fun skipChapter() {
        if (skipLabel != null) dispatch("seanimeskip", JSONObject())
    }

    private fun setSkip(label: String?) {
        val value = label?.takeIf { it.isNotBlank() }
        if (value == skipLabel) return
        skipLabel = value
        skipListeners.toList().forEach { it(value) }
    }

    fun player(context: Context): WebMediaPlayer {
        appContext = context.applicationContext
        return player ?: WebMediaPlayer(Looper.getMainLooper(), ::dispatch).also { player = it }
    }

    val isSupported: Boolean
        get() = WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER) &&
            WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)

    /**
     * Installs the shim and message listener for [server]. Call before loading
     * the server's page, and again (with the new address) after changing server.
     */
    @SuppressLint("RequiresFeature")
    fun attach(context: Context, webView: WebView, server: String) {
        player(context)
        if (!isSupported) {
            Log.w(TAG, "WebView too old for media controls (needs WEB_MESSAGE_LISTENER and DOCUMENT_START_SCRIPT)")
            return
        }
        detachScripts()
        this.webView = webView

        val origin = originOf(server) ?: return
        val rules = setOf(origin)

        WebViewCompat.addWebMessageListener(webView, JS_OBJECT, rules) { _, message, _, isMainFrame, _ ->
            if (isMainFrame) message.data?.let(::onMessage)
        }
        val shim = appContext.assets.open("media-session-shim.js").bufferedReader().use { it.readText() }
        scriptHandler = WebViewCompat.addDocumentStartJavaScript(webView, shim, rules)
    }

    /** Call from the activity's onDestroy. */
    fun detach(webView: WebView) {
        if (this.webView !== webView) return
        detachScripts()
        this.webView = null
        player?.reset()
        setSkip(null)
        if (serviceStarted) {
            appContext.stopService(Intent(appContext, PlaybackService::class.java))
            serviceStarted = false
        }
    }

    @SuppressLint("RequiresFeature")
    private fun detachScripts() {
        val view = webView ?: return
        scriptHandler?.remove()
        scriptHandler = null
        WebViewCompat.removeWebMessageListener(view, JS_OBJECT)
    }

    private fun onMessage(data: String) {
        val player = player ?: return
        val msg = try {
            JSONObject(data)
        } catch (_: Exception) {
            return
        }
        when (msg.optString("type")) {
            "reset" -> {
                player.reset()
                setSkip(null)
            }
            "metadata" -> player.setMetadata(
                msg.optString("title"),
                msg.optString("artist"),
                msg.optString("artwork").takeIf { !msg.isNull("artwork") },
            )
            "state" -> player.setWebState(msg.optString("state"))
            "position" -> player.setPosition(
                msg.optDouble("duration", -1.0),
                msg.optDouble("position", 0.0),
                msg.optDouble("rate", 1.0),
            )
            "tracks" -> player.setTracks(msg.optBoolean("previous"), msg.optBoolean("next"))
            "skip" -> setSkip(if (msg.isNull("label")) null else msg.optString("label"))
        }
        if (player.hasMedia) ensureServiceStarted()
    }

    /**
     * The service stays started until the activity goes away, even between
     * episodes, because Android won't let us start it again from the background.
     * Media3 takes the notification down by itself while nothing is loaded.
     */
    private fun ensureServiceStarted() {
        if (serviceStarted) return
        try {
            appContext.startService(Intent(appContext, PlaybackService::class.java))
            serviceStarted = true
        } catch (e: IllegalStateException) {
            Log.w(TAG, "Couldn't start playback service from the background", e)
        }
    }

    private fun dispatch(action: String, details: JSONObject) {
        val js = "window.__seanimeMediaSession && window.__seanimeMediaSession.dispatch(" +
            "${JSONObject.quote(action)}, $details)"
        webView?.evaluateJavascript(js, null)
    }

    /** "http://host:port" for origin rules (no trailing slash, no path). */
    private fun originOf(server: String): String? {
        val uri = Uri.parse(server)
        val scheme = uri.scheme ?: return null
        val host = uri.host ?: return null
        val hostPart = if (host.contains(':')) "[$host]" else host
        return if (uri.port != -1) "$scheme://$hostPart:${uri.port}" else "$scheme://$hostPart"
    }
}
