package videofile

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaInfoCanCopyVideoToHls(t *testing.T) {
	for codec, want := range map[string]bool{"h264": true, "hevc": true, "AV1": false, "vp8": false, "vp9": false} {
		mi := &MediaInfo{Video: &Video{Codec: codec}}
		require.Equal(t, want, mi.CanCopyVideoToHls(), codec)
	}
	require.True(t, (&MediaInfo{}).CanCopyVideoToHls(), "audio only")
}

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
		wantVideo   bool
	}{
		{"h264 aac mkv", info("mkv", "h264", "yuv420p", "aac"), []string{"HEVC", "Hi10P", "AC3"}, "", false},
		{"mkv in a browser without mkv", info("MKV", "h264", "yuv420p", "aac"), []string{"MKV"}, "MKV", false},
		{"mp4 in a browser without mkv", info("mp4", "h264", "yuv420p", "aac"), []string{"MKV"}, "", false},
		{"unsupported hevc", info("mp4", "hevc", "yuv420p10le", "aac"), []string{"HEVC"}, "HEVC", true},
		{"supported hevc", info("mkv", "hevc", "yuv420p10le", "aac"), []string{"Hi10P"}, "", false},
		{"10-bit h264", info("mkv", "h264", "yuv420p10le", "aac"), []string{"Hi10P"}, "Hi10P", true},
		{"unsupported av1", info("webm", "av1", "yuv420p", "opus"), []string{"AV1"}, "AV1", true},
		{"second audio track", info("mkv", "h264", "yuv420p", "aac", "ac3"), []string{"AC3"}, "AC3", false},
		{"supported ac3", info("mkv", "h264", "yuv420p", "ac3"), nil, "", false},
		{"truehd", info("mkv", "h264", "yuv420p", "truehd"), []string{"TRUEHD"}, "TRUEHD", false},
		{"container no browser plays", info("avi", "h264", "yuv420p", "aac"), nil, "AVI", false},
		{"container and video no browser plays", info("avi", "mpeg4", "yuv420p", "mp3"), nil, "AVI", true},
		{"unsupported video in an unsupported mkv", info("mkv", "hevc", "yuv420p", "aac"), []string{"MKV", "HEVC"}, "MKV", true},
		{"video no browser plays", info("mkv", "mpeg2video", "yuv420p", "aac"), nil, "MPEG2VIDEO", true},
		{"audio no browser plays", info("mkv", "h264", "yuv420p", "wmav2"), nil, "WMAV2", false},
		{"no video or audio info", info("mp4", "", ""), nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, isVideo := tt.info.UndecodableCodec(tt.unsupported)
			require.Equal(t, tt.want, name)
			require.Equal(t, tt.wantVideo, isVideo)
		})
	}
}
