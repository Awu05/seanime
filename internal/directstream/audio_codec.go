package directstream

import (
	"seanime/internal/mkvparser"
	"slices"
	"strings"
)

// ClientAudioSupport is what the player's browser reported it can play.
type ClientAudioSupport struct {
	// UnsupportedCodecs are audio codec names, as audioCodecName gives them, the browser can't decode.
	UnsupportedCodecs []string
	CanPlayHls        bool
}

// assumedBrowserAudioSupport is used when the client didn't report its support: most browsers
// can't decode any of these codecs, and every browser the web player runs in can play HLS.
var assumedBrowserAudioSupport = ClientAudioSupport{
	UnsupportedCodecs: []string{"AC3", "EAC3", "DTS", "TRUEHD"},
	CanPlayHls:        true,
}

// audioCodecName names the MKV audio codec IDs that browsers may be unable to decode, or returns "".
func audioCodecName(codecID string) string {
	id := strings.ToUpper(codecID)
	switch {
	case strings.HasPrefix(id, "A_EAC3"):
		return "EAC3"
	case strings.HasPrefix(id, "A_AC3"):
		return "AC3"
	case strings.HasPrefix(id, "A_DTS"):
		return "DTS"
	case id == "A_TRUEHD", id == "A_MLP":
		return "TRUEHD"
	}
	return ""
}

// undecodableAudioCodec returns the name of the first audio track's codec the client can't decode.
// Every track counts, not only the default one: the player picks the track from the user's
// preferred language, and switching to a track it can't decode would play silence.
func undecodableAudioCodec(metadata *mkvparser.Metadata, support ClientAudioSupport) (string, bool) {
	if metadata == nil {
		return "", false
	}
	for _, track := range metadata.AudioTracks {
		name := audioCodecName(track.CodecID)
		if name != "" && slices.Contains(support.UnsupportedCodecs, name) {
			return name, true
		}
	}
	return "", false
}
