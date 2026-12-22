package directstream

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"seanime/internal/api/anilist"
	"seanime/internal/events"
	"seanime/internal/library/anime"
	"seanime/internal/mkvparser"
	"seanime/internal/nativeplayer"
	"seanime/internal/util/result"
	"seanime/internal/util/torrentutil"
	"sync/atomic"

	"github.com/anacrolix/torrent"
	"github.com/google/uuid"
	"github.com/samber/mo"
)

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Torrent
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

var _ Stream = (*TorrentStream)(nil)

// TorrentStream is a stream that is a torrent.
type TorrentStream struct {
	BaseStream
	torrent       *torrent.Torrent
	file          *torrent.File
	onTerminate   func()
	streamReadyCh chan struct{} // Closed by the initiator when the stream is ready
	// transcodeSourceUrl is where the transcoder reads the file from, empty if it can't
	transcodeSourceUrl string
	audioSupport       ClientAudioSupport
	isTranscoding      atomic.Bool
}

func (s *TorrentStream) Type() nativeplayer.StreamType {
	return nativeplayer.StreamTypeTorrent
}

func (s *TorrentStream) LoadContentType() string {
	s.contentTypeOnce.Do(func() {
		r := s.file.NewReader()
		defer r.Close()
		s.contentType = ContentTypeFromPath(s.file.DisplayPath(), r)
	})

	return s.contentType
}

func (s *TorrentStream) LoadPlaybackInfo() (ret *nativeplayer.PlaybackInfo, err error) {
	s.playbackInfoOnce.Do(func() {
		if s.file == nil || s.torrent == nil {
			ret = &nativeplayer.PlaybackInfo{}
			err = fmt.Errorf("torrent is not set")
			s.playbackInfoErr = err
			return
		}

		id := uuid.New().String()

		var entryListData *anime.EntryListData
		if animeCollection := s.manager.animeCollection.Load(); animeCollection != nil {
			if listEntry, ok := animeCollection.GetListEntryFromAnimeId(s.media.ID); ok {
				entryListData = anime.NewEntryListData(listEntry)
			}
		}

		playbackInfo := nativeplayer.PlaybackInfo{
			ID:                id,
			StreamType:        s.Type(),
			StreamPath:        s.file.Path(),
			MimeType:          s.LoadContentType(),
			StreamUrl:         "{{SERVER_URL}}/api/v1/directstream/stream?id=" + id + "&clientId=" + s.clientId + s.manager.GetHMACTokenQueryParam("/api/v1/directstream/stream", "&"),
			ContentLength:     s.file.Length(),
			MkvMetadata:       nil,
			MkvMetadataParser: mo.None[*mkvparser.MetadataParser](),
			Episode:           s.episode,
			Media:             s.media,
			EntryListData:     entryListData,
		}

		// If the content type is an EBML content type, we can create a metadata parser
		if isEbmlContent(s.LoadContentType()) {
			reader := torrentutil.NewReadSeeker(s.torrent, s.file, s.logger)
			parser := mkvparser.NewMetadataParser(reader, s.logger)
			parseCtx, cancel := context.WithTimeout(context.Background(), mkvparser.DefaultParseTimeout)
			defer cancel()
			metadata := parser.GetMetadata(parseCtx)
			if metadata.Error != nil {
				err = fmt.Errorf("failed to get metadata: %w", metadata.Error)
				s.logger.Error().Err(metadata.Error).Msg("directstream(torrent): Failed to get metadata")
				s.playbackInfoErr = err
				return
			}

			// Add subtitle tracks from subtitle files in the torrent
			s.AppendSubtitleFile(s.torrent, s.file, metadata)

			playbackInfo.MkvMetadata = metadata
			playbackInfo.MkvMetadataParser = mo.Some(parser)

			s.useAudioTranscode(&playbackInfo, metadata)
		}

		s.playbackInfo = &playbackInfo
	})

	return s.playbackInfo, s.playbackInfoErr
}

const enableTranscodingHint = "Enable transcoding in the media streaming settings to convert it, or play the episode externally."

