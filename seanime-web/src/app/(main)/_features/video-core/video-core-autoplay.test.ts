import { createStore } from "jotai"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { vc_autoplayMutedAtom, vc_shouldBeMutedAtom, vc_storedMutedAtom } from "./video-core.atoms"
import { attemptAutoplay, onFirstUserGesture } from "./video-core-autoplay"

function makeVideoElement(playImpl: () => Promise<void>) {
    return {
        muted: false,
        play: vi.fn(playImpl),
    }
}

describe("attemptAutoplay", () => {
    it("plays the video and marks the ref as triggered", async () => {
        const video = makeVideoElement(() => Promise.resolve())
        const triggeredRef = { current: false }

        attemptAutoplay(video, triggeredRef)
        await Promise.resolve()

        expect(video.play).toHaveBeenCalledTimes(1)
        expect(triggeredRef.current).toBe(true)
    })

    it("does nothing if already triggered, even if called again", async () => {
        const video = makeVideoElement(() => Promise.resolve())
        const triggeredRef = { current: true }

        attemptAutoplay(video, triggeredRef)
        await Promise.resolve()

        expect(video.play).not.toHaveBeenCalled()
    })

    it("retries muted when the initial unmuted play() is rejected by the browser", async () => {
        let calls = 0
        const video = makeVideoElement(() => {
            calls++
            return calls === 1 ? Promise.reject(new DOMException("blocked", "NotAllowedError")) : Promise.resolve()
        })
        const triggeredRef = { current: false }
        const onMuted = vi.fn()

        attemptAutoplay(video, triggeredRef, undefined, onMuted)
        await Promise.resolve()
        await Promise.resolve()
        await Promise.resolve()

        expect(video.play).toHaveBeenCalledTimes(2)
        expect(video.muted).toBe(true)
        expect(onMuted).toHaveBeenCalledOnce()
    })

    it("keeps the sound on when play() fails for another reason", async () => {
        const video = makeVideoElement(vi.fn()
            .mockRejectedValueOnce(new DOMException("interrupted", "AbortError"))
            .mockResolvedValue(undefined))
        const onMuted = vi.fn()

        attemptAutoplay(video, { current: false }, undefined, onMuted)
        await vi.waitFor(() => expect(video.play).toHaveBeenCalledTimes(2))

        expect(video.muted).toBe(false)
        expect(onMuted).not.toHaveBeenCalled()
    })

    it("reports an error instead of throwing when even the muted retry is rejected", async () => {
        const video = makeVideoElement(() => Promise.reject(new Error("still blocked")))
        const triggeredRef = { current: false }
        const onError = vi.fn()

        expect(() => attemptAutoplay(video, triggeredRef, onError)).not.toThrow()
        await Promise.resolve()
        await Promise.resolve()
        await Promise.resolve()

        expect(onError).toHaveBeenCalledTimes(2)
    })
})

describe("onFirstUserGesture", () => {
    beforeEach(() => {
        vi.useFakeTimers()
        vi.stubGlobal("navigator", { userActivation: { isActive: true } })
    })
    afterEach(() => {
        vi.useRealTimers()
        vi.unstubAllGlobals()
    })

    const keydown = (key: string) => Object.assign(new Event("keydown"), { key })

    it.each([new Event("click"), keydown("m")])("calls back once, after the event's own handlers", event => {
        const target = new EventTarget()
        const callback = vi.fn()
        onFirstUserGesture(callback, target)

        target.dispatchEvent(event)
        expect(callback).not.toHaveBeenCalled()
        vi.runAllTimers()
        target.dispatchEvent(new Event("click"))
        vi.runAllTimers()
        expect(callback).toHaveBeenCalledOnce()
    })

    it("waits for a gesture that allows sound", () => {
        const target = new EventTarget()
        const callback = vi.fn()
        onFirstUserGesture(callback, target)

        vi.stubGlobal("navigator", { userActivation: { isActive: false } })
        target.dispatchEvent(keydown("Escape"))
        vi.runAllTimers()
        expect(callback).not.toHaveBeenCalled()

        vi.stubGlobal("navigator", { userActivation: { isActive: true } })
        target.dispatchEvent(new Event("click"))
        vi.runAllTimers()
        expect(callback).toHaveBeenCalledOnce()
    })

    it.each(["Enter", " "])("leaves %j on a button to the click that follows", key => {
        const button = Object.assign(new EventTarget(), { closest: () => ({}) })
        const callback = vi.fn()
        onFirstUserGesture(callback, button)

        button.dispatchEvent(keydown(key))
        vi.runAllTimers()
        expect(callback).not.toHaveBeenCalled()
        button.dispatchEvent(new Event("click"))
        vi.runAllTimers()
        expect(callback).toHaveBeenCalledOnce()
    })

    it("does not call back after cleanup, even with a gesture in progress", () => {
        const target = new EventTarget()
        const callback = vi.fn()
        const cleanup = onFirstUserGesture(callback, target)

        target.dispatchEvent(new Event("click"))
        cleanup()
        vi.runAllTimers()
        expect(callback).not.toHaveBeenCalled()
    })
})

describe("automatic mute", () => {
    beforeEach(() => {
        vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => undefined })
    })
    afterEach(() => {
        vi.unstubAllGlobals()
    })

    it("is not saved, and one use of a mute control turns it off", () => {
        const store = createStore()
        store.set(vc_autoplayMutedAtom, true)
        expect(store.get(vc_shouldBeMutedAtom)).toBe(true)
        expect(store.get(vc_storedMutedAtom)).toBe(false)

        store.set(vc_storedMutedAtom, false)
        expect(store.get(vc_shouldBeMutedAtom)).toBe(false)
    })

    it("does not turn off a mute the user chose", () => {
        const store = createStore()
        store.set(vc_storedMutedAtom, true)
        store.set(vc_autoplayMutedAtom, true)
        store.set(vc_autoplayMutedAtom, false)
        expect(store.get(vc_shouldBeMutedAtom)).toBe(true)
    })
})
