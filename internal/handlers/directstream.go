package handlers

import (
	"fmt"
	"net/http"
	"seanime/internal/core"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/directstream"
	"seanime/internal/mkvparser"
	"seanime/internal/security"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
)

// HandleDirectstreamPlayLocalFile
//
//	@summary request local file stream.
//	@desc This starts a local file stream. The player receives the playback info through websocket events.
//	@returns bool
//	@route /api/v1/directstream/play/localfile [POST]
func (h *Handler) HandleDirectstreamPlayLocalFile(c echo.Context) error {
	if err := h.guardMediaConsumption(c); err != nil {
		return err
	}

	type body struct {
		Path     string `json:"path"`     // The path of the file.
		ClientId string `json:"clientId"` // The session id
		// UnsupportedCodecs lists the containers and codecs (e.g. "MKV", "HEVC", "AC3") the client's browser can't play.
		UnsupportedCodecs []string `json:"unsupportedCodecs,omitempty"`
		// CanPlayHls is whether the client's browser can play HLS. The file is only converted for
		// clients that report this.
		CanPlayHls *bool `json:"canPlayHls,omitempty"`
		// FailedToPlay is set to play the file again, converted, after the client couldn't decode it.
		FailedToPlay bool `json:"failedToPlay,omitempty"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	profileID := core.GetProfileIDFromContext(c)
	b.ClientId = getRequestClientId(c, b.ClientId)
	b.Path = util.ResolvePhysicalPath(b.Path)
	if err := h.guardStrictFilesystemPath(c, b.Path); err != nil {
		return err
	}

	lfs, _, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	opts := directstream.PlayLocalFileOptions{
		ClientId:   b.ClientId,
		Path:       b.Path,
		LocalFiles: lfs,
	}

	settings := h.getMediastreamSettings(c)
	if b.CanPlayHls != nil && settings != nil && settings.TranscodeEnabled && !h.App.FeatureManager.IsDisabled(core.Transcode) {
		if err := h.guardPrivilegedMediastream(c, h.App.SecondarySettings.Mediastream); err != nil {
			return err
		}
		opts.ClientSupport = &directstream.ClientMediaSupport{
			UnsupportedCodecs: b.UnsupportedCodecs,
			CanPlayHls:        *b.CanPlayHls,
			FailedToPlay:      b.FailedToPlay,
		}
		opts.TranscodeMode = localFileTranscodeMode(settings)
	}

	session := h.getStreamSession(c)

	if err := session.DirectStreamManager.PlayLocalFile(c.Request().Context(), opts); err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, true)
}

func localFileTranscodeMode(settings *models.MediastreamSettings) directstream.TranscodeMode {
	switch {
	case settings.DirectPlayOnly:
		return directstream.TranscodeNever
	case settings.DisableAutoSwitchToDirectPlay:
		return directstream.TranscodeAlways
	default:
		return directstream.TranscodeAsNeeded
	}
}

// HandleDirectstreamConvertSubs
//
//	@summary converts subtitles from one format to another.
//	@returns string
//	@route /api/v1/directstream/subs/convert-subs [POST]
func (h *Handler) HandleDirectstreamConvertSubs(c echo.Context) error {
	type body struct {
		Url     string `json:"url"`
		Content string `json:"content"`
		To      string `json:"to"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	if b.Url == "" && b.Content == "" {
		return h.RespondWithError(c, fmt.Errorf("url or content is required"))
	}

	if b.To == "" {
		return h.RespondWithError(c, fmt.Errorf("to is required"))
	}

	to := mkvparser.SubtitleTypeASS
	switch b.To {
	case "ass":
		to = mkvparser.SubtitleTypeASS
	case "vtt":
		to = mkvparser.SubtitleTypeWEBVTT
	}

	session := h.getStreamSession(c)

	if len(b.Content) > 0 {
		// Convert from content
		ret, err := session.VideoCore.ConvertSubsTo(b.Content, mkvparser.SubtitleTypeUnknown, to)
		if err != nil {
			return h.RespondWithError(c, err)
		}
		return h.RespondWithData(c, ret)
	}

	// Convert from url
	if err := security.ValidateOutboundUrl(b.Url); err != nil {
		return h.RespondWithStatusError(c, echo.ErrForbidden.Code, err)
	}

	ret, err := session.VideoCore.FetchAndConvertSubsTo(b.Url, to)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, ret)
}

// directStreamManagerFor returns whichever DirectStreamManager owns the
// request's clientId stream. Local-file and direct debrid-URL plays register
// into the per-profile session's manager, but debrid StartStream, Nakama, and
// playlist playback register into the App singleton manager — serving only
// from the session manager would 404 those. Falls back to the session
// manager for requests with no matching stream anywhere (e.g. still loading).
func (h *Handler) directStreamManagerFor(c echo.Context) *directstream.Manager {
	clientId := c.QueryParam("clientId")
	session := h.getStreamSession(c)
	if session.DirectStreamManager.HasStream(clientId) {
		return session.DirectStreamManager
	}
	if h.App.DirectStreamManager != nil && h.App.DirectStreamManager.HasStream(clientId) {
		return h.App.DirectStreamManager
	}
	return session.DirectStreamManager
}

func (h *Handler) HandleDirectstreamGetStream(c echo.Context) error {
	if !canConsumeMedia(c.Request(), h.App.Config.Server.Password, h.App.Config.Server.AccessAllowlist, isAuthenticatedMultiUserSession(h.App, c.Request())) {
		return h.RespondWithStatusError(c, http.StatusForbidden, errPrivilegedExecutionDenied)
	}

	dsm := h.directStreamManagerFor(c)
	handler := dsm.ServeEchoStream()
	handler.ServeHTTP(c.Response(), c.Request())
	return nil
}

func (h *Handler) HandleDirectstreamGetAttachments(c echo.Context) error {
	if err := h.guardMediaConsumption(c); err != nil {
		return err
	}

	dsm := h.directStreamManagerFor(c)
	return dsm.ServeEchoAttachments(c)
}
