package app.seanime.client

import android.annotation.SuppressLint
import android.app.UiModeManager
import android.content.Context
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.webkit.WebView
import androidx.webkit.ScriptHandler
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature

/**
 * D-pad navigation for Android TV. The web UI is built for mouse and touch, so on
 * a TV the app injects tv-navigation.js into the server's pages: arrow keys move
 * focus to the nearest clickable element, OK clicks it, and a focus ring shows
 * where you are.
 */
object TvNavigation {
    private var scriptHandler: ScriptHandler? = null
    private var attachedTo: WebView? = null

    fun isTv(context: Context): Boolean {
        val uiMode = context.getSystemService(UiModeManager::class.java)?.currentModeType
        return uiMode == Configuration.UI_MODE_TYPE_TELEVISION ||
            context.packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK)
    }

    /** Installs the script for [server]'s origin on a TV. Call before loading the server. */
    @SuppressLint("RequiresFeature")
    fun attach(context: Context, webView: WebView, server: String) {
        remove()
        if (!isTv(context) || !WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)) return
        val origin = ServerPrefs.originOf(server) ?: return
        val script = context.assets.open("tv-navigation.js").bufferedReader().use { it.readText() }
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

    /**
     * Back button: lets the page close an open dialog/menu or leave the player
     * controls first. [onNotHandled] runs (on the main thread) if it didn't.
     */
    fun back(webView: WebView, onNotHandled: () -> Unit) {
        webView.evaluateJavascript("!!(window.__seanimeTv && window.__seanimeTv.back())") { result ->
            if (result != "true") onNotHandled()
        }
    }
}
