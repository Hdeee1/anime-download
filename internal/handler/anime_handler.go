package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"anime-download/internal/archiver"
	"anime-download/internal/catalog"
	"anime-download/internal/model"
	"anime-download/internal/organizer"
)

type EpisodeBusyChecker interface {
	IsEpisodeBusy(animeID string, season, episode int) bool
}

type AnimeHandler struct {
	catalog     *catalog.CatalogService
	busyChecker EpisodeBusyChecker
}

func NewAnimeHandler(catalog *catalog.CatalogService, busyChecker ...EpisodeBusyChecker) *AnimeHandler {
	var checker EpisodeBusyChecker
	if len(busyChecker) > 0 {
		checker = busyChecker[0]
	}
	return &AnimeHandler{
		catalog:     catalog,
		busyChecker: checker,
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(model.APIResponse{
		Success: true,
		Data:    data,
		Error:   nil,
	})
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(model.APIResponse{
		Success: false,
		Data:    nil,
		Error:   &message,
	})
}

// GetAllAnime handles GET /api/anime
func (h *AnimeHandler) GetAllAnime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	summaries := h.catalog.GetAllAnime()
	writeJSON(w, http.StatusOK, summaries)
}

// GetAnimeDetail handles GET /api/anime/{id}
func (h *AnimeHandler) GetAnimeDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// Go 1.22 path value or fallback prefix trim
	id := r.PathValue("id")
	if id == "" {
		id = strings.TrimPrefix(r.URL.Path, "/api/anime/")
	}

	if id == "" {
		writeError(w, http.StatusBadRequest, "Missing anime ID")
		return
	}

	detail, err := h.catalog.GetAnimeDetail(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

// ReloadCatalog handles POST /api/anime/reload
func (h *AnimeHandler) ReloadCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if err := h.catalog.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to reload catalog: "+err.Error())
		return
	}

	all := h.catalog.GetAllAnime()
	writeJSON(w, http.StatusOK, map[string]any{
		"message":    "Catalog reloaded successfully",
		"totalAnime": len(all),
	})
}

// ImportAnime handles POST /api/anime
func (h *AnimeHandler) ImportAnime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.ImportAnimeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request payload: "+err.Error())
		return
	}

	detail, err := h.catalog.AddOrUpdateAnime(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, detail)
}

// UpdateEpisodeURL handles PUT /api/anime/{id}/seasons/{season}/episodes/{episode}
func (h *AnimeHandler) UpdateEpisodeURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	animeID := r.PathValue("id")
	if animeID == "" {
		writeError(w, http.StatusBadRequest, "Missing anime ID")
		return
	}

	seasonStr := r.PathValue("season")
	seasonNum, err := strconv.Atoi(seasonStr)
	if err != nil || seasonNum <= 0 {
		writeError(w, http.StatusBadRequest, "Invalid season number")
		return
	}

	episodeStr := r.PathValue("episode")
	episodeNum, err := strconv.Atoi(episodeStr)
	if err != nil || episodeNum <= 0 {
		writeError(w, http.StatusBadRequest, "Invalid episode number")
		return
	}

	var req model.UpdateEpisodeURLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request payload: "+err.Error())
		return
	}

	cleanURL := strings.TrimSpace(req.URL)
	if cleanURL == "" {
		writeError(w, http.StatusBadRequest, "URL cannot be empty")
		return
	}
	if !strings.HasPrefix(cleanURL, "http://") && !strings.HasPrefix(cleanURL, "https://") {
		writeError(w, http.StatusBadRequest, "URL must start with http:// or https://")
		return
	}

	if h.busyChecker != nil && h.busyChecker.IsEpisodeBusy(animeID, seasonNum, episodeNum) {
		writeError(w, http.StatusConflict, fmt.Sprintf("Episode %d is currently downloading or queued; please cancel the download before updating its URL", episodeNum))
		return
	}

	detail, err := h.catalog.UpdateEpisodeURL(animeID, seasonNum, episodeNum, cleanURL)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

