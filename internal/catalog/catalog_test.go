package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"anime-download/internal/model"
)

func TestCatalogService_SelfContained(t *testing.T) {
	tempDir := t.TempDir()
	jsonFile := filepath.Join(tempDir, "test_anime.json")
	storageDir := filepath.Join(tempDir, "storage")

	sampleJSON := `{
  "anime": [
    {
      "id": "fate-stay-night",
      "title": "Fate/stay night: Unlimited Blade Works",
      "seasons": [
        {
          "season": 1,
          "title": "Season 1",
          "totalEpisodes": 12,
          "episodes": [
            { "number": 1, "url": "https://example.com/ep1.mp4" },
            { "number": 2, "url": "https://example.com/ep2.mp4" }
          ]
        },
        {
          "season": 2,
          "title": "Season 2",
          "totalEpisodes": 12,
          "episodes": []
        }
      ]
    }
  ]
}`

	if err := os.WriteFile(jsonFile, []byte(sampleJSON), 0644); err != nil {
		t.Fatalf("Failed to write test json: %v", err)
	}

	cs, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to initialize catalog service: %v", err)
	}

	summaries := cs.GetAllAnime()
	if len(summaries) != 1 {
		t.Fatalf("Expected 1 anime summary, got %d", len(summaries))
	}

	// Verify total episodes calculation preserves totalEpisodes (12 + 12 = 24)
	if summaries[0].TotalEpisodes != 24 {
		t.Errorf("Expected TotalEpisodes 24, got %d", summaries[0].TotalEpisodes)
	}

	// Verify title sanitization in GetStoragePath
	folder, filename, fullPath := cs.GetStoragePath("Fate/stay night: Unlimited Blade Works", 1, 1)
	expectedSanitized := "Fate-stay night - Unlimited Blade Works"
	expectedFolder := filepath.Join(storageDir, expectedSanitized, "Season 1")
	expectedFilename := expectedSanitized + " - S01E01.mp4"

	if folder != expectedFolder {
		t.Errorf("Expected folder %q, got %q", expectedFolder, folder)
	}
	if filename != expectedFilename {
		t.Errorf("Expected filename %q, got %q", expectedFilename, filename)
	}

	// Test downloaded detection with non-empty file
	if err := os.MkdirAll(folder, 0755); err != nil {
		t.Fatalf("Failed to create folder: %v", err)
	}
	if err := os.WriteFile(fullPath, []byte("dummy video content"), 0644); err != nil {
		t.Fatalf("Failed to write dummy video: %v", err)
	}

	detail, err := cs.GetAnimeDetail("fate-stay-night")
	if err != nil {
		t.Fatalf("Failed to get anime detail: %v", err)
	}

	if detail.Seasons[0].DownloadedCount != 1 {
		t.Errorf("Expected DownloadedCount 1, got %d", detail.Seasons[0].DownloadedCount)
	}
	if !detail.Seasons[0].Episodes[0].IsDownloaded {
		t.Errorf("Expected episode 1 to be marked as downloaded")
	}
	if detail.Seasons[0].Episodes[1].IsDownloaded {
		t.Errorf("Expected episode 2 to NOT be marked as downloaded")
	}
}

