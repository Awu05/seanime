package app.seanime.client

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.app.PictureInPictureParams
import android.app.RemoteAction
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ApplicationInfo
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.util.Rational
import android.view.View
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import androidx.activity.OnBackPressedCallback
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.core.view.isVisible
import androidx.core.view.updateLayoutParams
import androidx.media3.common.Player
import androidx.lifecycle.Lifecycle
import app.seanime.client.databinding.ActivityMainBinding
import app.seanime.client.download.DownloadHandler
import app.seanime.client.media.MediaBridge
import app.seanime.client.update.AppUpdater

/** Hosts the Seanime web UI from the configured server in a WebView. */
class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private lateinit var server: String

    /** The view the page made fullscreen (usually the video player), if any. */
    private var customView: View? = null
    private var customViewCallback: WebChromeClient.CustomViewCallback? = null

    private var mainFrameFailed = false

    /** Set when the server changes, so the old server's pages leave the back stack once the new one loads. */
    private var clearHistoryOnLoad = false

    /** Saves files the web UI downloads (blob:/data: exports, http downloads). */
    private val downloads = DownloadHandler(this)

    private val isTv by lazy { TvNavigation.isTv(this) }

    private var fileCallback: ValueCallback<Array<Uri>>? = null
    private val fileChooser =
        registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
            fileCallback?.onReceiveValue(WebChromeClient.FileChooserParams.parseResult(result.resultCode, result.data))
            fileCallback = null
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)

        val saved = ServerPrefs.get(this)
        if (saved == null || intent?.action == ACTION_CHANGE_SERVER) {
            startActivity(SetupActivity.intent(this))
            finish()
            return
        }
        server = saved

        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)

        applyInsets()
        configureWebView(binding.webView)
        registerPipControls()
        registerShortcuts()

        binding.retryButton.setOnClickListener { binding.webView.reload() }
        binding.changeServerButton.setOnClickListener { startActivity(SetupActivity.intent(this)) }

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                // On a TV, the page first gets to close an open dialog/menu or leave the player controls.
                if (isTv) TvNavigation.back(binding.webView) { defaultBack() } else defaultBack()
            }

            fun defaultBack() {
                when {
                    customView != null -> exitFullscreen()
                    binding.webView.canGoBack() -> binding.webView.goBack()
                    else -> {
                        isEnabled = false
                        onBackPressedDispatcher.onBackPressed()
                        isEnabled = true
                    }
                }
            }
        })

        if (savedInstanceState == null || binding.webView.restoreState(savedInstanceState) == null) {
            binding.webView.loadUrl(server)
        }
        // A TV remote's keys go to the focused view.
        binding.webView.requestFocus()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.action == ACTION_CHANGE_SERVER) {
            startActivity(SetupActivity.intent(this))
            return
        }
        if (intent.getBooleanExtra(EXTRA_RELOAD, false)) {
            val newServer = ServerPrefs.get(this) ?: return
            server = newServer
            MediaBridge.attach(this, binding.webView, server)
            downloads.attach(binding.webView, server)
            TvNavigation.attach(this, binding.webView, server)
            PlaybackDefaults.attach(this, binding.webView, server)
            // clearHistory() keeps the current entry, so it has to run once the
            // new server's page is the current one (see onPageFinished).
            clearHistoryOnLoad = true
            binding.webView.loadUrl(server)
        }
    }

    // --- WebView -----------------------------------------------------------

    @SuppressLint("SetJavaScriptEnabled")
    private fun configureWebView(webView: WebView) {
        val debuggable = applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0
        WebView.setWebContentsDebuggingEnabled(debuggable)

        CookieManager.getInstance().apply {
            setAcceptCookie(true)
            setAcceptThirdPartyCookies(webView, true)
        }

        webView.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            mediaPlaybackRequiresUserGesture = false
            // A server on http:// may still pull https:// artwork and vice versa.
            mixedContentMode = WebSettings.MIXED_CONTENT_COMPATIBILITY_MODE
            // target=_blank / window.open load in this WebView and go through LinkRouter.
            setSupportMultipleWindows(false)
            javaScriptCanOpenWindowsAutomatically = true
            userAgentString = "$userAgentString SeanimeAndroid/${appVersion()}"
        }

        // Media notification / lock-screen controls for the web player.
        MediaBridge.attach(this, webView, server)
        downloads.attach(webView, server)
        // D-pad navigation for the web UI on Android TV.
        TvNavigation.attach(this, webView, server)
        // In-browser player instead of the server's desktop media player.
        PlaybackDefaults.attach(this, webView, server)

        webView.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                LinkRouter.intercept(this@MainActivity, server, request.url, request.isRedirect, view.url)

            override fun onPageStarted(view: WebView, url: String?, favicon: Bitmap?) {
                mainFrameFailed = false
            }

            override fun onPageFinished(view: WebView, url: String?) {
                showError(mainFrameFailed)
                CookieManager.getInstance().flush()
                if (clearHistoryOnLoad && url != null && ServerPrefs.isSameOrigin(server, Uri.parse(url))) {
                    clearHistoryOnLoad = false
                    view.clearHistory()
                }
            }

            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                if (!request.isForMainFrame) return
                mainFrameFailed = true
                binding.errorDetail.text = getString(R.string.setup_error_unreachable, server, error.description)
                showError(true)
            }
        }

        webView.webChromeClient = object : WebChromeClient() {
            override fun onProgressChanged(view: WebView, newProgress: Int) {
                binding.progress.progress = newProgress
                binding.progress.isVisible = newProgress < 100
            }

            override fun onShowCustomView(view: View, callback: CustomViewCallback) {
                if (customView != null) {
                    callback.onCustomViewHidden(); return
                }
                customView = view
                customViewCallback = callback
                binding.fullscreenContainer.addView(
                    view,
                    FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT),
                )
                binding.fullscreenContainer.isVisible = true
                setSystemBarsHidden(true)
                updatePipParams()
            }

            override fun onHideCustomView() {
                exitFullscreen()
            }

            override fun onShowFileChooser(
                webView: WebView,
                filePathCallback: ValueCallback<Array<Uri>>,
                params: FileChooserParams,
            ): Boolean {
                fileCallback?.onReceiveValue(null)
                fileCallback = filePathCallback
                return try {
                    fileChooser.launch(params.createIntent())
                    true
                } catch (_: Exception) {
                    fileCallback = null
                    false
                }
            }
        }

        webView.setDownloadListener { url, userAgent, contentDisposition, mimeType, _ ->
            downloads.onDownloadStart(url, userAgent, contentDisposition, mimeType)
        }
    }

    /**
     * The error view is drawn over the WebView, and a remote's D-pad can't move
     * focus from the WebView to buttons inside its bounds, so focus moves with it.
     */
    private fun showError(visible: Boolean) {
        val wasVisible = binding.errorView.isVisible
        binding.errorView.isVisible = visible
        if (visible && !wasVisible) binding.retryButton.requestFocus()
        if (!visible && wasVisible) binding.webView.requestFocus()
    }

    private fun exitFullscreen() {
        val view = customView ?: return
        binding.fullscreenContainer.removeView(view)
        binding.fullscreenContainer.isVisible = false
        customView = null
        customViewCallback?.onCustomViewHidden()
        customViewCallback = null
        setSystemBarsHidden(false)
        updatePipParams()
        // An update downloaded during playback can install now that the video left
        // fullscreen, but only while the app is on screen (the page can also leave
        // fullscreen in the background, e.g. after the PiP window is closed).
        if (lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED) && !isFinishing) {
            AppUpdater.onResume(this) {
                customView == null && !isInPictureInPictureMode && !MediaBridge.isPlaying
            }
        }
    }

    // --- Picture-in-picture --------------------------------------------------

    /** PiP only makes sense while a video is fullscreen. */
    private fun pipParams(): PictureInPictureParams =
        PictureInPictureParams.Builder()
            .setAspectRatio(Rational(16, 9))
            .setActions(pipActions())
            .apply {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    setAutoEnterEnabled(customView != null)
                    setSeamlessResizeEnabled(true)
                }
            }
            .build()

    /**
     * With no custom actions the PiP window shows the media session's controls
     * (previous, play/pause, next). While the web player offers "Skip Intro" /
     * "Skip Ending" we have to supply our own actions to add that button, so we
     * supply play/pause and next as well.
     */
    private fun pipActions(): List<RemoteAction> {
        val skipLabel = MediaBridge.skipLabel ?: return emptyList()
        val player = MediaBridge.player(this)

        val actions = mutableListOf<RemoteAction>()
        actions += if (player.playWhenReady) {
            pipAction(ACTION_PIP_PLAY_PAUSE, R.drawable.ic_pip_pause, getString(R.string.media_pause))
        } else {
            pipAction(ACTION_PIP_PLAY_PAUSE, R.drawable.ic_pip_play, getString(R.string.media_play))
        }
        actions += pipAction(ACTION_PIP_SKIP, R.drawable.ic_pip_skip, getString(R.string.media_skip_chapter, skipLabel))
        if (player.isCommandAvailable(Player.COMMAND_SEEK_TO_NEXT)) {
            actions += pipAction(ACTION_PIP_NEXT, R.drawable.ic_pip_next, getString(R.string.media_next_episode))
        }
        return actions.take(maxNumPictureInPictureActions)
    }

    private fun pipAction(action: String, icon: Int, title: String): RemoteAction {
        val intent = PendingIntent.getBroadcast(
            this,
            action.hashCode(),
            Intent(action).setPackage(packageName),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        return RemoteAction(Icon.createWithResource(this, icon), title, title, intent)
    }

    private val pipActionReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val player = MediaBridge.player(this@MainActivity)
            when (intent.action) {
                ACTION_PIP_PLAY_PAUSE -> if (player.playWhenReady) player.pause() else player.play()
                ACTION_PIP_SKIP -> MediaBridge.skipChapter()
                ACTION_PIP_NEXT -> player.seekToNext()
            }
        }
    }

    // Keep the PiP buttons in sync with the skip button and the play state.
    private val onSkipChanged: (String?) -> Unit = { updatePipParams() }
    private val pipPlayerListener = object : Player.Listener {
        override fun onEvents(player: Player, events: Player.Events) {
            if (events.containsAny(Player.EVENT_PLAY_WHEN_READY_CHANGED, Player.EVENT_AVAILABLE_COMMANDS_CHANGED)) {
                updatePipParams()
            }
        }
    }

    private fun registerPipControls() {
        ContextCompat.registerReceiver(
            this,
            pipActionReceiver,
            IntentFilter().apply {
                addAction(ACTION_PIP_PLAY_PAUSE)
                addAction(ACTION_PIP_SKIP)
                addAction(ACTION_PIP_NEXT)
            },
            ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        MediaBridge.addSkipListener(onSkipChanged)
        MediaBridge.player(this).addListener(pipPlayerListener)
    }

    private fun unregisterPipControls() {
        unregisterReceiver(pipActionReceiver)
        MediaBridge.removeSkipListener(onSkipChanged)
        MediaBridge.player(this).removeListener(pipPlayerListener)
    }

    private fun updatePipParams() {
        try {
            setPictureInPictureParams(pipParams())
        } catch (_: IllegalStateException) {
            // PiP is turned off for this app in system settings.
        }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        // Android 12+ auto-enters via setAutoEnterEnabled.
        if (customView != null && Build.VERSION.SDK_INT < Build.VERSION_CODES.S) {
            try {
                enterPictureInPictureMode(pipParams())
            } catch (_: IllegalStateException) {
                // PiP is turned off for this app in system settings.
            }
        }
    }

    override fun onPictureInPictureModeChanged(isInPictureInPictureMode: Boolean, newConfig: Configuration) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        binding.progress.isVisible = false
        // Leaving PiP while the activity is only CREATED means the user closed
        // the PiP window (expanding it goes back to RESUMED). Don't keep playing
        // a video nobody can see.
        if (!isInPictureInPictureMode && lifecycle.currentState == Lifecycle.State.CREATED) {
            MediaBridge.player(this).pause()
        }
    }

    override fun onPause() {
        super.onPause()
        // WebView.onPause() also pauses media, so skip it while in PiP or while
        // a video is playing (background playback from the media notification).
        if (!isInPictureInPictureMode && !MediaBridge.isPlaying) binding.webView.onPause()
    }

    override fun onStop() {
        super.onStop()
        // A TV has no notification shade to stop background playback from, and
        // its player never goes fullscreen, so it never enters PiP: leaving the
        // app (Home) would keep the episode playing behind the launcher.
        if (isTv && !isInPictureInPictureMode && MediaBridge.isPlaying) MediaBridge.player(this).pause()
    }

    override fun onResume() {
        super.onResume()
        binding.webView.onResume()
        // Check for, download and install app updates. Installing restarts the
        // app, so it waits while a video is playing, fullscreen or in PiP.
        AppUpdater.onResume(this) {
            customView == null && !isInPictureInPictureMode && !MediaBridge.isPlaying
        }
    }

    // --- Layout ---------------------------------------------------------------

    /** Keep the page clear of the status/nav bars (edge-to-edge is forced on Android 15). */
    private fun applyInsets() {
        ViewCompat.setOnApplyWindowInsetsListener(binding.root) { _, insets ->
            val bars = insets.getInsets(
                WindowInsetsCompat.Type.systemBars() or
                    WindowInsetsCompat.Type.displayCutout() or
                    WindowInsetsCompat.Type.ime(),
            )
            listOf(binding.webView, binding.errorView, binding.progress).forEach { v ->
                v.updateLayoutParams<FrameLayout.LayoutParams> {
                    topMargin = bars.top
                    leftMargin = bars.left
                    rightMargin = bars.right
                    if (v !== binding.progress) bottomMargin = bars.bottom
                }
            }
            insets
        }
    }

    private fun setSystemBarsHidden(hidden: Boolean) {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        if (hidden) {
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller.hide(WindowInsetsCompat.Type.systemBars())
        } else {
            controller.show(WindowInsetsCompat.Type.systemBars())
        }
    }

    private fun registerShortcuts() {
        val shortcut = ShortcutInfoCompat.Builder(this, "change_server")
            .setShortLabel(getString(R.string.shortcut_change_server))
            .setIcon(IconCompat.createWithResource(this, R.mipmap.ic_launcher))
            .setIntent(Intent(this, MainActivity::class.java).setAction(ACTION_CHANGE_SERVER))
            .build()
        ShortcutManagerCompat.pushDynamicShortcut(this, shortcut)
    }

    private fun appVersion(): String =
        packageManager.getPackageInfo(packageName, 0).versionName ?: "0"

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::binding.isInitialized) binding.webView.saveState(outState)
    }

    override fun onDestroy() {
        if (::binding.isInitialized) {
            unregisterPipControls()
            MediaBridge.detach(binding.webView)
            downloads.detach()
            TvNavigation.detach(binding.webView)
            PlaybackDefaults.detach(binding.webView)
            binding.webView.stopLoading()
            binding.webView.destroy()
        }
        super.onDestroy()
    }

    companion object {
        const val EXTRA_RELOAD = "reload"
        const val ACTION_CHANGE_SERVER = "app.seanime.client.CHANGE_SERVER"
        private const val ACTION_PIP_PLAY_PAUSE = "app.seanime.client.PIP_PLAY_PAUSE"
        private const val ACTION_PIP_SKIP = "app.seanime.client.PIP_SKIP"
        private const val ACTION_PIP_NEXT = "app.seanime.client.PIP_NEXT"
    }
}
