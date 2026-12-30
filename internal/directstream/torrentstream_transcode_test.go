package directstream

import (
	"context"
	"errors"
	"reflect"
	"seanime/internal/events"
	"seanime/internal/mkvparser"
	"seanime/internal/nativeplayer"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"seanime/internal/videocore"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeTranscodeRequester struct {
	reencoded        []bool
	undecodableVideo bool
	requestErr       error
	undecodable      string
	probeErr         error
	onRequest        func()
	requested        []string
	preloaded        []string
	shutdowns        []string
}

func (f *fakeTranscodeRequester) RequestTranscodeStream(filepath string, clientId string, reencodeVideo bool) error {
	f.reencoded = append(f.reencoded, reencodeVideo)
	f.requested = append(f.requested, filepath+"|"+clientId)
	if f.onRequest != nil {
		f.onRequest()
	}
	return f.requestErr
}

func (f *fakeTranscodeRequester) UndecodableCodec(string, []string) (string, bool, error) {
	return f.undecodable, f.undecodableVideo, f.probeErr
}

func (f *fakeTranscodeRequester) PreloadFirstSegments(filepath string, clientId string) {
	f.preloaded = append(f.preloaded, filepath+"|"+clientId)
}

func (f *fakeTranscodeRequester) NotifyDownloadComplete(string, string, int64) {}

func (f *fakeTranscodeRequester) GetTranscodeDir() string { return "" }

func (f *fakeTranscodeRequester) ShutdownTranscodeStream(clientId string) {
	f.shutdowns = append(f.shutdowns, clientId)
}

// playerEventRecorder records the native player events sent to clients, and runs onEvent for each.
type playerEventRecorder struct {
	*events.MockWSEventManager
	playerEvents []string
	onEvent      func(playerEvent string)
}

func (r *playerEventRecorder) SendEventTo(clientId string, t string, payload interface{}, noLog ...bool) {
	r.MockWSEventManager.SendEventTo(clientId, t, payload, noLog...)
	if t != string(events.NativePlayerEventType) {
		return
	}
	playerEvent := reflect.ValueOf(payload).FieldByName("Type").String()
	r.playerEvents = append(r.playerEvents, playerEvent)
	if r.onEvent != nil {
		r.onEvent(playerEvent)
	}
}

const testSourceUrl = "http://127.0.0.1:43211/api/v1/torrentstream/stream/ep.mkv?clientId=client-1"

var noAc3Support = ClientAudioSupport{UnsupportedCodecs: []string{"AC3", "DTS"}, CanPlayHls: true}

func newTranscodeTestStream(requester TranscodeRequester, sourceUrl string) *TorrentStream {
	ctx, cancel := context.WithCancel(context.Background())
	logger := util.NewLogger()
	ws := &playerEventRecorder{MockWSEventManager: events.NewMockWSEventManager(logger)}
	router := videocore.NewClientRouter(ws, logger)
	vc := videocore.New(videocore.NewVideoCoreOptions{WsEventManager: ws, Router: router, Logger: logger})
	manager := &Manager{
		Logger:             logger,
		transcodeRequester: requester,
		wsEventManager:     ws,
		nativePlayer:       nativeplayer.New(nativeplayer.NewNativePlayerOptions{WsEventManager: ws, Logger: logger, VideoCore: vc}),
		streams:            result.NewMap[string, Stream](),
	}
	s := &TorrentStream{
		onTerminate:        func() {},
		transcodeSourceUrl: sourceUrl,
		audioSupport:       noAc3Support,
		BaseStream: BaseStream{
			manager:               manager,
			logger:                logger,
			clientId:              "client-1",
			streamCtx:             ctx,
			streamCancelFunc:      cancel,
			subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		},
	}
	s.self = s
	return s
}

func recorder(s *TorrentStream) *playerEventRecorder {
	return s.manager.wsEventManager.(*playerEventRecorder)
}

func warningToasts(s *TorrentStream) []string {
	var ret []string
	for _, e := range recorder(s).Events() {
		if e.Type == events.WarningToast {
			ret = append(ret, e.Payload.(string))
		}
	}
	return ret
}

func metadataWithAudio(codecID string) *mkvparser.Metadata {
	return audioMetadata(codecID)
}

func directPlaybackInfo() *nativeplayer.PlaybackInfo {
	return &nativeplayer.PlaybackInfo{StreamUrl: "{{SERVER_URL}}/api/v1/directstream/stream?id=1", MimeType: "video/x-matroska"}
}

func requireTranscoded(t *testing.T, info *nativeplayer.PlaybackInfo) {
	t.Helper()
	require.Equal(t, "{{SERVER_URL}}/api/v1/mediastream/transcode/master.m3u8?clientId=client-1", info.StreamUrl)
	require.Equal(t, "application/x-mpegURL", info.MimeType)
}

func TestTorrentStreamUseAudioTranscode(t *testing.T) {
	t.Run("audio the client can't decode switches the player to the transcoded stream", func(t *testing.T) {
		requester := &fakeTranscodeRequester{}
		s := newTranscodeTestStream(requester, testSourceUrl)
		info := directPlaybackInfo()

		s.useAudioTranscode(info, metadataWithAudio("A_AC3"))

		require.Equal(t, []string{testSourceUrl + "|client-1"}, requester.requested)
		require.Equal(t, []string{testSourceUrl + "|client-1"}, requester.preloaded)
		requireTranscoded(t, info)
		require.Empty(t, warningToasts(s))
	})

	noHls := noAc3Support
	noHls.CanPlayHls = false

	tests := []struct {
		name      string
		requester *fakeTranscodeRequester
		noManager bool
		sourceUrl string
		support   *ClientAudioSupport
		codecID   string
		wantToast string // the user is told the video will have no sound, and why
	}{
		{name: "audio the client decodes keeps the direct stream", requester: &fakeTranscodeRequester{}, sourceUrl: testSourceUrl, codecID: "A_AAC"},
		{name: "ac3 on a client that decodes it keeps the direct stream", requester: &fakeTranscodeRequester{}, sourceUrl: testSourceUrl,
			support: &ClientAudioSupport{UnsupportedCodecs: []string{"DTS"}, CanPlayHls: true}, codecID: "A_AC3"},
		{name: "a client without hls keeps the direct stream", requester: &fakeTranscodeRequester{}, sourceUrl: testSourceUrl, support: &noHls,
			codecID: "A_AC3", wantToast: "can't play converted video"},
		{name: "no source url keeps the direct stream", requester: &fakeTranscodeRequester{}, sourceUrl: "", codecID: "A_AC3", wantToast: "Play the episode externally to hear it"},
		{name: "no transcoder keeps the direct stream", noManager: true, sourceUrl: testSourceUrl, codecID: "A_AC3", wantToast: "Enable transcoding"},
		{name: "failed transcode request keeps the direct stream", requester: &fakeTranscodeRequester{requestErr: errors.New("transcoder not initialized")},
			sourceUrl: testSourceUrl, codecID: "A_AC3", wantToast: "Enable transcoding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requester TranscodeRequester
			if !tt.noManager {
				requester = tt.requester
			}
			s := newTranscodeTestStream(requester, tt.sourceUrl)
			if tt.support != nil {
				s.audioSupport = *tt.support
			}
			info := directPlaybackInfo()
			want := *info

			s.useAudioTranscode(info, metadataWithAudio(tt.codecID))
			require.Equal(t, want, *info)

			toasts := warningToasts(s)
			if tt.wantToast != "" {
				require.Len(t, toasts, 1)
				require.Contains(t, toasts[0], "(AC3)")
				require.Contains(t, toasts[0], "no sound")
				require.Contains(t, toasts[0], tt.wantToast)
			} else {
				require.Empty(t, toasts)
			}

			// Terminating a stream that never transcoded must not shut down the client's transcode session
			s.Terminate()
			if tt.requester != nil {
				require.Empty(t, tt.requester.preloaded)
				require.Empty(t, tt.requester.shutdowns)
			}
		})
	}

	t.Run("a terminated stream doesn't request a transcode", func(t *testing.T) {
		requester := &fakeTranscodeRequester{}
		s := newTranscodeTestStream(requester, testSourceUrl)
		s.Terminate()

		s.useAudioTranscode(directPlaybackInfo(), metadataWithAudio("A_AC3"))

		require.Empty(t, requester.requested)
		require.Empty(t, requester.shutdowns)
	})

	t.Run("terminated while requesting shuts the transcode down", func(t *testing.T) {
		requester := &fakeTranscodeRequester{}
		s := newTranscodeTestStream(requester, testSourceUrl)
		requester.onRequest = s.Terminate
		info := directPlaybackInfo()
		want := *info

		s.useAudioTranscode(info, metadataWithAudio("A_AC3"))

		require.Equal(t, []string{"client-1"}, requester.shutdowns)
		require.Empty(t, requester.preloaded)
		require.Equal(t, want, *info)
	})
}

