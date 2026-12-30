package directstream

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"seanime/internal/api/anilist"
	hibiketorrent "seanime/internal/extension/hibike/torrent"
	"seanime/internal/library/anime"
	"seanime/internal/mkvparser"
	"seanime/internal/nativeplayer"
	httputil "seanime/internal/util/http"
	"seanime/internal/util/result"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/samber/mo"
)

////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Torrent
////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

var _ Stream = (*DebridStream)(nil)

// DebridStream is a stream that is a torrent.
type DebridStream struct {
	BaseStream
	streamUrl         string
	contentLength     int64
	filepath          string
	torrent           *hibiketorrent.AnimeTorrent
	streamReadyCh     chan struct{}        // Closed by the initiator when the stream is ready
	httpStream        *httputil.FileStream // Shared file-backed cache for multiple readers
	cacheMu           sync.RWMutex         // Protects httpStream access
	downloaderMu      sync.Mutex           // Protects downloader (set on the loadStream goroutine, read from Terminate)
	downloader        *DebridDownloader
	terminateDebridOn sync.Once // guards DebridStream-specific terminate body
}

func (s *DebridStream) Type() nativeplayer.StreamType {
	return nativeplayer.StreamTypeDebrid
}

func (s *DebridStream) LoadContentType() string {
	s.contentTypeOnce.Do(func() {
		s.cacheMu.RLock()
		if s.httpStream == nil {
			s.cacheMu.RUnlock()
			_ = s.initializeStream()
		} else {
			s.cacheMu.RUnlock()
		}

		info, ok := s.manager.FetchStreamInfo(s.streamUrl)
		if !ok {
			s.logger.Warn().Str("url", s.streamUrl).Msg("directstream(debrid): Failed to fetch stream info for content type")
			return
		}
		s.logger.Debug().Str("url", s.streamUrl).Str("contentType", info.ContentType).Int64("contentLength", info.ContentLength).Msg("directstream(debrid): Fetched content type and length")
		s.contentType = info.ContentType
		if s.contentType == "application/force-download" {
			s.contentType = "application/octet-stream"
		}
		s.contentLength = info.ContentLength
	})

	return s.contentType
}

// Close cleanup the HTTP cache and other resources
func (s *DebridStream) Close() error {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	s.logger.Debug().Msg("directstream(debrid): Closing HTTP cache")

	if s.httpStream != nil {
		if err := s.httpStream.Close(); err != nil {
			s.logger.Error().Err(err).Msg("directstream(debrid): Failed to close HTTP cache")
			return err
		}
		s.httpStream = nil
	}

	s.logger.Debug().Msg("directstream(debrid): HTTP cache closed successfully")

	return nil
}

// Terminate overrides BaseStream.Terminate to also clean up the HTTP cache and transcode session.
// The DebridStream-specific cleanup is guarded by its own sync.Once so concurrent Terminate()
// calls don't double-run ShutdownTranscodeStream or Close. BaseStream.Terminate is separately
// guarded by its own terminateOnce.
func (s *DebridStream) Terminate() {
	s.terminateDebridOn.Do(func() {
		// Clean up background downloader (Cleanup is idempotent via its own sync.Once).
		s.downloaderMu.Lock()
		hadDownloader := s.downloader != nil
		s.downloaderMu.Unlock()
		if hadDownloader {
			ReleaseDebridDownloader(s.streamUrl)
		}
		// Clean up transcode session for this client
		if s.manager.transcodeRequester != nil {
			s.manager.transcodeRequester.ShutdownTranscodeStream(s.clientId)
		}
		// Clean up HTTP cache
		if err := s.Close(); err != nil {
			s.logger.Error().Err(err).Msg("directstream(debrid): Failed to clean up HTTP cache during termination")
		}
	})

	// Call the base implementation
	s.BaseStream.Terminate()
}

