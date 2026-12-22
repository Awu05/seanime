package torrentstream

import (
	"net/url"
	"seanime/internal/directstream"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// TestExternalPlayerStreamingUrlCarriesTheStreamToken guards external player links (VLC, mpv):
// they can't send the login cookie, so the URL itself must carry the profile's stream token -
// and a well-formed query even when no server-password HMAC token is added.
func TestExternalPlayerStreamingUrlCarriesTheStreamToken(t *testing.T) {
	tc := newTestTorrentClient(t)
	tor := addTestTorrent(t, tc, "Show - 01.mkv")

	repo := &Repository{
		logger:              util.NewLogger(),
		directStreamManager: &directstream.Manager{},
		streamTokenFunc:     func() string { return "stream-token" },
	}
	repo.client = NewClient(repo)
	t.Cleanup(func() { unregisterClient(repo.client) })
	repo.client.torrentClient.Store(tc)
	repo.client.currentFile = mo.Some(tor.Files()[0])

	raw := repo.client.GetExternalPlayerStreamingUrl("living-room-tv")
	u, err := url.Parse(strings.NewReplacer("{{SCHEME}}", "http", "{{HOST}}", "seanime.local").Replace(raw))
	require.NoError(t, err)
	require.Equal(t, "/api/v1/torrentstream/stream/Show - 01.mkv", u.Path)
	require.Equal(t, "stream-token", u.Query().Get("auth_token"))
	require.Equal(t, "living-room-tv", u.Query().Get("clientId"))
}

// TestLocalStreamingUrl guards the URL the transcoder reads a torrent file from: it must point at the
// server's own address, not the external player address, and carry the same authorization.
func TestLocalStreamingUrl(t *testing.T) {
	tc := newTestTorrentClient(t)
	tor := addTestTorrent(t, tc, "Show - 01.mkv")

	newRepo := func(localServerURI string) *Repository {
		repo := &Repository{
			logger:              util.NewLogger(),
			directStreamManager: &directstream.Manager{},
			streamTokenFunc:     func() string { return "stream-token" },
			localServerURI:      localServerURI,
		}
		repo.client = NewClient(repo)
		t.Cleanup(func() { unregisterClient(repo.client) })
		repo.client.torrentClient.Store(tc)
		return repo
	}

	t.Run("points at the server itself", func(t *testing.T) {
		repo := newRepo("https://127.0.0.1:43211")

		u, err := url.Parse(repo.client.GetLocalStreamingUrl(tor.Files()[0], "client-1"))
		require.NoError(t, err)
		require.Equal(t, "https", u.Scheme)
		require.Equal(t, "127.0.0.1:43211", u.Host)
		require.Equal(t, "/api/v1/torrentstream/stream/Show - 01.mkv", u.Path)
		require.Equal(t, "stream-token", u.Query().Get("auth_token"))
		require.Equal(t, "client-1", u.Query().Get("clientId"))
	})

	t.Run("empty without the server address", func(t *testing.T) {
		repo := newRepo("")

		require.Empty(t, repo.client.GetLocalStreamingUrl(tor.Files()[0], "client-1"))
	})
}
