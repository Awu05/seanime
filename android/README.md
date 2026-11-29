# Seanime for Android (thin client)

A small native shell around the Seanime web UI. It doesn't run a server on the
phone; it connects to the Seanime server you already run (PC, NAS, Docker).

## What it does

- **Server setup**: first launch asks for the server address and checks it via
  `GET /api/v1/status` before saving. To change it later, long-press the app
  icon and pick **Change server**, or use the button on the connection-error
  screen.
- **Full web UI** in a WebView, with cookies and local storage kept, so
  profiles, the server password and client identity work as in a browser.
- **External players**: `intent://` and custom-scheme links (`vlc://`,
  `outplayer://`, `magnet:`, ...) open the matching app. In Seanime go to
  **Settings → External player link** and set, for example:
  - mpv-android: `intent://{url}#Intent;type={mime};package=is.xyz.mpv;scheme={scheme};end`
  - VLC: `intent://{url}#Intent;type={mime};package=org.videolan.vlc;scheme={scheme};end`

  The web UI removes `http://` from `{url}` in `intent://` links and fills in
  `{scheme}` (http or https) and `{mime}` itself.
- **Fullscreen and picture-in-picture**: when the web player goes fullscreen,
  the system bars hide. Leaving the app while a video is fullscreen enters PiP
  (on Android 12+ this happens automatically).
- **Media controls**: while the built-in player has a video loaded, you get a
  media notification, lock-screen and quick-settings controls, headset and
  Bluetooth buttons, and play/pause in the PiP window, with the episode title
  and artwork. Controls: previous/next episode, play/pause, ±10s and seeking on
  the progress bar. Previous and next only appear when the player has an
  episode to go to (the same rule as its on-screen buttons). Otherwise the ±10s
  buttons take their place.
- **Skip Intro / Skip Ending**: whenever the player offers its skip button,
  the same "Skip …" button also shows in the PiP window, where the on-screen
  one can't be tapped. It doesn't appear in the media notification or on the
  lock screen. If auto-skip is on, the player skips by itself and no button is
  shown, just as on screen.
  Video keeps playing when you leave the app.
- Links to other sites open in your browser. AniList login stays in the app.

### How the media controls work

The web player already drives `navigator.mediaSession` (see
`seanime-web/src/app/(main)/_features/video-core/video-core-media-session.ts`),
but Android WebView doesn't connect that to the system. So:

1. `assets/media-session-shim.js` is injected at document start, only into
   the server's origin. It replaces `navigator.mediaSession` and forwards
   metadata, playback state and (throttled) position to the app through a
   `WebMessageListener`.
2. `media/WebMediaPlayer.kt` is a Media3 `SimpleBasePlayer` that mirrors that
   state and extrapolates position between updates.
3. `media/PlaybackService.kt` is a `MediaSessionService` that publishes it.
   Media3 handles the notification and the foreground service.
4. Button presses go back through `window.__seanimeMediaSession.dispatch()`,
   which calls the page's own action handler. If the page registered none, it
   controls the `<video>` directly.
5. Previous/next: the web player registers `previoustrack`/`nexttrack` only
   while there is an episode to go to (`setTrackAvailability` in
   `video-core-media-session.ts`). The shim reports that, and
   `WebMediaPlayer` puts placeholder items before and after the current one,
   because Media3 only offers "next" when the playlist has a next item.
   Pressing either button calls the web player's `playEpisode()`.
6. Skip chapters: the Media Session API has no "skip intro" action, so the
   shim adds a Seanime-only `navigator.mediaSession.seanimeSetSkip(info,
   handler)`. The web player calls it, if it exists, with the chapter it
   currently offers to skip (`setSkipChapter` in `video-core-media-session.ts`).
   Browsers don't have it, so it does nothing there. While a chapter is
   skippable, `MainActivity` gives the PiP window its own buttons (play/pause,
   skip, next), because Android otherwise only shows the session's standard
   controls there. The notification and lock screen are left unchanged.

This needs a WebView with `WEB_MESSAGE_LISTENER` and `DOCUMENT_START_SCRIPT`
(any WebView updated since about 2021). On older WebViews the controls turn
off and everything else still works.

## Build

You need a recent Android Studio that supports AGP 9.5, or JDK 17+ plus the
Android SDK with API 37.

Toolchain: AGP 9.5.3 (with built-in Kotlin, so there's no `kotlin-android`
plugin in the app module), Kotlin 2.4.21, Gradle 9.9.3, compileSdk 37,
targetSdk 36, Media3 1.11.1.

1. In Android Studio choose **File → Open** and select this `android/` folder.
   Studio downloads Gradle 9.9.3 and the dependencies.
2. Run the `app` configuration on a device or emulator.

To build from the command line, create the wrapper once with a local Gradle
(`gradle wrapper`), then run:

```sh
./gradlew assembleDebug        # app/build/outputs/apk/debug/app-debug.apk
```

Debug builds install as `app.seanime.client.debug`, so they can sit next to a
release build.

## Network notes

- Plain `http://` is allowed (see `res/xml/network_security_config.xml`)
  because most servers run on a LAN or Tailscale address.
- From outside your home network, use Tailscale or an HTTPS reverse proxy.
  Don't expose the server to the internet without a server password.
- From an emulator, the host machine is `http://10.0.2.2:43211`.

## Not done yet (good next steps)

- **Background video.** Some WebView versions pause video when the app is
  hidden. If yours does, background playback only works in PiP.
- **PiP aspect ratio** is fixed at 16:9; a JS bridge could report the real
  video size.
- **Download links** go to the browser instead of `DownloadManager`.
- **Adaptive launcher icon**: it currently reuses the web's 192px PNG.
- **Release signing and CI**: add a signing config and a workflow that runs
  `./gradlew assembleRelease`.