func TestCatalogService_AddOrUpdateAnime(t *testing.T) {
	tempDir := t.TempDir()
	jsonFile := filepath.Join(tempDir, "test_anime.json")
	storageDir := filepath.Join(tempDir, "storage")

	initialJSON := `{"anime": []}`
	if err := os.WriteFile(jsonFile, []byte(initialJSON), 0644); err != nil {
		t.Fatalf("Failed to write initial json: %v", err)
	}

	cs, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to initialize catalog service: %v", err)
	}

	// 1. Test adding a new anime with season and episodes
	reqNew := model.ImportAnimeRequest{
		AnimeTitle:   "Sousou no Frieren",
		SeasonNumber: 1,
		SeasonTitle:  "First Season",
		Episodes: []model.ImportEpisodeItem{
			{Number: 2, URL: "https://example.com/ep2.mp4"},
			{Number: 1, URL: "https://example.com/ep1.mp4"},
		},
	}

	detail, err := cs.AddOrUpdateAnime(reqNew)
	if err != nil {
		t.Fatalf("AddOrUpdateAnime failed: %v", err)
	}

	if detail.Title != "Sousou no Frieren" {
		t.Errorf("Expected title 'Sousou no Frieren', got %q", detail.Title)
	}
	if len(detail.Seasons) != 1 {
		t.Fatalf("Expected 1 season, got %d", len(detail.Seasons))
	}
	// Verify sorting of episodes
	if len(detail.Seasons[0].Episodes) != 2 {
		t.Fatalf("Expected 2 episodes, got %d", len(detail.Seasons[0].Episodes))
	}
	if detail.Seasons[0].Episodes[0].Number != 1 || detail.Seasons[0].Episodes[1].Number != 2 {
		t.Errorf("Expected episodes sorted by number: got %d and %d",
			detail.Seasons[0].Episodes[0].Number, detail.Seasons[0].Episodes[1].Number)
	}

	// Verify persistence to disk
	csReloaded, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to reload catalog from disk: %v", err)
	}
	all := csReloaded.GetAllAnime()
	if len(all) != 1 || all[0].Title != "Sousou no Frieren" {
		t.Fatalf("Disk persistence failed, got %v", all)
	}

	// 2. Test adding a new season to existing anime by AnimeID
	reqNewSeason := model.ImportAnimeRequest{
		AnimeID:      detail.ID,
		SeasonNumber: 2,
		SeasonTitle:  "Second Season",
		Episodes: []model.ImportEpisodeItem{
			{Number: 1, URL: "https://example.com/s2ep1.mp4"},
		},
	}

	detail2, err := cs.AddOrUpdateAnime(reqNewSeason)
	if err != nil {
		t.Fatalf("Failed to add new season: %v", err)
	}
	if len(detail2.Seasons) != 2 {
		t.Fatalf("Expected 2 seasons, got %d", len(detail2.Seasons))
	}
	if detail2.Seasons[1].Season != 2 || detail2.Seasons[1].Title != "Second Season" {
		t.Errorf("Unexpected season 2 data: %+v", detail2.Seasons[1])
	}

	// 3. Test overwrite and append episodes
	reqOverwriteAndAppend := model.ImportAnimeRequest{
		AnimeID:      detail.ID,
		SeasonNumber: 1,
		Episodes: []model.ImportEpisodeItem{
			{Number: 1, URL: "https://example.com/ep1_updated.mp4"}, // overwrite
			{Number: 3, URL: "https://example.com/ep3.mp4"},         // append
		},
	}

	detail3, err := cs.AddOrUpdateAnime(reqOverwriteAndAppend)
	if err != nil {
		t.Fatalf("Failed to overwrite and append: %v", err)
	}
	s1 := detail3.Seasons[0]
	if len(s1.Episodes) != 3 {
		t.Fatalf("Expected 3 episodes after append (not 4), got %d", len(s1.Episodes))
	}
	if s1.Episodes[0].URL != "https://example.com/ep1_updated.mp4" {
		t.Errorf("Expected episode 1 URL to be overwritten, got %q", s1.Episodes[0].URL)
	}
	if s1.Episodes[2].Number != 3 || s1.Episodes[2].URL != "https://example.com/ep3.mp4" {
		t.Errorf("Expected episode 3 to be appended, got %+v", s1.Episodes[2])
	}

	// 4. Test validation errors
	invalidReqs := []model.ImportAnimeRequest{
		{AnimeTitle: "", Episodes: []model.ImportEpisodeItem{{Number: 1, URL: "https://x.com/a.mp4"}}},
		{AnimeTitle: "Valid", Episodes: []model.ImportEpisodeItem{}},
		{AnimeTitle: "Valid", Episodes: []model.ImportEpisodeItem{{Number: 0, URL: "https://x.com/a.mp4"}}},
		{AnimeTitle: "Valid", Episodes: []model.ImportEpisodeItem{{Number: 1, URL: "invalid-url"}}},
	}

	for i, inv := range invalidReqs {
		if _, err := cs.AddOrUpdateAnime(inv); err == nil {
			t.Errorf("Expected error for invalid request #%d, got nil", i)
		}
	}
}

