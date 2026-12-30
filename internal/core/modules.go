package core

import (
	"context"
	"fmt"
	"os"
	"seanime/internal/api/anilist"
	"seanime/internal/continuity"
	"seanime/internal/database/models"
	debrid_client "seanime/internal/debrid/client"
	"seanime/internal/directstream"
	discordrpc_presence "seanime/internal/discordrpc/presence"
	"seanime/internal/events"
	"seanime/internal/library/autodownloader"
	"seanime/internal/library/autoscanner"
	"seanime/internal/library/fillermanager"
	"seanime/internal/library/playbackmanager"
	"seanime/internal/library_explorer"
	"seanime/internal/manga"
	"seanime/internal/mediaplayers/iina"
	"seanime/internal/mediaplayers/mediaplayer"
	"seanime/internal/mediaplayers/mpchc"
	"seanime/internal/mediaplayers/mpv"
	"seanime/internal/mediaplayers/vlc"
	"seanime/internal/mediastream"
	"seanime/internal/nakama"
	"seanime/internal/nativeplayer"
	"seanime/internal/notifier"
	"seanime/internal/platforms/shared_platform"
	"seanime/internal/playlist"
	"seanime/internal/plugin"
	"seanime/internal/torrent_clients/qbittorrent"
	"seanime/internal/torrent_clients/torrent_client"
	"seanime/internal/torrent_clients/transmission"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/videocore"
	"time"

	"github.com/cli/browser"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// initModulesOnce will initialize modules that need to persist.
// This function is called once after the App instance is created.
// The settings of these modules will be set/refreshed in InitOrRefreshModules.
func (a *App) initModulesOnce() {

	if a.StreamSessionManager == nil {
		// Bumped from 30m to 2h so a viewer who pauses mid-episode (meal, sleep, etc.)
		// doesn't lose their direct/torrent stream session and have to rebootstrap.
		a.StreamSessionManager = NewStreamSessionManager(2 * time.Hour)
		a.Cleanups = append(a.Cleanups, func() {
			a.StreamSessionManager.Stop()
		})
	}

	if a.AnilistPool == nil {
		a.AnilistPool = NewAnilistClientPool(a)
	}

	a.LocalManager.SetRefreshAnilistCollectionsFunc(func() {
		_, _ = a.RefreshAnimeCollection(context.Background())
		_, _ = a.RefreshMangaCollection(context.Background())
	})

	plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
		OnRefreshAnilistAnimeCollection: func() {
			_, _ = a.RefreshAnimeCollection(context.Background())
		},
		OnRefreshAnilistMangaCollection: func() {
			_, _ = a.RefreshMangaCollection(context.Background())
		},
	})

	// +---------------------+
	// |     Discord RPC     |
	// +---------------------+

	a.DiscordPresence = discordrpc_presence.New(nil, a.Logger)
	a.AddCleanupFunction(func() {
		a.DiscordPresence.Close()
	})

	plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
		DiscordPresence: a.DiscordPresence,
	})

	// +---------------------+
	// |       Filler        |
	// +---------------------+

	a.FillerManager = fillermanager.New(&fillermanager.NewFillerManagerOptions{
		DB:     a.Database,
		Logger: a.Logger,
	})

	plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
		FillerManager: a.FillerManager,
	})

	// +---------------------+
	// |     Continuity      |
	// +---------------------+

	a.ContinuityManager = continuity.NewManager(&continuity.NewManagerOptions{
		FileCacher: a.FileCacher,
		Logger:     a.Logger,
		Database:   a.Database,
	})

	// +---------------------+
	// |   Playback Manager  |
	// +---------------------+

	// Playback Manager
	a.PlaybackManager = playbackmanager.New(&playbackmanager.NewPlaybackManagerOptions{
		Logger:              a.Logger,
		WSEventManager:      a.WSEventManager,
		PlatformRef:         a.AnilistPlatformRef,
		MetadataProviderRef: a.MetadataProviderRef,
		Database:            a.Database,
		DiscordPresence:     a.DiscordPresence,
		IsOfflineRef:        a.IsOfflineRef(),
		ContinuityManager:   a.ContinuityManager,
		RefreshAnimeCollectionFunc: func() {
			_, _ = a.RefreshAnimeCollection(context.Background())
		},
	})

	// +---------------------+
	// | Torrent Repository  |
	// +---------------------+

	a.TorrentRepository = torrent.NewRepository(&torrent.NewRepositoryOptions{
		Logger:              a.Logger,
		MetadataProviderRef: a.MetadataProviderRef,
		ExtensionBankRef:    a.ExtensionBankRef,
	})

	// +---------------------+
	// |  Manga Downloader   |
	// +---------------------+

	a.MangaDownloader = manga.NewDownloader(&manga.NewDownloaderOptions{
		Database:       a.Database,
		Logger:         a.Logger,
		WSEventManager: a.WSEventManager,
		DownloadDir:    a.Config.Manga.DownloadDir,
		Repository:     a.MangaRepository,
		IsOfflineRef:   a.IsOfflineRef(),
	})

	a.MangaDownloader.Start()

	// +---------------------+
	// |    Media Stream     |
	// +---------------------+

	a.MediastreamRepository = mediastream.NewRepository(&mediastream.NewRepositoryOptions{
		Logger:         a.Logger,
		WSEventManager: a.WSEventManager,
		FileCacher:     a.FileCacher,
	})

	a.AddCleanupFunction(func() {
		a.MediastreamRepository.OnCleanup()
	})

	// +---------------------+
	// |     Video Core      |
	// +---------------------+

	a.VideoCoreRouter = videocore.NewClientRouter(a.WSEventManager, a.Logger)
	a.VideoCore = videocore.New(videocore.NewVideoCoreOptions{
		WsEventManager:      a.WSEventManager,
		Router:              a.VideoCoreRouter,
		Logger:              a.Logger,
		ContinuityManager:   a.ContinuityManager,
		MetadataProviderRef: a.MetadataProviderRef,
		DiscordPresence:     a.DiscordPresence,
		PlatformRef:         a.AnilistPlatformRef,
		RefreshAnimeCollectionFunc: func() {
			_, _ = a.RefreshAnimeCollection(context.Background())
		},
		IsOfflineRef: a.IsOfflineRef(),
	})
	a.VideoCoreRouter.SetFallback(a.VideoCore)

	// +---------------------+
	// |    Native Player    |
	// +---------------------+

	a.NativePlayer = nativeplayer.New(nativeplayer.NewNativePlayerOptions{
		WsEventManager: a.WSEventManager,
		Logger:         a.Logger,
		VideoCore:      a.VideoCore,
	})

	// +---------------------+
	// |   Direct Stream     |
	// +---------------------+

	a.DirectStreamManager = directstream.NewManager(directstream.NewManagerOptions{
		Logger:              a.Logger,
		WSEventManager:      a.WSEventManager,
		ContinuityManager:   a.ContinuityManager,
		MetadataProviderRef: a.MetadataProviderRef,
		DiscordPresence:     a.DiscordPresence,
		PlatformRef:         a.AnilistPlatformRef,
		RefreshAnimeCollectionFunc: func() {
			_, _ = a.RefreshAnimeCollection(context.Background())
		},
		AutoUpdateProgressFunc: func() bool { return a.autoUpdateProgress("") },
		IsOfflineRef:           a.IsOfflineRef(),
		NativePlayer:           a.NativePlayer,
		VideoCore:              a.VideoCore,
		HMACTokenFunc: func(endpoint string, symbol string) string {
			qp, err := a.GetServerPasswordHMACAuth().GenerateQueryParam(endpoint, symbol)
			if err != nil {
				return ""
			}
			return qp
		},
		TranscodeRequester: &mediastreamTranscodeAdapter{repo: a.MediastreamRepository},
	})

	// +---------------------+
	// |   Torrent Stream    |
	// +---------------------+

	a.TorrentstreamRepository = torrentstream.NewRepository(&torrentstream.NewRepositoryOptions{
		Logger:              a.Logger,
		BaseAnimeCache:      anilist.NewBaseAnimeCache(),
		CompleteAnimeCache:  anilist.NewCompleteAnimeCache(),
		MetadataProviderRef: a.MetadataProviderRef,
		TorrentRepository:   a.TorrentRepository,
		PlatformRef:         a.AnilistPlatformRef,
		PlaybackManager:     a.PlaybackManager,
		WSEventManager:      a.WSEventManager,
		Database:            a.Database,
		DirectStreamManager: a.DirectStreamManager,
		NativePlayer:        a.NativePlayer,
	})

	// +---------------------+
	// | Debrid Client Repo  |
	// +---------------------+

	a.DebridClientRepository = debrid_client.NewRepository(&debrid_client.NewRepositoryOptions{
		Logger:              a.Logger,
		WSEventManager:      a.WSEventManager,
		Database:            a.Database,
		MetadataProviderRef: a.MetadataProviderRef,
		PlatformRef:         a.AnilistPlatformRef,
		PlaybackManager:     a.PlaybackManager,
		TorrentRepository:   a.TorrentRepository,
		DirectStreamManager: a.DirectStreamManager,
	})

	plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
		PlaybackManager: a.PlaybackManager,
		MangaRepository: a.MangaRepository,
		VideoCore:       a.VideoCore,
	})

	// +---------------------+
	// |   Auto Downloader   |
	// +---------------------+

	a.AutoDownloader = autodownloader.New(&autodownloader.NewAutoDownloaderOptions{
		Logger:                  a.Logger,
		TorrentClientRepository: a.TorrentClientRepository,
		TorrentRepository:       a.TorrentRepository,
		Database:                a.Database,
		WSEventManager:          a.WSEventManager,
		MetadataProviderRef:     a.MetadataProviderRef,
		DebridClientRepository:  a.DebridClientRepository,
		IsOfflineRef:            a.IsOfflineRef(),
	})

	// This is run in a goroutine
	a.AutoDownloader.Start()

	// +---------------------+
	// |    Auto Scanner     |
	// +---------------------+

	a.AutoScanner = autoscanner.New(&autoscanner.NewAutoScannerOptions{
		Database:           a.Database,
		PlatformRef:        a.AnilistPlatformRef,
		ProfilePlatformRef: a.ScanPlatformRef,
		ProfileLibrarySettings: func(profileID string) *models.LibrarySettings {
			if !a.MultiUserEnabled.Load() {
				return nil // single-user: the settings pushed through SetSettings
			}
			return a.ScanLibrarySettings(profileID)
		},
		Logger:              a.Logger,
		WSEventManager:      a.WSEventManager,
		Enabled:             false, // Will be set in InitOrRefreshModules
		AutoDownloader:      a.AutoDownloader,
		MetadataProviderRef: a.MetadataProviderRef,
		LogsDir:             a.Config.Logs.Dir,
		OnRefreshCollection: func() {
			go func() {
				_, _ = a.RefreshAnimeCollection(context.Background())
			}()
		},
	})

	// This is run in a goroutine
	a.AutoScanner.Start()

	// +---------------------+
	// |       Nakama        |
	// +---------------------+

	a.NakamaManager = nakama.NewManager(&nakama.NewManagerOptions{
		Logger:                  a.Logger,
		WSEventManager:          a.WSEventManager,
		PlaybackManager:         a.PlaybackManager,
		TorrentstreamRepository: a.TorrentstreamRepository,
		DebridClientRepository:  a.DebridClientRepository,
		PlatformRef:             a.AnilistPlatformRef,
		ServerHost:              a.Config.Server.Host,
		ServerPort:              a.Config.Server.Port,
		NativePlayer:            a.NativePlayer,
		VideoCore:               a.VideoCore,
		DirectStreamManager:     a.DirectStreamManager,
		IsOfflineRef:            a.IsOfflineRef(),
	})
	a.StreamSessionManager.SetKeepAlive(func(s *ProfileStreamSession) bool {
		return a.NakamaManager.IsPartyPlayingThrough(s.VideoCore)
	})

	// +---------------------+
	// |      Playlist       |
	// +---------------------+

	a.PlaylistManager = playlist.NewManager(&playlist.NewManagerOptions{
		TorrentstreamRepository: a.TorrentstreamRepository,
		DebridClientRepository:  a.DebridClientRepository,
		DirectStreamManager:     a.DirectStreamManager,
		PlatformRef:             a.AnilistPlatformRef,
		PlaybackManager:         a.PlaybackManager,
		WSEventManager:          a.WSEventManager,
		NakamaManager:           a.NakamaManager,
		NativePlayer:            a.NativePlayer,
		Database:                a.Database,
		Logger:                  a.Logger,
	})

	// +---------------------+
	// |   Anime Library     |
	// +---------------------+
	a.LibraryExplorer = library_explorer.NewLibraryExplorer(library_explorer.NewLibraryExplorerOptions{
		PlatformRef: a.AnilistPlatformRef,
		Logger:      a.Logger,
		Database:    a.Database,
	})

}

