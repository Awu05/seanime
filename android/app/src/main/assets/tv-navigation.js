// Injected at document start into the Seanime server's pages, on Android TV only.
//
// The web UI is built for mouse and touch: many clickable things are <div>s
// with onClick (episode cards, list rows...), which a D-pad can't focus. This
// adds spatial navigation: the arrow keys move focus to the nearest clickable
// element in that direction, OK/Enter clicks it, and a focus ring shows where
// you are. In the video player, left/right keep seeking; up/down move into the
// player controls (skip intro, next episode, settings...).
//
// window.__seanimeTv.back() is called by the app on the Back button: it closes
// an open dialog/menu, leaves the player controls or shrinks the player to the
// mini player, and returns true if it did. Pressed twice quickly, it closes the
// player and stops the stream.
(function () {
    if (window.__seanimeTv) return

    var CLICKABLE = [
        "a[href]", "button", "input:not([type=hidden])", "select", "textarea", "summary",
        "[tabindex]", "[contenteditable=true]",
        "[role=button]", "[role=link]", "[role=tab]", "[role=menuitem]", "[role=menuitemcheckbox]",
        "[role=menuitemradio]", "[role=option]", "[role=checkbox]", "[role=switch]", "[role=radio]",
        "[role=slider]", "[role=combobox]",
        ".cursor-pointer", "[data-episode-card]",
    ].join(",")
    var NATIVE_CLICK = "a[href], button, input, select, textarea, summary"
    var SCOPES = "[role=dialog][data-state=open], [role=alertdialog][data-state=open], [role=menu][data-state=open]"
    // The video player lives in a drawer that is a dialog too; it isn't a scope to trap focus in.
    var PLAYER_DRAWER = "[data-vc-element=drawer-content]"
    var SKIP_BUTTON = "[data-vc-element=skip-oped-button-container] button"
    var SELF_NAV = "[role=menu], [role=listbox]" // these handle arrow keys themselves
    var FOCUS_ATTR = "data-tv-focus"
    var ENTRY_WAIT_MS = 600

    var style = document.createElement("style")
    style.textContent =
        "[" + FOCUS_ATTR + "] { outline: 3px solid #fff !important; outline-offset: 3px !important;" +
        " box-shadow: 0 0 0 6px rgba(127, 90, 240, .6) !important; border-radius: 10px; }"
    function addStyle() {
        if (!style.isConnected) (document.head || document.documentElement).appendChild(style)
    }
    addStyle()
    document.addEventListener("DOMContentLoaded", addStyle)

    function isVisible(el) {
        var r = el.getBoundingClientRect()
        if (r.width < 3 || r.height < 3) return false
        if (el.closest("[aria-hidden=true], [inert]")) return false
        var s = getComputedStyle(el)
        return s.visibility !== "hidden" && s.display !== "none" && parseFloat(s.opacity) > 0.05 && s.pointerEvents !== "none"
    }

    // Stricter, for the player: its controls hide by fading or sliding a parent
    // off screen, so the element itself still looks visible.
    function isShown(el) {
        if (!isVisible(el)) return false
        var r = el.getBoundingClientRect()
        if (r.bottom <= 0 || r.right <= 0 || r.top >= window.innerHeight || r.left >= window.innerWidth) return false
        if (el.checkVisibility) return el.checkVisibility({ opacityProperty: true, visibilityProperty: true })
        for (var n = el.parentElement; n && n !== document.body; n = n.parentElement) {
            if (parseFloat(getComputedStyle(n).opacity) <= 0.05) return false
        }
        return true
    }

    function isDisabled(el) {
        return el.disabled || el.getAttribute("aria-disabled") === "true"
    }

    // The open dialog/menu on top, if any: navigation stays inside it.
    function scope() {
        var open = Array.prototype.filter.call(document.querySelectorAll(SCOPES), function (el) {
            return !el.matches(PLAYER_DRAWER) && isVisible(el)
        })
        return open.length ? open[open.length - 1] : null
    }

    // --- Video player -------------------------------------------------------------

    function playerVideo() {
        var fs = document.fullscreenElement
        var videos = (fs || document).querySelectorAll("video")
        for (var i = 0; i < videos.length; i++) {
            var r = videos[i].getBoundingClientRect()
            var big = r.width * r.height > window.innerWidth * window.innerHeight * 0.5
            if (fs || big) return videos[i]
        }
        return null
    }

    function playerRoot(video) {
        return document.fullscreenElement ||
            video.closest("[data-vc-element=container]") ||
            video.parentElement
    }

    // The player shows its controls on pointer movement, and keeps them up for a
    // few seconds after the last one. It ignores moves under 15px, so alternate
    // between two points or every press after the first would be dropped.
    var wakeShift = 0
    function wakeControls(root) {
        var r = root.getBoundingClientRect()
        wakeShift = wakeShift ? 0 : 40
        var init = { bubbles: true, clientX: r.left + r.width / 2 + wakeShift, clientY: r.top + r.height / 2 }
        try {
            root.dispatchEvent(new PointerEvent("pointermove", init))
        } catch (e) {
        }
        root.dispatchEvent(new MouseEvent("mousemove", init))
    }

    // Whether a player control has focus and is on screen. Focus left on a
    // control after the controls hid is dropped, so the keys seek and play again.
    function inControls(player) {
        if (!focused || !focused.isConnected || !player.contains(focused)) return false
        if (isShown(focused)) return true
        clearFocus()
        return false
    }

    // --- Spatial navigation ---------------------------------------------------------

    function candidates(root, current, shownOnly) {
        var list = (root || document).querySelectorAll(CLICKABLE)
        var out = []
        for (var i = 0; i < list.length; i++) {
            var el = list[i]
            if (el === current || isDisabled(el)) continue
            if (current && (el.contains(current) || current.contains(el))) continue
            if (el.tagName === "VIDEO") continue
            if (shownOnly ? isShown(el) : isVisible(el)) out.push(el)
        }
        return out
    }

    function score(from, to, dir) {
        var primary, gap
        if (dir === "right" || dir === "left") {
            primary = dir === "right" ? to.left - from.right : from.left - to.right
            gap = Math.max(0, Math.max(from.top, to.top) - Math.min(from.bottom, to.bottom))
        } else {
            primary = dir === "down" ? to.top - from.bottom : from.top - to.bottom
            gap = Math.max(0, Math.max(from.left, to.left) - Math.min(from.right, to.right))
        }
        if (primary < -4) return Infinity // not in that direction
        var fromCenter = dir === "right" || dir === "left" ? (from.top + from.bottom) / 2 : (from.left + from.right) / 2
        var toCenter = dir === "right" || dir === "left" ? (to.top + to.bottom) / 2 : (to.left + to.right) / 2
        return Math.max(0, primary) + gap * 3 + Math.abs(fromCenter - toCenter) * 0.05
    }

    function nearest(current, dir, root, shownOnly) {
        var from = current.getBoundingClientRect()
        var best = null, bestScore = Infinity
        candidates(root, current, shownOnly).forEach(function (el) {
            var s = score(from, el.getBoundingClientRect(), dir)
            if (s < bestScore) {
                bestScore = s
                best = el
            }
        })
        return best
    }

    // First thing to focus when nothing is: the clickable closest to the top-left of the screen.
    function first(root) {
        var best = null, bestScore = Infinity
        candidates(root, null, false).forEach(function (el) {
            var r = el.getBoundingClientRect()
            if (r.bottom < 0 || r.top > window.innerHeight) return
            var s = Math.max(0, r.top) * 2 + Math.max(0, r.left)
            if (s < bestScore) {
                bestScore = s
                best = el
            }
        })
        return best
    }

    // The left end of the bottom control bar.
    function bottomLeftControl(player) {
        var best = null, bestScore = -Infinity
        candidates(player, null, true).forEach(function (el) {
            var r = el.getBoundingClientRect()
            var s = r.bottom * 4 - r.left
            if (s > bestScore) {
                bestScore = s
                best = el
            }
        })
        return best
    }

    // Entering the player controls: the "Skip Intro / Ending" button when it's
    // shown, otherwise the left end of the bottom control bar. Both appear on the
    // render after wakeControls, which can take a while on a slow TV, so look
    // every frame until something shows. A newer key press cancels the wait.
    var entryRun = 0
    function enterControls(player, dir) {
        var run = ++entryRun
        var deadline = Date.now() + ENTRY_WAIT_MS
        function attempt() {
            if (run !== entryRun || !player.isConnected) return
            var skip = player.querySelector(SKIP_BUTTON)
            if (skip && isShown(skip)) return focus(skip, dir, true)
            var control = bottomLeftControl(player)
            // The skip button renders with the controls, so once they show it isn't coming.
            if (control && (Date.now() >= deadline || !skip)) return focus(control, dir, true)
            if (Date.now() < deadline) requestAnimationFrame(attempt)
        }
        requestAnimationFrame(attempt)
    }

    var focused = null

    // inPlayer: the player doesn't scroll, and its controls may still be sliding
    // in, so scrolling them into view would scroll the player's clipped drawer.
    function focus(el, dir, inPlayer) {
        if (focused && focused !== el) focused.removeAttribute(FOCUS_ATTR)
        if (el.tabIndex < 0 && !el.hasAttribute("tabindex")) el.setAttribute("tabindex", "-1")
        el.focus({ preventScroll: true })
        el.setAttribute(FOCUS_ATTR, "")
        focused = el
        if (inPlayer) return
        el.scrollIntoView({
            block: dir === "up" || dir === "down" ? "center" : "nearest",
            inline: "nearest",
            behavior: "smooth",
        })
    }

    function clearFocus() {
        entryRun++
        if (focused) focused.removeAttribute(FOCUS_ATTR)
        if (document.activeElement && document.activeElement.blur) document.activeElement.blur()
        focused = null
    }

    document.addEventListener("focusout", function (e) {
        if (e.target === focused) {
            focused.removeAttribute(FOCUS_ATTR)
            focused = null
        }
    }, true)

    function move(dir, root, shownOnly) {
        var active = document.activeElement
        var current = focused && focused.isConnected ? focused :
            (active && active !== document.body && active !== document.documentElement ? active : null)
        if (current && root && !root.contains(current)) current = null
        var next = current ? nearest(current, dir, root, shownOnly) : first(root)
        if (next) focus(next, dir, shownOnly)
        return !!next
    }

    // --- Keys -------------------------------------------------------------------------

    var DIRS = { ArrowUp: "up", ArrowDown: "down", ArrowLeft: "left", ArrowRight: "right" }

    function isTextField(el) {
        if (!el) return false
        if (el.isContentEditable || el.tagName === "TEXTAREA") return true
        if (el.tagName !== "INPUT") return false
        return !/^(button|checkbox|radio|range|submit|reset|file|color|image)$/i.test(el.type)
    }

    function consume(e) {
        e.preventDefault()
        e.stopPropagation()
    }

    // OK in the player: press the focused control, or play / pause. Handled here
    // because the player's own Enter shortcut would pause and cancel the click.
    function playerEnter(e, video) {
        var player = playerRoot(video)
        if (inControls(player)) {
            consume(e)
            wakeControls(player)
            focused.click()
            return
        }
        var active = document.activeElement
        if (!active || active === document.body || active === video) {
            consume(e)
            if (video.paused) video.play()
            else video.pause()
        }
    }

    function isOk(e) {
        return e.key === "Enter" || e.key === "NumpadEnter"
    }

    // When OK last went down, until its keyup. A held key repeats about every 50ms after a
    // 500ms delay, so a gap over OK_HELD_MS also ends the press, in case a keyup never arrives.
    var OK_HELD_MS = 1000
    var okDownAt = 0
    function okHeld() {
        return okDownAt > 0 && Date.now() - okDownAt < OK_HELD_MS
    }
    window.addEventListener("keyup", function (e) {
        if (isOk(e)) okDownAt = 0
    }, true)
    // The keyup is lost if the page loses focus mid-press (another app, a native view).
    window.addEventListener("blur", function () {
        okDownAt = 0
    })

    window.addEventListener("keydown", function (e) {
        if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return
        var dir = DIRS[e.key]
        var active = document.activeElement
        var root = scope()
        var video = root ? null : playerVideo()

        if (isOk(e)) {
            // Holding OK repeats the keydown; one press is one click (or it starts a stream several
            // times). The WebView may not set e.repeat on those, so track the press until its keyup.
            var held = e.repeat || okHeld()
            okDownAt = Date.now()
            if (held) return consume(e)
            if (video) return playerEnter(e, video)
            if (focused && focused.isConnected && active === focused && !focused.matches(NATIVE_CLICK)) {
                consume(e)
                focused.click()
            }
            return
        }
        if (!dir) return

        // Text fields keep left/right for the cursor.
        if (isTextField(active) && (dir === "left" || dir === "right")) return
        // Menus and listboxes move with the arrow keys themselves.
        if (active && active.closest && active.closest(SELF_NAV)) return

        if (video) {
            var player = playerRoot(video)
            var controls = inControls(player)
            // Left/right seek unless a player control is focused.
            if (!controls && (dir === "left" || dir === "right")) return
            consume(e)
            wakeControls(player)
            if (controls) {
                if (!move(dir, player, true) && dir === "down") clearFocus() // back to seeking
                return
            }
            enterControls(player, dir)
            return
        }

        if (move(dir, root, false)) consume(e)
    }, true)

    function escape() {
        var target = document.activeElement || document.body
        target.dispatchEvent(new KeyboardEvent("keydown", {
            key: "Escape", code: "Escape", keyCode: 27, bubbles: true, cancelable: true,
        }))
    }

    // Asks the web player to close (see video-core-close-request.ts). Returns whether one was open.
    function closePlayer() {
        return !window.dispatchEvent(new CustomEvent("seanime:close-player", { cancelable: true }))
    }

    // The full-size player while it has no video, i.e. it's loading or shows an error.
    function playerCoversScreen() {
        var drawer = document.querySelector(PLAYER_DRAWER)
        if (!drawer) return false
        var r = drawer.getBoundingClientRect()
        return r.width * r.height > window.innerWidth * window.innerHeight * 0.5
    }

    // Whether the mini player is open with no page to go back to. Back would then leave the app,
    // before a second press could close the player.
    function backWouldLeaveMiniPlayer() {
        return !!document.querySelector(PLAYER_DRAWER) && !!window.navigation && !window.navigation.canGoBack
    }

    var DOUBLE_BACK_MS = 800
    var lastBackAt = 0

    window.__seanimeTv = {
        back: function () {
            // Closing menus with quick presses must not close the player behind them.
            if (scope()) {
                lastBackAt = 0
                escape()
                return true
            }

            var now = Date.now()
            var isDouble = now - lastBackAt < DOUBLE_BACK_MS
            lastBackAt = isDouble ? 0 : now
            if (isDouble && closePlayer()) return true

            var video = playerVideo()
            if (!video) {
                if (!playerCoversScreen()) return backWouldLeaveMiniPlayer()
                escape()
                return true
            }
            var player = playerRoot(video)
            if (inControls(player)) {
                clearFocus()
                return true
            }
            // The full-size player shrinks to the mini player, like Escape does.
            // From the mini player (not found here, it's small) Back works as usual.
            if (video.closest(PLAYER_DRAWER)) {
                escape()
                return true
            }
            return backWouldLeaveMiniPlayer()
        },
    }
})()
