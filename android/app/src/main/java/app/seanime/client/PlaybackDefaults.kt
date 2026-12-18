package app.seanime.client

import android.annotation.SuppressLint
import android.content.Context
import android.webkit.WebView
import androidx.webkit.ScriptHandler
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature

/**
 * Makes the web UI play videos in its own in-browser player. Its playback
 * defaults target a desktop browser next to the server ("Desktop media player"),
 * which can't work from a phone or TV. See playback-defaults.js.
 */
object PlaybackDefaults {
    private var scriptHandler: ScriptHandler? = null
    private var attachedTo: WebView? = null

    /** Installs the script for [server]'s origin. Call before loading the server. */
    @SuppressLint("RequiresFeature")
    fun attach(context: Context, webView: WebView, server: String) {
        remove()
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)) return
        val origin = ServerPrefs.originOf(server) ?: return
        val script = context.assets.open("playback-defaults.js").bufferedReader().use { it.readText() }
        scriptHandler = WebViewCompat.addDocumentStartJavaScript(webView, script, setOf(origin))
        attachedTo = webView
    }

    /**
     * Removes the script if it was attached to [webView]. An activity destroyed
     * after a newer one attached must leave the newer one's script alone.
     */
    fun detach(webView: WebView) {
        if (attachedTo === webView) remove()
    }

    @SuppressLint("RequiresFeature")
    private fun remove() {
        scriptHandler?.remove()
        scriptHandler = null
        attachedTo = null
    }
}
