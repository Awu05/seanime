package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/database/db_bridge"
	"seanime/internal/library/anime"
	"seanime/internal/testutil"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalFilesForPaths(t *testing.T) {
	lfs := []*anime.LocalFile{
		{Path: "/library/show/episode-01.mkv"},
		{Path: "/library/show/episode-02.mkv"},
	}

	t.Run("returns scanned files only", func(t *testing.T) {
		// delete requests should resolve to files already known by the scanner
		selected, err := localFilesForPaths(lfs, []string{
			"/library/show/episode-01.mkv",
			"/library/show/episode-01.mkv",
		})

		require.NoError(t, err)
		require.Len(t, selected, 1)
		assert.Equal(t, "/library/show/episode-01.mkv", selected[0].Path)
	})

	t.Run("rejects arbitrary paths", func(t *testing.T) {
		// request body paths should not become raw filesystem delete targets
		selected, err := localFilesForPaths(lfs, []string{"/etc/passwd"})

		require.Error(t, err)
		assert.Nil(t, selected)
	})
}

func TestHandleDeleteLocalFiles(t *testing.T) {
	setup := func(t *testing.T) (*Handler, string) {
		env := testutil.NewTestEnv(t)
		db_bridge.ClearAllLocalFilesCache()
		t.Cleanup(db_bridge.ClearAllLocalFilesCache)
		return &Handler{App: &core.App{Database: env.NewDatabase(""), Logger: env.Logger()}}, t.TempDir()
	}

	writeFile := func(t *testing.T, path string) *anime.LocalFile {
		require.NoError(t, os.WriteFile(path, []byte("video"), 0o644))
		return &anime.LocalFile{Path: path}
	}

	// A directory that is not empty cannot be removed on any platform
	makeUndeletable := func(t *testing.T, path string) *anime.LocalFile {
		require.NoError(t, os.Mkdir(path, 0o755))
		writeFile(t, filepath.Join(path, "child"))
		return &anime.LocalFile{Path: path}
	}

	deleteFiles := func(t *testing.T, h *Handler, lfs ...*anime.LocalFile) *httptest.ResponseRecorder {
		paths := make([]string, 0, len(lfs))
		for _, lf := range lfs {
			paths = append(paths, lf.Path)
		}
		body, err := json.Marshal(map[string]any{"paths": paths})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/library/local-files", strings.NewReader(string(body)))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		require.NoError(t, h.HandleDeleteLocalFiles(echo.New().NewContext(req, rec)))
		return rec
	}

	// Reads from the database rather than the cache
	savedPaths := func(t *testing.T, h *Handler) []string {
		db_bridge.ClearAllLocalFilesCache()
		lfs, _, err := db_bridge.GetLocalFiles(h.App.Database, "")
		require.NoError(t, err)
		paths := make([]string, 0, len(lfs))
		for _, lf := range lfs {
			paths = append(paths, lf.Path)
		}
		return paths
	}

	t.Run("deletes the selected files only", func(t *testing.T) {
		h, dir := setup(t)
		selected := writeFile(t, filepath.Join(dir, "01.mkv"))
		kept := writeFile(t, filepath.Join(dir, "02.mkv"))
		_, err := db_bridge.InsertLocalFiles(h.App.Database, "", []*anime.LocalFile{selected, kept})
		require.NoError(t, err)

		rec := deleteFiles(t, h, selected)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.NoFileExists(t, selected.Path)
		assert.FileExists(t, kept.Path)
		assert.Equal(t, []string{kept.Path}, savedPaths(t, h))
	})

	t.Run("forgets deleted files when another one fails", func(t *testing.T) {
		h, dir := setup(t)
		first := writeFile(t, filepath.Join(dir, "01.mkv"))
		failing := makeUndeletable(t, filepath.Join(dir, "02.mkv"))
		last := writeFile(t, filepath.Join(dir, "03.mkv"))
		_, err := db_bridge.InsertLocalFiles(h.App.Database, "", []*anime.LocalFile{first, failing, last})
		require.NoError(t, err)

		rec := deleteFiles(t, h, first, failing, last)

		assert.NotEqual(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), "could not delete 1 of 3 files: 02.mkv")
		assert.NotContains(t, rec.Body.String(), "01.mkv")
		assert.NoFileExists(t, first.Path)
		assert.NoFileExists(t, last.Path)
		assert.Equal(t, []string{failing.Path}, savedPaths(t, h))
	})

	t.Run("keeps every file listed when none could be deleted", func(t *testing.T) {
		h, dir := setup(t)
		failing := makeUndeletable(t, filepath.Join(dir, "01.mkv"))
		_, err := db_bridge.InsertLocalFiles(h.App.Database, "", []*anime.LocalFile{failing})
		require.NoError(t, err)

		rec := deleteFiles(t, h, failing)

		assert.NotEqual(t, http.StatusOK, rec.Code)
		assert.Equal(t, []string{failing.Path}, savedPaths(t, h))
	})
}
