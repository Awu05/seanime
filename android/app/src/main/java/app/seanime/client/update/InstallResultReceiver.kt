package app.seanime.client.update

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.util.Log
import android.widget.Toast
import androidx.core.content.IntentCompat
import app.seanime.client.R

/** Receives the result of an update install started by [AppUpdater]. */
class InstallResultReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != AppUpdater.ACTION_INSTALL_STATUS) return

        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)
        AppUpdater.onInstallResult(intent.getLongExtra(AppUpdater.EXTRA_VERSION_CODE, -1), status)

        when (status) {
            // Android needs the user to confirm: show its install dialog.
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_INTENT, Intent::class.java)
                if (confirm != null) {
                    confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    try {
                        context.startActivity(confirm)
                    } catch (e: Exception) {
                        Log.w(TAG, "Couldn't show the install confirmation", e)
                    }
                }
            }

            // Usually not delivered for a self-update: Android stops the app to
            // replace it (the user reopens it, or taps "Open" in the installer).
            PackageInstaller.STATUS_SUCCESS -> Log.i(TAG, "Update installed")

            // The user cancelled; AppUpdater won't ask again until the next start.
            PackageInstaller.STATUS_FAILURE_ABORTED -> Log.i(TAG, "Update cancelled")

            else -> {
                val message = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
                Log.w(TAG, "Update failed ($status): $message")
                Toast.makeText(context, context.getString(R.string.update_failed, message ?: status.toString()), Toast.LENGTH_LONG).show()
            }
        }
    }

    private companion object {
        const val TAG = "InstallResultReceiver"
    }
}
