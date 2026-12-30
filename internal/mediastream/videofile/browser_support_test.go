package videofile

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaInfoUndecodableCodec(t *testing.T) {
	info := func(ext, video, pixFmt string, audios ...string) *MediaInfo {
		mi := &MediaInfo{Extension: ext}
		if video != "" {
			mi.Video = &Video{Codec: video, PixFmt: pixFmt}
		}
		for _, codec := range audios {
			mi.Audios = append(mi.Audios, Audio{Codec: codec})
		}
		return mi
	}

	tests := []struct {
		name        string
		info        *MediaInfo
		unsupported []string
		want        string
	}{
		{"h264 aac mkv", info("mkv", "h264", "yuv420p", "aac"), []string{"HEVC", "Hi10P", "AC3"}, ""},
		{"mkv in a browser without mkv", info("MKV", "h264", "yuv420p", "aac"), []string{"MKV"}, "MKV"},
		{"mp4 in a browser without mkv", info("mp4", "h264", "yuv420p", "aac"), []string{"MKV"}, ""},
		{"unsupported hevc", info("mp4", "hevc", "yuv420p10le", "aac"), []string{"HEVC"}, "HEVC"},
		{"supported hevc", info("mkv", "hevc", "yuv420p10le", "aac"), []string{"Hi10P"}, ""},
		{"10-bit h264", info("mkv", "h264", "yuv420p10le", "aac"), []string{"Hi10P"}, "Hi10P"},
		{"unsupported av1", info("webm", "av1", "yuv420p", "opus"), []string{"AV1"}, "AV1"},
		{"second audio track", info("mkv", "h264", "yuv420p", "aac", "ac3"), []string{"AC3"}, "AC3"},
		{"supported ac3", info("mkv", "h264", "yuv420p", "ac3"), nil, ""},
		{"truehd", info("mkv", "h264", "yuv420p", "truehd"), []string{"TRUEHD"}, "TRUEHD"},
		{"container no browser plays", info("avi", "h264", "yuv420p", "aac"), nil, "AVI"},
		{"video no browser plays", info("mkv", "mpeg2video", "yuv420p", "aac"), nil, "MPEG2VIDEO"},
		{"audio no browser plays", info("mkv", "h264", "yuv420p", "wmav2"), nil, "WMAV2"},
		{"no video or audio info", info("mp4", "", ""), nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.info.UndecodableCodec(tt.unsupported))
		})
	}
}