// useAudioTranscode sends the stream through the HLS transcoder when the client can't decode its audio.
// It leaves the direct stream when there is no need or the audio can't be converted.
func (s *TorrentStream) useAudioTranscode(playbackInfo *nativeplayer.PlaybackInfo, metadata *mkvparser.Metadata) {
	codec, undecodable := undecodableAudioCodec(metadata, s.audioSupport)
	if !undecodable {
		return
	}
	if !s.audioSupport.CanPlayHls {
		s.warnSilentAudio(codec, "This browser can't play converted video, so play the episode externally.")
		return
	}
	if s.manager.transcodeRequester == nil {
		s.warnSilentAudio(codec, enableTranscodingHint)
		return
	}
	if s.transcodeSourceUrl == "" {
		s.logger.Warn().Str("codec", codec).Msg("directstream(torrent): No address for the transcoder to read the file from")
		s.warnSilentAudio(codec, "Play the episode externally to hear it.")
		return
	}
	if s.terminated() {
		return
	}

	s.logger.Info().Str("codec", codec).Msg("directstream(torrent): The client can't decode the audio, using HLS transcode")
	if err := s.manager.transcodeRequester.RequestTranscodeStream(s.transcodeSourceUrl, s.clientId); err != nil {
		s.logger.Warn().Err(err).Msg("directstream(torrent): Failed to request transcode, falling back to direct stream")
		s.warnSilentAudio(codec, enableTranscodingHint)
		return
	}
	s.isTranscoding.Store(true)
	if s.terminated() {
		// Terminated while the transcode was being requested
		s.stopTranscode()
		return
	}
	s.manager.transcodeRequester.PreloadFirstSegments(s.transcodeSourceUrl, s.clientId)

	playbackInfo.StreamUrl = "{{SERVER_URL}}/api/v1/mediastream/transcode/master.m3u8?clientId=" + s.clientId
	playbackInfo.MimeType = "application/x-mpegURL"
}

func (s *TorrentStream) GetAttachmentByName(filename string) (*mkvparser.AttachmentInfo, bool) {
	return getAttachmentByName(s.streamCtx, s, filename)
}

func (s *TorrentStream) GetStreamHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		//s.logger.Trace().Str("range", r.Header.Get("Range")).Str("method", r.Method).Msg("directstream(torrent): Stream endpoint hit")

		if s.file == nil || s.torrent == nil {
			s.logger.Error().Msg("directstream(torrent): No torrent to stream")
			http.Error(w, "No torrent to stream", http.StatusNotFound)
			return
		}

		size := s.file.Length()
		contentType := s.LoadContentType()
		name := s.file.DisplayPath()

		// Handle HEAD requests explicitly to provide file size information
		if r.Method == http.MethodHead {
			s.logger.Trace().Msg("directstream(torrent): Handling HEAD request")
			// Set the content length from torrent file
			w.Header().Set("Content-Length", fmt.Sprintf("%d", size))
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=\"%s\"", name))
			w.WriteHeader(http.StatusOK)
			return
		}

		if isThumbnailRequest(r) {
			reader := s.file.NewReader()
			ra, ok := handleRange(w, r, reader, name, size)
			if !ok {
				return
			}
			serveContentRange(w, r, r.Context(), reader, name, size, contentType, ra)
			return
		}

		s.logger.Trace().Str("file", name).Msg("directstream(torrent): New reader")
		tr := torrentutil.NewReadSeeker(s.torrent, s.file, s.logger)
		defer func() {
			s.logger.Trace().Msg("directstream(torrent): Closing reader")
			_ = tr.Close()
		}()

		ra, ok := handleRange(w, r, tr, name, size)
		if !ok {
			return
		}

		go func() {
			if _, ok := s.playbackInfo.MkvMetadataParser.Get(); ok {
				// Start a subtitle stream from the current position
				subReader := s.file.NewReader()
				subReader.SetResponsive()
				s.StartSubtitleStream(s, s.streamCtx, subReader, ra.Start)
			}
		}()

		serveContentRange(w, r, s.streamCtx, tr, name, size, s.LoadContentType(), ra)
	})
}