// InitOrRefreshModules will initialize or refresh modules that depend on settings.
// This function is called:
//   - After the App instance is created
//   - After settings are updated.
//
// DEVNOTE: Make sure there's no blocking code in this function.
func (a *App) InitOrRefreshModules(profileID string) {
	a.moduleMu.Lock()
	defer a.moduleMu.Unlock()

	a.Logger.Debug().Msgf("app: Refreshing modules")

	// Stop watching if already watching
	if a.Watcher != nil {
		a.Watcher.StopWatching()
	}

	// If Discord presence is already initialized, close it
	if a.DiscordPresence != nil {
		a.DiscordPresence.Close()
	}

	// Get settings from database
	settings, err := a.Database.GetSettings()
	if err != nil || settings == nil {
		a.Logger.Warn().Msg("app: Did not initialize modules, no settings found")
		return
	}

	a.Settings = settings // Store settings instance in app
	if settings.Library != nil {
		a.LibraryDir = settings.GetLibrary().LibraryPath

		if a.MetadataProviderRef.IsPresent() {
			a.MetadataProviderRef.Get().SetUseFallbackProvider(settings.GetLibrary().UseFallbackMetadataProvider)
		}
	}

	if settings.Anilist != nil {
		shared_platform.ShouldCache.Store(!settings.Anilist.DisableCacheLayer)
		shared_platform.ForceSimklFallback.Store(settings.Anilist.ForceSimklFallback)
	}

	// Initialize JWT secret if not set — load from DB or generate and persist
	if a.JWTSecret == "" {
		config, configErr := a.Database.GetInstanceConfig()
		if configErr == nil && config.JWTSecret != "" {
			a.JWTSecret = config.JWTSecret
		} else {
			secret, genErr := GenerateJWTSecret()
			if genErr != nil {
				a.Logger.Error().Err(genErr).Msg("app: Failed to generate JWT secret")
			} else {
				a.JWTSecret = secret
				_ = a.Database.SetInstanceJWTSecret(secret)
			}
		}
	}

	// Bootstrap admin from environment variables (Docker)
	if !a.IsDesktopSidecar {
		adminExists, _ := a.Database.AdminExists()
		if !adminExists {
			if adminUser, adminPass, ok := envAdminCredentials(os.Getenv); ok {
				a.bootstrapAdminFromEnv(adminUser, adminPass, os.Getenv("SEANIME_INSTANCE_ACCESS_CODE"))
			}
		}
		exists, _ := a.Database.AdminExists()
		a.MultiUserEnabled.Store(exists)
	} else {
		exists, _ := a.Database.AdminExists()
		a.MultiUserEnabled.Store(exists)
		if !exists {
			a.ensureDefaultProfile()
		}
	}

	// +---------------------+
	// |   Module settings   |
	// +---------------------+
	// Refresh settings of modules that were initialized in initModulesOnce

	notifier.GlobalNotifier.SetSettings(a.Config.Data.AppDataDir, a.Settings.GetNotifications(), a.Logger)

	// Refresh updater settings
	if settings.Library != nil {
		plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
			AnimeLibraryPaths: a.Database.AllLibraryPathsFromSettings(settings),
		})

		if a.Updater != nil {
			a.Updater.SetEnabled(!settings.Library.DisableUpdateCheck)
			if settings.Library.UpdateChannel != "" {
				a.Updater.UpdateChannel = settings.Library.UpdateChannel
			} else {
				a.Updater.UpdateChannel = "github"
			}
		}

		// Refresh auto scanner settings (thread safe)
		if a.AutoScanner != nil {
			go a.AutoScanner.SetSettings(*settings.Library)
		}

		// Update the torrent manager settings (thread safe)
		go a.TorrentRepository.SetSettings(&torrent.RepositorySettings{
			DefaultAnimeProvider: settings.Library.TorrentProvider,
			AutoSelectProvider:   settings.Library.AutoSelectTorrentProvider,
		})

		if a.LibraryExplorer != nil {
			// Update the library paths for the library explorer (thread safe)
			go a.LibraryExplorer.SetLibraryPaths(settings.GetLibrary().GetLibraryPaths())
		}
	}

	if settings.MediaPlayer != nil {
		a.MediaPlayer.VLC = &vlc.VLC{
			Host:     settings.MediaPlayer.Host,
			Port:     settings.MediaPlayer.VlcPort,
			Password: settings.MediaPlayer.VlcPassword,
			Path:     settings.MediaPlayer.VlcPath,
			Logger:   a.Logger,
		}
		a.MediaPlayer.MpcHc = &mpchc.MpcHc{
			Host:   settings.MediaPlayer.Host,
			Port:   settings.MediaPlayer.MpcPort,
			Path:   settings.MediaPlayer.MpcPath,
			Logger: a.Logger,
		}
		a.MediaPlayer.Mpv = mpv.New(a.Logger, settings.MediaPlayer.MpvSocket, settings.MediaPlayer.MpvPath, settings.MediaPlayer.MpvArgs)
		a.MediaPlayer.Iina = iina.New(a.Logger, settings.MediaPlayer.IinaSocket, settings.MediaPlayer.IinaPath, settings.MediaPlayer.IinaArgs)

		// Atomically update shared state and propagate to all active sessions.
		// Holding the session manager write lock serializes against concurrent session creation,
		// so newly-created sessions observe either the full old state or the full new state.
		a.StreamSessionManager.WithSessionsLocked(func(sessions []*ProfileStreamSession) {
			// Set media player repository
			a.MediaPlayerRepository = mediaplayer.NewRepository(&mediaplayer.NewRepositoryOptions{
				Logger:            a.Logger,
				Default:           settings.MediaPlayer.Default,
				VLC:               a.MediaPlayer.VLC,
				MpcHc:             a.MediaPlayer.MpcHc,
				Mpv:               a.MediaPlayer.Mpv, // Socket
				Iina:              a.MediaPlayer.Iina,
				WSEventManager:    a.WSEventManager,
				ContinuityManager: a.ContinuityManager,
			})

			pmSettings := &playbackmanager.Settings{
				AutoPlayNextEpisode: a.Settings.GetLibrary().AutoPlayNextEpisode,
			}
			dsmSettings := &directstream.Settings{
				AutoPlayNextEpisode: a.Settings.GetLibrary().AutoPlayNextEpisode,
			}

			a.PlaybackManager.SetMediaPlayerRepository(a.MediaPlayerRepository)
			a.PlaybackManager.SetSettings(pmSettings)
			a.DirectStreamManager.SetSettings(dsmSettings)
			a.TorrentstreamRepository.SetMediaPlayerRepository(a.MediaPlayerRepository)

			// Propagate to active per-profile stream sessions
			for _, session := range sessions {
				if session.PlaybackManager != nil {
					session.PlaybackManager.SetMediaPlayerRepository(a.MediaPlayerRepository)
					session.PlaybackManager.SetSettings(pmSettings)
				}
				if session.DirectStreamManager != nil {
					session.DirectStreamManager.SetSettings(dsmSettings)
				}
				if session.TorrentStream != nil {
					session.TorrentStream.SetMediaPlayerRepository(a.MediaPlayerRepository)
				}
			}
		})

		plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
			MediaPlayerRepository: a.MediaPlayerRepository,
		})
	} else {
		a.Logger.Warn().Msg("app: Did not initialize media player module, no settings found")
	}

	// Atomically update VideoCore settings and propagate to all active sessions.
	if a.VideoCore != nil {
		a.StreamSessionManager.WithSessionsLocked(func(sessions []*ProfileStreamSession) {
			a.VideoCore.SetSettings(settings)
			for _, session := range sessions {
				session.VideoCore.SetSettings(settings)
			}
		})
	}

	// +---------------------+
	// |       Torrents      |
	// +---------------------+

	if settings.Torrent != nil {
		// Init qBittorrent
		qbit := qbittorrent.NewClient(&qbittorrent.NewClientOptions{
			Logger:   a.Logger,
			Username: settings.Torrent.QBittorrentUsername,
			Password: settings.Torrent.QBittorrentPassword,
			Port:     settings.Torrent.QBittorrentPort,
			Host:     settings.Torrent.QBittorrentHost,
			Path:     settings.Torrent.QBittorrentPath,
			Tags:     settings.Torrent.QBittorrentTags,
			Category: settings.Torrent.QBittorrentCategory,
		})
		// Login to qBittorrent
		go func() {
			if settings.Torrent.Default == "qbittorrent" {
				err = qbit.Login()
				if err != nil {
					a.Logger.Error().Err(err).Msg("app: Failed to login to qBittorrent")
				} else {
					a.Logger.Info().Msg("app: Logged in to qBittorrent")
				}
			}
		}()
		// Init Transmission
		trans, err := transmission.New(&transmission.NewTransmissionOptions{
			Logger:   a.Logger,
			Username: settings.Torrent.TransmissionUsername,
			Password: settings.Torrent.TransmissionPassword,
			Port:     settings.Torrent.TransmissionPort,
			Host:     settings.Torrent.TransmissionHost,
			Path:     settings.Torrent.TransmissionPath,
		})
		if err != nil && settings.Torrent.TransmissionUsername != "" && settings.Torrent.TransmissionPassword != "" { // Only log error if username and password are set
			a.Logger.Error().Err(err).Msg("app: Failed to initialize transmission client")
		}

		// Shutdown torrent client first
		if a.TorrentClientRepository != nil {
			a.TorrentClientRepository.Shutdown()
		}

		// Torrent Client Repository
		a.TorrentClientRepository = torrent_client.NewRepository(&torrent_client.NewRepositoryOptions{
			Logger:              a.Logger,
			QbittorrentClient:   qbit,
			Transmission:        trans,
			TorrentRepository:   a.TorrentRepository,
			Provider:            settings.Torrent.Default,
			MetadataProviderRef: a.MetadataProviderRef,
		})

		a.TorrentClientRepository.InitActiveTorrentCount(settings.Torrent.ShowActiveTorrentCount, a.WSEventManager)

		// Set AutoDownloader qBittorrent client
		a.AutoDownloader.SetTorrentClientRepository(a.TorrentClientRepository)

		plugin.GlobalAppContext.SetModulesPartial(plugin.AppContextModules{
			TorrentClientRepository: a.TorrentClientRepository,
			AutoDownloader:          a.AutoDownloader,
		})
	} else {
		a.Logger.Warn().Msg("app: Did not initialize torrent client module, no settings found")
	}

	// +---------------------+
	// |   AutoDownloader    |
	// +---------------------+

	// Update Auto Downloader
	if settings.AutoDownloader != nil {
		go a.AutoDownloader.SetSettings(settings.AutoDownloader)
	}

	// +---------------------+
	// |   Library Watcher   |
	// +---------------------+

	// Initialize library watcher with paths from both settings and library_paths table
	if settings.Library != nil && settings.Library.AutoScan {
		watchPaths := settings.Library.GetLibraryPaths()

		// Also include paths from the library_paths table
		dbPaths, err := a.Database.GetAllLibraryPathStrings()
		if err == nil && len(dbPaths) > 0 {
			seen := make(map[string]bool)
			for _, p := range watchPaths {
				seen[p] = true
			}
			for _, p := range dbPaths {
				if !seen[p] {
					watchPaths = append(watchPaths, p)
					seen[p] = true
				}
			}
		}

		if len(watchPaths) > 0 {
			go a.initLibraryWatcher(watchPaths)
		}
	}

	// +---------------------+
	// |       Discord       |
	// +---------------------+

	if settings.Discord != nil && a.DiscordPresence != nil {
		go a.DiscordPresence.SetSettings(settings.Discord)
	}

	// +---------------------+
	// |     Continuity      |
	// +---------------------+

	if settings.Library != nil {
		go a.ContinuityManager.SetSettings(&continuity.Settings{
			WatchContinuityEnabled: settings.Library.EnableWatchContinuity,
		})
	}

	if settings.Manga != nil {
		go a.MangaRepository.SetSettings(settings)
	}

	// +---------------------+
	// |       Nakama        |
	// +---------------------+

	if settings.Nakama != nil {
		go a.NakamaManager.SetSettings(settings.Nakama)
	}

	a.Logger.Info().Msg("app: Refreshed modules")

}

