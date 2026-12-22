package directstream

import (
	"seanime/internal/mkvparser"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAudioCodecName(t *testing.T) {
	tests := map[string]string{
		"A_AC3":          "AC3",
		"A_AC3/BSID9":    "AC3",
		"A_EAC3":         "EAC3",
		"a_eac3":         "EAC3",
		"A_DTS":          "DTS",
		"A_DTS/EXPRESS":  "DTS",
		"A_DTS/LOSSLESS": "DTS",
		"A_TRUEHD":       "TRUEHD",
		"A_MLP":          "TRUEHD",
		"A_AAC":          "",
		"A_OPUS":         "",
		"A_FLAC":         "",
		"":               "",
	}
	for codecID, want := range tests {
		require.Equal(t, want, audioCodecName(codecID), codecID)
	}
}

func audioMetadata(codecIDs ...string) *mkvparser.Metadata {
	m := &mkvparser.Metadata{}
	for _, id := range codecIDs {
		m.AudioTracks = append(m.AudioTracks, &mkvparser.TrackInfo{Type: mkvparser.TrackTypeAudio, CodecID: id})
	}
	return m
}

func TestUndecodableAudioCodec(t *testing.T) {
	noAc3 := ClientAudioSupport{UnsupportedCodecs: []string{"AC3", "DTS"}, CanPlayHls: true}

	tests := []struct {
		name      string
		metadata  *mkvparser.Metadata
		support   ClientAudioSupport
		wantCodec string
	}{
		{name: "no metadata", support: noAc3},
		{name: "decodable audio", metadata: audioMetadata("A_AAC", "A_OPUS"), support: noAc3},
		{name: "undecodable audio", metadata: audioMetadata("A_AC3"), support: noAc3, wantCodec: "AC3"},
		{name: "a second track counts", metadata: audioMetadata("A_AAC", "A_DTS"), support: noAc3, wantCodec: "DTS"},
		{name: "codecs the client decodes don't count", metadata: audioMetadata("A_EAC3", "A_TRUEHD"), support: noAc3},
		{name: "a client that decodes everything", metadata: audioMetadata("A_AC3"), support: ClientAudioSupport{CanPlayHls: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codec, found := undecodableAudioCodec(tt.metadata, tt.support)
			require.Equal(t, tt.wantCodec != "", found)
			require.Equal(t, tt.wantCodec, codec)
		})
	}
}
