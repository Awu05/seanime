package directstream

import (
	"seanime/internal/events"
	"seanime/internal/nativeplayer"
)

// startTranscode points the player at an HLS transcode of source, a file path or a URL the server can read.
// reencodeVideo is for clients that can't decode the video codec, otherwise the video may be copied as is.
// It leaves playbackInfo as is when it fails or the stream was terminated.
// Streams that call it must call stopTranscode when they end.
func (s *BaseStream) startTranscode(playbackInfo *nativeplayer.PlaybackInfo, source string, reencodeVideo bool) error {
	if s.terminated() {
		return nil
	}
	if err := s.manager.transcodeRequester.RequestTranscodeStream(source, s.clientId, reencodeVideo); err != nil {
		return err
	}
	s.isTranscoding.Store(true)
	if s.terminated() {
		// Terminated while the transcode was being requested
		s.stopTranscode()
		return nil
	}
	s.manager.transcodeRequester.PreloadFirstSegments(source, s.clientId)

	playbackInfo.StreamUrl = "{{SERVER_URL}}/api/v1/mediastream/transcode/master.m3u8?clientId=" + s.clientId +
		s.manager.GetHMACTokenQueryParam("/api/v1/mediastream/transcode", "&")
	playbackInfo.MimeType = "application/x-mpegURL"
	return nil
}

func (s *BaseStream) stopTranscode() {
	if s.isTranscoding.CompareAndSwap(true, false) {
		s.manager.transcodeRequester.ShutdownTranscodeStream(s.clientId)
	}
}

func (s *BaseStream) terminated() bool {
	return s.streamCtx != nil && s.streamCtx.Err() != nil
}

func (s *BaseStream) warnClient(message string) {
	if s.manager.wsEventManager != nil {
		s.manager.wsEventManager.SendEventTo(s.clientId, events.WarningToast, message)
	}
}
