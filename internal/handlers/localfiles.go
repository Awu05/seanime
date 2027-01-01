package handlers

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/database/db_bridge"
	"seanime/internal/library/anime"
	"seanime/internal/library/filesystem"
	"seanime/internal/library_explorer"
	"strings"
	"time"

	"github.com/goccy/go-json"
	"github.com/labstack/echo/v4"
	"github.com/samber/lo"
	"github.com/sourcegraph/conc/pool"
)

// HandleGetLocalFiles
//
//	@summary returns all local files.
//	@desc Reminder that local files are scanned from the library path.
//	@route /api/v1/library/local-files [GET]
//	@returns []anime.LocalFile
func (h *Handler) HandleGetLocalFiles(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	profileID := core.GetProfileIDFromContext(c)
	lfs, _, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, lfs)
}

func (h *Handler) HandleDumpLocalFilesToFile(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	profileID := core.GetProfileIDFromContext(c)
	lfs, _, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	filename := fmt.Sprintf("seanime-localfiles-%s.json", time.Now().Format("2006-01-02_15-04-05"))

	c.Response().Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Response().Header().Set("Content-Type", "application/json")

	jsonData, err := json.MarshalIndent(lfs, "", "  ")
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return c.Blob(200, "application/json", jsonData)
}

// HandleImportLocalFiles
//
//	@summary imports local files from the given path.
//	@desc This will import local files from the given path.
//	@desc The response is ignored, the client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-files/import [POST]
func (h *Handler) HandleImportLocalFiles(c echo.Context) error {
	type body struct {
		DataFilePath string `json:"dataFilePath"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	if err := h.guardStrictFilesystemPath(c, b.DataFilePath); err != nil {
		return err
	}

	contentB, err := os.ReadFile(b.DataFilePath)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	var lfs []*anime.LocalFile
	if err := json.Unmarshal(contentB, &lfs); err != nil {
		return h.RespondWithError(c, err)
	}

	if len(lfs) == 0 {
		return h.RespondWithError(c, errors.New("no local files found"))
	}

	profileID := core.GetProfileIDFromContext(c)
	_, err = db_bridge.InsertLocalFiles(h.App.Database, profileID, lfs)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	h.App.Database.TrimLocalFileEntries()

	anime.ClearMissingEpisodesCache()

	return h.RespondWithData(c, true)
}

// HandleLocalFileBulkAction
//
//	@summary performs an action on all local files.
//	@desc This will perform the given action on all local files.
//	@desc The response is ignored, the client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-files [POST]
//	@returns []anime.LocalFile
func (h *Handler) HandleLocalFileBulkAction(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		Action string `json:"action"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	profileID := core.GetProfileIDFromContext(c)

	// Get all the local files
	lfs, lfsId, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	switch b.Action {
	case "lock":
		for _, lf := range lfs {
			// Note: Don't lock local files that are not associated with a media.
			// Else refreshing the library will ignore them.
			if lf.MediaId != 0 {
				lf.Locked = true
			}
		}
	case "unlock":
		for _, lf := range lfs {
			lf.Locked = false
		}
	}

	// Save the local files
	retLfs, err := db_bridge.SaveLocalFiles(h.App.Database, profileID, lfsId, lfs)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	return h.RespondWithData(c, retLfs)
}

// HandleUpdateLocalFileData
//
//	@summary updates the local file with the given path.
//	@desc This will update the local file with the given path.
//	@desc The response is ignored, the client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-file [PATCH]
//	@returns []anime.LocalFile
func (h *Handler) HandleUpdateLocalFileData(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		Path     string                   `json:"path"`
		Metadata *anime.LocalFileMetadata `json:"metadata"`
		Locked   bool                     `json:"locked"`
		Ignored  bool                     `json:"ignored"`
		MediaId  int                      `json:"mediaId"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	profileID := core.GetProfileIDFromContext(c)

	// Get all the local files
	lfs, lfsId, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	lf, found := lo.Find(lfs, func(i *anime.LocalFile) bool {
		return i.HasSamePath(b.Path)
	})
	if !found {
		return h.RespondWithError(c, errors.New("local file not found"))
	}
	lf.Metadata = b.Metadata
	lf.Locked = b.Locked
	lf.Ignored = b.Ignored
	lf.MediaId = b.MediaId

	// Save the local files
	retLfs, err := db_bridge.SaveLocalFiles(h.App.Database, profileID, lfsId, lfs)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	anime.ClearMissingEpisodesCache()

	return h.RespondWithData(c, retLfs)
}

// HandleSuperUpdateLocalFiles
//
//	@summary updates local files with the given paths.
//	@desc The client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-files/super-update [PATCH]
//	@returns bool
func (h *Handler) HandleSuperUpdateLocalFiles(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		Files []*library_explorer.SuperUpdateFileOptions `json:"files"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}
	profileID := core.GetProfileIDFromContext(c)

	// Super update the files
	err := h.App.LibraryExplorer.SuperUpdateFiles(profileID, b.Files)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	anime.ClearMissingEpisodesCache()

	return h.RespondWithData(c, true)
}

