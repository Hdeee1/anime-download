package organizer

import (
	"os"
	"path/filepath"
	"testing"

	"anime-download/internal/catalog"
	"anime-download/internal/model"
)

func TestScanAndOrganize_LegacyFormats(t *testing.T) {
	storageDir := t.TempDir()
	jsonFile := filepath.Join(t.TempDir(), "anime_list.json")
	if err := os.WriteFile(jsonFile, []byte(`{"anime":[]}`), 0644); err != nil {
		t.Fatalf("write json: %v", err)
	}

	// 1. Violet Evergarden Season 1/Violet Evergarden_1-1080p-1738655905038.mp4
	violetDir := filepath.Join(storageDir, "Violet Evergarden Season 1")
	if err := os.MkdirAll(violetDir, 0755); err != nil {
		t.Fatalf("mkdir violet: %v", err)
	}
	violetSrc := filepath.Join(violetDir, "Violet Evergarden_1-1080p-1738655905038.mp4")
	if err := os.WriteFile(violetSrc, []byte("violet-ep-1"), 0644); err != nil {
		t.Fatalf("write violet: %v", err)
	}

	// 2. Kusuriya No Hitorigoto Season 1/Kusuriya No Hitorigoto/Kusuriya no Hitorigoto_1-1080p-1738359126039.mp4
	kusuriyaNestedDir := filepath.Join(storageDir, "Kusuriya No Hitorigoto Season 1", "Kusuriya No Hitorigoto")
	if err := os.MkdirAll(kusuriyaNestedDir, 0755); err != nil {
		t.Fatalf("mkdir kusuriya: %v", err)
	}
	kusuriyaSrc := filepath.Join(kusuriyaNestedDir, "Kusuriya no Hitorigoto_1-1080p-1738359126039.mp4")
	if err := os.WriteFile(kusuriyaSrc, []byte("kusuriya-ep-1"), 0644); err != nil {
		t.Fatalf("write kusuriya: %v", err)
	}

	// 3. Fansub pattern
	frierenDir := filepath.Join(storageDir, "Frieren")
	if err := os.MkdirAll(frierenDir, 0755); err != nil {
		t.Fatalf("mkdir frieren: %v", err)
	}
	frierenSrc := filepath.Join(frierenDir, "[SubsPlease] Frieren - 03 (1080p) [ABCD1234].mkv")
	if err := os.WriteFile(frierenSrc, []byte("frieren-ep-3"), 0644); err != nil {
		t.Fatalf("write frieren: %v", err)
	}

	cs, err := catalog.NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}

	scanItems, err := ScanLibrary(cs)
	if err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}
	if len(scanItems) != 3 {
		t.Fatalf("expected 3 scanned items, got %d: %+v", len(scanItems), scanItems)
	}

	// Sorted alphabetically by AnimeTitle: Frieren, Kusuriya No Hitorigoto, Violet Evergarden
	if scanItems[0].AnimeTitle != "Frieren" || scanItems[0].SeasonNumber != 1 || scanItems[0].EpisodeNumber != 3 {
		t.Errorf("unexpected item 0: %+v", scanItems[0])
	}
	if scanItems[1].AnimeTitle != "Kusuriya No Hitorigoto" || scanItems[1].SeasonNumber != 1 || scanItems[1].EpisodeNumber != 1 {
		t.Errorf("unexpected item 1: %+v", scanItems[1])
	}
	if scanItems[2].AnimeTitle != "Violet Evergarden" || scanItems[2].SeasonNumber != 1 || scanItems[2].EpisodeNumber != 1 {
		t.Errorf("unexpected item 2: %+v", scanItems[2])
	}

	// Organize all scanned items
	var toOrganize []model.LibraryOrganizeItem
	for _, it := range scanItems {
		toOrganize = append(toOrganize, model.LibraryOrganizeItem{
			SourcePath:    it.SourcePath,
			AnimeTitle:    it.AnimeTitle,
			SeasonNumber:  it.SeasonNumber,
			EpisodeNumber: it.EpisodeNumber,
		})
	}

	res, err := OrganizeLibrary(cs, toOrganize)
	if err != nil {
		t.Fatalf("OrganizeLibrary failed: %v", err)
	}
	if res.MovedCount != 3 || res.RegisteredAnime != 3 || res.RegisteredEps != 3 {
		t.Fatalf("unexpected organize result: %+v", res)
	}

	// Verify old empty directories were cleaned up
	if _, err := os.Stat(violetDir); !os.IsNotExist(err) {
		t.Errorf("expected old violet dir %q to be removed", violetDir)
	}
	if _, err := os.Stat(filepath.Join(storageDir, "Kusuriya No Hitorigoto Season 1")); !os.IsNotExist(err) {
		t.Errorf("expected old kusuriya dir to be removed")
	}

	// Verify canonical files exist and are recognized by CatalogService
	detail, err := cs.GetAnimeDetail("violet-evergarden")
	if err != nil {
		t.Fatalf("GetAnimeDetail(violet-evergarden): %v", err)
	}
	if detail.Seasons[0].DownloadedCount != 1 || !detail.Seasons[0].Episodes[0].IsDownloaded {
		t.Errorf("expected violet episode 1 to be recognized as downloaded: %+v", detail.Seasons[0])
	}

	// Rescan should now return 0 items because everything is canonical & registered
	rescan, err := ScanLibrary(cs)
	if err != nil {
		t.Fatalf("rescan failed: %v", err)
	}
	if len(rescan) != 0 {
		t.Errorf("expected 0 items on rescan, got %d: %+v", len(rescan), rescan)
	}
}

func TestOrganizeLibrary_RejectsTraversalAndSkipsConflict(t *testing.T) {
	storageDir := t.TempDir()
	jsonFile := filepath.Join(t.TempDir(), "anime_list.json")
	if err := os.WriteFile(jsonFile, []byte(`{"anime":[]}`), 0644); err != nil {
		t.Fatalf("write json: %v", err)
	}

	cs, err := catalog.NewCatalogService(jsonFile, storageDir)
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}

	// Create existing canonical target
	targetDir := filepath.Join(storageDir, "Test", "Season 1")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "Test - S01E01.mp4"), []byte("existing"), 0644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	legacySrc := filepath.Join(storageDir, "Test Season 1", "Test_1-1080p-123456789.mp4")
	if err := os.MkdirAll(filepath.Dir(legacySrc), 0755); err != nil {
		t.Fatalf("mkdir legacy: %v", err)
	}
	if err := os.WriteFile(legacySrc, []byte("legacy"), 0644); err != nil {
		t.Fatalf("write legacy: %v", err)
	}

	res, err := OrganizeLibrary(cs, []model.LibraryOrganizeItem{
		{SourcePath: "/etc/passwd", AnimeTitle: "Evil", SeasonNumber: 1, EpisodeNumber: 1},
		{SourcePath: legacySrc, AnimeTitle: "Test", SeasonNumber: 1, EpisodeNumber: 1},
	})
	if err != nil {
		t.Fatalf("OrganizeLibrary error: %v", err)
	}
	if res.MovedCount != 0 || res.SkippedCount != 2 {
		t.Fatalf("expected MovedCount=0, SkippedCount=2, got %+v", res)
	}
}
