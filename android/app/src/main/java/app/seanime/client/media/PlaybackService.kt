package app.seanime.client.media

import android.app.PendingIntent
import android.content.Intent
import androidx.annotation.OptIn
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.CommandButton
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import app.seanime.client.MainActivity
import app.seanime.client.R

/**
 * Publishes the web player's state as a system media session: the media
 * notification, lock-screen and quick-settings controls, Bluetooth/headset
 * buttons, and the controls shown in the picture-in-picture window.
 * Media3 makes it a foreground service while playing.
 *
 * The "Skip Intro" / "Skip Ending" button is deliberately not here: it is
 * only offered in the player itself and in the PiP window (see MainActivity).
 */
@OptIn(UnstableApi::class)
class PlaybackService : MediaSessionService() {

    private var session: MediaSession? = null

    override fun onCreate() {
        super.onCreate()

        val openApp = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

        session = MediaSession.Builder(this, MediaBridge.player(this))
            .setSessionActivity(openApp)
            .setMediaButtonPreferences(mediaButtons())
            .build()
            .also(::addSession)
    }

    /**
     * Layout: [previous] [-10s] play/pause [+10s] [next].
     * Buttons whose command the player doesn't currently offer (no previous or
     * next episode) are left out, and the ±10s buttons move into the freed
     * back / forward slots.
     */
    private fun mediaButtons(): List<CommandButton> = listOf(
        CommandButton.Builder(CommandButton.ICON_PREVIOUS)
            .setDisplayName(getString(R.string.media_previous_episode))
            .setPlayerCommand(Player.COMMAND_SEEK_TO_PREVIOUS)
            .setSlots(CommandButton.SLOT_BACK)
            .build(),
        CommandButton.Builder(CommandButton.ICON_NEXT)
            .setDisplayName(getString(R.string.media_next_episode))
            .setPlayerCommand(Player.COMMAND_SEEK_TO_NEXT)
            .setSlots(CommandButton.SLOT_FORWARD)
            .build(),
        CommandButton.Builder(CommandButton.ICON_SKIP_BACK_10)
            .setDisplayName(getString(R.string.media_seek_back))
            .setPlayerCommand(Player.COMMAND_SEEK_BACK)
            .setSlots(CommandButton.SLOT_BACK, CommandButton.SLOT_OVERFLOW)
            .build(),
        CommandButton.Builder(CommandButton.ICON_SKIP_FORWARD_10)
            .setDisplayName(getString(R.string.media_seek_forward))
            .setPlayerCommand(Player.COMMAND_SEEK_FORWARD)
            .setSlots(CommandButton.SLOT_FORWARD, CommandButton.SLOT_OVERFLOW)
            .build(),
    )

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? = session

    // Swiping the app away from recents kills the WebView, so stop with it.
    override fun onTaskRemoved(rootIntent: Intent?) {
        pauseAllPlayersAndStopSelf()
    }

    override fun onDestroy() {
        // The player belongs to MediaBridge and outlives the service.
        session?.release()
        session = null
        super.onDestroy()
    }
}
