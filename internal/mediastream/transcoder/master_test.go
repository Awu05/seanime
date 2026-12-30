package transcoder

import (
	"seanime/internal/mediastream/videofile"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetMasterReencodeVideo(t *testing.T) {
	h264 := "avc1.640028"
	for name, codec := range map[string]*string{"h264": &h264, "codec without a mime string": nil} {
		t.Run(name, func(t *testing.T) {
			fs := &FileStream{Info: &videofile.MediaInfo{Video: &videofile.Video{
				MimeCodec: codec, Quality: videofile.P720, Width: 1280, Height: 720, Bitrate: 2_000_000,
			}}}

			require.Contains(t, fs.GetMaster(false), "./original/index.m3u8")

			master := fs.GetMaster(true)
			require.NotContains(t, master, "./original/")
			require.Contains(t, master, "./720p/index.m3u8", "the source resolution must stay available")
			require.NotContains(t, master, "./1080p/")
		})
	}
}