func (s *DebridStream) LoadPlaybackInfo() (ret *nativeplayer.PlaybackInfo, err error) {
	s.playbackInfoOnce.Do(func() {
		if s.streamUrl == "" {
			ret = &nativeplayer.PlaybackInfo{}
			err = fmt.Errorf("stream url is not set")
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

		contentType := s.LoadContentType()

		playbackInfo := nativeplayer.PlaybackInfo{
			ID:                id,
			StreamType:        s.Type(),
			StreamPath:        s.filepath,
			MimeType:          contentType,
			StreamUrl:         "{{SERVER_URL}}/api/v1/directstream/stream?id=" + id + "&clientId=" + s.clientId + s.manager.GetHMACTokenQueryParam("/api/v1/directstream/stream", "&"),
			ContentLength:     s.contentLength, // loaded by LoadContentType
			MkvMetadata:       nil,
			MkvMetadataParser: mo.None[*mkvparser.MetadataParser](),
			Episode:           s.episode,
			Media:             s.media,
			EntryListData:     entryListData,
		}

		// If the content type is an EBML content type, we can create a metadata parser
		// Note: We'll assume everything that comes from debrid is an EBML file
		if isEbmlContent(s.LoadContentType()) || s.LoadContentType() == "application/octet-stream" || s.LoadContentType() == "application/force-download" {
			reader, err := httputil.NewHttpReadSeekerFromURL(s.streamUrl)
			if err != nil {
				err = fmt.Errorf("failed to create reader for stream url: %w", err)
				s.logger.Error().Err(err).Msg("directstream(debrid): Failed to create reader for stream url")
				s.playbackInfoErr = err
				return
			}
			defer reader.Close() // Close this specific reader instance

			_, _ = reader.Seek(0, io.SeekStart)
			s.logger.Trace().Msgf(
				"directstream(debrid): Loading metadata for stream url: %s",
				s.streamUrl,
			)

			parser := mkvparser.NewMetadataParser(reader, s.logger)
			parseCtx, cancel := context.WithTimeout(context.Background(), mkvparser.DefaultParseTimeout)
			defer cancel()
			metadata := parser.GetMetadata(parseCtx)
			if metadata.Error != nil {
				err = fmt.Errorf("failed to get metadata: %w", metadata.Error)
				s.logger.Error().Err(metadata.Error).Msg("directstream(debrid): Failed to get metadata")
				s.playbackInfoErr = err
				return
			}

			playbackInfo.MkvMetadata = metadata
			playbackInfo.MkvMetadataParser = mo.Some(parser)

			// Browsers can't play MKV containers or unsupported audio codecs directly.
			// Route through the HLS transcoder which remuxes to MPEG-TS segments.
			if s.manager.transcodeRequester != nil {
				needsTranscode := s.needsAudioTranscode(metadata)
				isMkv := isEbmlContent(contentType) || contentType == "application/octet-stream" || contentType == "application/force-download"

				if needsTranscode || isMkv {
					reason := "MKV container"
					if needsTranscode {
						reason = "unsupported audio codec"
					}
					s.logger.Info().Str("reason", reason).Msg("directstream(debrid): Using HLS transcode")
					if tErr := s.manager.transcodeRequester.RequestTranscodeStream(s.streamUrl, s.clientId, false); tErr != nil {
						s.logger.Warn().Err(tErr).Msg("directstream(debrid): Failed to request transcode, falling back to direct stream")
					} else {
						// Preload the first segments so they're ready when the player starts
						s.manager.transcodeRequester.PreloadFirstSegments(s.streamUrl, s.clientId)
						playbackInfo.StreamUrl = "{{SERVER_URL}}/api/v1/mediastream/transcode/master.m3u8?clientId=" + s.clientId
						playbackInfo.MimeType = "application/x-mpegURL"
						// Start background download for local file switchover
						s.startBackgroundDownload()

						// Start subtitle extraction from the remote URL immediately.
						// It may fail partway through if the CDN doesn't support range requests,
						// but we'll get partial subtitles. Once the background download completes,
						// subtitle extraction restarts from the local file for full coverage.
						go func() {
							subReader, subErr := httputil.NewHttpReadSeekerFromURL(s.streamUrl)
							if subErr != nil {
								s.logger.Warn().Err(subErr).Msg("directstream(debrid): Failed to create subtitle reader for transcode path")
								return
							}
							s.StartSubtitleStream(s, s.streamCtx, subReader, 0)
						}()
					}
				}
			}
		}

		s.playbackInfo = &playbackInfo
	})

	return s.playbackInfo, s.playbackInfoErr
}

func (s *DebridStream) GetAttachmentByName(filename string) (*mkvparser.AttachmentInfo, bool) {
	return getAttachmentByName(s.streamCtx, s, filename)
}

var videoProxyClient = &http.Client{
	Transport: &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   false, // Fixes issues on Linux
	},
	Timeout: 60 * time.Second,
}