// InitOrRefreshMediastreamSettings will initialize or refresh the mediastream settings.
// It is called after the App instance is created and after settings are updated.
func (a *App) InitOrRefreshMediastreamSettings() {

	var settings *models.MediastreamSettings
	var found bool
	settings, found = a.Database.GetMediastreamSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertMediastreamSettings(&models.MediastreamSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			TranscodeEnabled:    false,
			TranscodeHwAccel:    "cpu",
			TranscodePreset:     "fast",
			PreTranscodeEnabled: false,
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize mediastream module")
			return
		}
	}

	a.MediastreamRepository.InitializeModules(settings, a.Config.Cache.Dir, a.Config.Cache.TranscodeDir)
	a.MediastreamRepository.MarkSettingsDirty()

	// Cleanup cache
	go func() {
		if settings.TranscodeEnabled {
			// If transcoding is enabled, trim files
			_ = a.FileCacher.TrimMediastreamVideoFiles()
		} else {
			// If transcoding is disabled, clear all files
			_ = a.FileCacher.ClearMediastreamVideoFiles()
		}
	}()

	a.SecondarySettings.Mediastream = settings
}

// torrentstreamInitMaxAttempts and torrentstreamInitRetryDelay bound the background retry
// after a failed torrent client initialization. Vars (not consts) so tests can shrink them.
var (
	torrentstreamInitMaxAttempts = 6
	torrentstreamInitRetryDelay  = 5 * time.Second
)