// Terminate overrides BaseStream.Terminate to also terminate the torrent stream.
func (s *TorrentStream) Terminate() {
	s.onTerminate()

	// Call the base implementation
	s.BaseStream.Terminate()

	// After the base cancels the stream context, so a transcode starting concurrently sees one or the other
	s.stopTranscode()
}

// StreamError overrides BaseStream.StreamError, whose Terminate is the base one, to also stop the transcode.
func (s *TorrentStream) StreamError(err error) {
	s.BaseStream.StreamError(err)
	s.stopTranscode()
}

func (s *TorrentStream) terminated() bool {
	return s.streamCtx != nil && s.streamCtx.Err() != nil
}

// warnSilentAudio tells the user why the video will play without sound, and what to do about it.
func (s *TorrentStream) warnSilentAudio(codec string, hint string) {
	if s.manager.wsEventManager == nil {
		return
	}
	s.manager.wsEventManager.SendEventTo(s.clientId, events.WarningToast, fmt.Sprintf(
		"This file's audio (%s) can't play in this browser, so the video will have no sound. %s", codec, hint))
}

func (s *TorrentStream) stopTranscode() {
	if s.isTranscoding.CompareAndSwap(true, false) {
		s.manager.transcodeRequester.ShutdownTranscodeStream(s.clientId)
	}
}

type PlayTorrentStreamOptions struct {
	ClientId      string
	EpisodeNumber int
	AnidbEpisode  string
	Media         *anilist.BaseAnime
	Torrent       *torrent.Torrent
	File          *torrent.File
	OnTerminate   func()
	// TranscodeSourceUrl is a URL the server itself can read the file from, used to transcode audio the client can't decode
	TranscodeSourceUrl string
	// AudioSupport is what the client reported it can play, nil if it didn't report it
	AudioSupport *ClientAudioSupport
}

// PlayTorrentStream is used by a module to load a new torrent stream.
func (m *Manager) PlayTorrentStream(ctx context.Context, opts PlayTorrentStreamOptions) (chan struct{}, error) {
	m.playbackMu.Lock()
	defer m.playbackMu.Unlock()

	episodeCollection, err := anime.NewEpisodeCollection(ctx, anime.NewEpisodeCollectionOptions{
		AnimeMetadata:       nil,
		Media:               opts.Media,
		MetadataProviderRef: m.metadataProviderRef,
		Logger:              m.Logger,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot play local file, could not create episode collection: %w", err)
	}

	episode, ok := episodeCollection.EpisodeToStream(opts.AnidbEpisode)
	if !ok {
		return nil, fmt.Errorf("cannot play torrent stream, could not find episode: %s", opts.AnidbEpisode)
	}

	stream := &TorrentStream{
		torrent:            opts.Torrent,
		file:               opts.File,
		onTerminate:        opts.OnTerminate,
		transcodeSourceUrl: opts.TranscodeSourceUrl,
		audioSupport:       assumedBrowserAudioSupport,
		BaseStream: BaseStream{
			manager:               m,
			logger:                m.Logger,
			clientId:              opts.ClientId,
			media:                 opts.Media,
			filename:              filepath.Base(opts.File.DisplayPath()),
			episode:               episode,
			episodeCollection:     episodeCollection,
			subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		},
		streamReadyCh: make(chan struct{}),
	}
	if opts.AudioSupport != nil {
		stream.audioSupport = *opts.AudioSupport
	}

	go func() {
		<-stream.streamReadyCh
		m.loadStream(stream)
	}()

	return stream.streamReadyCh, nil
}

// AppendSubtitleFile finds the subtitle file for the torrent and appends it as a track to the metadata
//   - If there's only one subtitle file, use it
//   - If there are multiple subtitle files, use the one that matches the name of the selected torrent file
//   - If there are no subtitle files, do nothing
//
// If the subtitle file is not ASS/SSA, it will be converted to ASS/SSA.
func (s *TorrentStream) AppendSubtitleFile(t *torrent.Torrent, file *torrent.File, metadata *mkvparser.Metadata) {

}
