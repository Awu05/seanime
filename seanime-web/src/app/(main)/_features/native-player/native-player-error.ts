import { type ErrorData, ErrorDetails } from "hls.js"

export function formatHlsFatalErrorMessage(error: ErrorData): string {
    return `HLS error: ${error.error?.message || error.details}`
}

const HLS_CODEC_ERRORS: string[] = [
    ErrorDetails.MANIFEST_INCOMPATIBLE_CODECS_ERROR,
    ErrorDetails.BUFFER_ADD_CODEC_ERROR,
    ErrorDetails.BUFFER_INCOMPATIBLE_CODECS_ERROR,
]

// isHlsCodecError reports whether hls.js failed because the browser can't decode the stream, the
// HLS counterpart of a video element's MEDIA_ERR_DECODE / MEDIA_ERR_SRC_NOT_SUPPORTED.
export function isHlsCodecError(error: ErrorData): boolean {
    return HLS_CODEC_ERRORS.includes(error.details)
}
