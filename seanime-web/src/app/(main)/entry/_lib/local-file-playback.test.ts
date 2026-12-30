import { describe, expect, it } from "vitest"
import { getConversionRetry, getLocalFilePlaybackMethod, getMediastreamPageFile, keepConversionRetry } from "./local-file-playback"

describe("getLocalFilePlaybackMethod", () => {
    const browser = { isElectron: false, electronPlaybackMethod: "nativePlayer", downloadedMediaPlayback: "default", canStreamInBrowser: true }

    it("streams in the browser only when that is enabled on the device", () => {
        expect(getLocalFilePlaybackMethod(browser)).toBe("transcode")
        expect(getLocalFilePlaybackMethod({ ...browser, canStreamInBrowser: false })).toBe("default")
    })

    it("prefers a chosen external player link to streaming in the browser", () => {
        expect(getLocalFilePlaybackMethod({ ...browser, downloadedMediaPlayback: "externalPlayerLink" })).toBe("externalPlayerLink")
    })

    it("uses the desktop app's player only in the desktop app", () => {
        const desktop = { ...browser, isElectron: true, downloadedMediaPlayback: "externalPlayerLink" }
        expect(getLocalFilePlaybackMethod(desktop)).toBe("nativePlayer")
        expect(getLocalFilePlaybackMethod({ ...desktop, electronPlaybackMethod: "default" })).toBe("externalPlayerLink")
    })

    it("lets a forced method win over the settings", () => {
        const desktop = { ...browser, isElectron: true }
        expect(getLocalFilePlaybackMethod({ ...desktop, forced: "externalPlayerLink" })).toBe("externalPlayerLink")
        expect(getLocalFilePlaybackMethod({ ...desktop, electronPlaybackMethod: "default", forced: "nativeplayer" })).toBe("nativePlayer")
        expect(getLocalFilePlaybackMethod({ ...browser, downloadedMediaPlayback: "externalPlayerLink", forced: "playbackmanager" })).toBe("transcode")
    })
})

describe("getMediastreamPageFile", () => {
    const localFile = { path: "/ep1.mkv", mediaId: 7 } as any
    const failed = { playbackError: "failed", playbackInfo: { streamType: "localfile" as const, localFile } }
    const target = { path: "/ep1.mkv", mediaId: 7 }

    it("offers a local file that failed to play or load", () => {
        expect(getMediastreamPageFile(failed)).toEqual(target)
        expect(getMediastreamPageFile({ playbackError: "failed", playbackInfo: null, failedLocalFile: localFile })).toEqual(target)
    })

    it("offers nothing while playing, for other streams, or for files without a media", () => {
        expect(getMediastreamPageFile({ ...failed, playbackError: null })).toBeNull()
        expect(getMediastreamPageFile({ ...failed, playbackInfo: { streamType: "torrent", localFile } })).toBeNull()
        expect(getMediastreamPageFile({ playbackError: "failed", playbackInfo: null })).toBeNull()
        expect(getMediastreamPageFile({ ...failed, failedLocalFile: { ...localFile, mediaId: 0 } })).toBeNull()
    })
})

describe("conversion retry", () => {
    const direct = (id: string, path = "/ep1.mkv") => ({
        id, streamType: "localfile" as const, streamUrl: "/api/v1/directstream/stream?id=" + id, localFile: { path } as any,
    })
    const converted = (id: string) => ({ ...direct(id), streamUrl: "/api/v1/mediastream/transcode/master.m3u8?clientId=a" })

    it("retries a local file that was played directly", () => {
        expect(getConversionRetry(direct("a"), null, true)).toEqual({ playbackId: "a", path: "/ep1.mkv" })
    })

    it("doesn't retry what conversion can't fix", () => {
        expect(getConversionRetry(converted("a"), null, true)).toBeNull()
        expect(getConversionRetry(direct("a"), null, false)).toBeNull()
        expect(getConversionRetry({ ...direct("a"), streamType: "torrent" }, null, true)).toBeNull()
        expect(getConversionRetry(null, null, true)).toBeNull()
    })

    it("doesn't loop when the retry also plays directly and fails", () => {
        const retry = getConversionRetry(direct("a"), null, true)
        const kept = keepConversionRetry(direct("b"), retry)
        expect(getConversionRetry(direct("b"), kept, true)).toBeNull()
    })

    it("keeps the same retry when one stream reports several errors", () => {
        const retry = getConversionRetry(direct("a"), null, true)
        expect(getConversionRetry(direct("a"), retry, true)).toEqual(retry)
    })

    it("retries again when the file is opened later", () => {
        const retry = getConversionRetry(direct("a"), null, true)
        expect(keepConversionRetry(converted("b"), retry)).toBeNull()
        expect(keepConversionRetry(direct("c", "/ep2.mkv"), retry)).toBeNull()
    })
})
