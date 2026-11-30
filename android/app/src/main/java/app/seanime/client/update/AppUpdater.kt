package app.seanime.client.update

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.lifecycleScope
import app.seanime.client.BuildConfig
import app.seanime.client.R
import com.google.android.material.dialog.MaterialAlertDialogBuilder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * Keeps the app up to date from the GitHub releases of [BuildConfig.UPDATE_REPO].
 *
 * Every release carries seanime-<version>_Android.apk and a manifest,
 * seanime-<version>_Android.json: {"versionCode", "versionName", "apk", "sha256"}.
 * The versionCode is the one inside the APK. A release without Android
 * changes reuses the previous APK and manifest, so the app only updates when
 * the APK actually changed.
 *
 * On start/resume ([onResume]) it checks at most every [CHECK_INTERVAL_MS],
 * downloads a newer APK into the cache, verifies its SHA-256, and installs it
 * with PackageInstaller once `canInstallNow` says nothing is playing.
 *
 * If the user cancels the install, says "Not now" to the permission dialog, or
 * the install fails, that version is left alone until the app is started again
 * (a newer version is still offered).
 */
object AppUpdater {
    private const val TAG = "AppUpdater"
    private const val CHECK_INTERVAL_MS = 15 * 60 * 1000L
    private const val MANIFEST_SUFFIX = "_Android.json"
    const val ACTION_INSTALL_STATUS = "app.seanime.client.INSTALL_STATUS"
    const val EXTRA_VERSION_CODE = "app.seanime.client.extra.VERSION_CODE"

    data class Update(val versionCode: Long, val versionName: String, val apkUrl: String, val sha256: String)

    private var lastCheckAt = 0L
    private var checkJob: Job? = null
    private var installJob: Job? = null

    /** A verified, downloaded update waiting for a good moment to install. */
    private var ready: Pair<Update, File>? = null

    /** PackageInstaller session committed and not finished yet (e.g. waiting for the user to confirm). */
    private var inFlightSessionId: Int? = null

    /** Versions not to offer again in this run: cancelled, failed, or "Not now". */
    private val skipped = mutableSetOf<Long>()

    private val enabled: Boolean
        get() = !BuildConfig.DEBUG && BuildConfig.UPDATE_REPO.isNotBlank()

    fun onResume(activity: AppCompatActivity, canInstallNow: () -> Boolean) {
        if (!enabled) return
        clearFinishedSession(activity)

        // Drop a download that is no longer newer (installed meanwhile) or was deleted.
        ready?.let { (update, file) ->
            if (update.versionCode <= installedVersionCode(activity) || !file.exists()) ready = null
        }
        // Already downloaded: try to install (e.g. back from the permission screen).
        ready?.let { (update, file) -> maybeInstall(activity, update, file, canInstallNow) }

        // Keep checking for newer releases even while an update is waiting.
        if (checkJob?.isActive == true) return
        val now = SystemClock.elapsedRealtime()
        if (lastCheckAt != 0L && now - lastCheckAt < CHECK_INTERVAL_MS) return
        lastCheckAt = now

        checkJob = activity.lifecycleScope.launch {
            try {
                val update = withContext(Dispatchers.IO) { findUpdate(activity) } ?: return@launch
                if (ready?.first?.versionCode == update.versionCode) return@launch
                Log.i(TAG, "Update available: ${update.versionName} (${update.versionCode})")
                val file = withContext(Dispatchers.IO) { download(activity, update) }
                ready = update to file
                maybeInstall(activity, update, file, canInstallNow)
            } catch (e: Exception) {
                Log.w(TAG, "Update check failed", e)
            }
        }
    }