// torrentstreamInitFailureToastMessage formats a user-facing warning for a torrent streaming
// init failure. Previously this reason only ever reached the docker logs, so a misconfiguration
// like reusing another service's port (e.g. qBittorrent's WebUI port) silently broke every
// torrent stream with the unhelpful "torrent client is not initialized" and no clue why.
func torrentstreamInitFailureToastMessage(err error) string {
	return fmt.Sprintf("Torrent streaming failed to start: %s", err.Error())
}

// retryUntilSuccess calls fn up to maxAttempts times, sleeping delay between attempts (not
// before the first), stopping as soon as fn succeeds. Returns the last error if every attempt
// failed. sleep is injected so tests can run this without waiting in real time.
func retryUntilSuccess(maxAttempts int, delay time.Duration, sleep func(time.Duration), fn func() error) error {
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			sleep(delay)
		}
		if err = fn(); err == nil {
			return nil
		}
	}
	return err
}

// InitOrRefreshTorrentstreamSettings will initialize or refresh the mediastream settings.
// It is called after the App instance is created and after settings are updated.
func (a *App) InitOrRefreshTorrentstreamSettings() {

	var settings *models.TorrentstreamSettings
	var found bool
	settings, found = a.Database.GetTorrentstreamSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			Enabled:             false,
			AutoSelect:          true,
			PreferredResolution: "",
			DisableIPV6:         false,
			DownloadDir:         "",
			AddToLibrary:        false,
			TorrentClientHost:   "",
			TorrentClientPort:   43213,
			StreamingServerHost: "0.0.0.0",
			StreamingServerPort: 43214,
			IncludeInLibrary:    false,
			StreamUrlAddress:    "",
			SlowSeeding:         false,
			PreloadNextStream:   false,
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize mediastream module")
			return
		}
	}

	err := a.TorrentstreamRepository.InitModules(settings, a.Config.Server.Host, a.Config.Server.Port)
	if err != nil && settings.Enabled {
		a.Logger.Error().Err(err).Msg("app: Failed to initialize Torrent streaming module")
		//_, _ = a.Database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
		//	BaseModel: models.BaseModel{
		//		ID: 1,
		//	},
		//	Enabled: false,
		//})

		// Initialization can fail on a transient startup race (e.g. the listen port not yet
		// released after a container restart). Without a retry, this leaves the module - and
		// every session sharing its engine - permanently uninitialized until the next settings
		// save, failing every torrent stream with "torrent client is not initialized" in the
		// meantime. Retry a few times in the background instead of failing closed forever.
		go func() {
			defer util.HandlePanicThen(func() {})
			retryErr := retryUntilSuccess(torrentstreamInitMaxAttempts, torrentstreamInitRetryDelay, time.Sleep, func() error {
				return a.TorrentstreamRepository.InitModules(settings, a.Config.Server.Host, a.Config.Server.Port)
			})
			if retryErr != nil {
				a.Logger.Error().Err(retryErr).Msg("app: Torrent streaming module still failed to initialize after retries")
				a.WSEventManager.SendEvent(events.WarningToast, torrentstreamInitFailureToastMessage(retryErr))
				return
			}
			a.Logger.Info().Msg("app: Torrent streaming module initialized after retry")
			a.StreamSessionManager.WithSessionsLocked(func(sessions []*ProfileStreamSession) {
				for _, session := range sessions {
					if session.TorrentStream != nil {
						session.TorrentStream.SyncSharedTorrentClient(a.TorrentstreamRepository)
					}
				}
			})
		}()
	}

	a.Cleanups = append(a.Cleanups, func() {
		a.TorrentstreamRepository.Shutdown()
	})

	// Atomically update secondary settings and propagate to all active sessions.
	// Holding the session manager write lock serializes against concurrent session creation
	// (which reads a.SecondarySettings.Torrentstream in the factory), so new sessions either
	// see the old settings + get propagated the new ones, or observe the new settings directly.
	a.StreamSessionManager.WithSessionsLocked(func(sessions []*ProfileStreamSession) {
		a.SecondarySettings.Torrentstream = settings
		for _, session := range sessions {
			if session.TorrentStream != nil {
				session.TorrentStream.SetSettings(settings, a.Config.Server.Host, a.Config.Server.Port)
				// Repair a per-session client reference that went stale or never got set (see
				// SyncSharedTorrentClient's doc comment) - cheap no-op once already in sync.
				session.TorrentStream.SyncSharedTorrentClient(a.TorrentstreamRepository)
			}
		}
	})
}