func TestTorrentStreamStopsTranscode(t *testing.T) {
	t.Run("terminate shuts the transcode down once", func(t *testing.T) {
		requester := &fakeTranscodeRequester{}
		s := newTranscodeTestStream(requester, testSourceUrl)
		s.useAudioTranscode(directPlaybackInfo(), metadataWithAudio("A_DTS"))

		s.Terminate()
		s.Terminate()

		require.Equal(t, []string{"client-1"}, requester.shutdowns)
	})

	t.Run("a stream error shuts the transcode down", func(t *testing.T) {
		requester := &fakeTranscodeRequester{}
		s := newTranscodeTestStream(requester, testSourceUrl)
		s.useAudioTranscode(directPlaybackInfo(), metadataWithAudio("A_AC3"))

		var stream Stream = s
		stream.StreamError(errors.New("decode failed"))

		require.Equal(t, []string{"client-1"}, requester.shutdowns)
		require.Contains(t, recorder(s).playerEvents, string(nativeplayer.ServerEventError))
	})
}

func TestLoadStreamSkipsPlaybackOfTerminatedStream(t *testing.T) {
	s := newTranscodeTestStream(&fakeTranscodeRequester{}, testSourceUrl)
	// Content type and playback info are already loaded, so loading only reports progress to the player
	s.contentTypeOnce.Do(func() { s.contentType = "video/x-matroska" })
	s.playbackInfoOnce.Do(func() { s.playbackInfo = directPlaybackInfo() })

	rec := recorder(s)
	rec.onEvent = func(playerEvent string) {
		if len(rec.playerEvents) == 2 {
			// The player is closed while the stream's metadata loads
			s.Terminate()
		}
	}

	s.manager.loadStream(s)

	require.Equal(t, []string{string(nativeplayer.ServerEventOpenAndAwait), string(nativeplayer.ServerEventOpenAndAwait)}, rec.playerEvents)
}
