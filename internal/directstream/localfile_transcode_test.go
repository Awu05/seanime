package directstream

import (
	"errors"
	"os"
	"path/filepath"
	"seanime/internal/events"
	"seanime/internal/library/anime"
	"seanime/internal/nativeplayer"
	"testing"

	"github.com/stretchr/testify/require"

	"seanime/internal/api/anilist"
)

var hlsClient = &ClientMediaSupport{UnsupportedCodecs: []string{"HEVC"}, CanPlayHls: true}

func newLocalFileTestStream(t *testing.T, requester TranscodeRequester, filename string, support *ClientMediaSupport, mode TranscodeMode) *LocalFileStream {
	t.Helper()
	path := filepath.Join(t.TempDir(), filename)
	require.NoError(t, os.WriteFile(path, []byte("video"), 0644))

	ts := newTranscodeTestStream(requester, "")
	s := &LocalFileStream{
		localFile:     &anime.LocalFile{Path: path},
		clientSupport: support,
		transcodeMode: mode,
	}
	s.manager, s.logger, s.clientId = ts.manager, ts.logger, ts.clientId
	s.streamCtx, s.streamCancelFunc = ts.streamCtx, ts.streamCancelFunc
	s.subtitleEventCache, s.activeSubtitleStreams = ts.subtitleEventCache, ts.activeSubtitleStreams
	s.media = &anilist.BaseAnime{ID: 1}
	s.self = s
	return s
}

func localFileToasts(s *LocalFileStream) []string {
	var ret []string
	for _, e := range s.manager.wsEventManager.(*playerEventRecorder).Events() {
		if e.Type == events.WarningToast {
			ret = append(ret, e.Payload.(string))
		}
	}
	return ret
}

func TestLocalFilePlayback(t *testing.T) {
	noHls := &ClientMediaSupport{UnsupportedCodecs: []string{"HEVC"}}

	tests := []struct {
		name          string
		filename      string
		requester     *fakeTranscodeRequester
		support       *ClientMediaSupport
		mode          TranscodeMode
		wantTranscode bool
		wantToast     string
	}{
		{name: "playable file plays directly", requester: &fakeTranscodeRequester{}, support: hlsClient, mode: TranscodeAsNeeded},
		{name: "unplayable file is converted", requester: &fakeTranscodeRequester{undecodable: "HEVC"}, support: hlsClient, mode: TranscodeAsNeeded, wantTranscode: true},
		{name: "extension without a content type is converted", filename: "ep.wmv", requester: &fakeTranscodeRequester{undecodable: "WMV"}, support: hlsClient, mode: TranscodeAsNeeded, wantTranscode: true},
		{name: "always transcode converts a playable file", requester: &fakeTranscodeRequester{}, support: hlsClient, mode: TranscodeAlways, wantTranscode: true},
		{name: "direct play only never converts", requester: &fakeTranscodeRequester{undecodable: "HEVC"}, support: hlsClient, mode: TranscodeNever, wantToast: "(HEVC)"},
		{name: "direct play only is quiet for a playable file", requester: &fakeTranscodeRequester{}, support: hlsClient, mode: TranscodeNever},
		{name: "a client that didn't report its support plays directly", requester: &fakeTranscodeRequester{undecodable: "HEVC"}, mode: TranscodeAlways},
		{name: "a client without hls plays directly", requester: &fakeTranscodeRequester{undecodable: "HEVC"}, support: noHls, mode: TranscodeAsNeeded, wantToast: "can't play converted video"},
		{name: "failed probe plays directly", requester: &fakeTranscodeRequester{probeErr: errors.New("no ffprobe")}, support: hlsClient, mode: TranscodeAsNeeded},
		{name: "failed transcode plays directly", requester: &fakeTranscodeRequester{undecodable: "HEVC", requestErr: errors.New("no ffmpeg")}, support: hlsClient, mode: TranscodeAsNeeded, wantToast: "couldn't be converted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filename := tt.filename
			if filename == "" {
				filename = "ep.mp4"
			}
			s := newLocalFileTestStream(t, tt.requester, filename, tt.support, tt.mode)

			s.manager.loadStream(s)

			require.Equal(t, string(nativeplayer.ServerEventWatch), last(s.manager.wsEventManager.(*playerEventRecorder).playerEvents))
			info, err := s.LoadPlaybackInfo()
			require.NoError(t, err)
			if tt.wantTranscode {
				requireTranscoded(t, info)
				require.Equal(t, []string{s.localFile.Path + "|client-1"}, tt.requester.requested)
			} else {
				require.Contains(t, info.StreamUrl, "/directstream/stream")
			}

			if tt.wantToast == "" {
				require.Empty(t, localFileToasts(s))
			} else {
				require.Len(t, localFileToasts(s), 1)
				require.Contains(t, localFileToasts(s)[0], tt.wantToast)
			}

			var stream Stream = s
			stream.Terminate()
			stream.Terminate()
			if tt.wantTranscode {
				require.Equal(t, []string{"client-1"}, tt.requester.shutdowns)
			} else {
				require.Empty(t, tt.requester.shutdowns)
			}
		})
	}
}

func last(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

func TestLocalFileStreamErrorStopsTranscode(t *testing.T) {
	requester := &fakeTranscodeRequester{undecodable: "HEVC"}
	s := newLocalFileTestStream(t, requester, "ep.mp4", hlsClient, TranscodeAsNeeded)
	s.manager.loadStream(s)

	var stream Stream = s
	stream.StreamError(errors.New("decode failed"))

	require.Equal(t, []string{"client-1"}, requester.shutdowns)
}
