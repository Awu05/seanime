// Injected at document start into the Seanime server's pages.
//
// Playback settings are stored per device in localStorage, and the web UI's
// defaults are meant for a desktop browser on the server's machine: "Desktop
// media player" asks the server to open MPV/VLC on the server, which on a phone
// or TV fails with "no default media player set". This switches the app to the
// in-browser player once per install. Anything changed in Settings afterwards
// is kept, since this only runs while the marker key is missing.
(function () {
    var MARKER = "seanime-android-playback-defaults"
    try {
        var storage = window.localStorage
        if (storage.getItem(MARKER) === "1") return

        // Torrent / debrid streaming: "Native player (in-browser)" instead of the
        // desktop media player. An external player link chosen by the user is kept.
        var stream = storage.getItem("sea-playback-torrentstream")
        if (stream === null || stream === JSON.stringify("default")) {
            storage.setItem("sea-playback-torrentstream", JSON.stringify("nativePlayer"))
        }

        // Downloaded files: play through Transcoding / Direct Play on this device.
        // The web UI turns this off for user agents it sees as desktops, which
        // includes Android TV (no "Mobile" in its user agent).
        storage.setItem("sea-mediastream-active-on-device", JSON.stringify(true))

        storage.setItem(MARKER, "1")
    } catch (e) {
        // Storage unavailable: the page keeps its own defaults.
    }
})()
