import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
    canPlayHls,
    checkCodecSupport,
    getLearnedUnsupportedVideoCodecs,
    getUnsupportedAudioCodecs,
    getUnsupportedVideoCodecs,
    isMatroskaUnsupported,
    learnUnsupportedVideoCodecs,
    matroskaPlaybackError,
} from "./codec-utils"

describe("isMatroskaUnsupported", () => {
    it("flags a non-Chromium browser that says it can't play MKV, like Firefox or Safari", () => {
        expect(isMatroskaUnsupported({ isChromium: false, canPlayType: () => "" })).toBe(true)
    })

    it("trusts a non-Chromium browser that reports MKV support", () => {
        expect(isMatroskaUnsupported({ isChromium: false, canPlayType: () => "maybe" })).toBe(false)
    })

    it("never flags Chromium browsers, which play MKV even when they report otherwise", () => {
        expect(isMatroskaUnsupported({ isChromium: true, canPlayType: () => "" })).toBe(false)
    })
})

describe("matroskaPlaybackError", () => {
    it("explains why an MKV file can't play in this browser", () => {
        expect(matroskaPlaybackError("/Show/Episode 01.MKV", true, false)).toContain("can't play MKV")
    })

    it("stays quiet when the server converts the MKV file", () => {
        expect(matroskaPlaybackError("/Show/Episode 01.mkv", true, true)).toBeNull()
    })

    it("stays quiet for other files or browsers that play MKV", () => {
        expect(matroskaPlaybackError("/Show/Episode 01.mp4", true, false)).toBeNull()
        expect(matroskaPlaybackError("/Show/Episode 01.mkv", false, false)).toBeNull()
        expect(matroskaPlaybackError(undefined, true, false)).toBeNull()
    })
})

describe("checkCodecSupport", () => {
    const defaultOptions = {
        isMobile: false,
        canUseMatroskaFallback: false,
        canPlayType: () => "" as const,
    }

    it("returns false for empty/undefined input", () => {
        expect(checkCodecSupport("", defaultOptions)).toBe(false)
    })

    it("returns false in mobile environment", () => {
        expect(checkCodecSupport("video/mp4", { ...defaultOptions, isMobile: true })).toBe(false)
    })

    it("uses direct Matroska support when reported", () => {
        const canPlayType = (codec: string) => {
            if (codec === "video/x-matroska; codecs=\"vp8, opus\"" || codec === "video/matroska; codecs=\"vp8, opus\"") {
                return "probably"
            }
            return ""
        }
        expect(checkCodecSupport("video/x-matroska; codecs=\"vp8, opus\"", { ...defaultOptions, canPlayType })).toBe(true)
        expect(checkCodecSupport("video/matroska; codecs=\"vp8, opus\"", { ...defaultOptions, canPlayType })).toBe(true)
    })

    it("does not infer Matroska support outside Chromium", () => {
        const canPlayType = (codec: string) => codec.startsWith("video/mp4") ? "probably" as const : "" as const
        expect(checkCodecSupport("video/matroska; codecs=\"avc1.640028\"", { ...defaultOptions, canPlayType })).toBe(false)
    })

    it("performs MP4 fallback in Chromium", () => {
        const canPlayType = (codec: string) => {
            if (codec === "video/mp4; codecs=\"avc1.640028\"") {
                return "probably"
            }
            return ""
        }
        const options = { ...defaultOptions, canUseMatroskaFallback: true, canPlayType }
        expect(checkCodecSupport("video/x-matroska; codecs=\"avc1.640028\"", options)).toBe(true)
        expect(checkCodecSupport("video/matroska; codecs=\"avc1.640028\"", options)).toBe(true)
    })

    it("performs WebM fallback in Chromium", () => {
        const canPlayType = (codec: string) => {
            if (codec === "video/webm; codecs=\"vp09.00.40.08, opus\"") {
                return "probably"
            }
            return ""
        }
        const options = { ...defaultOptions, canUseMatroskaFallback: true, canPlayType }
        expect(checkCodecSupport("video/x-matroska; codecs=\"vp09.00.40.08, opus\"", options)).toBe(true)
        expect(checkCodecSupport("video/matroska; codecs=\"vp09.00.40.08, opus\"", options)).toBe(true)
    })

    it("returns false if direct check and fallbacks fail", () => {
        const options = { ...defaultOptions, canUseMatroskaFallback: true }
        expect(checkCodecSupport("video/x-matroska; codecs=\"hvc1.1.6.L120.B0\"", options)).toBe(false)
    })

    it("does not use Matroska fallbacks for other containers", () => {
        const canPlayType = (codec: string) => codec.startsWith("video/webm") ? "probably" as const : "" as const
        const options = { ...defaultOptions, canUseMatroskaFallback: true, canPlayType }
        expect(checkCodecSupport("video/quicktime; codecs=\"avc1.640028\"", options)).toBe(false)
    })
})

