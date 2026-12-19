import { describe, expect, it } from "vitest"
import { EpisodeSwitchGuard } from "./video-core-episode-switch-guard"

function makeGuard(expiryMs = 10_000) {
    let t = 1_000
    const guard = new EpisodeSwitchGuard(expiryMs, () => t)
    return { guard, advance: (ms: number) => { t += ms } }
}

describe("EpisodeSwitchGuard", () => {
    it("lets only the first of a burst of requests from the same stream through", () => {
        const { guard, advance } = makeGuard()
        const results: boolean[] = []
        for (let i = 0; i < 12; i++) {
            results.push(guard.tryBegin("stream-25"))
            advance(50)
        }
        expect(results).toEqual([true, ...Array(11).fill(false)])
    })

    it("allows a switch again once a new stream has loaded", () => {
        const { guard } = makeGuard()
        expect(guard.tryBegin("stream-25")).toBe(true)
        expect(guard.tryBegin("stream-25")).toBe(false)
        expect(guard.tryBegin("stream-24")).toBe(true)
        expect(guard.tryBegin("stream-24")).toBe(false)
    })

    it("lets the same stream retry after the expiry, for a switch that never happened", () => {
        const { guard, advance } = makeGuard(10_000)
        expect(guard.tryBegin("stream-25")).toBe(true)
        advance(9_999)
        expect(guard.tryBegin("stream-25")).toBe(false)
        advance(1)
        expect(guard.tryBegin("stream-25")).toBe(true)
    })
})
