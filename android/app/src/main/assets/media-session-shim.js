// Injected at document start into the Seanime server's pages only.
//
// Android WebView doesn't connect navigator.mediaSession to the system, so this
// replaces it with an object that forwards metadata, playback state and position
// to the app (window.SeanimeMediaBridge, added by WebViewCompat.addWebMessageListener).
// The app shows them in the media notification and lock screen, and sends button
// presses back via window.__seanimeMediaSession.dispatch(action, details), which
// calls the page's own action handler (or drives the <video> directly if the
// page registered none).
(function () {
    if (window.__seanimeMediaSession) return
    var bridge = window.SeanimeMediaBridge
    if (!bridge) return

    function send(msg) {
        try {
            bridge.postMessage(JSON.stringify(msg))
        } catch (e) {
        }
    }

    if (typeof window.MediaMetadata !== "function") {
        window.MediaMetadata = function MediaMetadata(init) {
            init = init || {}
            this.title = init.title || ""
            this.artist = init.artist || ""
            this.album = init.album || ""
            this.artwork = init.artwork || []
        }
    }

    function absolute(src) {
        try {
            return new URL(src, location.href).href
        } catch (e) {
            return null
        }
    }

    var handlers = {}
    var metadata = null
    var playbackState = "none"
    var lastPosition = null
    var lastTracks = ""
    var skipHandler = null
    var lastSkipLabel = null

    // The web player registers previoustrack / nexttrack only while there is an
    // episode to go to, so the app shows those buttons only then.
    function sendTracks() {
        var previous = !!handlers.previoustrack
        var next = !!handlers.nexttrack
        var key = previous + "," + next
        if (key === lastTracks) return
        lastTracks = key
        send({ type: "tracks", previous: previous, next: next })
    }

    var session = {
        get metadata() {
            return metadata
        },
        set metadata(value) {
            metadata = value || null
            var art = metadata && metadata.artwork && metadata.artwork.length
                ? absolute(metadata.artwork[metadata.artwork.length - 1].src)
                : null
            send({
                type: "metadata",
                title: metadata ? String(metadata.title || "") : "",
                artist: metadata ? String(metadata.artist || "") : "",
                artwork: art,
            })
        },
        get playbackState() {
            return playbackState
        },
        set playbackState(value) {
            if (value === playbackState) return
            playbackState = value
            lastPosition = null
            send({ type: "state", state: String(value) })
        },
        setActionHandler: function (action, handler) {
            if (handler) handlers[action] = handler
            else delete handlers[action]
            if (action === "previoustrack" || action === "nexttrack") sendTracks()
        },
        // The web player calls this on every timeupdate (~4x a second). The app
        // extrapolates position itself, so only send when it drifts or changes.
        setPositionState: function (state) {
            if (!state || !isFinite(state.duration) || state.duration <= 0) {
                lastPosition = null
                send({ type: "position", duration: -1, position: 0, rate: 1 })
                return
            }
            var now = Date.now()
            var rate = state.playbackRate || 1
            var position = state.position || 0
            if (lastPosition && lastPosition.duration === state.duration && lastPosition.rate === rate) {
                var elapsed = playbackState === "playing" ? (now - lastPosition.time) / 1000 * rate : 0
                if (Math.abs(lastPosition.position + elapsed - position) < 1.5) return
            }
            lastPosition = { duration: state.duration, rate: rate, position: position, time: now }
            send({ type: "position", duration: state.duration, position: position, rate: rate })
        },
        // Seanime extension (not in the Media Session API): the web player calls this
        // while it shows its "Skip Intro" / "Skip Ending" button, and with null after.
        seanimeSetSkip: function (info, handler) {
            skipHandler = info && handler ? handler : null
            var label = skipHandler ? String(info.label || "") : null
            if (label === lastSkipLabel) return
            lastSkipLabel = label
            send({ type: "skip", label: label })
        },
        setMicrophoneActive: function () {
        },
        setCameraActive: function () {
        },
    }

    function activeVideo() {
        var videos = document.querySelectorAll("video")
        for (var i = 0; i < videos.length; i++) {
            if (!videos[i].paused) return videos[i]
        }
        return videos[0] || null
    }

    window.__seanimeMediaSession = {
        dispatch: function (action, details) {
            if (action === "seanimeskip") {
                if (skipHandler) {
                    try {
                        skipHandler()
                    } catch (e) {
                    }
                }
                return
            }
            details = details || {}
            details.action = action
            var handler = handlers[action]
            if (handler) {
                try {
                    handler(details)
                } catch (e) {
                }
                return
            }
            // Without a handler there's no episode to go to.
            if (action === "previoustrack" || action === "nexttrack") return
            var video = activeVideo()
            if (!video) return
            if (action === "play") video.play()
            else if (action === "pause") video.pause()
            else if (action === "seekto" && details.seekTime != null) video.currentTime = details.seekTime
            else if (action === "seekforward") video.currentTime += details.seekOffset || 10
            else if (action === "seekbackward") video.currentTime -= details.seekOffset || 10
        },
    }

    try {
        Object.defineProperty(Navigator.prototype, "mediaSession", {
            configurable: true,
            get: function () {
                return session
            },
        })
    } catch (e) {
    }
    try {
        Object.defineProperty(navigator, "mediaSession", { configurable: true, value: session })
    } catch (e) {
    }

    send({ type: "reset" })
})()
