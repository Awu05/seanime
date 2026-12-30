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
- **Plays in the app by default**: the web UI's playback defaults target a
  desktop browser next to the server ("Desktop media player" makes the server
  open MPV/VLC on its own machine, which fails with "no default media player
  set"). On first run `assets/playback-defaults.js` switches torrent/debrid
  streaming to **Native player (in-browser)** and turns on **Transcoding /
  Direct Play** for this device. It runs once per install, so changes made
  later in **Settings → Playback** stick. Downloaded files also need media
  streaming enabled on the server (**Settings → Media streaming → Enable**).
- **External players**: `intent://` and custom-scheme links (`vlc://`,
  `outplayer://`, `magnet:`, ...) open the matching app. In Seanime go to
  **Settings → External player link**, set a link, and pick "External player
  link" under **Settings → Playback**. For example:
  - Ask each time: `intent://{url}#Intent;type={mime};scheme={scheme};end`
    (no package, so Android shows its "Open with" list of installed video
    players; "Always" there makes it the default)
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
  Video keeps playing when you leave the app. Closing the PiP window pauses it.
- Links to other sites open in your browser. AniList login stays in the app,
  and so does the login page of a proxy in front of the server (Authelia,
  Authentik, Cloudflare Access...), so its cookies end up in the app.
- **Downloads**: files the web UI exports (logs, profiles, issue reports) open
  a "Save as" screen. Other downloads go to Android's Downloads folder with the
  app's cookies (Android 10+; on older versions they open in the browser).

### Android TV

The same APK runs on Android TV (Shield, Google TV...):

- **Launcher:** it appears in the TV launcher with a banner
  (`res/drawable-xhdpi/banner.png`, 320×180).
- **Remote:** on a TV the app injects `assets/tv-navigation.js` into the
  server's pages (`TvNavigation.kt`), because the web UI is built for mouse
  and touch and many clickable things are `<div>`s a remote can't focus.
  - The arrow keys move focus to the nearest clickable element in that
    direction, with a white focus ring. That includes `.cursor-pointer`
    elements and episode cards.
  - OK clicks the focused element.
  - Focus stays inside an open dialog. Menus and lists keep their own arrow
    keys, and text fields keep left/right for the cursor.
- **Video player:**
  - Left/right seek.
  - Up/down show the controls and go to the Skip Intro/Ending button if it's
    shown, otherwise the bottom control bar. Moving down past the last row
    hands left/right back to seeking.
  - OK with no control focused plays or pauses.
- **Back:** closes an open dialog/menu, leaves the player controls or shrinks
  the player to the mini player before going back a page. Pressing it twice
  within 0.8s closes the player and stops the stream. From the mini player, the
  first press also goes back a page. With no page to go back to it does nothing,
  so close the player before leaving the app with Back.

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

## Updates

The app updates itself from this repository's GitHub releases
(`update/AppUpdater.kt`):

- **When it checks:** on start and resume, at most every 15 minutes, using
  `GET /repos/<owner>/<repo>/releases/latest`. CI sets the repository with
  `-PupdateRepo`. Builds without it (local builds, signed with your own key)
  have the updater off.
- **When it updates:** if the release's `seanime-<version>_Android.json`
  manifest has a higher `versionCode` than the installed app, it downloads the
  APK into the cache and checks its SHA-256 against the manifest.
- **How it installs:** through `PackageInstaller`. It waits while a video is
  playing, fullscreen or in PiP, and tries again on the next resume or when the
  video leaves fullscreen.
- **The first time:**
  - Android asks you to allow Seanime to install apps (the app explains this
    and opens the setting). Android TV often lacks that per-app screen; the
    app then opens the security settings and says where the switch is
    (Device Preferences → Security & restrictions → Unknown sources).
  - The first update also needs one tap to confirm, because a browser or file
    manager did the original install.
  - On Android 12+, later updates install without a prompt, because Seanime
    installed itself (`UPDATE_PACKAGES_WITHOUT_USER_ACTION`).
- **If you say no:** cancelling the install, tapping "Not now" on the
  permission dialog, or a failed install leaves that version alone until the
  app is started again. A newer version is still offered.
- **After installing:** Android stops the app to replace it. Reopen it, or tap
  "Open" in the installer.
- **Debug builds:** the updater is off.

## Releases (CI)

Every release (`.github/workflows/release-draft-new.yml`) attaches
`seanime-<version>_Android.apk`. The `build-android` job
(`.github/workflows/android-build.yml`) does one of two things:

- If nothing under `android/` (or that workflow) changed since the most recent
  release that has an APK and manifest, it copies both and renames them to the
  new version. The manifest keeps the APK's real `versionCode`, so installed
  apps don't "update" to the same APK.
- Otherwise it builds a new signed APK, with `versionName` set to the release
  version, and writes `seanime-<version>_Android.json` with its `versionCode`
  and SHA-256.

`versionCode` = (major·1000000 + minor·1000 + patch)·100 + stage, where stage
is 99 for a final release and alpha.N → N, beta.N → 30+N, rc.N → 60+N (N up to
29). A pre-release therefore sorts below its final release: 4.9.0-beta.2 is
400900032 and 4.9.0 is 400900099. Releases up to 4.8.19 used
major·1000000 + minor·1000 + patch, which is always lower. A stable release
never reuses a pre-release's APK.

If the Android build fails, the release still goes out, without the APK.

### Signing (one-time setup)

Android only installs signed APKs, and updates must be signed with the same key,
so CI signs with a keystore you keep in repository secrets:

Create the keystore outside the repository. With a JDK installed (`keytool`):

```sh
keytool -genkeypair -v -keystore seanime-release.p12 -alias seanime \
  -keyalg RSA -keysize 4096 -validity 10000
```

Without a JDK, use `openssl` (included with Git for Windows, macOS and most
Linux distributions). `MSYS_NO_PATHCONV=1` stops Git Bash on Windows from
rewriting `/CN=Seanime` as a file path; it does nothing elsewhere.

```sh
MSYS_NO_PATHCONV=1 openssl req -x509 -newkey rsa:4096 -sha256 -days 10000 -noenc \
  -keyout seanime-key.pem -out seanime-cert.pem -subj "/CN=Seanime"
openssl pkcs12 -export -in seanime-cert.pem -inkey seanime-key.pem \
  -name seanime -out seanime-release.p12
rm seanime-key.pem seanime-cert.pem
```

Both make a PKCS12 keystore. A keystore made with `openssl` has one password,
so use it for both `ANDROID_KEYSTORE_PASSWORD` and `ANDROID_KEY_PASSWORD`. To
get the value for `ANDROID_KEYSTORE_BASE64`:

```sh
base64 -w0 seanime-release.p12   # macOS: base64 -i seanime-release.p12
```

Add these under **Settings → Secrets and variables → Actions**:

| Secret | Value |
| --- | --- |
| `ANDROID_KEYSTORE_BASE64` | the base64 output above |
| `ANDROID_KEYSTORE_PASSWORD` | the keystore password |
| `ANDROID_KEY_ALIAS` | `seanime` (or the alias you chose) |
| `ANDROID_KEY_PASSWORD` | the key password |

Back up the `.jks` file and passwords. If you lose them, users have to
uninstall the app before they can install one signed with a new key. Without
the secrets, CI still builds the app (so build errors show up) but attaches no
APK, and it adds a warning to the run.

To sign a local release build, set the same values as environment variables
(`ANDROID_KEYSTORE_PATH` pointing at the `.jks`, plus the three passwords and
alias), then run `assembleRelease`.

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
- **Adaptive launcher icon**: it currently reuses the web's 192px PNG.
