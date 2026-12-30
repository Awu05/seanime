package mediastream

import (
	"errors"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/mediastream/optimizer"
	"seanime/internal/mediastream/transcoder"
	"seanime/internal/mediastream/videofile"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"sync"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type (
	Repository struct {
		transcoder         mo.Option[*transcoder.Transcoder]
		optimizer          *optimizer.Optimizer
		settings           mo.Option[*models.MediastreamSettings]
		playbackManager    *PlaybackManager
		mediaInfoExtractor *videofile.MediaInfoExtractor
		logger             *zerolog.Logger
		wsEventManager     events.WSEventManagerInterface
		fileCacher         *filecache.Cacher
		initMu        sync.Mutex // Protects transcoder initialization only
		settingsDirty bool       // True when settings changed while sessions are active
		cacheDir      string     // where attachments are stored
		transcodeDir       string // where stream segments are stored
	}

	NewRepositoryOptions struct {
		Logger         *zerolog.Logger
		WSEventManager events.WSEventManagerInterface
		FileCacher     *filecache.Cacher
	}
)

func NewRepository(opts *NewRepositoryOptions) *Repository {
	ret := &Repository{
		logger: opts.Logger,
		optimizer: optimizer.NewOptimizer(&optimizer.NewOptimizerOptions{
			Logger:         opts.Logger,
			WSEventManager: opts.WSEventManager,
		}),
		settings:           mo.None[*models.MediastreamSettings](),
		transcoder:         mo.None[*transcoder.Transcoder](),
		wsEventManager:     opts.WSEventManager,
		fileCacher:         opts.FileCacher,
		mediaInfoExtractor: videofile.NewMediaInfoExtractor(opts.FileCacher, opts.Logger),
	}
	ret.playbackManager = NewPlaybackManager(ret)

	return ret
}

func (r *Repository) IsInitialized() bool {
	return r.settings.IsPresent()
}

// HasMediaContainer reports whether a file has been loaded for clientId.
func (r *Repository) HasMediaContainer(clientId string) bool {
	if r == nil || r.playbackManager == nil {
		return false
	}
	_, ok := r.playbackManager.GetMediaContainer(clientId)
	return ok
}

func (r *Repository) OnCleanup() {
	r.ShutdownAllTranscode()
}

func (r *Repository) InitializeModules(settings *models.MediastreamSettings, cacheDir string, transcodeDir string) {
	if settings == nil {
		r.logger.Error().Msg("mediastream: Settings not present")
		return
	}
	// Create the temp directory
	err := os.MkdirAll(transcodeDir, 0755)
	if err != nil {
		r.logger.Error().Err(err).Msg("mediastream: Failed to create transcode directory")
	}

	if settings.FfmpegPath == "" {
		settings.FfmpegPath = "ffmpeg"
	}

	if settings.FfprobePath == "" {
		settings.FfprobePath = "ffprobe"
	}

	// Set the settings
	r.settings = mo.Some[*models.MediastreamSettings](settings)

	r.cacheDir = cacheDir
	r.transcodeDir = transcodeDir

	// Set the optimizer settings
	r.optimizer.SetLibraryDir(settings.PreTranscodeLibraryDir)

	// Initialize the transcoder only if not already running with active sessions
	r.initMu.Lock()
	if r.transcoder.IsPresent() && r.playbackManager.HasActiveSessions() {
		// Transcoder is running with active sessions — don't destroy it, just mark settings dirty
		r.settingsDirty = true
		r.logger.Info().Msg("mediastream: Transcoder has active sessions, deferring reinitialization")
	} else {
		r.initializeTranscoder(r.settings)
	}
	r.initMu.Unlock()

	r.logger.Info().Msg("mediastream: Module initialized")
}

// CacheWasCleared should be called when the cache directory is manually cleared.
func (r *Repository) CacheWasCleared() {
	r.playbackManager.mediaContainers.Clear()
}

func (r *Repository) ClearTranscodeDir() {
	r.initMu.Lock()
	defer r.initMu.Unlock()

	r.logger.Trace().Msg("mediastream: Clearing transcode directory")

	// Empty the transcode directory
	if r.transcodeDir != "" {
		files, err := os.ReadDir(r.transcodeDir)
		if err != nil {
			r.logger.Error().Err(err).Msg("mediastream: Failed to read transcode directory")
			return
		}

		for _, file := range files {
			err = os.RemoveAll(filepath.Join(r.transcodeDir, file.Name()))
			if err != nil {
				r.logger.Error().Err(err).Msg("mediastream: Failed to remove file from transcode directory")
			}
		}
	}

	r.logger.Debug().Msg("mediastream: Transcode directory cleared")

	r.playbackManager.mediaContainers.Clear()
}

// ShutdownAllTranscode destroys the transcoder and all sessions. Used on app shutdown or full reset.
func (r *Repository) ShutdownAllTranscode() {
	r.initMu.Lock()
	defer r.initMu.Unlock()

	if !r.IsInitialized() {
		return
	}

	r.logger.Warn().Msg("mediastream: Shutting down all transcode sessions")

	r.playbackManager.KillAllPlayback()

	if r.transcoder.IsPresent() {
		r.transcoder.MustGet().Destroy()
		r.transcoder = mo.None[*transcoder.Transcoder]()
	}

	r.wsEventManager.SendEvent(events.MediastreamShutdownStream, nil)
}

// MarkSettingsDirty flags that settings have changed. The transcoder will be reinitialized
// on the next new session when no active sessions exist.
func (r *Repository) MarkSettingsDirty() {
	r.initMu.Lock()
	defer r.initMu.Unlock()
	r.settingsDirty = true
	r.logger.Info().Msg("mediastream: Settings marked dirty, will reinitialize transcoder when all sessions end")
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Optimize
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type StartMediaOptimizationOptions struct {
	Filepath          string
	Quality           optimizer.Quality
	AudioChannelIndex int
}

func (r *Repository) StartMediaOptimization(opts *StartMediaOptimizationOptions) (err error) {
	if !r.IsInitialized() {
		return errors.New("module not initialized")
	}

	mediaInfo, err := r.mediaInfoExtractor.GetInfo(r.settings.MustGet().FfmpegPath, opts.Filepath)
	if err != nil {
		return
	}

	err = r.optimizer.StartMediaOptimization(&optimizer.StartMediaOptimizationOptions{
		Filepath:  opts.Filepath,
		Quality:   opts.Quality,
		MediaInfo: mediaInfo,
	})
	return
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Transcode
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) TranscoderIsInitialized() bool {
	return r.IsInitialized() && r.transcoder.IsPresent()
}

func (r *Repository) RequestTranscodeStream(filepath string, clientId string, reencodeVideo bool) (ret *MediaContainer, err error) {
	r.logger.Debug().Str("filepath", util.RedactURLSecrets(filepath)).Str("clientId", clientId).Msg("mediastream: Transcode stream requested")

	if !r.IsInitialized() {
		return nil, errors.New("module not initialized")
	}

	// Initialize or reinitialize the transcoder if needed
	r.initMu.Lock()
	if !r.transcoder.IsPresent() || (r.settingsDirty && !r.playbackManager.HasActiveSessions()) {
		if ok := r.initializeTranscoder(r.settings); !ok {
			r.initMu.Unlock()
			return nil, errors.New("real-time transcoder not initialized, check your settings")
		}
		r.settingsDirty = false
	}
	r.initMu.Unlock()

	ret, err = r.playbackManager.RequestPlayback(filepath, StreamTypeTranscode, clientId, reencodeVideo)

	return
}

// UndecodableCodec names the first thing in the file a client can't play. See videofile.MediaInfo.UndecodableCodec.
func (r *Repository) UndecodableCodec(filepath string, unsupportedCodecs []string) (name string, isVideo bool, err error) {
	if !r.IsInitialized() {
		return "", false, errors.New("module not initialized")
	}

	mediaInfo, err := r.mediaInfoExtractor.GetInfo(r.settings.MustGet().FfprobePath, filepath)
	if err != nil {
		return "", false, err
	}
	name, isVideo = mediaInfo.UndecodableCodec(unsupportedCodecs)
	return name, isVideo, nil
}

func (r *Repository) RequestPreloadTranscodeStream(filepath string) (err error) {
	r.logger.Debug().Str("filepath", util.RedactURLSecrets(filepath)).Msg("mediastream: Transcode stream preloading requested")

	if !r.IsInitialized() {
		return errors.New("module not initialized")
	}

	_, err = r.playbackManager.PreloadPlayback(filepath, StreamTypeTranscode)

	return
}

// PreloadFirstSegments triggers generation of the first video and audio segments
// so they're ready by the time the player starts requesting them.
func (r *Repository) PreloadFirstSegments(filepath string, clientId string) {
	if !r.IsInitialized() || !r.transcoder.IsPresent() {
		return
	}

	mc, ok := r.playbackManager.GetMediaContainer(clientId)
	if !ok || mc.MediaInfo == nil {
		return
	}

	tc := r.transcoder.MustGet()

	// Trigger first video segment (original quality)
	if !mc.ReencodeVideo {
		go func() {
			_, err := tc.GetVideoSegment(filepath, mc.Hash, mc.MediaInfo, transcoder.Original, 0, clientId)
			if err != nil {
				r.logger.Warn().Err(err).Msg("mediastream: Failed to preload first video segment")
			} else {
				r.logger.Debug().Msg("mediastream: First video segment preloaded")
			}
		}()
	}

	// Trigger first audio segment (first audio track)
	if len(mc.MediaInfo.Audios) > 0 {
		go func() {
			_, err := tc.GetAudioSegment(filepath, mc.Hash, mc.MediaInfo, int32(mc.MediaInfo.Audios[0].Index), 0, clientId)
			if err != nil {
				r.logger.Warn().Err(err).Msg("mediastream: Failed to preload first audio segment")
			} else {
				r.logger.Debug().Msg("mediastream: First audio segment preloaded")
			}
		}()
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Direct Play
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) RequestDirectPlay(filepath string, clientId string) (ret *MediaContainer, err error) {
	r.logger.Debug().Str("filepath", util.RedactURLSecrets(filepath)).Msg("mediastream: Direct play requested")

	if !r.IsInitialized() {
		return nil, errors.New("module not initialized")
	}

	ret, err = r.playbackManager.RequestPlayback(filepath, StreamTypeDirect, clientId, false)

	return
}

func (r *Repository) RequestPreloadDirectPlay(filepath string) (err error) {
	r.logger.Debug().Str("filepath", util.RedactURLSecrets(filepath)).Msg("mediastream: Direct stream preloading requested")

	if !r.IsInitialized() {
		return errors.New("module not initialized")
	}

	_, err = r.playbackManager.PreloadPlayback(filepath, StreamTypeDirect)

	return
}

// NotifyDownloadComplete forwards download completion to the active transcoder.
func (r *Repository) NotifyDownloadComplete(remotePath string, localPath string, expectedSize int64) {
	if tc, ok := r.transcoder.Get(); ok {
		tc.NotifyDownloadComplete(remotePath, localPath, expectedSize)
	}
}

// GetTranscodeDir returns the transcode directory path.
func (r *Repository) GetTranscodeDir() string {
	return r.transcodeDir
}

///////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) initializeTranscoder(settings mo.Option[*models.MediastreamSettings]) bool {
	// Destroy the old transcoder if it exists
	if r.transcoder.IsPresent() {
		tc, _ := r.transcoder.Get()
		tc.Destroy()
	}

	r.transcoder = mo.None[*transcoder.Transcoder]()

	// If the transcoder is not enabled, don't initialize the transcoder
	if !settings.MustGet().TranscodeEnabled {
		return false
	}

	// If the temp directory is not set, don't initialize the transcoder
	if r.transcodeDir == "" {
		r.logger.Error().Msg("mediastream: Transcode directory not set, could not initialize transcoder")
		return false
	}

	opts := &transcoder.NewTranscoderOptions{
		Logger:                r.logger,
		HwAccelKind:           settings.MustGet().TranscodeHwAccel,
		Preset:                settings.MustGet().TranscodePreset,
		FfmpegPath:            settings.MustGet().FfmpegPath,
		FfprobePath:           settings.MustGet().FfprobePath,
		HwAccelCustomSettings: settings.MustGet().TranscodeHwAccelCustomSettings,
		TempOutDir:            r.transcodeDir,
	}

	tc, err := transcoder.NewTranscoder(opts)
	if err != nil {
		r.logger.Error().Err(err).Msg("mediastream: Failed to initialize transcoder")
		return false
	}

	r.playbackManager.mediaContainers.Clear()
	r.playbackManager.KillAllPlayback()

	r.logger.Info().Msg("mediastream: Transcoder module initialized")
	r.transcoder = mo.Some[*transcoder.Transcoder](tc)

	return true
}