// HandleUpdateLocalFiles
//
//	@summary updates local files with the given paths.
//	@desc The client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-files [PATCH]
//	@returns bool
func (h *Handler) HandleUpdateLocalFiles(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		Paths   []string `json:"paths"`
		Action  string   `json:"action"`
		MediaId int      `json:"mediaId,omitempty"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	profileID := core.GetProfileIDFromContext(c)

	// Get all the local files
	lfs, lfsId, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	// Update the files
	for _, path := range b.Paths {
		lf, found := lo.Find(lfs, func(i *anime.LocalFile) bool {
			return i.HasSamePath(path)
		})
		if !found {
			continue
		}
		switch b.Action {
		case "lock":
			lf.Locked = true
		case "unlock":
			lf.Locked = false
		case "ignore":
			lf.MediaId = 0
			lf.Ignored = true
			lf.Locked = false
		case "unignore":
			lf.Ignored = false
			lf.Locked = false
		case "unmatch":
			lf.MediaId = 0
			lf.Locked = false
			lf.Ignored = false
		case "match":
			lf.MediaId = b.MediaId
			lf.Locked = true
			lf.Ignored = false
		}
	}

	// Save the local files
	_, err = db_bridge.SaveLocalFiles(h.App.Database, profileID, lfsId, lfs)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	anime.ClearMissingEpisodesCache()

	return h.RespondWithData(c, true)
}

// HandleDeleteLocalFiles
//
//	@summary deletes local files with the given paths.
//	@desc This will delete the local files with the given paths.
//	@desc The client should refetch the entire library collection and media entry.
//	@route /api/v1/library/local-files [DELETE]
//	@returns bool
func (h *Handler) HandleDeleteLocalFiles(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	type body struct {
		Paths []string `json:"paths"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return h.RespondWithError(c, err)
	}

	profileID := core.GetProfileIDFromContext(c)

	// Get all the local files
	lfs, lfsId, err := db_bridge.GetLocalFiles(h.App.Database, profileID)
	if err != nil {
		return h.RespondWithError(c, err)
	}
	selectedFiles, err := localFilesForPaths(lfs, b.Paths)
	if err != nil {
		return h.RespondWithError(c, err)
	}

	deletedFiles, deleteErr := removeFilesFromDisk(selectedFiles)
	if len(deletedFiles) == 0 && deleteErr != nil {
		return h.RespondWithError(c, deleteErr)
	}

	// Remove the files from the list
	lfs = lo.Filter(lfs, func(i *anime.LocalFile, _ int) bool {
		return !lo.ContainsBy(deletedFiles, func(lf *anime.LocalFile) bool {
			return lf.HasSamePath(i.Path)
		})
	})

	// Save the local files
	_, err = db_bridge.SaveLocalFiles(h.App.Database, profileID, lfsId, lfs)
	if err != nil {
		return h.RespondWithError(c, errors.Join(deleteErr, err))
	}

	anime.ClearMissingEpisodesCache()

	go h.App.UpdateLibrarySize(true)

	if deleteErr != nil {
		return h.RespondWithError(c, deleteErr)
	}

	return h.RespondWithData(c, true)
}

// removeFilesFromDisk tries to delete every file and returns the ones that were deleted.
// The error names each file that could not be deleted.
func removeFilesFromDisk(files []*anime.LocalFile) ([]*anime.LocalFile, error) {
	errs := make([]error, len(files))
	p := pool.New()
	for i, lf := range files {
		p.Go(func() {
			errs[i] = os.Remove(lf.Path)
		})
	}
	p.Wait()

	deleted := make([]*anime.LocalFile, 0, len(files))
	failures := make([]string, 0)
	for i, lf := range files {
		err := errs[i]
		if err == nil {
			deleted = append(deleted, lf)
			continue
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		failures = append(failures, fmt.Sprintf("%s (%v)", filepath.Base(lf.Path), err))
	}

	if len(failures) > 0 {
		return deleted, fmt.Errorf("could not delete %d of %d files: %s", len(failures), len(files), strings.Join(failures, ", "))
	}
	return deleted, nil
}

func localFilesForPaths(lfs []*anime.LocalFile, paths []string) ([]*anime.LocalFile, error) {
	ret := make([]*anime.LocalFile, 0, len(paths))
	for _, path := range paths {
		lf, found := lo.Find(lfs, func(i *anime.LocalFile) bool {
			return i.HasSamePath(path)
		})
		if !found {
			return nil, fmt.Errorf("local file not found: %s", path)
		}
		ret = append(ret, lf)
	}

	return lo.UniqBy(ret, func(lf *anime.LocalFile) string {
		return lf.Path
	}), nil
}

// HandleRemoveEmptyDirectories
//
//	@summary removes empty directories.
//	@desc This will remove empty directories in the library path.
//	@route /api/v1/library/empty-directories [DELETE]
//	@returns bool
func (h *Handler) HandleRemoveEmptyDirectories(c echo.Context) error {
	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	libraryPaths, err := h.App.Database.GetAllLibraryPathsFromSettings()
	if err != nil {
		return h.RespondWithError(c, err)
	}

	for _, path := range libraryPaths {
		filesystem.RemoveEmptyDirectories(path, h.App.Logger)
	}

	return h.RespondWithData(c, true)
}
