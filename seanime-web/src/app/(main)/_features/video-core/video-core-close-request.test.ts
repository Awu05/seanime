import { readFileSync } from "fs"
import path from "path"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { CLOSE_PLAYER_EVENT } from "./video-core-close-request"

const script = readFileSync(path.resolve(import.meta.dirname, "../../../../../../android/app/src/main/assets/tv-navigation.js"), "utf8")

// Runs the Android TV app's script on a page without videos. openMenus is how many menus Escape has to close.
function loadTvScript(options: { drawer?: { width: number, height: number }, openMenus?: number, canGoBack?: boolean } = {}) {
    let openMenus = options.openMenus ?? 0
    const keys: string[] = []
    const win = Object.assign(new EventTarget(), {
        innerWidth: 1920,
        innerHeight: 1080,
        navigation: { canGoBack: options.canGoBack ?? true },
    }) as any
    const menu = {
        matches: () => false,
        closest: () => null,
        getBoundingClientRect: () => ({ width: 300, height: 300 }),
    }
    const doc = Object.assign(new EventTarget(), {
        head: { appendChild: () => {} },
        body: {
            dispatchEvent: (e: { key: string }) => {
                keys.push(e.key)
                if (openMenus > 0) openMenus--
            },
        },
        createElement: () => ({ isConnected: false }),
        querySelectorAll: (selector: string) => selector.includes("[role=dialog]") && openMenus > 0 ? [menu] : [],
        querySelector: () => options.drawer ? { getBoundingClientRect: () => options.drawer } : null,
    })
    class KeyboardEvent {
        key: string

        constructor(_: string, init: { key: string }) {
            this.key = init.key
        }
    }
    const getComputedStyle = () => ({ visibility: "visible", display: "block", opacity: "1" })
    new Function("window", "document", "KeyboardEvent", "getComputedStyle", script)(win, doc, KeyboardEvent, getComputedStyle)
    const onClose = vi.fn((e: Event) => e.preventDefault())
    return { back: win.__seanimeTv.back as () => boolean, keys, onClose, openPlayer: () => win.addEventListener(CLOSE_PLAYER_EVENT, onClose) }
}

describe("Back button on Android TV", () => {
    beforeEach(() => {
        vi.useFakeTimers()
    })
    afterEach(() => {
        vi.useRealTimers()
    })

    it("closes the player when pressed twice quickly", () => {
        const { back, onClose, openPlayer } = loadTvScript()
        openPlayer()
        expect(back()).toBe(false)
        vi.advanceTimersByTime(500)
        expect(back()).toBe(true)
        expect(onClose).toHaveBeenCalledTimes(1)

        vi.advanceTimersByTime(100)
        back()
        expect(onClose).toHaveBeenCalledTimes(1)
    })

    it("keeps the player open when the presses are apart", () => {
        const { back, onClose, openPlayer } = loadTvScript()
        openPlayer()
        for (let i = 0; i < 3; i++) {
            back()
            vi.advanceTimersByTime(900)
        }
        expect(onClose).not.toHaveBeenCalled()
    })

    it("closes menus without closing the player behind them", () => {
        const { back, keys, onClose, openPlayer } = loadTvScript({ openMenus: 2 })
        openPlayer()
        back()
        back()
        back()
        expect(keys).toEqual(["Escape", "Escape"])
        expect(onClose).not.toHaveBeenCalled()

        back()
        expect(onClose).toHaveBeenCalledTimes(1)
    })

    it("stays in the app while the mini player is open", () => {
        const drawer = { width: 480, height: 270 }
        const { back, onClose, openPlayer } = loadTvScript({ drawer, canGoBack: false })
        openPlayer()
        expect(back()).toBe(true)
        expect(onClose).not.toHaveBeenCalled()
        expect(back()).toBe(true)
        expect(onClose).toHaveBeenCalledTimes(1)

        expect(loadTvScript({ canGoBack: false }).back()).toBe(false)
    })

    it("goes back as usual when no player is open", () => {
        const { back } = loadTvScript()
        expect([back(), back()]).toEqual([false, false])
    })

    it("shrinks a full-size player that has no video yet, but not the mini player", () => {
        const full = loadTvScript({ drawer: { width: 1920, height: 1080 } })
        expect(full.back()).toBe(true)
        expect(full.keys).toEqual(["Escape"])

        const mini = loadTvScript({ drawer: { width: 480, height: 270 } })
        expect(mini.back()).toBe(false)
        expect(mini.keys).toEqual([])
    })
})
