package handlers

import (
	"errors"
	"os"
	"seanime/internal/api/anilist"
	"seanime/internal/api/metadata"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/directstream"
	"seanime/internal/events"
	hibiketorrent "seanime/internal/extension/hibike/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
)

// HandleGetTorrentstreamSettings
//
//	@summary get torrentstream settings.
//	@desc This returns the torrentstream settings.
//	@returns models.TorrentstreamSettings
//	@route /api/v1/torrentstream/settings [GET]
func (h *Handler) HandleGetTorrentstreamSettings(c echo.Context) error {
	torrentstreamSettings := h.getTorrentstreamSettings(c)
	if torrentstreamSettings == nil {
		return h.RespondWithError(c, errors.New("torrent streaming settings not found"))
	}

	return h.RespondWithData(c, torrentstreamSettings)
}

// HandleSaveTorrentstreamSettings
//
//	@summary save torrentstream settings.
//	@desc This saves the torrentstream settings.
//	@desc The client should refetch the server status.
//	@returns models.TorrentstreamSettings
//	@route /api/v1/torrentstream/settings [PATCH]
func (h *Handler) HandleSaveTorrentstreamSettings(c echo.Context) error {

	profileID := core.GetProfileIDFromContext(c)

	type body struct {
		Settings models.TorrentstreamSettings `json:"settings"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	prevSettings := h.getTorrentstreamSettings(c)
	if err := h.guardStrictTorrentstreamRootMutation(c, prevSettings, &b.Settings); err != nil {
		return err
	}

	// Validate the download directory
	if b.Settings.DownloadDir != "" {
		dir, err := os.Stat(util.ResolvePhysicalPath(b.Settings.DownloadDir))
		if err != nil {
			h.App.Logger.Error().Err(err).Msgf("torrentstream: Download directory %s does not exist", b.Settings.DownloadDir)
			h.App.WSEventManager.SendToProfile(profileID, events.ErrorToast, "Download directory does not exist")
			b.Settings.DownloadDir = ""
		}
		if !dir.IsDir() {
			h.App.Logger.Error().Msgf("torrentstream: Download directory %s is not a directory", b.Settings.DownloadDir)
			h.App.WSEventManager.SendToProfile(profileID, events.ErrorToast, "Download directory is not a directory")
			b.Settings.DownloadDir = ""
		}
	}

	var settings *models.TorrentstreamSettings
	var err error
	if h.App.MultiUserEnabled.Load() && profileID != "" {
		settings, err = h.App.Database.UpsertTorrentstreamSettingsForProfile(profileID, &b.Settings)
	} else {
		b.Settings.BaseModel = models.BaseModel{ID: 1}
		settings, err = h.App.Database.UpsertTorrentstreamSettings(&b.Settings)
	}
	if err != nil {
		return h.RespondWithError(c, err)
	}

	h.App.InitOrRefreshTorrentstreamSettings()

	return h.RespondWithData(c, settings)
}

// HandleGetTorrentstreamTorrentFilePreviews
//
//	@summary get list of torrent files from a batch
//	@desc This returns a list of file previews from the torrent
//	@returns []torrentstream.FilePreview
//	@route /api/v1/torrentstream/torrent-file-previews [POST]
func (h *Handler) HandleGetTorrentstreamTorrentFilePreviews(c echo.Context) error {
	type body struct {
		Torrent       *hibiketorrent.AnimeTorrent `json:"torrent"`
		EpisodeNumber int                         `json:"episodeNumber"`
		Media         *anilist.BaseAnime          `json:"media"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	magnet, err := h.App.TorrentRepository.ResolveMagnetLink(b.Torrent)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	// Get the media metadata
	animeMetadata, _ := h.App.MetadataProviderRef.Get().GetAnimeMetadata(metadata.AnilistPlatform, b.Media.ID)
	absoluteOffset := 0
	if animeMetadata != nil {
		absoluteOffset = animeMetadata.GetOffset()
	}

	session := h.getStreamSession(c)

	files, err := session.TorrentStream.GetTorrentFilePreviewsFromManualSelection(&torrentstream.GetTorrentFilePreviewsOptions{
		Torrent:        b.Torrent,
		Magnet:         magnet,
		EpisodeNumber:  b.EpisodeNumber,
		AbsoluteOffset: absoluteOffset,
		Media:          b.Media,
	})
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, files)
}

