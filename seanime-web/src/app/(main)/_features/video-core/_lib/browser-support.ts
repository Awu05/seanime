import {
    browserCannotPlayMatroska,
    canPlayHls,
    getLearnedUnsupportedVideoCodecs,
    getUnsupportedAudioCodecs,
    getUnsupportedVideoCodecs,
} from "@/app/(main)/_features/video-core/_lib/codec-utils"
import Hls from "hls.js"

type CanPlayType = (codec: string) => "probably" | "maybe" | ""

function probeCanPlayType(): CanPlayType {
    const video = document.createElement("video")
    return codec => video.canPlayType(codec) as "probably" | "maybe" | ""
}

// The video codecs this browser can't play, plus "MKV" when it can't play that container.
export function getBrowserUnsupportedVideoCodecs(): string[] {
    const probed = getUnsupportedVideoCodecs(probeCanPlayType())
    if (browserCannotPlayMatroska()) probed.push("MKV")
    return [...new Set([...probed, ...getLearnedUnsupportedVideoCodecs()])]
}

// The server converts audio the browser can't decode (e.g. AC3) through HLS, if the browser can play HLS.
export function getBrowserAudioSupport() {
    const canPlayType = probeCanPlayType()
    return {
        unsupportedAudioCodecs: getUnsupportedAudioCodecs(canPlayType),
        canPlayHls: canPlayHls({ hlsJsSupported: Hls.isSupported(), canPlayType }),
    }
}
