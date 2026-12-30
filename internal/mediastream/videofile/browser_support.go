package videofile

import (
	"slices"
	"strings"
)

// UndecodableCodec names the first container or codec a browser can't play, or returns "" when it can play the file.
// unsupported lists the names the browser reported (codec-utils.ts in the web client): "MKV", "HEVC", "Hi10P",
// "AV1", "AC3", "EAC3", "DTS" and "TRUEHD". Formats no browser plays don't need to be reported.
// Every audio track counts, because the player can switch to any of them.
// isVideo is whether the browser can't decode the video codec, even if the container is what is named.
func (mi *MediaInfo) UndecodableCodec(unsupported []string) (name string, isVideo bool) {
	videoCodec := ""
	if mi.Video != nil {
		if codec, known := videoCodecName(mi.Video); !known || slices.Contains(unsupported, codec) {
			videoCodec = codec
		}
	}
	isVideo = videoCodec != ""

	switch ext := strings.ToLower(mi.Extension); ext {
	case "mp4", "m4v", "webm", "mov":
	case "mkv":
		if slices.Contains(unsupported, "MKV") {
			return "MKV", isVideo
		}
	default:
		return strings.ToUpper(ext), isVideo
	}

	if isVideo {
		return videoCodec, true
	}
	for i := range mi.Audios {
		if name, known := audioCodecName(mi.Audios[i].Codec); !known || slices.Contains(unsupported, name) {
			return name, false
		}
	}
	return "", false
}

// CanCopyVideoToHls reports whether the video can be put in an HLS stream without encoding it again.
// The segments are MPEG-TS, which has no support for AV1, VP8 and VP9.
func (mi *MediaInfo) CanCopyVideoToHls() bool {
	if mi == nil || mi.Video == nil {
		return true
	}
	switch strings.ToLower(mi.Video.Codec) {
	case "av1", "vp8", "vp9":
		return false
	}
	return true
}

// videoCodecName names a video codec. known is false for codecs no browser plays.
func videoCodecName(video *Video) (name string, known bool) {
	switch codec := strings.ToLower(video.Codec); codec {
	case "h264":
		if strings.Contains(video.PixFmt, "10") {
			return "Hi10P", true
		}
		return "H264", true
	case "hevc", "h265":
		return "HEVC", true
	case "av1", "vp8", "vp9":
		return strings.ToUpper(codec), true
	default:
		return strings.ToUpper(codec), false
	}
}

// audioCodecName names an audio codec. known is false for codecs no browser plays.
func audioCodecName(codec string) (name string, known bool) {
	codec = strings.ToLower(codec)
	switch codec {
	case "ac3", "eac3", "dts", "truehd", "aac", "mp3", "opus", "vorbis", "flac":
		return strings.ToUpper(codec), true
	case "mlp":
		return "TRUEHD", true
	}
	// Uncompressed audio, e.g. pcm_s16le
	return strings.ToUpper(codec), strings.HasPrefix(codec, "pcm_")
}
