package anime_test

import (
	"seanime/internal/api/anilist"
	"seanime/internal/api/metadata"
	"seanime/internal/api/metadata_provider"
	"seanime/internal/library/anime"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/require"
)

// newEpisodeCollectionWithoutMapping builds a collection for media that has no metadata mapping.
// animeMetadata nil means the metadata lists no episodes.
func newEpisodeCollectionWithoutMapping(t *testing.T, media *anilist.BaseAnime, animeMetadata *metadata.AnimeMetadata) *anime.EpisodeCollection {
	t.Helper()
	anime.ClearEpisodeCollectionCache()
	t.Cleanup(anime.ClearEpisodeCollectionCache)

	if animeMetadata == nil {
		animeMetadata = anime.NewAnimeMetadataFromEpisodeCount(media, nil)
	}

	env := testutil.NewTestEnv(t)
	provider := metadata_provider.NewTestProviderWithEnv(env, env.MustNewDatabase(util.NewLogger()))

	ec, err := anime.NewEpisodeCollection(t.Context(), anime.NewEpisodeCollectionOptions{
		AnimeMetadata:       animeMetadata,
		Media:               media,
		MetadataProviderRef: util.NewRef(provider),
	})
	require.NoError(t, err)
	require.True(t, ec.HasMappingError)
	return ec
}

// unknownCountMedia has no episode count and no airing schedule, like many adult entries on AniList.
func unknownCountMedia(id int, status anilist.MediaStatus, format anilist.MediaFormat) *anilist.BaseAnime {
	return &anilist.BaseAnime{
		ID:     id,
		Status: new(status),
		Format: new(format),
		Title:  &anilist.BaseAnime_Title{Romaji: new("Unknown count")},
	}
}

func episodeNumbers(ec *anime.EpisodeCollection) []int {
	ret := make([]int, 0, len(ec.Episodes))
	for _, episode := range ec.Episodes {
		ret = append(ret, episode.EpisodeNumber)
	}
	return ret
}

func TestNewEpisodeCollectionWithoutMappingEpisodeCount(t *testing.T) {
	twelve := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}

	tests := []struct {
		name          string
		media         *anilist.BaseAnime
		animeMetadata func(media *anilist.BaseAnime) *metadata.AnimeMetadata
		want          []int
	}{
		{
			name:  "unknown count lists placeholders",
			media: unknownCountMedia(900001, anilist.MediaStatusReleasing, anilist.MediaFormatOna),
			want:  twelve,
		},
		{
			name:  "unknown count of a movie lists one episode",
			media: unknownCountMedia(900002, anilist.MediaStatusReleasing, anilist.MediaFormatMovie),
			want:  []int{1},
		},
		{
			name:  "unknown count of an unreleased show lists nothing",
			media: unknownCountMedia(900003, anilist.MediaStatusNotYetReleased, anilist.MediaFormatTv),
			want:  []int{},
		},
		{
			name:  "unknown AniList count uses the metadata episode count",
			media: unknownCountMedia(900004, anilist.MediaStatusReleasing, anilist.MediaFormatOva),
			animeMetadata: func(media *anilist.BaseAnime) *metadata.AnimeMetadata {
				// No air dates, so the download info can't count aired episodes
				return anime.NewAnimeMetadataFromEpisodeCount(media, []int{1, 2, 3, 4})
			},
			want: []int{1, 2, 3, 4},
		},
		{
			name: "zero aired episodes lists nothing",
			media: &anilist.BaseAnime{
				ID:                900005,
				Status:            new(anilist.MediaStatusReleasing),
				Format:            new(anilist.MediaFormatTv),
				Title:             &anilist.BaseAnime_Title{Romaji: new("Nothing aired")},
				NextAiringEpisode: &anilist.BaseAnime_NextAiringEpisode{Episode: 1},
			},
			want: []int{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var animeMetadata *metadata.AnimeMetadata
			if tt.animeMetadata != nil {
				animeMetadata = tt.animeMetadata(tt.media)
			}

			ec := newEpisodeCollectionWithoutMapping(t, tt.media, animeMetadata)

			require.Equal(t, tt.want, episodeNumbers(ec))
		})
	}
}

func TestEpisodeCollectionEpisodeToStream(t *testing.T) {
	t.Run("unknown count streams episodes past the placeholders", func(t *testing.T) {
		ec := newEpisodeCollectionWithoutMapping(t, unknownCountMedia(900011, anilist.MediaStatusReleasing, anilist.MediaFormatTv), nil)

		episode, found := ec.EpisodeToStream("1")
		require.True(t, found)
		require.Equal(t, 1, episode.EpisodeNumber)

		episode, found = ec.EpisodeToStream("13")
		require.True(t, found)
		require.Equal(t, 13, episode.EpisodeNumber)
		require.Equal(t, "13", episode.AniDBEpisode)
		require.Equal(t, 13, episode.ProgressNumber)

		_, found = ec.EpisodeToStream("S1")
		require.False(t, found)
		_, found = ec.EpisodeToStream("0")
		require.False(t, found)
	})

	t.Run("known count only streams listed episodes", func(t *testing.T) {
		ec := newEpisodeCollectionWithoutMapping(t, unknownCountMedia(900012, anilist.MediaStatusReleasing, anilist.MediaFormatMovie), nil)

		_, found := ec.EpisodeToStream("1")
		require.True(t, found)
		_, found = ec.EpisodeToStream("2")
		require.False(t, found)
	})
}

func TestEpisodeCollectionExtendPlaceholders(t *testing.T) {
	t.Run("unknown count lists placeholders up to the given episode", func(t *testing.T) {
		ec := newEpisodeCollectionWithoutMapping(t, unknownCountMedia(900021, anilist.MediaStatusReleasing, anilist.MediaFormatTv), nil)

		ec.ExtendPlaceholders(15)
		require.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, episodeNumbers(ec))

		// Never shrinks the list
		ec.ExtendPlaceholders(3)
		require.Len(t, ec.Episodes, 15)
	})

	t.Run("known count is left alone", func(t *testing.T) {
		ec := newEpisodeCollectionWithoutMapping(t, unknownCountMedia(900022, anilist.MediaStatusReleasing, anilist.MediaFormatMovie), nil)

		ec.ExtendPlaceholders(5)
		require.Equal(t, []int{1}, episodeNumbers(ec))
	})
}
