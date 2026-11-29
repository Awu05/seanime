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
// an open dialog/menu or leaves the player controls, and returns true if it did.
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
    var SELF_NAV = "[role=menu], [role=listbox]" // these handle arrow keys themselves
    var FOCUS_ATTR = "data-tv-focus"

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

    function isDisabled(el) {
        return el.disabled || el.getAttribute("aria-disabled") === "true"
    }

    // The open dialog/menu on top, if any: navigation stays inside it.
    function scope() {
        var open = Array.prototype.filter.call(document.querySelectorAll(SCOPES), isVisible)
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

    // The player shows its controls on pointer movement.
    function wakeControls(root) {
        var r = root.getBoundingClientRect()
        var init = { bubbles: true, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 }
        try {
            root.dispatchEvent(new PointerEvent("pointermove", init))
        } catch (e) {
        }
        root.dispatchEvent(new MouseEvent("mousemove", init))
    }

    // --- Spatial navigation ---------------------------------------------------------

    function candidates(root, current) {
        var list = (root || document).querySelectorAll(CLICKABLE)
        var out = []
        for (var i = 0; i < list.length; i++) {
            var el = list[i]
            if (el === current || isDisabled(el)) continue
            if (current && (el.contains(current) || current.contains(el))) continue
            if (el.tagName === "VIDEO") continue
            if (isVisible(el)) out.push(el)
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

    function nearest(current, dir, root) {
        var from = current.getBoundingClientRect()
        var best = null, bestScore = Infinity
        candidates(root, current).forEach(function (el) {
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
        candidates(root, null).forEach(function (el) {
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

    // Entering the player controls: the "Skip Intro / Ending" button when it's
    // shown, otherwise the left end of the bottom control bar.
    function playerEntry(player) {
        var skip = player.querySelector("[data-vc-element=skip-oped-button-container] button")
        if (skip && isVisible(skip)) return skip
        var best = null, bestScore = -Infinity
        candidates(player, null).forEach(function (el) {
            var r = el.getBoundingClientRect()
            var s = r.bottom * 4 - r.left
            if (s > bestScore) {
                bestScore = s
                best = el
            }
        })
        return best
    }

    var focused = null

    function focus(el, dir) {
        if (focused && focused !== el) focused.removeAttribute(FOCUS_ATTR)
        if (el.tabIndex < 0 && !el.hasAttribute("tabindex")) el.setAttribute("tabindex", "-1")
        el.focus({ preventScroll: true })
        el.setAttribute(FOCUS_ATTR, "")
        focused = el
        el.scrollIntoView({
            block: dir === "up" || dir === "down" ? "center" : "nearest",
            inline: "nearest",
            behavior: "smooth",
        })
    }

    function clearFocus() {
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

    function move(dir, root) {
        var active = document.activeElement
        var current = focused && focused.isConnected ? focused :
            (active && active !== document.body && active !== document.documentElement ? active : null)
        if (current && root && !root.contains(current)) current = null
        var next = current ? nearest(current, dir, root) : first(root)
        if (next) focus(next, dir)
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

    window.addEventListener("keydown", function (e) {
        if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return
        var dir = DIRS[e.key]
        var active = document.activeElement

        if (e.key === "Enter" || e.key === "NumpadEnter") {
            var video = playerVideo()
            if (focused && focused.isConnected && active === focused && !focused.matches(NATIVE_CLICK)) {
                e.preventDefault()
                e.stopPropagation()
                focused.click()
            } else if (video && (!active || active === document.body || active === video)) {
                // OK with no player control focused: play / pause.
                e.preventDefault()
                e.stopPropagation()
                if (video.paused) video.play()
                else video.pause()
            }
            return
        }
        if (!dir) return

        // Text fields keep left/right for the cursor.
        if (isTextField(active) && (dir === "left" || dir === "right")) return
        // Menus and listboxes move with the arrow keys themselves.
        if (active && active.closest && active.closest(SELF_NAV)) return

        var root = scope()
        var video = root ? null : playerVideo()
        if (video) {
            var player = playerRoot(video)
            var inControls = focused && focused.isConnected && player.contains(focused)
            // Left/right seek unless a player control is focused.
            if (!inControls && (dir === "left" || dir === "right")) return
            e.preventDefault()
            e.stopPropagation()
            wakeControls(player)
            if (inControls) {
                if (!move(dir, player) && dir === "down") clearFocus() // back to seeking
                return
            }
            // Let the controls appear before looking for them.
            setTimeout(function () {
                var target = playerEntry(player)
                if (target) focus(target, dir)
            }, 120)
            return
        }

        if (move(dir, root)) {
            e.preventDefault()
            e.stopPropagation()
        }
    }, true)

    window.__seanimeTv = {
        back: function () {
            var root = scope()
            if (root) {
                var target = document.activeElement || document.body
                target.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", code: "Escape", keyCode: 27, bubbles: true }))
                return true
            }
            var video = playerVideo()
            if (video && focused && playerRoot(video).contains(focused)) {
                clearFocus()
                return true
            }
            return false
        },
    }
})()
