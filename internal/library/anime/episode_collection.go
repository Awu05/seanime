package anime

import (
	"cmp"
	"context"
	"fmt"
	"seanime/internal/api/anilist"
	"seanime/internal/api/metadata"
	"seanime/internal/api/metadata_provider"
	"seanime/internal/hook"
	"seanime/internal/platforms/platform"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"slices"
	"strconv"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/lo"
)

var episodeCollectionCache = result.NewBoundedCache[int, *EpisodeCollection](10)
var EpisodeCollectionFromLocalFilesCache = result.NewBoundedCache[int, *EpisodeCollection](10)

const unknownEpisodeCountPlaceholders = 12

func ClearEpisodeCollectionCache() {
	episodeCollectionCache.Clear()
	EpisodeCollectionFromLocalFilesCache.Clear()
}

type (
	// EpisodeCollection represents a collection of episodes.
	EpisodeCollection struct {
		HasMappingError bool                    `json:"hasMappingError"`
		Episodes        []*Episode              `json:"episodes"`
		Metadata        *metadata.AnimeMetadata `json:"metadata"`
		// Set when the episode count is unknown, builds the placeholder for any episode number
		newPlaceholder func(episodeNumber int) *Episode
	}
)

type NewEpisodeCollectionOptions struct {
	// AnimeMetadata can be nil, if not provided, it will be fetched from the metadata provider.
	AnimeMetadata       *metadata.AnimeMetadata
	Media               *anilist.BaseAnime
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	Logger              *zerolog.Logger
}