// needsAudioTranscode checks if the MKV metadata contains audio codecs that browsers can't decode.
func (s *DebridStream) needsAudioTranscode(metadata *mkvparser.Metadata) bool {
	if metadata == nil {
		return false
	}
	unsupportedCodecs := []string{"A_AC3", "A_EAC3", "A_DTS", "A_TRUEHD", "A_MLP", "A_DTS/EXPRESS", "A_DTS/LOSSLESS"}
	for _, track := range metadata.Tracks {
		if track.Type == mkvparser.TrackTypeAudio {
			for _, codec := range unsupportedCodecs {
				if strings.EqualFold(track.CodecID, codec) {
					s.logger.Debug().Str("codecID", track.CodecID).Msg("directstream(debrid): Detected unsupported audio codec")
					return true
				}
			}
		}
	}
	return false
}

// startBackgroundDownload begins downloading the debrid file to local storage
// (deduplicated across clients streaming the same URL). Switchover to the
// local file happens only on full completion: an early switch let ffmpeg
// heads outrun the partial file, hit EOF, and get permanently cached as a
// truncated segment — worse than waiting for the download to finish, which
// estimated keyframes already make tolerable for seeking.
func (s *DebridStream) startBackgroundDownload() {
	if s.manager.transcodeRequester == nil {
		return
	}

	downloadDir := s.manager.transcodeRequester.GetTranscodeDir()
	if downloadDir == "" {
		return
	}

	hashBytes := sha1.Sum([]byte(s.streamUrl))
	hash := hex.EncodeToString(hashBytes[:])

	d, started := AcquireDebridDownloader(s.streamUrl, hash, downloadDir, s.contentLength, s.logger, s.streamCtx)
	if !started {
		s.logger.Info().Int64("size", s.contentLength).Msg("directstream(debrid): File exceeds download cap, using remote-only with estimated keyframes")
		return
	}

	s.downloaderMu.Lock()
	s.downloader = d
	s.downloaderMu.Unlock()

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.streamCtx.Done():
				return
			case <-ticker.C:
				if d.IsComplete() {
					s.manager.transcodeRequester.NotifyDownloadComplete(s.streamUrl, d.FilePath(), 0)
					s.logger.Info().Msg("directstream(debrid): Background download complete, switched to local file")

					// Start subtitle extraction from the local file
					go func() {
						f, err := os.Open(d.FilePath())
						if err != nil {
							s.logger.Warn().Err(err).Msg("directstream(debrid): Failed to open local file for subtitle extraction")
							return
						}
						s.StartSubtitleStream(s, s.streamCtx, f, 0)
					}()
					return
				}
				if d.Error() != nil {
					s.logger.Warn().Err(d.Error()).Msg("directstream(debrid): Background download failed, continuing with remote stream")
					return
				}
				s.logger.Debug().Msgf("directstream(debrid): Download progress: %.1f%%", d.Progress()*100)
			}
		}
	}()
}