func (a *App) InitOrRefreshDebridSettings() {

	settings, found := a.Database.GetDebridSettings()
	if !found {

		var err error
		settings, err = a.Database.UpsertDebridSettings(&models.DebridSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
			Enabled:                      false,
			Provider:                     "",
			ApiKey:                       "",
			IncludeDebridStreamInLibrary: false,
			StreamAutoSelect:             false,
			StreamPreferredResolution:    "",
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize debrid module")
			return
		}
	}

	a.SecondarySettings.Debrid = settings

	err := a.DebridClientRepository.InitializeProvider(settings)
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to initialize debrid provider")
		return
	}
}

// InitOrRefreshDummyDebridSettings initializes the settings row for the dummy (test) debrid provider.
func (a *App) InitOrRefreshDummyDebridSettings() {
	settings, found := a.Database.GetDummyDebridSettings()
	if !found {
		var err error
		settings, err = a.Database.UpsertDummyDebridSettings(&models.DummyDebridSettings{
			BaseModel: models.BaseModel{
				ID: 1,
			},
		})
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to initialize dummy debrid module")
			return
		}
	}

	a.SecondarySettings.DummyDebrid = settings
}

// InitOrRefreshAnilistData will initialize the Anilist anime collection and the account.
// This function should be called after App.Database is initialized and after settings are updated.
func (a *App) InitOrRefreshAnilistData() {
	a.Logger.Debug().Msg("app: Fetching Anilist data")

	var currUser *user.User
	acc, err := a.Database.GetAccount()
	if err != nil || acc.Username == "" {
		a.ServerReady = true
		currUser = user.NewSimulatedUser() // Create a simulated user if no account is found
	} else {
		currUser, err = user.NewUser(acc)
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to create user from account")
			return
		}
	}

	a.user = currUser

	// Set username to Anilist platform
	a.AnilistPlatformRef.Get().SetUsername(currUser.Viewer.Name)

	a.Logger.Info().Msg("app: Authenticated to AniList")

	go func() {
		_, err = a.RefreshAnimeCollection(context.Background())
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to fetch Anilist anime collection")
		}

		a.ServerReady = true
		a.WSEventManager.SendEvent(events.ServerReady, nil)

		_, err = a.RefreshMangaCollection(context.Background())
		if err != nil {
			a.Logger.Error().Err(err).Msg("app: Failed to fetch Anilist manga collection")
		}
	}()

	go func(username string) {
		a.DiscordPresence.SetUsername(username)
	}(currUser.Viewer.Name)

	a.Logger.Info().Msg("app: Fetched Anilist data")
}

