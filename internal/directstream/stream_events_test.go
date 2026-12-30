package directstream

import (
	"bytes"
	"os"
	"seanime/internal/events"
	"seanime/internal/library/anime"
	"seanime/internal/mkvparser"
	"seanime/internal/platforms/platform"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"seanime/internal/videocore"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// startPlayerEvents runs the manager's event loop and returns a function that sends it events as a browser would.
func startPlayerEvents(t *testing.T, m *Manager) (send func(eventType videocore.ClientEventType, payload any)) {
	t.Helper()
	ws := events.NewMockWSEventManager(m.Logger)
	router := videocore.NewClientRouter(ws, m.Logger)
	m.videoCore = videocore.New(videocore.NewVideoCoreOptions{WsEventManager: ws, Router: router, Logger: m.Logger})
	router.SetFallback(m.videoCore)
	m.videoCoreSubscriber = m.videoCore.Subscribe("directstream-test")
	m.listenToPlayerEvents()
	t.Cleanup(func() {
		m.videoCore.Unsubscribe("directstream-test")
		m.videoCore.Shutdown()
	})
	return func(eventType videocore.ClientEventType, payload any) {
		ws.MockSendClientEvent(&events.WebsocketClientEvent{
			ClientID: "client-1",
			Type:     events.VideoCoreEventType,
			Payload:  map[string]any{"clientId": "client-1", "type": eventType, "payload": payload},
		})
	}
}

func loadedPayload(playbackId string) map[string]any {
	return map[string]any{"state": videocore.PlaybackState{
		ClientId:     "client-1",
		PlayerType:   videocore.NativePlayer,
		PlaybackInfo: &videocore.VideoPlaybackInfo{Id: playbackId, Episode: &anime.Episode{}},
	}}
}

func terminatedPayload(playbackId string) map[string]any {
	return map[string]any{"id": playbackId, "clientId": "client-1", "playerType": "native"}
}

func requireStillRunning(t *testing.T, s *LocalFileStream) {
	t.Helper()
	require.Never(t, func() bool { return s.streamCtx.Err() != nil }, 150*time.Millisecond, 10*time.Millisecond)
}

func requireStopped(t *testing.T, s *LocalFileStream) {
	t.Helper()
	require.Eventually(t, func() bool {
		_, registered := s.manager.streams.Get("client-1")
		return s.streamCtx.Err() != nil && !registered
	}, 2*time.Second, 5*time.Millisecond)
}

func TestSwitchingStreamsKeepsTheNewStream(t *testing.T) {
	for _, tt := range []struct {
		name   string
		loaded bool
	}{{"while it loads", false}, {"once it is ready", true}} {
		t.Run(tt.name, func(t *testing.T) {
			s := newLocalFileTestStream(t, &fakeTranscodeRequester{}, "ep.mp4", hlsClient, TranscodeAsNeeded)
			send := startPlayerEvents(t, s.manager)
			send(videocore.PlayerEventVideoLoaded, loadedPayload("old"))
			if tt.loaded {
				s.manager.loadStream(s)
			} else {
				s.manager.streams.Set("client-1", s)
			}

			send(videocore.PlayerEventVideoError, map[string]any{"id": "old", "error": "decode failed"})
			send(videocore.PlayerEventVideoTerminated, terminatedPayload("old"))
			requireStillRunning(t, s)

			ownId := ""
			if tt.loaded {
				ownId = s.playbackInfo.ID
			}
			send(videocore.PlayerEventVideoTerminated, terminatedPayload(ownId))
			requireStopped(t, s)
		})
	}
}

func TestErrorOfTheCurrentStreamStopsIt(t *testing.T) {
	s := newLocalFileTestStream(t, &fakeTranscodeRequester{}, "ep.mp4", hlsClient, TranscodeAsNeeded)
	send := startPlayerEvents(t, s.manager)
	s.manager.loadStream(s)
	send(videocore.PlayerEventVideoLoaded, loadedPayload(s.playbackInfo.ID))

	send(videocore.PlayerEventVideoError, map[string]any{"id": s.playbackInfo.ID, "error": "decode failed"})
	requireStopped(t, s)
}

func TestLateEventsOfThePreviousStreamAreIgnored(t *testing.T) {
	for _, tt := range []struct {
		name   string
		loaded bool
	}{{"while the new one loads", false}, {"once the new one is ready", true}} {
		t.Run(tt.name, func(t *testing.T) {
			s := newLocalFileTestStream(t, &fakeTranscodeRequester{}, "ep.mp4", hlsClient, TranscodeAsNeeded)
			fakePlatform := testmocks.NewFakePlatformBuilder().Build()
			s.manager.platformRef = util.NewRef[platform.Platform](fakePlatform)
			s.manager.autoUpdateProgressFunc = func() bool { return true }
			s.episode = &anime.Episode{ProgressNumber: 2}
			send := startPlayerEvents(t, s.manager)
			send(videocore.PlayerEventVideoLoaded, loadedPayload("old"))
			if tt.loaded {
				s.manager.loadStream(s)
				// Reading the file would now fail, which stops the stream
				require.NoError(t, os.Remove(s.localFile.Path))
			} else {
				s.manager.streams.Set("client-1", s)
				// Sent by a page that was loaded before events had an ID
				send(videocore.PlayerEventVideoLoadedMetadata, map[string]any{"currentTime": 0, "duration": 100})
				send(videocore.PlayerEventVideoCompleted, map[string]any{"currentTime": 90, "duration": 100})
			}

			late := map[string]any{"id": "old", "currentTime": 90, "duration": 100}
			send(videocore.PlayerEventVideoLoadedMetadata, late)
			send(videocore.PlayerEventVideoCompleted, late)
			requireStillRunning(t, s)
			require.Empty(t, fakePlatform.UpdateEntryProgressCalls())

			if tt.loaded {
				current := map[string]any{"id": s.playbackInfo.ID, "currentTime": 90, "duration": 100}
				send(videocore.PlayerEventVideoCompleted, current)
				require.Eventually(t, func() bool { return len(fakePlatform.UpdateEntryProgressCalls()) == 1 }, 2*time.Second, 5*time.Millisecond)
				send(videocore.PlayerEventVideoLoadedMetadata, current)
				requireStopped(t, s)
			}
		})
	}
}

// blockingWriter blocks when it's sent a line containing match, until released.
type blockingWriter struct {
	match            string
	blocked, release chan struct{}
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.match) {
		close(w.blocked)
		<-w.release
	}
	return len(p), nil
}

