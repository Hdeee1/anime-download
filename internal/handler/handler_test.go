package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"anime-download/internal/catalog"
	"anime-download/internal/downloader"
	"anime-download/internal/model"
)

func setupTestServices(t *testing.T) (*catalog.CatalogService, *downloader.WorkerPool, string) {
	tempDir := t.TempDir()
	jsonFile := filepath.Join(tempDir, "test.json")
	storageDir := filepath.Join(tempDir, "storage")

	catalogData := `{
  "anime": [
    {
      "id": "test-anime",
      "title": "Test Anime",
      "seasons": [
        {
          "season": 1,
          "title": "Season 1",
          "totalEpisodes": 2,
          "episodes": [
            { "number": 1, "url": "https://example.com/1.mp4" },
            { "number": 2, "url": "https://example.com/2.mp4" }
          ]
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(jsonFile, []byte(catalogData), 0644); err != nil {
		t.Fatalf("Failed to write test catalog: %v", err)
	}

	cs, err := catalog.NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to initialize catalog: %v", err)
	}

	wp := downloader.NewWorkerPool(2, 10)
	wp.Start()

	return cs, wp, tempDir
}

func TestAnimeHandler_GetAllAnime(t *testing.T) {
	cs, wp, _ := setupTestServices(t)
	defer wp.Stop()

	h := NewAnimeHandler(cs)
	req := httptest.NewRequest(http.MethodGet, "/api/anime", nil)
	rr := httptest.NewRecorder()

	h.GetAllAnime(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", rr.Code)
	}

	var resp model.APIResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse json response: %v", err)
	}
	if !resp.Success {
		t.Errorf("Expected success to be true")
	}
}

func TestDownloadHandler_EnqueueAndCancel(t *testing.T) {
	cs, wp, _ := setupTestServices(t)
	defer wp.Stop()

	h := NewDownloadHandler(cs, wp)

	payload := model.DownloadRequest{
		AnimeID:        "test-anime",
		SeasonNumber:   1,
		EpisodeNumbers: []int{1},
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/downloads", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	h.EnqueueDownloads(rr, req)

	if rr.Code != http.StatusAccepted {
		t.Fatalf("Expected status 202, got %d: %s", rr.Code, rr.Body.String())
	}

	// Verify downloads list
	reqList := httptest.NewRequest(http.MethodGet, "/api/downloads", nil)
	rrList := httptest.NewRecorder()
	h.GetDownloads(rrList, reqList)

	if rrList.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", rrList.Code)
	}

	// Cancel job
	jobs := wp.GetAllJobs()
	if len(jobs) == 0 {
		t.Fatalf("Expected at least 1 job in pool")
	}

	reqCancel := httptest.NewRequest(http.MethodDelete, "/api/downloads/"+jobs[0].JobID, nil)
	rrCancel := httptest.NewRecorder()
	h.CancelDownload(rrCancel, reqCancel)

	if rrCancel.Code != http.StatusOK {
		t.Errorf("Expected status 200 for cancel, got %d", rrCancel.Code)
	}
}

func TestAnimeHandler_ImportAnime(t *testing.T) {
	cs, wp, _ := setupTestServices(t)
	defer wp.Stop()

	h := NewAnimeHandler(cs)

	// 1. Success case: add new anime
	payload := model.ImportAnimeRequest{
		AnimeTitle:   "Dungeon Meshi",
		SeasonNumber: 1,
		Episodes: []model.ImportEpisodeItem{
			{Number: 1, URL: "https://example.com/ep1.mp4"},
		},
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/anime", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	h.ImportAnime(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected status 201 Created, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp model.APIResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if !resp.Success {
		t.Errorf("Expected resp.Success to be true")
	}

	// 2. Bad Request: Invalid payload
	badPayload := model.ImportAnimeRequest{
		AnimeTitle:   "Bad Request",
		SeasonNumber: 1,
		Episodes:     []model.ImportEpisodeItem{}, // empty episodes
	}
	badBody, _ := json.Marshal(badPayload)
	reqBad := httptest.NewRequest(http.MethodPost, "/api/anime", bytes.NewReader(badBody))
	rrBad := httptest.NewRecorder()

	h.ImportAnime(rrBad, reqBad)

	if rrBad.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 Bad Request, got %d", rrBad.Code)
	}
}

type mockBusyChecker struct {
	busy bool
}

func (m *mockBusyChecker) IsEpisodeBusy(animeID string, season, episode int) bool {
	return m.busy
}

func TestAnimeHandler_UpdateEpisodeURL(t *testing.T) {
	cs, wp, _ := setupTestServices(t)
	defer wp.Stop()

	h := NewAnimeHandler(cs, wp)

	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/anime/{id}/seasons/{season}/episodes/{episode}", h.UpdateEpisodeURL)

	// 1. Success case
	updatePayload := model.UpdateEpisodeURLRequest{
		URL: "https://example.com/updated_episode_1.mp4",
	}
	body, _ := json.Marshal(updatePayload)
	req := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/1/episodes/1", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp model.APIResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	if !resp.Success {
		t.Errorf("Expected resp.Success to be true")
	}

	// 2. Conflict case: Episode is busy (queued/downloading)
	busyChecker := &mockBusyChecker{busy: true}
	hBusy := NewAnimeHandler(cs, busyChecker)
	muxBusy := http.NewServeMux()
	muxBusy.HandleFunc("PUT /api/anime/{id}/seasons/{season}/episodes/{episode}", hBusy.UpdateEpisodeURL)

	reqBusy := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/1/episodes/2", bytes.NewReader(body))
	rrBusy := httptest.NewRecorder()
	muxBusy.ServeHTTP(rrBusy, reqBusy)

	if rrBusy.Code != http.StatusConflict {
		t.Errorf("Expected status 409 Conflict when episode is busy, got %d: %s", rrBusy.Code, rrBusy.Body.String())
	}

	// 3. Validation: Empty URL
	badPayload := model.UpdateEpisodeURLRequest{URL: ""}
	badBody, _ := json.Marshal(badPayload)
	reqEmpty := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/1/episodes/1", bytes.NewReader(badBody))
	rrEmpty := httptest.NewRecorder()
	mux.ServeHTTP(rrEmpty, reqEmpty)

	if rrEmpty.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 Bad Request for empty URL, got %d", rrEmpty.Code)
	}

	// 4. Validation: Invalid protocol
	invalidProtoPayload := model.UpdateEpisodeURLRequest{URL: "ftp://example.com/ep.mp4"}
	invalidProtoBody, _ := json.Marshal(invalidProtoPayload)
	reqProto := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/1/episodes/1", bytes.NewReader(invalidProtoBody))
	rrProto := httptest.NewRecorder()
	mux.ServeHTTP(rrProto, reqProto)

	if rrProto.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 Bad Request for non-http URL, got %d", rrProto.Code)
	}

	// 5. Not Found: Non-existent episode
	reqNotFound := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/1/episodes/999", bytes.NewReader(body))
	rrNotFound := httptest.NewRecorder()
	mux.ServeHTTP(rrNotFound, reqNotFound)

	if rrNotFound.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 Not Found for missing episode, got %d", rrNotFound.Code)
	}

	// 6. Bad Request: Invalid season number path param
	reqBadSeason := httptest.NewRequest(http.MethodPut, "/api/anime/test-anime/seasons/abc/episodes/1", bytes.NewReader(body))
	rrBadSeason := httptest.NewRecorder()
	mux.ServeHTTP(rrBadSeason, reqBadSeason)

	if rrBadSeason.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 Bad Request for invalid season path, got %d", rrBadSeason.Code)
	}
}

func TestAnimeHandler_ArchiveAndExtractEndpoints(t *testing.T) {
	storageDir := t.TempDir()
	jsonFile := filepath.Join(t.TempDir(), "anime_list.json")

	initial := `{
  "anime": [
    {
      "id": "test-anime",
      "title": "Test Anime",
      "seasons": [
        {
          "season": 1,
          "title": "Season 1",
          "totalEpisodes": 2,
          "episodes": [
            {"number": 1, "url": "https://example.com/1.mp4"},
            {"number": 2, "url": "https://example.com/2.mp4"}
          ]
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(jsonFile, []byte(initial), 0644); err != nil {
		t.Fatalf("write json: %v", err)
	}

	cs, err := catalog.NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}

	seasonDir := filepath.Join(storageDir, "Test Anime", "Season 1")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	ep1Path := filepath.Join(seasonDir, "Test Anime - S01E01.mp4")
	ep2Path := filepath.Join(seasonDir, "Test Anime - S01E02.mp4")
	if err := os.WriteFile(ep1Path, bytes.Repeat([]byte("video-data"), 256), 0644); err != nil {
		t.Fatalf("write ep1: %v", err)
	}
	if err := os.WriteFile(ep2Path, bytes.Repeat([]byte("video-data-2"), 256), 0644); err != nil {
		t.Fatalf("write ep2: %v", err)
	}

	wp := downloader.NewWorkerPool(1, 10)
	animeHandler := NewAnimeHandler(cs, wp)
	downloadHandler := NewDownloadHandler(cs, wp)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/archive/formats", animeHandler.GetArchiveFormats)
	mux.HandleFunc("POST /api/anime/{id}/archive", animeHandler.BatchArchiveAnime)
	mux.HandleFunc("POST /api/anime/{id}/extract", animeHandler.BatchExtractAnime)
	mux.HandleFunc("POST /api/anime/{id}/seasons/{season}/episodes/{episode}/archive", animeHandler.ArchiveEpisode)
	mux.HandleFunc("POST /api/anime/{id}/seasons/{season}/episodes/{episode}/extract", animeHandler.ExtractEpisode)
	mux.HandleFunc("POST /api/downloads", downloadHandler.EnqueueDownloads)

	// 1. Archive single episode (zip)
	req := httptest.NewRequest(http.MethodPost, "/api/anime/test-anime/seasons/1/episodes/1/archive", bytes.NewBufferString(`{"format":"zip"}`))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for ArchiveEpisode, got %d: %s", rr.Code, rr.Body.String())
	}
	if _, err := os.Stat(ep1Path); !os.IsNotExist(err) {
		t.Fatalf("expected ep1.mp4 to be removed")
	}

	// 2. Archiving already-archived episode returns 409
	reqDup := httptest.NewRequest(http.MethodPost, "/api/anime/test-anime/seasons/1/episodes/1/archive", bytes.NewBufferString(`{"format":"zip"}`))
	rrDup := httptest.NewRecorder()
	mux.ServeHTTP(rrDup, reqDup)
	if rrDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict, got %d", rrDup.Code)
	}

	// 3. Extract single episode
	reqExt := httptest.NewRequest(http.MethodPost, "/api/anime/test-anime/seasons/1/episodes/1/extract", nil)
	rrExt := httptest.NewRecorder()
	mux.ServeHTTP(rrExt, reqExt)
	if rrExt.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for ExtractEpisode, got %d: %s", rrExt.Code, rrExt.Body.String())
	}
	if _, err := os.Stat(ep1Path); err != nil {
		t.Fatalf("expected ep1.mp4 to be restored: %v", err)
	}

	// 4. Batch archive & batch extract
	reqBatchArc := httptest.NewRequest(http.MethodPost, "/api/anime/test-anime/archive", bytes.NewBufferString(`{"format":"zip","seasonNumber":1}`))
	rrBatchArc := httptest.NewRecorder()
	mux.ServeHTTP(rrBatchArc, reqBatchArc)
	if rrBatchArc.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for BatchArchiveAnime, got %d: %s", rrBatchArc.Code, rrBatchArc.Body.String())
	}

	reqBatchExt := httptest.NewRequest(http.MethodPost, "/api/anime/test-anime/extract", bytes.NewBufferString(`{"seasonNumber":1}`))
	rrBatchExt := httptest.NewRecorder()
	mux.ServeHTTP(rrBatchExt, reqBatchExt)
	if rrBatchExt.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for BatchExtractAnime, got %d: %s", rrBatchExt.Code, rrBatchExt.Body.String())
	}

	// 5. Invalid auto-archive format in EnqueueDownloads returns 400
	reqBadFmt := httptest.NewRequest(http.MethodPost, "/api/downloads", bytes.NewBufferString(`{"animeId":"test-anime","seasonNumber":1,"episodeNumbers":[1],"autoArchive":true,"archiveFormat":"rar"}`))
	rrBadFmt := httptest.NewRecorder()
	mux.ServeHTTP(rrBadFmt, reqBadFmt)
	if rrBadFmt.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for invalid archiveFormat, got %d", rrBadFmt.Code)
	}
}