func (a *App) performActionsOnce() {

	go func() {
		if a.Settings == nil || a.Settings.Library == nil {
			return
		}

		if a.Settings.GetLibrary().OpenWebURLOnStart {
			// Open the web URL
			err := browser.OpenURL(a.Config.GetServerURI("127.0.0.1"))
			if err != nil {
				a.Logger.Warn().Err(err).Msg("app: Failed to open web URL, please open it manually in your browser")
			} else {
				a.Logger.Info().Msg("app: Opened web URL")
			}
		}

		if a.Settings.GetLibrary().RefreshLibraryOnStart {
			go func() {
				a.Logger.Debug().Msg("app: Refreshing library")
				a.AutoScanner.RunNow()
				a.Logger.Info().Msg("app: Refreshed library")
			}()
		}

		if a.Settings.GetLibrary().OpenTorrentClientOnStart && a.TorrentClientRepository != nil {
			// Start the torrent client
			ok := a.TorrentClientRepository.Start()
			if !ok {
				a.Logger.Warn().Msg("app: Failed to open torrent client")
			} else {
				a.Logger.Info().Msg("app: Started torrent client")
			}

		}
	}()

}

func (a *App) bootstrapAdminFromEnv(username, password, accessCode string) {
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to hash admin password from env")
		return
	}

	profile, err := a.Database.CreateProfile(&models.Profile{
		UUIDBaseModel: models.UUIDBaseModel{ID: uuid.New().String()},
		Name:          username,
		IsAdmin:       true,
	})
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to create admin profile from env")
		return
	}

	_, err = a.Database.CreateAdmin(&models.Admin{
		UUIDBaseModel: models.UUIDBaseModel{ID: uuid.New().String()},
		Username:      username,
		PasswordHash:  string(passwordHash),
		ProfileID:     profile.ID,
	})
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to create admin from env")
		return
	}

	// Clone global settings for the admin profile
	_, _ = a.Database.CloneSettingsForProfile(profile.ID)
	a.Database.CloneMediastreamSettingsForProfile(profile.ID)
	a.Database.CloneTorrentstreamSettingsForProfile(profile.ID)
	a.Database.CloneDebridSettingsForProfile(profile.ID)

	if accessCode != "" {
		codeHash, err := bcrypt.GenerateFromPassword([]byte(accessCode), bcrypt.DefaultCost)
		if err == nil {
			_ = a.Database.SetInstanceAccessCodeHash(string(codeHash))
		}
	}

	a.Logger.Info().Str("username", username).Msg("app: Admin account bootstrapped from environment variables")
}

