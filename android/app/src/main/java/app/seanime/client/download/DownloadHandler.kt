package app.seanime.client.download

import android.annotation.SuppressLint
import android.app.Activity
import android.app.DownloadManager
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.util.Base64
import android.util.Log
import android.webkit.CookieManager
import android.webkit.URLUtil
import android.webkit.WebView
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import androidx.webkit.ScriptHandler
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import app.seanime.client.LinkRouter
import app.seanime.client.R
import app.seanime.client.ServerPrefs
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/**
 * Saves files the web UI downloads.
 *
 * - blob: and data: URLs (log and profile exports, issue reports) only exist
 *   inside the WebView, so download-shim.js sends their contents here and the
 *   user picks where to save them (Storage Access Framework, no permission).
 * - http(s) downloads go to DownloadManager with the WebView's cookies and user
 *   agent (Android 10+, where the public Downloads folder needs no permission);
 *   on older versions they open in the browser.
 *
 * Create it as a property of the activity (it registers an activity result).
 */
class DownloadHandler(private val activity: AppCompatActivity) {

    private var webView: WebView? = null
    private var scriptHandler: ScriptHandler? = null

    /** File waiting for the user to pick a location. */
    private var pending: ByteArray? = null

    private val saveLauncher =
        activity.registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
            val bytes = pending
            pending = null
            val uri = result.data?.data
            if (result.resultCode != Activity.RESULT_OK || uri == null || bytes == null) return@registerForActivityResult
            activity.lifecycleScope.launch {
                val ok = withContext(Dispatchers.IO) {
                    runCatching {
                        activity.contentResolver.openOutputStream(uri)?.use { it.write(bytes) }
                            ?: error("Couldn't open $uri")
                    }
                }
                ok.onSuccess { toast(R.string.download_saved) }
                    .onFailure {
                        Log.w(TAG, "Couldn't save the download", it)
                        toast(R.string.download_failed)
                    }
            }
        }

    /** Installs the download script and listener for [server]'s origin. Call before loading it. */
    @SuppressLint("RequiresFeature")
    fun attach(webView: WebView, server: String) {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER) ||
            !WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)
        ) {
            return
        }
        detach()
        this.webView = webView
        val origin = ServerPrefs.originOf(server) ?: return
        val rules = setOf(origin)

        WebViewCompat.addWebMessageListener(webView, JS_OBJECT, rules) { _, message, _, isMainFrame, _ ->
            if (isMainFrame) message.data?.let(::onMessage)
        }
        val shim = activity.assets.open("download-shim.js").bufferedReader().use { it.readText() }
        scriptHandler = WebViewCompat.addDocumentStartJavaScript(webView, shim, rules)
    }

    @SuppressLint("RequiresFeature")
    fun detach() {
        val view = webView ?: return
        scriptHandler?.remove()
        scriptHandler = null
        WebViewCompat.removeWebMessageListener(view, JS_OBJECT)
        webView = null
    }

    /** WebView DownloadListener. */
    fun onDownloadStart(url: String, userAgent: String?, contentDisposition: String?, mimeType: String?) {
        val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
        when {
            // Normally caught by download-shim.js first; ask the page for the blob.
            url.startsWith("blob:") -> webView?.evaluateJavascript(
                "window.__seanimeDownloads && window.__seanimeDownloads.save(" +
                    "${JSONObject.quote(url)}, ${JSONObject.quote(name)})",
                null,
            )
            url.startsWith("data:") -> saveDataUrl(url, name, mimeType)
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && URLUtil.isNetworkUrl(url) ->
                enqueue(url, name, userAgent, mimeType)
            else -> LinkRouter.openExternally(activity, Uri.parse(url))
        }
    }

    private fun onMessage(data: String) {
        val msg = runCatching { JSONObject(data) }.getOrNull() ?: return
        if (msg.has("error")) {
            Log.w(TAG, "Page couldn't read the download: ${msg.optString("error")}")
            toast(R.string.download_failed)
            return
        }
        saveDataUrl(msg.optString("data"), msg.optString("name", "download"), msg.optString("mime"))
    }

    /** Decodes a data: URL and asks the user where to save it. */
    private fun saveDataUrl(dataUrl: String, name: String, mimeType: String?) {
        activity.lifecycleScope.launch {
            val bytes = withContext(Dispatchers.Default) { runCatching { decodeDataUrl(dataUrl) }.getOrNull() }
            if (bytes == null) {
                toast(R.string.download_failed)
                return@launch
            }
            pending = bytes
            val mime = mimeType?.takeIf { it.isNotBlank() } ?: "application/octet-stream"
            val intent = Intent(Intent.ACTION_CREATE_DOCUMENT)
                .addCategory(Intent.CATEGORY_OPENABLE)
                .setType(mime)
                .putExtra(Intent.EXTRA_TITLE, name)
            try {
                saveLauncher.launch(intent)
            } catch (e: Exception) {
                pending = null
                Log.w(TAG, "No app to save files with", e)
                toast(R.string.download_failed)
            }
        }
    }

    private fun decodeDataUrl(dataUrl: String): ByteArray {
        val comma = dataUrl.indexOf(',')
        require(dataUrl.startsWith("data:") && comma > 0) { "Not a data: URL" }
        val meta = dataUrl.substring(5, comma)
        val payload = dataUrl.substring(comma + 1)
        return if (meta.endsWith(";base64")) {
            Base64.decode(payload, Base64.DEFAULT)
        } else {
            Uri.decode(payload).toByteArray()
        }
    }

    private fun enqueue(url: String, name: String, userAgent: String?, mimeType: String?) {
        try {
            val request = DownloadManager.Request(Uri.parse(url))
                .setTitle(name)
                .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                .setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, name)
            mimeType?.takeIf { it.isNotBlank() }?.let(request::setMimeType)
            userAgent?.let { request.addRequestHeader("User-Agent", it) }
            // Session cookies (login proxy, etc.) so authenticated downloads work.
            CookieManager.getInstance().getCookie(url)?.let { request.addRequestHeader("Cookie", it) }
            activity.getSystemService(DownloadManager::class.java).enqueue(request)
            Toast.makeText(activity, activity.getString(R.string.download_started, name), Toast.LENGTH_SHORT).show()
        } catch (e: Exception) {
            Log.w(TAG, "DownloadManager couldn't take $url", e)
            LinkRouter.openExternally(activity, Uri.parse(url))
        }
    }

    private fun toast(message: Int) = Toast.makeText(activity, message, Toast.LENGTH_SHORT).show()

    private companion object {
        const val TAG = "DownloadHandler"
        const val JS_OBJECT = "SeanimeDownloadBridge"
    }
}