func TestCatalogService_UpdateEpisodeURL(t *testing.T) {
	tempDir := t.TempDir()
	jsonFile := filepath.Join(tempDir, "test_anime.json")
	storageDir := filepath.Join(tempDir, "storage")

	sampleJSON := `{
  "anime": [
    {
      "id": "my-hero",
      "title": "My Hero Academia",
      "seasons": [
        {
          "season": 1,
          "title": "Season 1",
          "totalEpisodes": 1,
          "episodes": [
            { "number": 1, "url": "https://example.com/old_ep1.mp4" }
          ]
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(jsonFile, []byte(sampleJSON), 0644); err != nil {
		t.Fatalf("Failed to write test json: %v", err)
	}

	cs, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to initialize catalog service: %v", err)
	}

	// 1. Successful update
	newURL := "https://example.com/new_ep1.mp4"
	epDetail, err := cs.UpdateEpisodeURL("my-hero", 1, 1, newURL)
	if err != nil {
		t.Fatalf("Expected successful update, got: %v", err)
	}
	if epDetail.URL != newURL {
		t.Errorf("Expected URL %q, got %q", newURL, epDetail.URL)
	}
	if epDetail.Number != 1 {
		t.Errorf("Expected episode number 1, got %d", epDetail.Number)
	}

	// Verify persistence in memory
	_, directURL, err := cs.FindEpisode("my-hero", 1, 1)
	if err != nil || directURL != newURL {
		t.Errorf("Expected FindEpisode to return new URL, got %q, err: %v", directURL, err)
	}

	// Verify persistence to disk by reloading a new catalog instance from the file
	csReloaded, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("Failed to reload catalog: %v", err)
	}
	_, reloadedURL, err := csReloaded.FindEpisode("my-hero", 1, 1)
	if err != nil || reloadedURL != newURL {
		t.Errorf("Expected reloaded URL to match %q, got %q", newURL, reloadedURL)
	}

	// 2. Validation: Empty URL
	if _, err := cs.UpdateEpisodeURL("my-hero", 1, 1, "   "); err == nil {
		t.Errorf("Expected error for empty URL, got nil")
	}

	// 3. Validation: Non-http URL
	if _, err := cs.UpdateEpisodeURL("my-hero", 1, 1, "ftp://example.com/video.mp4"); err == nil {
		t.Errorf("Expected error for non-http URL, got nil")
	}

	// 4. Validation: Anime not found
	if _, err := cs.UpdateEpisodeURL("non-existent-anime", 1, 1, newURL); err == nil {
		t.Errorf("Expected error for non-existent anime, got nil")
	}

	// 5. Validation: Season not found
	if _, err := cs.UpdateEpisodeURL("my-hero", 99, 1, newURL); err == nil {
		t.Errorf("Expected error for non-existent season, got nil")
	}

	// 6. Validation: Episode not found
	if _, err := cs.UpdateEpisodeURL("my-hero", 1, 999, newURL); err == nil {
		t.Errorf("Expected error for non-existent episode, got nil")
	}
}

func TestResolveEpisodeStorage_DetectsVideoAndArchives(t *testing.T) {
	storageDir := t.TempDir()
	jsonFile := filepath.Join(t.TempDir(), "anime_list.json")

	initial := `{
  "anime": [
    {
      "id": "demo-anime",
      "title": "Demo Anime",
      "seasons": [
        {
          "season": 1,
          "title": "Season 1",
          "totalEpisodes": 4,
          "episodes": [
            {"number": 1, "url": "https://example.com/1.mp4"},
            {"number": 2, "url": "https://example.com/2.mp4"},
            {"number": 3, "url": "https://example.com/3.mp4"},
            {"number": 4, "url": "https://example.com/4.mp4"}
          ]
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(jsonFile, []byte(initial), 0644); err != nil {
		t.Fatalf("write json: %v", err)
	}

	cs, err := NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}

	seasonDir := filepath.Join(storageDir, "Demo Anime", "Season 1")
	if err := os.MkdirAll(seasonDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Ep 1: .mkv (manual extracted video)
	if err := os.WriteFile(filepath.Join(seasonDir, "Demo Anime - S01E01.mkv"), []byte("mkv"), 0644); err != nil {
		t.Fatalf("write ep1: %v", err)
	}
	// Ep 2: .7z (archived)
	if err := os.WriteFile(filepath.Join(seasonDir, "Demo Anime - S01E02.7z"), []byte("7zdata"), 0644); err != nil {
		t.Fatalf("write ep2: %v", err)
	}
	// Ep 3: .mp4.zip (external software archive naming)
	if err := os.WriteFile(filepath.Join(seasonDir, "Demo Anime - S01E03.mp4.zip"), []byte("zipdata"), 0644); err != nil {
		t.Fatalf("write ep3: %v", err)
	}
	// Ep 4: missing

	detail, err := cs.GetAnimeDetail("demo-anime")
	if err != nil {
		t.Fatalf("GetAnimeDetail: %v", err)
	}
	if detail.Seasons[0].DownloadedCount != 3 {
		t.Fatalf("expected DownloadedCount=3, got %d", detail.Seasons[0].DownloadedCount)
	}

	eps := detail.Seasons[0].Episodes
	if !eps[0].IsDownloaded || eps[0].IsArchived || eps[0].StorageStatus != model.StorageVideo || eps[0].Filename != "Demo Anime - S01E01.mkv" {
		t.Errorf("ep1 unexpected: %+v", eps[0])
	}
	if !eps[1].IsDownloaded || !eps[1].IsArchived || eps[1].StorageStatus != model.StorageArchived || eps[1].Filename != "Demo Anime - S01E02.7z" {
		t.Errorf("ep2 unexpected: %+v", eps[1])
	}
	if !eps[2].IsDownloaded || !eps[2].IsArchived || eps[2].StorageStatus != model.StorageArchived || eps[2].Filename != "Demo Anime - S01E03.mp4.zip" {
		t.Errorf("ep3 unexpected: %+v", eps[2])
	}
	if eps[3].IsDownloaded || eps[3].IsArchived || eps[3].StorageStatus != model.StorageMissing {
		t.Errorf("ep4 unexpected: %+v", eps[3])
	}

	summaries := cs.GetAllAnime()
	if len(summaries) != 1 || summaries[0].DownloadedEpisodes != 3 {
		t.Errorf("expected summary DownloadedEpisodes=3, got %+v", summaries)
	}
}