func (a *App) ensureDefaultProfile() {
	count, _ := a.Database.CountProfiles()
	if count > 0 {
		return
	}
	profile, err := a.Database.CreateProfile(&models.Profile{
		UUIDBaseModel: models.UUIDBaseModel{ID: uuid.New().String()},
		Name:          "Default",
		IsAdmin:       true,
	})
	if err != nil {
		a.Logger.Error().Err(err).Msg("app: Failed to create default profile")
		return
	}
	_, _ = a.Database.CloneSettingsForProfile(profile.ID)
	a.Database.CloneMediastreamSettingsForProfile(profile.ID)
	a.Database.CloneTorrentstreamSettingsForProfile(profile.ID)
	a.Database.CloneDebridSettingsForProfile(profile.ID)
}

// mediastreamTranscodeAdapter adapts MediastreamRepository to the directstream.TranscodeRequester interface.
type mediastreamTranscodeAdapter struct {
	repo *mediastream.Repository
}

func (a *mediastreamTranscodeAdapter) RequestTranscodeStream(filepath string, clientId string, reencodeVideo bool) error {
	_, err := a.repo.RequestTranscodeStream(filepath, clientId, reencodeVideo)
	return err
}

func (a *mediastreamTranscodeAdapter) UndecodableCodec(filepath string, unsupportedCodecs []string) (string, bool, error) {
	return a.repo.UndecodableCodec(filepath, unsupportedCodecs)
}

func (a *mediastreamTranscodeAdapter) PreloadFirstSegments(filepath string, clientId string) {
	a.repo.PreloadFirstSegments(filepath, clientId)
}

func (a *mediastreamTranscodeAdapter) NotifyDownloadComplete(remotePath string, localPath string, expectedSize int64) {
	a.repo.NotifyDownloadComplete(remotePath, localPath, expectedSize)
}

func (a *mediastreamTranscodeAdapter) GetTranscodeDir() string {
	return a.repo.GetTranscodeDir()
}

func (a *mediastreamTranscodeAdapter) ShutdownTranscodeStream(clientId string) {
	a.repo.ShutdownTranscodeStream(clientId)
}