// GetArchiveFormats handles GET /api/archive/formats
func (h *AnimeHandler) GetArchiveFormats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"defaultFormat": archiver.DefaultFormat(),
		"formats":       archiver.AvailableFormats(),
	})
}

// ArchiveEpisode handles POST /api/anime/{id}/seasons/{season}/episodes/{episode}/archive
func (h *AnimeHandler) ArchiveEpisode(w http.ResponseWriter, r *http.Request) {
	h.handleSingleStorageAction(w, r, true)
}

// ExtractEpisode handles POST /api/anime/{id}/seasons/{season}/episodes/{episode}/extract
func (h *AnimeHandler) ExtractEpisode(w http.ResponseWriter, r *http.Request) {
	h.handleSingleStorageAction(w, r, false)
}

// BatchArchiveAnime handles POST /api/anime/{id}/archive
func (h *AnimeHandler) BatchArchiveAnime(w http.ResponseWriter, r *http.Request) {
	h.handleBatchStorageAction(w, r, true)
}

// BatchExtractAnime handles POST /api/anime/{id}/extract
func (h *AnimeHandler) BatchExtractAnime(w http.ResponseWriter, r *http.Request) {
	h.handleBatchStorageAction(w, r, false)
}

// ScanLibrary handles POST /api/library/scan
func (h *AnimeHandler) ScanLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	items, err := organizer.ScanLibrary(h.catalog)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to scan library: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"totalFound": len(items),
		"items":      items,
	})
}