func TestClosingThePlayerWhileASeekLooksForSubtitles(t *testing.T) {
	s := newLocalFileTestStream(t, &fakeTranscodeRequester{undecodable: "AC3"}, "ep.mkv", hlsClient, TranscodeAsNeeded)
	send := startPlayerEvents(t, s.manager)
	s.manager.loadStream(s)
	search := &blockingWriter{match: "Starting new subtitle stream", blocked: make(chan struct{}), release: make(chan struct{})}
	defer close(search.release)
	logger := zerolog.New(search)
	s.logger = &logger
	s.playbackInfo.MkvMetadata = &mkvparser.Metadata{Cues: []*mkvparser.CueInfo{{Time: 0, Position: 500}}}
	s.playbackInfo.MkvMetadataParser = mo.Some(mkvparser.NewMetadataParser(strings.NewReader(""), &logger))
	send(videocore.PlayerEventVideoLoaded, loadedPayload(s.playbackInfo.ID))

	send(videocore.PlayerEventVideoSeeked, map[string]any{"currentTime": 15, "duration": 100})
	<-search.blocked
	send(videocore.PlayerEventVideoTerminated, terminatedPayload(s.playbackInfo.ID))
	requireStopped(t, s)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSeekingAConvertedStreamSendsSubtitlesFromThere(t *testing.T) {
	for _, tt := range []struct {
		name      string
		requester *fakeTranscodeRequester
		want      bool
	}{
		{"converted", &fakeTranscodeRequester{undecodable: "AC3"}, true},
		{"direct", &fakeTranscodeRequester{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newLocalFileTestStream(t, tt.requester, "ep.mkv", hlsClient, TranscodeAsNeeded)
			send := startPlayerEvents(t, s.manager)
			s.manager.loadStream(s)
			var logs syncBuffer
			logger := zerolog.New(&logs)
			s.logger = &logger
			s.playbackInfo.MkvMetadata = &mkvparser.Metadata{Cues: []*mkvparser.CueInfo{
				{Time: 0, Position: 500}, {Time: uint64(10 * time.Second), Position: 1000},
			}}
			s.playbackInfo.MkvMetadataParser = mo.Some(mkvparser.NewMetadataParser(strings.NewReader(""), &logger))
			send(videocore.PlayerEventVideoLoaded, loadedPayload(s.playbackInfo.ID))

			send(videocore.PlayerEventVideoSeeked, map[string]any{"currentTime": 15, "duration": 100})

			startedThere := func() bool {
				return strings.Contains(logs.String(), `"offset":1000,"message":"directstream: Starting new subtitle stream"`)
			}
			if tt.want {
				require.Eventually(t, startedThere, 2*time.Second, 5*time.Millisecond)
			} else {
				require.Never(t, startedThere, 150*time.Millisecond, 10*time.Millisecond)
			}
			s.Terminate()
		})
	}
}

func TestSubtitleOffsetAt(t *testing.T) {
	ns := func(seconds int) uint64 { return uint64(time.Duration(seconds) * time.Second) }
	indexed := &mkvparser.Metadata{Duration: 100, Cues: []*mkvparser.CueInfo{
		{Time: 0, Position: 500}, {Time: ns(10), Position: 1000}, {Time: ns(20), Position: 2000},
	}}

	require.EqualValues(t, 0, subtitleOffsetAt(nil, 15, 10000))
	require.EqualValues(t, 0, subtitleOffsetAt(indexed, 0, 10000))
	require.EqualValues(t, 1000, subtitleOffsetAt(indexed, 15, 10000))
	require.EqualValues(t, 2000, subtitleOffsetAt(indexed, 20, 10000))
	require.EqualValues(t, 2500, subtitleOffsetAt(&mkvparser.Metadata{Duration: 100}, 25, 10000), "estimated without an index")
	require.EqualValues(t, 0, subtitleOffsetAt(&mkvparser.Metadata{}, 25, 10000), "unknown duration")
}