// NewEpisodeCollection creates a new episode collection by leveraging EntryDownloadInfo.
// The returned EpisodeCollection is cached for 6 hours.
//
// AnimeMetadata is optional, if not provided, it will be fetched from the metadata provider.
//
// Note: This is used by Torrent and Debrid streaming
func NewEpisodeCollection(ctx context.Context, opts NewEpisodeCollectionOptions) (ec *EpisodeCollection, err error) {
	if opts.Logger == nil {
		opts.Logger = new(zerolog.Nop())
	}

	if opts.Media == nil {
		return nil, fmt.Errorf("cannont create episode collectiom, media is nil")
	}

	if opts.MetadataProviderRef.IsAbsent() {
		return nil, fmt.Errorf("cannot create episode collection, metadata provider is nil")
	}

	if ec, ok := episodeCollectionCache.Get(opts.Media.ID); ok {
		opts.Logger.Debug().Msg("torrentstream: Using cached episode collection")
		return ec, nil
	}

	if opts.AnimeMetadata == nil {
		// Fetch the metadata
		opts.AnimeMetadata, err = opts.MetadataProviderRef.Get().GetAnimeMetadata(metadata.AnilistPlatform, opts.Media.ID)
		if err != nil {
			opts.AnimeMetadata = &metadata.AnimeMetadata{
				Titles:       make(map[string]string),
				Episodes:     make(map[string]*metadata.EpisodeMetadata),
				EpisodeCount: 0,
				SpecialCount: 0,
				Mappings: &metadata.AnimeMappings{
					AnilistId: opts.Media.GetID(),
				},
			}
			opts.AnimeMetadata.Titles["en"] = opts.Media.GetTitleSafe()
			opts.AnimeMetadata.Titles["x-jat"] = opts.Media.GetRomajiTitleSafe()
			err = nil
		}
	}

	profileID := util.ProfileIDFromContext(ctx)

	reqEvent := &AnimeEpisodeCollectionRequestedEvent{
		Media:             opts.Media,
		Metadata:          opts.AnimeMetadata,
		EpisodeCollection: &EpisodeCollection{},
	}
	reqEvent.ProfileID = profileID
	err = hook.GlobalHookManager.OnAnimeEpisodeCollectionRequested().Trigger(reqEvent)
	if err != nil {
		return nil, err
	}
	opts.Media = reqEvent.Media
	opts.AnimeMetadata = reqEvent.Metadata

	if reqEvent.DefaultPrevented {
		return reqEvent.EpisodeCollection, nil
	}

	ec = &EpisodeCollection{
		HasMappingError: false,
		Episodes:        make([]*Episode, 0),
		Metadata:        opts.AnimeMetadata,
	}

	// +---------------------+
	// |    Download Info    |
	// +---------------------+

	info, err := NewEntryDownloadInfo(ctx, &NewEntryDownloadInfoOptions{
		LocalFiles:          nil,
		AnimeMetadata:       opts.AnimeMetadata,
		Progress:            new(0), // Progress is 0 because we want the entire list
		Status:              new(anilist.MediaListStatusCurrent),
		Media:               opts.Media,
		MetadataProviderRef: opts.MetadataProviderRef,
	})
	if err != nil {
		opts.Logger.Error().Err(err).Msg("torrentstream: could not get media entry info")
		return nil, err
	}

	// As of v2.8.0, this should never happen, getMediaInfo always returns an anime metadata struct, even if it's not found
	// causing NewEntryDownloadInfo to return a valid list of episodes to download
	if info == nil || info.EpisodesToDownload == nil {
		opts.Logger.Debug().Msg("torrentstream: no episodes found from AniDB, using AniList")
		mediaWrapper := opts.MetadataProviderRef.Get().GetAnimeMetadataWrapper(opts.Media, nil)
		newPlaceholder := func(episodeNumber int) *Episode {
			episodeMetadata := mediaWrapper.GetEpisodeMetadata(strconv.Itoa(episodeNumber))

			return &Episode{
				Type:                  LocalFileTypeMain,
				DisplayTitle:          fmt.Sprintf("Episode %d", episodeNumber),
				EpisodeTitle:          opts.Media.GetPreferredTitle(),
				EpisodeNumber:         episodeNumber,
				AniDBEpisode:          fmt.Sprintf("%d", episodeNumber),
				AbsoluteEpisodeNumber: episodeNumber,
				ProgressNumber:        episodeNumber,
				LocalFile:             nil,
				IsDownloaded:          false,
				EpisodeMetadata: &EpisodeMetadata{
					AnidbId:  0,
					Image:    episodeMetadata.Image,
					AirDate:  "",
					Length:   0,
					Summary:  "",
					Overview: "",
					IsFiller: false,
				},
				FileMetadata:  nil,
				IsInvalid:     false,
				MetadataIssue: "",
				BaseAnime:     opts.Media,
			}
		}
		episodeCount, isGuess := fallbackEpisodeCount(opts.Media, opts.AnimeMetadata)
		for episodeNumber := 1; episodeNumber <= episodeCount; episodeNumber++ {
			ec.Episodes = append(ec.Episodes, newPlaceholder(episodeNumber))
		}
		if isGuess {
			ec.newPlaceholder = newPlaceholder
		}
		ec.HasMappingError = true
		return
	}

	if len(info.EpisodesToDownload) == 0 {
		opts.Logger.Error().Msg("torrentstream: no episodes found")
		return nil, fmt.Errorf("no episodes found")
	}

	ec.Episodes = lo.Map(info.EpisodesToDownload, func(episode *EntryDownloadEpisode, i int) *Episode {
		return episode.Episode
	})

	slices.SortStableFunc(ec.Episodes, func(i, j *Episode) int {
		return cmp.Compare(i.EpisodeNumber, j.EpisodeNumber)
	})

	event := &AnimeEpisodeCollectionEvent{
		EpisodeCollection: ec,
	}
	event.ProfileID = profileID
	err = hook.GlobalHookManager.OnAnimeEpisodeCollection().Trigger(event)
	if err != nil {
		return nil, err
	}
	ec = event.EpisodeCollection

	episodeCollectionCache.SetT(opts.Media.ID, ec, time.Minute*10)

	return
}

// fallbackEpisodeCount returns how many episodes to list when there is no download info,
// and whether that count is a guess because nothing says how many episodes have aired.
func fallbackEpisodeCount(media *anilist.BaseAnime, animeMetadata *metadata.AnimeMetadata) (count int, isGuess bool) {
	if count := media.GetCurrentEpisodeCount(); count != -1 {
		return count, false
	}
	if status := media.GetStatus(); status != nil && *status == anilist.MediaStatusNotYetReleased {
		return 0, false
	}
	if format := media.GetFormat(); format != nil && *format == anilist.MediaFormatMovie {
		return 1, false
	}
	if count := animeMetadata.GetMainEpisodeCount(); count > 0 {
		return count, false
	}
	return unknownEpisodeCountPlaceholders, true
}

/////////

type NewEpisodeCollectionFromLocalFilesOptions struct {
	LocalFiles          []*LocalFile
	Media               *anilist.BaseAnime
	AnimeCollection     *anilist.AnimeCollection
	PlatformRef         *util.Ref[platform.Platform]
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	Logger              *zerolog.Logger
}

