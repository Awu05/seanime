package app.seanime.client.media

import android.net.Uri
import android.os.Looper
import android.os.SystemClock
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.SimpleBasePlayer
import androidx.media3.common.util.UnstableApi
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import org.json.JSONObject

/**
 * A Media3 [Player] that doesn't play anything itself. It mirrors the web
 * player's navigator.mediaSession state (sent by media-session-shim.js) so a
 * MediaSession can show it, and turns button presses into media session
 * actions that [sendAction] delivers back to the page.
 *
 * Previous/next episode: Media3 only offers "next" when the playlist has a
 * next item, so while the page has a previoustrack / nexttrack handler the
 * playlist is [previous placeholder] + current + [next placeholder]. Any seek
 * made with a previous/next command is sent to the page as
 * previoustrack / nexttrack, whichever item Media3 picked; the page then loads
 * the new episode and reports its metadata.
 */
@OptIn(UnstableApi::class)
class WebMediaPlayer(
    looper: Looper,
    private val sendAction: (action: String, details: JSONObject) -> Unit,
) : SimpleBasePlayer(looper) {

    private var active = false
    private var playing = false
    private var title = ""
    private var artist = ""
    private var artworkUri: Uri? = null
    private var durationMs = C.TIME_UNSET
    private var rate = 1f
    private var hasPrevious = false
    private var hasNext = false

    // Position reported by the page and when, so it can be extrapolated while playing.
    private var basePositionMs = 0L
    private var baseRealtimeMs = 0L

    /** The page has a video loaded (playing or paused). */
    val hasMedia: Boolean get() = active

    /** The page's video is playing. (Not named isPlaying: Player already has that.) */
    val webPlaying: Boolean get() = active && playing

    // --- Updates from the page ------------------------------------------------

    fun reset() {
        active = false
        playing = false
        title = ""
        artist = ""
        artworkUri = null
        durationMs = C.TIME_UNSET
        rate = 1f
        hasPrevious = false
        hasNext = false
        rebase(0)
        invalidateState()
    }

    fun setMetadata(title: String, artist: String, artwork: String?) {
        this.title = title
        this.artist = artist
        this.artworkUri = artwork?.takeIf { it.isNotBlank() }?.let(Uri::parse)
        invalidateState()
    }

    /** [state] is navigator.mediaSession.playbackState: "none", "paused" or "playing". */
    fun setWebState(state: String) {
        val position = currentPositionMs()
        active = state == "playing" || state == "paused"
        playing = state == "playing"
        rebase(position)
        invalidateState()
    }

    /** A negative [durationSec] means the length is unknown. */
    fun setPosition(durationSec: Double, positionSec: Double, playbackRate: Double) {
        durationMs = if (durationSec > 0) (durationSec * 1000).toLong() else C.TIME_UNSET
        rate = playbackRate.toFloat().takeIf { it > 0f } ?: 1f
        rebase((positionSec * 1000).toLong())
        invalidateState()
    }

    /** Whether the page has a previous / next episode to go to. */
    fun setTracks(previous: Boolean, next: Boolean) {
        hasPrevious = previous
        hasNext = next
        invalidateState()
    }

    private fun rebase(positionMs: Long) {
        basePositionMs = positionMs.coerceAtLeast(0)
        baseRealtimeMs = SystemClock.elapsedRealtime()
    }

    private fun currentPositionMs(): Long {
        if (!playing) return basePositionMs
        val elapsed = SystemClock.elapsedRealtime() - baseRealtimeMs
        val position = basePositionMs + (elapsed * rate).toLong()
        return if (durationMs != C.TIME_UNSET) position.coerceAtMost(durationMs) else position
    }

    // --- Player state -----------------------------------------------------------

    override fun getState(): State {
        if (!active) {
            return State.Builder()
                .setAvailableCommands(Player.Commands.EMPTY)
                .setPlaybackState(Player.STATE_IDLE)
                .build()
        }

        val seekable = durationMs != C.TIME_UNSET
        val commands = Player.Commands.Builder()
            .addAll(
                Player.COMMAND_PLAY_PAUSE,
                Player.COMMAND_GET_CURRENT_MEDIA_ITEM,
                Player.COMMAND_GET_METADATA,
                Player.COMMAND_GET_TIMELINE,
                Player.COMMAND_SEEK_BACK,
                Player.COMMAND_SEEK_FORWARD,
            )
            .addIf(Player.COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM, seekable)
            .addIf(Player.COMMAND_SEEK_TO_PREVIOUS, hasPrevious)
            .addIf(Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM, hasPrevious)
            .addIf(Player.COMMAND_SEEK_TO_NEXT, hasNext)
            .addIf(Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM, hasNext)
            .build()

        val metadata = MediaMetadata.Builder()
            .setTitle(title.ifBlank { "Seanime" })
            .setArtist(artist)
            .setArtworkUri(artworkUri)
            .build()

        val current = MediaItemData.Builder(UID_CURRENT)
            .setMediaItem(MediaItem.Builder().setMediaId(UID_CURRENT).setMediaMetadata(metadata).build())
            .setDurationUs(if (seekable) durationMs * 1000 else C.TIME_UNSET)
            .setIsSeekable(seekable)
            .build()

        val playlist = buildList {
            if (hasPrevious) add(placeholder(UID_PREVIOUS))
            add(current)
            if (hasNext) add(placeholder(UID_NEXT))
        }

        return State.Builder()
            .setAvailableCommands(commands)
            .setPlaylist(playlist)
            .setCurrentMediaItemIndex(if (hasPrevious) 1 else 0)
            .setPlaybackState(Player.STATE_READY)
            .setPlayWhenReady(playing, Player.PLAY_WHEN_READY_CHANGE_REASON_REMOTE)
            .setContentPositionMs(PositionSupplier { currentPositionMs() })
            .setPlaybackParameters(PlaybackParameters(rate))
            .setSeekBackIncrementMs(SEEK_INCREMENT_MS)
            .setSeekForwardIncrementMs(SEEK_INCREMENT_MS)
            // "Previous" always means the previous episode, not "restart this one".
            .setMaxSeekToPreviousPositionMs(Long.MAX_VALUE)
            .build()
    }

    private fun placeholder(uid: String): MediaItemData =
        MediaItemData.Builder(uid)
            .setMediaItem(MediaItem.Builder().setMediaId(uid).build())
            .setIsPlaceholder(true)
            .build()

    // --- Button presses -----------------------------------------------------------
    // State is updated optimistically; the page confirms through the shim right after.

    override fun handleSetPlayWhenReady(playWhenReady: Boolean): ListenableFuture<*> {
        val position = currentPositionMs()
        playing = playWhenReady
        rebase(position)
        sendAction(if (playWhenReady) "play" else "pause", JSONObject())
        return Futures.immediateVoidFuture()
    }

    override fun handleSeek(mediaItemIndex: Int, positionMs: Long, seekCommand: Int): ListenableFuture<*> {
        val offsetSec = SEEK_INCREMENT_MS / 1000.0
        when (seekCommand) {
            Player.COMMAND_SEEK_TO_PREVIOUS, Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM -> {
                sendAction("previoustrack", JSONObject())
                return Futures.immediateVoidFuture()
            }
            Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM -> {
                sendAction("nexttrack", JSONObject())
                return Futures.immediateVoidFuture()
            }
            Player.COMMAND_SEEK_BACK ->
                sendAction("seekbackward", JSONObject().put("seekOffset", offsetSec))
            Player.COMMAND_SEEK_FORWARD ->
                sendAction("seekforward", JSONObject().put("seekOffset", offsetSec))
            else ->
                sendAction("seekto", JSONObject().put("seekTime", positionMs.coerceAtLeast(0) / 1000.0))
        }
        rebase(positionMs)
        return Futures.immediateVoidFuture()
    }

    companion object {
        const val SEEK_INCREMENT_MS = 10_000L
        private const val UID_PREVIOUS = "previous"
        private const val UID_CURRENT = "current"
        private const val UID_NEXT = "next"
    }
}