    /** Called by [InstallResultReceiver] when a session finishes or needs the user. */
    fun onInstallResult(versionCode: Long, status: Int) {
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> Unit // still in flight
            PackageInstaller.STATUS_SUCCESS -> inFlightSessionId = null
            else -> {
                // Cancelled or failed: don't ask again until the next start.
                inFlightSessionId = null
                if (versionCode > 0) skipped += versionCode
            }
        }
    }

    // --- Check & download --------------------------------------------------------

    private fun installedVersionCode(context: Context): Long =
        PackageInfoCompat.getLongVersionCode(context.packageManager.getPackageInfo(context.packageName, 0))

    /** Forgets a session that no longer exists (finished without us hearing back). */
    private fun clearFinishedSession(context: Context) {
        val id = inFlightSessionId ?: return
        if (context.packageManager.packageInstaller.getSessionInfo(id) == null) inFlightSessionId = null
    }

    /** The latest release's update if its APK is newer than this one, else null. Also clears old downloads. */
    private fun findUpdate(context: Context): Update? {
        val release = JSONObject(httpGet("https://api.github.com/repos/${BuildConfig.UPDATE_REPO}/releases/latest"))
        val assets = release.getJSONArray("assets")
        var manifestUrl: String? = null
        val assetUrls = mutableMapOf<String, String>()
        for (i in 0 until assets.length()) {
            val asset = assets.getJSONObject(i)
            val name = asset.getString("name")
            val url = asset.getString("browser_download_url")
            assetUrls[name] = url
            if (name.endsWith(MANIFEST_SUFFIX)) manifestUrl = url
        }
        if (manifestUrl == null) return null

        val manifest = JSONObject(httpGet(manifestUrl))
        val versionCode = manifest.getLong("versionCode")
        if (versionCode <= installedVersionCode(context)) {
            updatesDir(context).deleteRecursively()
            return null
        }
        val apkUrl = assetUrls[manifest.getString("apk")] ?: return null
        return Update(
            versionCode = versionCode,
            versionName = manifest.optString("versionName", versionCode.toString()),
            apkUrl = apkUrl,
            sha256 = manifest.getString("sha256").lowercase(),
        )
    }

    private fun updatesDir(context: Context) = File(context.cacheDir, "updates")

    /** Downloads (or reuses an earlier download of) the APK and checks its SHA-256. */
    private fun download(context: Context, update: Update): File {
        val dir = updatesDir(context).apply { mkdirs() }
        val file = File(dir, "seanime-${update.versionCode}.apk")
        if (file.exists() && sha256(file) == update.sha256) return file

        val partial = File(dir, "${file.name}.part")
        openConnection(update.apkUrl).run {
            try {
                if (responseCode != HttpURLConnection.HTTP_OK) error("APK download: HTTP $responseCode")
                inputStream.use { input -> partial.outputStream().use { input.copyTo(it) } }
            } finally {
                disconnect()
            }
        }
        val actual = sha256(partial)
        if (actual != update.sha256) {
            partial.delete()
            error("APK checksum mismatch (expected ${update.sha256}, got $actual)")
        }
        // Keep only this version.
        dir.listFiles()?.filter { it != partial }?.forEach { it.delete() }
        if (!partial.renameTo(file)) error("Couldn't save the update")
        return file
    }

    private fun httpGet(url: String): String = openConnection(url).run {
        try {
            if (responseCode != HttpURLConnection.HTTP_OK) error("GET $url: HTTP $responseCode")
            inputStream.bufferedReader().use { it.readText() }
        } finally {
            disconnect()
        }
    }

    private fun openConnection(url: String): HttpURLConnection =
        (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = 10_000
            readTimeout = 30_000
            instanceFollowRedirects = true // release assets redirect to GitHub's CDN
            setRequestProperty("Accept", "application/vnd.github+json")
            setRequestProperty("User-Agent", "SeanimeAndroid/${BuildConfig.VERSION_NAME}")
        }

    private fun sha256(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                val read = input.read(buffer)
                if (read < 0) break
                digest.update(buffer, 0, read)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    // --- Install -------------------------------------------------------------------

    private fun maybeInstall(
        activity: AppCompatActivity,
        update: Update,
        file: File,
        canInstallNow: () -> Boolean,
    ) {
        if (update.versionCode in skipped) return
        if (inFlightSessionId != null || installJob?.isActive == true) return
        // Installing restarts the app, so never interrupt playback; try again on a later resume.
        if (!canInstallNow()) {
            Log.i(TAG, "Update ${update.versionName} ready; waiting until nothing is playing")
            return
        }
        if (!activity.packageManager.canRequestPackageInstalls()) {
            MaterialAlertDialogBuilder(activity)
                .setTitle(activity.getString(R.string.update_permission_title, update.versionName))
                .setMessage(R.string.update_permission_message)
                .setPositiveButton(R.string.update_permission_open) { _, _ -> openInstallPermissionSettings(activity) }
                .setNegativeButton(R.string.update_permission_later) { _, _ -> skipped += update.versionCode }
                .setOnCancelListener { skipped += update.versionCode }
                .show()
            return
        }

        startInstall(activity, update, file)
    }

    /**
     * The per-app "Install unknown apps" screen. Android TV builds (the Shield
     * among them) often don't have it and keep the switch under Device
     * Preferences → Security & restrictions → Unknown sources, so fall back to
     * the security settings, then to Settings itself, and say where to look.
     */
    private fun openInstallPermissionSettings(activity: AppCompatActivity) {
        val attempts = listOf(
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${activity.packageName}")),
            Intent(Settings.ACTION_SECURITY_SETTINGS),
            Intent(Settings.ACTION_SETTINGS),
        )
        for ((i, intent) in attempts.withIndex()) {
            try {
                activity.startActivity(intent)
                if (i > 0) Toast.makeText(activity, R.string.update_permission_where, Toast.LENGTH_LONG).show()
                return
            } catch (e: Exception) {
                Log.w(TAG, "No settings screen for ${intent.action}", e)
            }
        }
        Toast.makeText(activity, R.string.update_permission_where, Toast.LENGTH_LONG).show()
    }

    private fun startInstall(activity: AppCompatActivity, update: Update, file: File) {
        installJob = activity.lifecycleScope.launch {
            try {
                // Copying the APK into the session is disk work: keep it off the main thread.
                inFlightSessionId = withContext(Dispatchers.IO) { install(activity, file, update.versionCode) }
                Toast.makeText(activity, activity.getString(R.string.update_installing, update.versionName), Toast.LENGTH_SHORT).show()
            } catch (e: Exception) {
                Log.w(TAG, "Couldn't start the update install", e)
                skipped += update.versionCode
            }
        }
    }

    /** Writes the APK into a new PackageInstaller session and commits it. Returns the session id. */
    private fun install(context: Context, file: File, versionCode: Long): Int {
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
            setSize(file.length())
            // Android 12+: once Seanime installed itself, later updates go through
            // without a prompt (needs UPDATE_PACKAGES_WITHOUT_USER_ACTION). The first one still asks.
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
            }
        }
        val sessionId = installer.createSession(params)
        val session = installer.openSession(sessionId)
        try {
            session.openWrite("seanime.apk", 0, file.length()).use { out ->
                file.inputStream().use { it.copyTo(out) }
                session.fsync(out)
            }
            val status = Intent(context, InstallResultReceiver::class.java)
                .setAction(ACTION_INSTALL_STATUS)
                .putExtra(EXTRA_VERSION_CODE, versionCode)
            // The system adds the result as extras, so this has to be mutable.
            val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0)
            val pending = PendingIntent.getBroadcast(context, sessionId, status, flags)
            session.commit(pending.intentSender)
            session.close()
            return sessionId
        } catch (e: Exception) {
            // Don't leave a staged copy of the APK behind.
            session.abandon()
            throw e
        }
    }
}