func (s *DebridStream) GetStreamHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		if s.streamUrl == "" {
			s.logger.Error().Msg("directstream(debrid): No URL to stream")
			http.Error(w, "No URL to stream", http.StatusNotFound)
			return
		}

		if r.Method == http.MethodHead {
			s.logger.Trace().Msg("directstream(debrid): Handling HEAD request")

			fileSize := s.contentLength
			w.Header().Set("Content-Length", fmt.Sprintf("%d", fileSize))
			w.Header().Set("Content-Type", s.LoadContentType())
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusOK)
			return
		}

		rangeHeader := r.Header.Get("Range")

		if err := s.initializeStream(); err != nil {
			s.logger.Error().Err(err).Msg("directstream(debrid): Failed to initialize FileStream")
			http.Error(w, "Failed to initialize FileStream", http.StatusInternalServerError)
			return
		}

		reader, err := s.getReader()
		if err != nil {
			s.logger.Error().Err(err).Msg("directstream(debrid): Failed to create reader for stream url")
			http.Error(w, "Failed to create reader for stream url", http.StatusInternalServerError)
			return
		}

		if isThumbnailRequest(r) {
			ra, ok := handleRange(w, r, reader, s.filename, s.contentLength)
			if !ok {
				return
			}
			serveContentRange(w, r, r.Context(), reader, s.filename, s.contentLength, s.contentType, ra)
			return
		}

		ra, ok := handleRange(w, r, reader, s.filename, s.contentLength)
		if !ok {
			return
		}

		if _, ok := s.playbackInfo.MkvMetadataParser.Get(); ok {
			subReader, err := s.getReader()
			if err != nil {
				s.logger.Error().Err(err).Msg("directstream(debrid): Failed to create subtitle reader for stream url")
				http.Error(w, "Failed to create subtitle reader for stream url", http.StatusInternalServerError)
				return
			}
			if ra.Start < s.contentLength-1024*1024 {
				go s.StartSubtitleStreamP(s, s.streamCtx, subReader, ra.Start, 0)
			}
		}

		req, err := http.NewRequest(http.MethodGet, s.streamUrl, nil)
		if err != nil {
			http.Error(w, "Failed to create request", http.StatusInternalServerError)
			return
		}

		req.Header.Set("Accept", "*/*")
		req.Header.Set("Range", rangeHeader)

		// Forward a curated subset of the client's headers to the debrid CDN.
		// We deliberately skip:
		//   - Range: already set above from our computed window
		//   - Host / Connection / Keep-Alive / Transfer-Encoding / Upgrade: hop-by-hop or set by Go's http client
		//   - Cookie / Authorization: debrid URLs are pre-signed, client cookies leak to the CDN
		for key, values := range r.Header {
			switch http.CanonicalHeaderKey(key) {
			case "Range", "Host", "Connection", "Keep-Alive", "Transfer-Encoding", "Upgrade", "Cookie", "Authorization", "Proxy-Authorization":
				continue
			}
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}

		resp, err := videoProxyClient.Do(req)
		if err != nil {
			http.Error(w, "Failed to proxy request", http.StatusInternalServerError)
			return
		}
		defer resp.Body.Close()

		// Copy response headers
		for key, values := range resp.Header {
			for _, value := range values {
				w.Header().Set(key, value)
			}
		}

		w.Header().Set("Content-Type", s.LoadContentType()) // overwrite the type
		w.WriteHeader(resp.StatusCode)

		_ = s.writeAndFlushToCache(resp.Body, w, ra.Start)
	})
}


type PlayDebridStreamOptions struct {
	StreamUrl    string
	MediaId      int
	AnidbEpisode string // Anizip episode
	Media        *anilist.BaseAnime
	Torrent      *hibiketorrent.AnimeTorrent // Selected torrent
	FileId       string                      // File ID or index
	UserAgent    string
	ClientId     string
	AutoSelect   bool
}

// PlayDebridStream is used by a module to load a new debrid stream.
func (m *Manager) PlayDebridStream(ctx context.Context, filepath string, opts PlayDebridStreamOptions) error {
	m.playbackMu.Lock()
	defer m.playbackMu.Unlock()

	episodeCollection, err := anime.NewEpisodeCollection(ctx, anime.NewEpisodeCollectionOptions{
		AnimeMetadata:       nil,
		Media:               opts.Media,
		MetadataProviderRef: m.metadataProviderRef,
		Logger:              m.Logger,
	})
	if err != nil {
		return fmt.Errorf("cannot play local file, could not create episode collection: %w", err)
	}

	episode, ok := episodeCollection.EpisodeToStream(opts.AnidbEpisode)
	if !ok {
		return fmt.Errorf("cannot play debrid stream, could not find episode: %s", opts.AnidbEpisode)
	}

	stream := &DebridStream{
		streamUrl: opts.StreamUrl,
		torrent:   opts.Torrent,
		filepath:  filepath,
		BaseStream: BaseStream{
			manager:               m,
			logger:                m.Logger,
			clientId:              opts.ClientId,
			media:                 opts.Media,
			filename:              "",
			episode:               episode,
			episodeCollection:     episodeCollection,
			subtitleEventCache:    result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		},
		streamReadyCh: make(chan struct{}),
	}

	go func() {
		m.loadStream(stream)
	}()

	return nil
}