// HandleTorrentstreamStartStream
//
//	@summary starts a torrent stream.
//	@desc This starts the entire streaming process.
//	@returns bool
//	@route /api/v1/torrentstream/start [POST]
func (h *Handler) HandleTorrentstreamStartStream(c echo.Context) error {

	type body struct {
		MediaId           int                              `json:"mediaId"`
		EpisodeNumber     int                              `json:"episodeNumber"`
		AniDBEpisode      string                           `json:"aniDBEpisode"`
		AutoSelect        bool                             `json:"autoSelect"`
		Torrent           *hibiketorrent.AnimeTorrent      `json:"torrent,omitempty"` // Nil if autoSelect is true
		FileIndex         *int                             `json:"fileIndex,omitempty"`
		PlaybackType      torrentstream.PlaybackType       `json:"playbackType"` // "default" or "externalPlayerLink"
		ClientId          string                           `json:"clientId"`
		BatchEpisodeFiles *hibiketorrent.BatchEpisodeFiles `json:"batchEpisodeFiles,omitempty"`
		// Preload is true if the stream should only be prepared.
		Preload bool `json:"preload,omitempty"`
		// UnsupportedVideoCodecs lists video codecs (e.g. "HEVC") the client's browser can't
		// play natively. Only meaningful when playbackType is "nativeplayer".
		UnsupportedVideoCodecs []string `json:"unsupportedVideoCodecs,omitempty"`
		// UnsupportedAudioCodecs lists audio codecs ("AC3", "EAC3", "DTS", "TRUEHD") the client's
		// browser can't decode. Only meaningful when playbackType is "nativeplayer".
		UnsupportedAudioCodecs []string `json:"unsupportedAudioCodecs,omitempty"`
		// CanPlayHls is whether the client's browser can play HLS. The audio support is only
		// used when this is set.
		CanPlayHls *bool `json:"canPlayHls,omitempty"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	b.ClientId = getRequestClientId(c, b.ClientId)

	userAgent := c.Request().Header.Get("User-Agent")

	opts := &torrentstream.StartStreamOptions{
		MediaId:                b.MediaId,
		EpisodeNumber:          b.EpisodeNumber,
		AniDBEpisode:           b.AniDBEpisode,
		AutoSelect:             b.AutoSelect,
		Torrent:                b.Torrent,
		FileIndex:              b.FileIndex,
		UserAgent:              userAgent,
		ClientId:               b.ClientId,
		PlaybackType:           b.PlaybackType,
		BatchEpisodeFiles:      b.BatchEpisodeFiles,
		UnsupportedVideoCodecs: b.UnsupportedVideoCodecs,
		AudioSupport:           clientAudioSupport(b.UnsupportedAudioCodecs, b.CanPlayHls),
	}

	session := h.getStreamSession(c)

	if !b.Preload {
		err := session.TorrentStream.StartStream(c.Request().Context(), opts)
		if err != nil {
			return h.RespondWithError(c, err)
		}
	} else {
		err := session.TorrentStream.PreloadStream(c.Request().Context(), opts)
		if err != nil {
			return h.RespondWithError(c, err)
		}
	}

	return h.RespondWithData(c, true)
}

// clientAudioSupport is the audio support a start request reported, nil if it didn't report it.
func clientAudioSupport(unsupportedCodecs []string, canPlayHls *bool) *directstream.ClientAudioSupport {
	if canPlayHls == nil {
		return nil
	}
	return &directstream.ClientAudioSupport{UnsupportedCodecs: unsupportedCodecs, CanPlayHls: *canPlayHls}
}

// HandleTorrentstreamStopStream
//
//	@summary stop a torrent stream.
//	@desc This stops the entire streaming process and drops the torrent if it's below a threshold.
//	@desc This is made to be used while the stream is running.
//	@returns bool
//	@route /api/v1/torrentstream/stop [POST]
func (h *Handler) HandleTorrentstreamStopStream(c echo.Context) error {
	session := h.getStreamSession(c)

	err := session.TorrentStream.StopStream()
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, true)
}

// HandleTorrentstreamPlaybackFailed
//
//	@summary reports that the client's browser couldn't decode the current torrent stream.
//	@desc Retries auto-select once with the failed release excluded, and returns the codecs that release uses so the client can remember them as unsupported.
//	@returns torrentstream.PlaybackFailureResponse
//	@route /api/v1/torrentstream/playback-failed [POST]
func (h *Handler) HandleTorrentstreamPlaybackFailed(c echo.Context) error {
	type body struct {
		ClientId string `json:"clientId"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	session := h.getStreamSession(c)
	return h.RespondWithData(c, session.TorrentStream.RetryAfterPlaybackFailure(getRequestClientId(c, b.ClientId)))
}

// HandleTorrentstreamDropTorrent
//
//	@summary drops a torrent stream.
//	@desc This stops the entire streaming process and drops the torrent completely.
//	@desc This is made to be used to force drop a torrent.
//	@returns bool
//	@route /api/v1/torrentstream/drop [POST]
func (h *Handler) HandleTorrentstreamDropTorrent(c echo.Context) error {
	session := h.getStreamSession(c)

	err := session.TorrentStream.DropTorrent()
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, true)
}

// HandleGetTorrentstreamBatchHistory
//
//	@summary returns the most recent batch selected.
//	@desc This returns the most recent batch selected.
//	@returns torrentstream.BatchHistoryResponse
//	@route /api/v1/torrentstream/batch-history [POST]
func (h *Handler) HandleGetTorrentstreamBatchHistory(c echo.Context) error {
	type body struct {
		MediaID int `json:"mediaId"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	if b.MediaID == 0 {
		return h.RespondWithData(c, &torrentstream.BatchHistoryResponse{})
	}

	session := h.getStreamSession(c)

	ret := session.TorrentStream.GetBatchHistory(b.MediaID)
	return h.RespondWithData(c, ret)
}

// HandleDeleteTorrentstreamBatchHistory
//
//	@summary deletes the saved batch selection.
//	@desc This clears the saved previous batch selection for a media entry.
//	@returns bool
//	@route /api/v1/torrentstream/batch-history/delete [POST]
func (h *Handler) HandleDeleteTorrentstreamBatchHistory(c echo.Context) error {
	type body struct {
		MediaID int `json:"mediaId"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	session := h.getStreamSession(c)
	if err := session.TorrentStream.DeleteBatchHistory(b.MediaID); err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, true)
}

// route /api/v1/torrentstream/stream/*
func (h *Handler) HandleTorrentstreamServeStream(c echo.Context) error {
	session := h.getStreamSession(c)
	session.TorrentStream.HTTPStreamHandler().ServeHTTP(c.Response().Writer, c.Request())
	return nil
}
