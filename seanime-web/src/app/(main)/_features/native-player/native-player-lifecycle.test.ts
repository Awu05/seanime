import { describe, expect, it } from "vitest"
import { createReplayGuard, shouldApplyNativePlayerEvent } from "./native-player-lifecycle"

describe("shouldApplyNativePlayerEvent", () => {
    it("always applies open-and-await, even after termination - it starts a new stream lifecycle", () => {
        expect(shouldApplyNativePlayerEvent("open-and-await", true)).toBe(true)
        expect(shouldApplyNativePlayerEvent("open-and-await", false)).toBe(true)
    })

    it("applies watch when the player has not been terminated", () => {
        expect(shouldApplyNativePlayerEvent("watch", false)).toBe(true)
    })

    it("ignores a watch that arrives after the player was terminated", () => {
        expect(shouldApplyNativePlayerEvent("watch", true)).toBe(false)
    })

    it("ignores an abort-open that arrives after the player was terminated", () => {
        expect(shouldApplyNativePlayerEvent("abort-open", true)).toBe(false)
    })

    it("applies abort-open when the player has not been terminated", () => {
        expect(shouldApplyNativePlayerEvent("abort-open", false)).toBe(true)
    })
})

describe("createReplayGuard", () => {
    it("applies the events of a file that is played again", () => {
        const guard = createReplayGuard()
        guard.request()
        expect(guard.onEvent("open-and-await")).toBe("apply")
        guard.playerClosed()
        expect(guard.onEvent("watch")).toBe("apply")
    })

    it("stops the stream if the player was closed before it opened, but not the next one", () => {
        const guard = createReplayGuard()
        guard.request()
        guard.playerClosed()
        expect(guard.onEvent("open-and-await")).toBe("ignore")
        expect(guard.onEvent("open-and-await")).toBe("ignore")
        expect(guard.onEvent("watch")).toBe("stop")
        expect(guard.onEvent("open-and-await")).toBe("apply")
        expect(guard.onEvent("watch")).toBe("apply")
    })

    it.each(["error", "abort-open"] as const)("ignores the %s of a stream that was closed before it opened", event => {
        const guard = createReplayGuard()
        guard.request()
        guard.playerClosed()
        expect(guard.onEvent(event)).toBe("ignore")
        expect(guard.onEvent("open-and-await")).toBe("apply")
    })

    it("applies later events if the request failed or the player was closed without one", () => {
        const guard = createReplayGuard()
        guard.request()
        guard.playerClosed()
        guard.requestFailed()
        expect(guard.onEvent("open-and-await")).toBe("apply")
        guard.playerClosed()
        expect(guard.onEvent("open-and-await")).toBe("apply")
    })
})
