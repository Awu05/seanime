import type { Anime_LocalFile, NativePlayer_PlaybackInfo } from "@/api/generated/types"
import type { ForcePlaybackMethod } from "@/app/(main)/entry/_lib/handle-play-media"

export type LocalFilePlaybackMethod = "nativePlayer" | "externalPlayerLink" | "transcode" | "default"

// getLocalFilePlaybackMethod returns how this device plays a local file. "transcode" is the built-in player
// in a browser, "nativePlayer" the one in the desktop app, and "default" the server's media player.
export function getLocalFilePlaybackMethod(options: {
    isElectron: boolean
    electronPlaybackMethod: string
    downloadedMediaPlayback: string
    canStreamInBrowser: boolean
    forced?: ForcePlaybackMethod
}): LocalFilePlaybackMethod {
    const { forced } = options
    if (options.isElectron && (forced ? forced === "nativeplayer" : options.electronPlaybackMethod === "nativePlayer")) {
        return "nativePlayer"
    }
    if (forced ? forced === "externalPlayerLink" : options.downloadedMediaPlayback === "externalPlayerLink") {
        return "externalPlayerLink"
    }
    return options.canStreamInBrowser ? "transcode" : "default"
}

export type ConversionRetry = { playbackId: string, path: string }

// getConversionRetry returns the retry to make after the browser failed to decode playbackInfo, or null when
// the failure is final. The server plays a file directly when it can't convert it, so a file that fails
// again after a retry isn't retried.
export function getConversionRetry(
    playbackInfo: Pick<NativePlayer_PlaybackInfo, "id" | "streamType" | "streamUrl" | "localFile"> | null | undefined,
    lastRetry: ConversionRetry | null,
    canConvert: boolean,
): ConversionRetry | null {
    const path = playbackInfo?.localFile?.path
    if (!canConvert || !playbackInfo || !path || playbackInfo.streamType !== "localfile" || isConverted(playbackInfo)) return null
    if (lastRetry?.path === path && lastRetry.playbackId !== playbackInfo.id) return null
    return { playbackId: playbackInfo.id, path }
}

// keepConversionRetry returns lastRetry while playbackInfo may be its result, so that opening the file again
// later can retry again.
export function keepConversionRetry(
    playbackInfo: Pick<NativePlayer_PlaybackInfo, "streamUrl" | "localFile">,
    lastRetry: ConversionRetry | null,
): ConversionRetry | null {
    return !isConverted(playbackInfo) && playbackInfo.localFile?.path === lastRetry?.path ? lastRetry : null
}

export type MediastreamPageFile = { path: string, mediaId: number }

// getMediastreamPageFile returns the local file the media streaming page can play after the pop-up player failed.
export function getMediastreamPageFile(state: {
    playbackError: string | null
    playbackInfo: Pick<NativePlayer_PlaybackInfo, "streamType" | "localFile"> | null
    failedLocalFile?: Anime_LocalFile | null
}): MediastreamPageFile | null {
    if (!state.playbackError) return null
    const file = state.failedLocalFile ?? (state.playbackInfo?.streamType === "localfile" ? state.playbackInfo.localFile : null)
    return file?.path && file.mediaId ? { path: file.path, mediaId: file.mediaId } : null
}

function isConverted(playbackInfo: Pick<NativePlayer_PlaybackInfo, "streamUrl">) {
    return /\.m3u8($|\?)/i.test(playbackInfo.streamUrl)
}