describe("getUnsupportedVideoCodecs", () => {
    it("flags every known problem codec when the browser reports no support at all", () => {
        expect(getUnsupportedVideoCodecs(() => "")).toEqual(["HEVC", "Hi10P", "AV1"])
    })

    it("flags only the codecs the browser rejects", () => {
        const canPlayType = (codec: string) => codec.includes("avc1.6E") ? "" as const : "probably" as const
        expect(getUnsupportedVideoCodecs(canPlayType)).toEqual(["Hi10P"])
    })

    it("does not flag codecs the browser probably supports", () => {
        expect(getUnsupportedVideoCodecs(() => "probably")).toEqual([])
    })

    it("does not flag codecs the browser maybe supports (avoid false positives)", () => {
        expect(getUnsupportedVideoCodecs(() => "maybe")).toEqual([])
    })
})

describe("getUnsupportedAudioCodecs", () => {
    it("flags every known problem codec when the browser reports no support at all", () => {
        expect(getUnsupportedAudioCodecs(() => "")).toEqual(["AC3", "EAC3", "DTS", "TRUEHD"])
    })

    it("flags only the codecs the browser can't probably play", () => {
        const canPlayType = (codec: string) => codec.includes("\"ac-3\"") || codec.includes("\"ec-3\"") ? "probably" as const : "" as const
        expect(getUnsupportedAudioCodecs(canPlayType)).toEqual(["DTS", "TRUEHD"])
    })

    it("counts any of a codec's probes as support", () => {
        const canPlayType = (codec: string) => codec.includes("dts+") ? "probably" as const : "" as const
        expect(getUnsupportedAudioCodecs(canPlayType)).toEqual(["AC3", "EAC3", "TRUEHD"])
    })

    it("flags codecs the browser only maybe supports, since a wrong guess plays the video without sound", () => {
        expect(getUnsupportedAudioCodecs(() => "maybe")).toEqual(["AC3", "EAC3", "DTS", "TRUEHD"])
    })

    it("does not flag codecs the browser probably supports", () => {
        expect(getUnsupportedAudioCodecs(() => "probably")).toEqual([])
    })
})

describe("canPlayHls", () => {
    it("is true with hls.js", () => {
        expect(canPlayHls({ hlsJsSupported: true, canPlayType: () => "" })).toBe(true)
    })

    it("is true with native HLS", () => {
        const canPlayType = (codec: string) => codec === "application/vnd.apple.mpegurl" ? "maybe" as const : "" as const
        expect(canPlayHls({ hlsJsSupported: false, canPlayType })).toBe(true)
    })

    it("is false with neither", () => {
        expect(canPlayHls({ hlsJsSupported: false, canPlayType: () => "" })).toBe(false)
    })
})

describe("learned unsupported video codecs", () => {
    beforeEach(() => {
        const store = new Map<string, string>()
        vi.stubGlobal("localStorage", {
            getItem: (key: string) => store.get(key) ?? null,
            setItem: (key: string, value: string) => void store.set(key, value),
        })
    })

    afterEach(() => {
        vi.unstubAllGlobals()
    })

    it("remembers codecs across calls without duplicates", () => {
        learnUnsupportedVideoCodecs(["Hi10P"])
        learnUnsupportedVideoCodecs(["Hi10P", "AV1"])
        expect(getLearnedUnsupportedVideoCodecs()).toEqual(["Hi10P", "AV1"])
    })

    it("forgets a codec 30 days after it was last learned", () => {
        const day = 24 * 60 * 60 * 1000
        learnUnsupportedVideoCodecs(["Hi10P"], 0)
        learnUnsupportedVideoCodecs(["AV1"], 20 * day)
        expect(getLearnedUnsupportedVideoCodecs(31 * day)).toEqual(["AV1"])
    })

    it("ignores corrupted storage", () => {
        localStorage.setItem("sea-learned-unsupported-video-codecs", "{not json")
        expect(getLearnedUnsupportedVideoCodecs()).toEqual([])
    })

    it("works without storage access", () => {
        vi.unstubAllGlobals()
        vi.stubGlobal("localStorage", undefined)
        learnUnsupportedVideoCodecs(["HEVC"])
        expect(getLearnedUnsupportedVideoCodecs()).toEqual([])
    })
})
