package app.seanime.client

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import android.widget.Toast
import java.net.URISyntaxException

/**
 * Decides where a navigation from the web UI goes:
 *  - the Seanime server and AniList (login) stay in the WebView
 *  - so do redirects, and anything while the WebView is off the server: that's
 *    a login proxy in front of the server (Authelia, Authentik, Cloudflare
 *    Access...), whose cookies have to end up in the WebView
 *  - other http(s) links from the server's pages open in the browser
 *  - intent:// and custom schemes (vlc://, outplayer://, magnet:, ...) go to the
 *    matching app, which is how the web UI's "External player link" setting
 *    hands streams to mpv-android, VLC, etc.
 */
object LinkRouter {

    private val inAppHosts = setOf("anilist.co")

    /**
     * Returns true when the WebView should NOT load [uri] itself.
     * [isRedirect] is WebResourceRequest.isRedirect; [currentUrl] is the page
     * the navigation starts from (WebView.getUrl()).
     */
    fun intercept(activity: Activity, server: String, uri: Uri, isRedirect: Boolean, currentUrl: String?): Boolean {
        val scheme = uri.scheme?.lowercase() ?: return false

        if (scheme == "http" || scheme == "https") {
            if (ServerPrefs.isSameOrigin(server, uri)) return false
            val host = uri.host?.lowercase().orEmpty()
            if (inAppHosts.any { host == it || host.endsWith(".$it") }) return false
            if (isRedirect) return false
            val onServer = currentUrl?.let { ServerPrefs.isSameOrigin(server, Uri.parse(it)) } ?: false
            if (!onServer) return false // e.g. a login proxy's pages, or the first load
            launch(activity, Intent(Intent.ACTION_VIEW, uri))
            return true
        }

        if (scheme == "intent") {
            openIntentUri(activity, uri.toString())
            return true
        }

        // about:, data:, blob:, javascript: are handled by the WebView.
        if (scheme in setOf("about", "data", "blob", "javascript", "file")) return false

        launch(activity, Intent(Intent.ACTION_VIEW, uri))
        return true
    }

    private fun openIntentUri(activity: Activity, url: String) {
        val intent = try {
            Intent.parseUri(url, Intent.URI_INTENT_SCHEME)
        } catch (_: URISyntaxException) {
            toast(activity); return
        }
        // Don't let a web page target arbitrary (non-exported) components.
        intent.addCategory(Intent.CATEGORY_BROWSABLE)
        intent.component = null
        intent.selector = null

        try {
            activity.startActivity(intent)
        } catch (_: ActivityNotFoundException) {
            val fallback = intent.getStringExtra("browser_fallback_url")
            val pkg = intent.`package`
            when {
                fallback != null -> launch(activity, Intent(Intent.ACTION_VIEW, Uri.parse(fallback)))
                pkg != null -> launch(activity, Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$pkg")))
                else -> toast(activity)
            }
        }
    }

    /** Hands [uri] to whatever app handles it (browser, download manager, player). */
    fun openExternally(activity: Activity, uri: Uri) = launch(activity, Intent(Intent.ACTION_VIEW, uri))

    private fun launch(activity: Activity, intent: Intent) {
        try {
            activity.startActivity(intent)
        } catch (_: ActivityNotFoundException) {
            toast(activity)
        }
    }

    private fun toast(activity: Activity) =
        Toast.makeText(activity, R.string.no_app_for_link, Toast.LENGTH_SHORT).show()
}
