package nativeplayer

import (
	"seanime/internal/library/anime"
	"seanime/internal/mkvparser"
)

type ServerEvent string

const (
	ServerEventOpenAndAwait  ServerEvent = "open-and-await"
	ServerEventAbortOpen     ServerEvent = "abort-open"
	ServerEventWatch         ServerEvent = "watch"
	ServerEventSubtitleEvent ServerEvent = "subtitle-event"
	ServerEventSetTracks     ServerEvent = "set-tracks"
	ServerEventError         ServerEvent = "error"
)

// OpenAndAwait opens the player and waits for the client to send the watch event.
func (p *NativePlayer) OpenAndAwait(clientId string, loadingState string) {
	p.videoCore.ClaimClient(clientId)
	p.sendPlayerEventTo(clientId, string(ServerEventOpenAndAwait), loadingState)
}

// AbortOpen closes the player
func (p *NativePlayer) AbortOpen(clientId string, reason string) {
	p.sendPlayerEventTo(clientId, string(ServerEventAbortOpen), reason)
}

// Watch sends the watch event to the client.
func (p *NativePlayer) Watch(clientId string, playbackInfo *PlaybackInfo) {
	p.videoCore.ClaimClient(clientId)
	p.sendPlayerEventTo(clientId, string(ServerEventWatch), playbackInfo, true)
}

// SubtitleEvent sends the subtitle event to the client.
func (p *NativePlayer) SubtitleEvent(clientId string, event *mkvparser.SubtitleEvent) {
	p.videoCore.RecordEvent(event)
	p.sendPlayerEventTo(clientId, string(ServerEventSubtitleEvent), event, true)
}

type SubtitleEventsPayload struct {
	Events       []*mkvparser.SubtitleEvent `json:"events"`
	PlaybackID   string                     `json:"playbackId"`
	GenerationID int64                      `json:"generationId"`
	SeekTime     float64                    `json:"seekTime"`
}

// SubtitleEvents sends multiple subtitle events to the client.
func (p *NativePlayer) SubtitleEvents(clientId string, events []*mkvparser.SubtitleEvent) {
	for _, event := range events {
		p.videoCore.RecordEvent(event)
	}
	p.sendPlayerEventTo(clientId, string(ServerEventSubtitleEvent), events, true)
}

// SetTracks sends the set tracks event to the client.
func (p *NativePlayer) SetTracks(clientId string, tracks []*mkvparser.TrackInfo) {
	p.sendPlayerEventTo(clientId, string(ServerEventSetTracks), tracks)
}

// Error stops the playback and displays an error message.
func (p *NativePlayer) Error(clientId string, err error) {
	p.LocalFileError(clientId, err, nil)
}

// LocalFileError is Error for a local file that failed before the client got its playback info,
// so that the client can offer another way to play it.
func (p *NativePlayer) LocalFileError(clientId string, err error, localFile *anime.LocalFile) {
	p.sendPlayerEventTo(clientId, string(ServerEventError), struct {
		Error     string           `json:"error"`
		LocalFile *anime.LocalFile `json:"localFile,omitempty"`
	}{
		Error:     err.Error(),
		LocalFile: localFile,
	})
	p.VideoCore().Reset()
}

// Stop terminates the videocore.VideoCore playback.
// It should only be called by a module.
func (p *NativePlayer) Stop() {
	p.logger.Debug().Msg("nativeplayer: Stopping playback, notifying subscribers")
	p.VideoCore().Terminate()
}