// PlayDebridStreamDirect plays a debrid stream URL through the native player without anime metadata.
// Used by the torrent list play button.
func (m *Manager) PlayDebridStreamDirect(clientId string, streamUrl string, title string) error {
	m.playbackMu.Lock()
	defer m.playbackMu.Unlock()

	// Create minimal stub media and episode
	stubMedia := &anilist.BaseAnime{
		ID: 0,
	}

	stubEpisode := &anime.Episode{
		Type:           anime.LocalFileTypeMain,
		DisplayTitle:   title,
		EpisodeTitle:   "",
		EpisodeNumber:  1,
		ProgressNumber: 1,
		AniDBEpisode:   "1",
	}

	stubCollection := &anime.EpisodeCollection{
		Episodes: []*anime.Episode{stubEpisode},
	}

	stream := &DebridStream{
		streamUrl: streamUrl,
		filepath:  title,
		BaseStream: BaseStream{
			manager:              m,
			logger:               m.Logger,
			clientId:             clientId,
			media:                stubMedia,
			filename:             title,
			episode:              stubEpisode,
			episodeCollection:    stubCollection,
			subtitleEventCache:   result.NewMap[string, *mkvparser.SubtitleEvent](),
			activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		},
		streamReadyCh: make(chan struct{}),
	}

	go func() {
		m.loadStream(stream)
	}()

	return nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// initializeStream creates the HTTP cache for this stream if it doesn't exist
func (s *DebridStream) initializeStream() error {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()

	if s.httpStream != nil {
		return nil // Already initialized
	}

	if s.streamUrl == "" {
		return fmt.Errorf("stream URL is not set")
	}

	// Get content length first
	if s.contentLength == 0 {
		info, ok := s.manager.FetchStreamInfo(s.streamUrl)
		if !ok {
			return fmt.Errorf("failed to fetch stream info")
		}
		s.contentLength = info.ContentLength
	}

	s.logger.Debug().Msgf("directstream(debrid): Initializing FileStream for stream URL: %s", s.streamUrl)

	// Create a file-backed stream with the known content length
	cache, err := httputil.NewFileStream(s.streamCtx, s.logger, s.contentLength)
	if err != nil {
		return fmt.Errorf("failed to create FileStream: %w", err)
	}

	s.httpStream = cache

	s.logger.Debug().Msgf("directstream(debrid): FileStream initialized")

	return nil
}

func (s *DebridStream) getReader() (io.ReadSeekCloser, error) {
	if err := s.initializeStream(); err != nil {
		return nil, err
	}

	s.cacheMu.RLock()
	defer s.cacheMu.RUnlock()

	if s.httpStream == nil {
		return nil, fmt.Errorf("FileStream not initialized")
	}

	return s.httpStream.NewReader()
}

// writeAndFlushToCache writes src into the shared FileStream cache and flushes it to w,
// starting at fileOffset. Guarded by cacheMu (like getReader) since Close() - triggered by
// Terminate on a rapid episode switch - can nil out httpStream concurrently with an in-flight
// request here; a direct s.httpStream.WriteAndFlush(...) call would panic in that case.
func (s *DebridStream) writeAndFlushToCache(src io.Reader, w http.ResponseWriter, fileOffset int64) error {
	s.cacheMu.RLock()
	defer s.cacheMu.RUnlock()

	if s.httpStream == nil {
		return fmt.Errorf("FileStream not initialized")
	}

	return s.httpStream.WriteAndFlush(src, w, fileOffset)
}