// OrganizeLibrary handles POST /api/library/organize
func (h *AnimeHandler) OrganizeLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req model.LibraryOrganizeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request payload: "+err.Error())
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "At least one item is required")
		return
	}

	res, err := organizer.OrganizeLibrary(h.catalog, req.Items)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *AnimeHandler) handleSingleStorageAction(w http.ResponseWriter, r *http.Request, isArchive bool) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	animeID := r.PathValue("id")
	if animeID == "" {
		writeError(w, http.StatusBadRequest, "Missing anime ID")
		return
	}

	seasonNum, err := strconv.Atoi(r.PathValue("season"))
	if err != nil || seasonNum <= 0 {
		writeError(w, http.StatusBadRequest, "Invalid season number")
		return
	}

	episodeNum, err := strconv.Atoi(r.PathValue("episode"))
	if err != nil || episodeNum <= 0 {
		writeError(w, http.StatusBadRequest, "Invalid episode number")
		return
	}

	var req model.ArchiveActionRequest
	if r.Body != nil {
		if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil && decErr != io.EOF {
			writeError(w, http.StatusBadRequest, "Invalid request payload: "+decErr.Error())
			return
		}
	}

	var normFormat string
	if isArchive {
		normFormat, err = archiver.NormalizeFormat(req.Format)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if h.busyChecker != nil && h.busyChecker.IsEpisodeBusy(animeID, seasonNum, episodeNum) {
		writeError(w, http.StatusConflict, fmt.Sprintf("Episode %d is currently downloading or queued", episodeNum))
		return
	}

	title, _, err := h.catalog.FindEpisode(animeID, seasonNum, episodeNum)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	storage := h.catalog.ResolveEpisodeStorage(title, seasonNum, episodeNum)
	if storage.StorageStatus == model.StorageMissing {
		writeError(w, http.StatusNotFound, "Episode file not found on disk")
		return
	}
	if isArchive && storage.StorageStatus == model.StorageArchived {
		writeError(w, http.StatusConflict, "Episode is already archived")
		return
	}
	if !isArchive && storage.StorageStatus == model.StorageVideo {
		writeError(w, http.StatusConflict, "Episode is already extracted as video")
		return
	}

	res, statusCode, actionErr := h.executeEpisodeStorageAction(r, animeID, seasonNum, episodeNum, storage, isArchive, normFormat)
	if actionErr != nil {
		writeError(w, statusCode, actionErr.Error())
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (h *AnimeHandler) handleBatchStorageAction(w http.ResponseWriter, r *http.Request, isArchive bool) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	animeID := r.PathValue("id")
	if animeID == "" {
		writeError(w, http.StatusBadRequest, "Missing anime ID")
		return
	}

	var req model.ArchiveActionRequest
	if r.Body != nil {
		if decErr := json.NewDecoder(r.Body).Decode(&req); decErr != nil && decErr != io.EOF {
			writeError(w, http.StatusBadRequest, "Invalid request payload: "+decErr.Error())
			return
		}
	}

	var normFormat string
	if isArchive {
		var err error
		normFormat, err = archiver.NormalizeFormat(req.Format)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	title, targets, err := h.catalog.ListAnimeEpisodeTargets(animeID, req.SeasonNumber, req.EpisodeNumbers)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	results := make([]model.ArchiveActionResult, 0)
	processedCount := 0
	var totalSavedBytes int64

	for _, t := range targets {
		if h.busyChecker != nil && h.busyChecker.IsEpisodeBusy(animeID, t.Season, t.Episode) {
			continue
		}
		storage := h.catalog.ResolveEpisodeStorage(title, t.Season, t.Episode)
		if isArchive && storage.StorageStatus != model.StorageVideo {
			continue
		}
		if !isArchive && storage.StorageStatus != model.StorageArchived {
			continue
		}

		res, _, actionErr := h.executeEpisodeStorageAction(r, animeID, t.Season, t.Episode, storage, isArchive, normFormat)
		if actionErr != nil {
			results = append(results, model.ArchiveActionResult{
				AnimeID:       animeID,
				Season:        t.Season,
				Episode:       t.Episode,
				Action:        actionName(isArchive),
				StorageStatus: storage.StorageStatus,
				Error:         actionErr.Error(),
			})
			continue
		}

		processedCount++
		totalSavedBytes += res.SavedBytes
		results = append(results, res)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"action":          actionName(isArchive),
		"processedCount":  processedCount,
		"totalSavedBytes": totalSavedBytes,
		"results":         results,
	})
}

func (h *AnimeHandler) executeEpisodeStorageAction(
	r *http.Request,
	animeID string,
	season, episode int,
	storage catalog.EpisodeStorageInfo,
	isArchive bool,
	normFormat string,
) (model.ArchiveActionResult, int, error) {
	if isArchive {
		arcPath, arcSize, oldSize, err := archiver.ArchiveFile(r.Context(), storage.FullPath, normFormat)
		if err != nil {
			return model.ArchiveActionResult{}, http.StatusInternalServerError, err
		}
		return model.ArchiveActionResult{
			AnimeID:       animeID,
			Season:        season,
			Episode:       episode,
			Action:        "archive",
			Format:        normFormat,
			Filename:      filepath.Base(arcPath),
			FileSize:      arcSize,
			OldSize:       oldSize,
			SavedBytes:    oldSize - arcSize,
			StorageStatus: model.StorageArchived,
		}, http.StatusOK, nil
	}

	videoPath, videoSize, oldSize, err := archiver.ExtractArchive(r.Context(), storage.FullPath, storage.BaseName)
	if err != nil {
		return model.ArchiveActionResult{}, http.StatusInternalServerError, err
	}
	return model.ArchiveActionResult{
		AnimeID:       animeID,
		Season:        season,
		Episode:       episode,
		Action:        "extract",
		Filename:      filepath.Base(videoPath),
		FileSize:      videoSize,
		OldSize:       oldSize,
		SavedBytes:    oldSize - videoSize,
		StorageStatus: model.StorageVideo,
	}, http.StatusOK, nil
}

func actionName(isArchive bool) string {
	if isArchive {
		return "archive"
	}
	return "extract"
}