func TestAnimeHandler_LibraryScanAndOrganize(t *testing.T) {
	storageDir := t.TempDir()
	jsonFile := filepath.Join(t.TempDir(), "anime_list.json")
	if err := os.WriteFile(jsonFile, []byte(`{"anime":[]}`), 0644); err != nil {
		t.Fatalf("write json: %v", err)
	}

	legacyDir := filepath.Join(storageDir, "Violet Evergarden Season 1")
	if err := os.MkdirAll(legacyDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	legacyFile := filepath.Join(legacyDir, "Violet Evergarden_1-1080p-1738655905038.mp4")
	if err := os.WriteFile(legacyFile, []byte("video"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	cs, err := catalog.NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}
	animeHandler := NewAnimeHandler(cs)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/library/scan", animeHandler.ScanLibrary)
	mux.HandleFunc("POST /api/library/organize", animeHandler.OrganizeLibrary)

	// 1. Scan
	reqScan := httptest.NewRequest(http.MethodPost, "/api/library/scan", nil)
	rrScan := httptest.NewRecorder()
	mux.ServeHTTP(rrScan, reqScan)
	if rrScan.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for ScanLibrary, got %d: %s", rrScan.Code, rrScan.Body.String())
	}

	var scanResp struct {
		Success bool `json:"success"`
		Data    struct {
			TotalFound int                     `json:"totalFound"`
			Items      []model.LibraryScanItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rrScan.Body.Bytes(), &scanResp); err != nil {
		t.Fatalf("unmarshal scan response: %v", err)
	}
	if scanResp.Data.TotalFound != 1 {
		t.Fatalf("expected 1 found item, got %d", scanResp.Data.TotalFound)
	}

	// 2. Organize
	orgBody, _ := json.Marshal(model.LibraryOrganizeRequest{
		Items: []model.LibraryOrganizeItem{
			{
				SourcePath:    scanResp.Data.Items[0].SourcePath,
				AnimeTitle:    scanResp.Data.Items[0].AnimeTitle,
				SeasonNumber:  scanResp.Data.Items[0].SeasonNumber,
				EpisodeNumber: scanResp.Data.Items[0].EpisodeNumber,
			},
		},
	})
	reqOrg := httptest.NewRequest(http.MethodPost, "/api/library/organize", bytes.NewReader(orgBody))
	rrOrg := httptest.NewRecorder()
	mux.ServeHTTP(rrOrg, reqOrg)
	if rrOrg.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for OrganizeLibrary, got %d: %s", rrOrg.Code, rrOrg.Body.String())
	}

	// 3. Empty items returns 400
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/library/organize", bytes.NewBufferString(`{"items":[]}`))
	rrEmpty := httptest.NewRecorder()
	mux.ServeHTTP(rrEmpty, reqEmpty)
	if rrEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for empty items, got %d", rrEmpty.Code)
	}
}