func NewEpisodeCollectionFromLocalFiles(ctx context.Context, opts NewEpisodeCollectionFromLocalFilesOptions) (*EpisodeCollection, error) {
	if opts.Logger == nil {
		opts.Logger = new(zerolog.Nop())
	}

	// Make sure to keep the local files from the media only
	opts.LocalFiles = lo.Filter(opts.LocalFiles, func(lf *LocalFile, i int) bool {
		return lf.MediaId == opts.Media.GetID()
	})

	// Create a new media entry
	entry, err := NewEntry(ctx, &NewEntryOptions{
		MediaId:             opts.Media.GetID(),
		LocalFiles:          opts.LocalFiles,
		AnimeCollection:     opts.AnimeCollection,
		PlatformRef:         opts.PlatformRef,
		MetadataProviderRef: opts.MetadataProviderRef,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot play local file, could not create entry: %w", err)
	}

	// Should be cached if it exists
	animeMetadata, err := opts.MetadataProviderRef.Get().GetAnimeMetadata(metadata.AnilistPlatform, opts.Media.ID)
	if err != nil {
		animeMetadata = &metadata.AnimeMetadata{
			Titles:       make(map[string]string),
			Episodes:     make(map[string]*metadata.EpisodeMetadata),
			EpisodeCount: 0,
			SpecialCount: 0,
			Mappings: &metadata.AnimeMappings{
				AnilistId: opts.Media.GetID(),
			},
		}
		animeMetadata.Titles["en"] = opts.Media.GetTitleSafe()
		animeMetadata.Titles["x-jat"] = opts.Media.GetRomajiTitleSafe()
		err = nil
	}

	ec := &EpisodeCollection{
		HasMappingError: false,
		Episodes:        entry.Episodes,
		Metadata:        animeMetadata,
	}

	return ec, nil
}

/////////

func (ec *EpisodeCollection) FindEpisodeByNumber(episodeNumber int) (*Episode, bool) {
	for _, episode := range ec.Episodes {
		if episode.EpisodeNumber == episodeNumber {
			return episode, true
		}
	}
	return nil, false
}

func (ec *EpisodeCollection) FindEpisodeByAniDB(anidbEpisode string) (*Episode, bool) {
	for _, episode := range ec.Episodes {
		if episode.AniDBEpisode == anidbEpisode {
			return episode, true
		}
	}
	return nil, false
}

// EpisodeToStream finds the episode for a stream that is starting.
// When the episode count is unknown, any episode number can be streamed, not only the listed placeholders.
func (ec *EpisodeCollection) EpisodeToStream(anidbEpisode string) (*Episode, bool) {
	if episode, ok := ec.FindEpisodeByAniDB(anidbEpisode); ok {
		return episode, true
	}
	if ec.newPlaceholder == nil {
		return nil, false
	}
	episodeNumber, err := strconv.Atoi(anidbEpisode)
	if err != nil || episodeNumber < 1 {
		return nil, false
	}
	return ec.newPlaceholder(episodeNumber), true
}

// ExtendPlaceholders lists placeholder episodes up to episodeNumber when the episode count is unknown.
func (ec *EpisodeCollection) ExtendPlaceholders(episodeNumber int) {
	if ec.newPlaceholder == nil {
		return
	}
	for n := len(ec.Episodes) + 1; n <= episodeNumber; n++ {
		ec.Episodes = append(ec.Episodes, ec.newPlaceholder(n))
	}
}

// GetMainLocalFiles returns the *main* local files.
func (ec *EpisodeCollection) GetMainLocalFiles() ([]*Episode, bool) {
	ret := make([]*Episode, 0)
	for _, episode := range ec.Episodes {
		if episode.LocalFile == nil || episode.LocalFile.IsMain() {
			ret = append(ret, episode)
		}
	}
	if len(ret) == 0 {
		return nil, false
	}
	return ret, true
}

// FindNextEpisode returns the *main* local file whose episode number is after the given local file.
func (ec *EpisodeCollection) FindNextEpisode(current *Episode) (*Episode, bool) {
	episodes, ok := ec.GetMainLocalFiles()
	if !ok {
		return nil, false
	}
	// Get the local file whose episode number is after the given local file
	var next *Episode
	for _, e := range episodes {
		if e.GetEpisodeNumber() == current.GetEpisodeNumber()+1 {
			next = e
			break
		}
	}
	if next == nil {
		return nil, false
	}
	return next, true
}
