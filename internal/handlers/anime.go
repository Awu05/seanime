package handlers

import (
	"seanime/internal/core"
	"seanime/internal/library/anime"
	"strconv"

	"github.com/labstack/echo/v4"
)

func (h *Handler) getAnimeEpisodeCollection(c echo.Context, mId int) (*anime.EpisodeCollection, error) {

	h.App.AddOnRefreshAnilistCollectionFunc("HandleGetAnimeEpisodeCollection", func() {
		anime.ClearEpisodeCollectionCache()
	})

	session := h.getStreamSession(c)

	completeAnime, animeMetadata, err := session.TorrentStream.GetMediaInfo(c.Request().Context(), mId)
	if err != nil {
		return nil, err
	}

	ec, err := anime.NewEpisodeCollection(c.Request().Context(), anime.NewEpisodeCollectionOptions{
		AnimeMetadata:       animeMetadata,
		Media:               completeAnime.ToBaseAnime(),
		MetadataProviderRef: h.App.MetadataProviderRef,
		Logger:              h.App.Logger,
	})
	if err != nil {
		return nil, err
	}

	// When the episode count is unknown, list the next episode to watch even past the placeholders
	if ec.HasMappingError {
		if animeCollection, err := h.getAnilistPlatform(c).GetAnimeCollection(c.Request().Context(), false); err == nil && animeCollection != nil {
			if listEntry, found := animeCollection.GetListEntryFromAnimeId(mId); found {
				ec.ExtendPlaceholders(listEntry.GetProgressSafe() + 1)
			}
		}
	}

	h.App.FillerManager.HydrateEpisodeFillerData(mId, ec.Episodes, core.GetProfileIDFromContext(c))

	return ec, nil
}

// HandleGetAnimeEpisodeCollection
//
//	@summary gets list of main episodes
//	@desc This returns a list of main episodes for the given AniList anime media id.
//	@desc It also loads the episode list into the different modules.
//	@returns anime.EpisodeCollection
//	@param id - int - true - "AniList anime media ID"
//	@route /api/v1/anime/episode-collection/{id} [GET]
func (h *Handler) HandleGetAnimeEpisodeCollection(c echo.Context) error {
	mId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return h.RespondWithError(c, err)
	}

	ec, err := h.getAnimeEpisodeCollection(c, mId)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, ec)
}
