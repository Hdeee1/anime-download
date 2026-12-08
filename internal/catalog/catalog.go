package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"anime-download/internal/model"
)

var invalidPathChars = strings.NewReplacer(
	"/", "-", "\\", "-", ":", " -", "*", "", "?", "", "\"", "'", "<", "", ">", "", "|", "-",
)

func sanitizeName(name string) string {
	s := invalidPathChars.Replace(name)
	return strings.TrimSpace(s)
}

func slugifyTitle(title string) string {
	s := strings.ToLower(title)
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if r == ' ' || r == '-' || r == '_' || r == '.' || r == ':' {
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		res = "anime"
	}
	return res
}

type CatalogService struct {
	mu           sync.RWMutex
	jsonFilePath string
	basePath     string
	data         *model.CatalogFile
}

func NewCatalogService(jsonFilePath, basePath string) (*CatalogService, error) {
	cs := &CatalogService{
		jsonFilePath: jsonFilePath,
		basePath:     basePath,
	}

	if err := cs.Reload(); err != nil {
		return nil, err
	}

	return cs, nil
}

// Reload reads the anime_list.json file and updates the in-memory catalog
func (cs *CatalogService) Reload() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	fileBytes, err := os.ReadFile(cs.jsonFilePath)
	if err != nil {
		return fmt.Errorf("failed to read json file: %w", err)
	}

	var catalogFile model.CatalogFile
	if err := json.Unmarshal(fileBytes, &catalogFile); err != nil {
		return fmt.Errorf("failed to parse json catalog: %w", err)
	}

	cs.data = &catalogFile
	return nil
}

// saveToFileLocked marshals the in-memory catalog and writes it atomically to jsonFilePath.
// Must be called with cs.mu held.
func (cs *CatalogService) saveToFileLocked() error {
	if cs.data == nil {
		return fmt.Errorf("catalog data is nil")
	}

	bytes, err := json.MarshalIndent(cs.data, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal catalog data: %w", err)
	}
	bytes = append(bytes, '\n')

	tmpPath := cs.jsonFilePath + ".tmp"
	if err := os.WriteFile(tmpPath, bytes, 0644); err != nil {
		return fmt.Errorf("failed to write temporary catalog file: %w", err)
	}

	if err := os.Rename(tmpPath, cs.jsonFilePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("failed to atomic rename catalog file: %w", err)
	}

	return nil
}

// EpisodeStorageInfo describes the resolved local file state for an episode.
type EpisodeStorageInfo struct {
	FolderPath    string
	BaseName      string
	Filename      string
	FullPath      string
	StorageStatus string
	IsDownloaded  bool
	IsArchived    bool
	FileSize      int64
}

var videoExts = []string{".mp4", ".mkv", ".webm", ".avi"}
var archiveExts = []string{".7z", ".zip", ".tar.zst", ".mp4.7z", ".mp4.zip", ".mp4.tar.zst", ".mkv.7z", ".mkv.zip", ".mkv.tar.zst"}

// GetStoragePath returns expected folder and filename for an episode with sanitized paths
func (cs *CatalogService) GetStoragePath(animeTitle string, season, episode int) (folderPath, filename, fullPath string) {
	safeTitle := sanitizeName(animeTitle)
	folderPath = filepath.Join(cs.basePath, safeTitle, fmt.Sprintf("Season %d", season))
	filename = fmt.Sprintf("%s - S%02dE%02d.mp4", safeTitle, season, episode)
	fullPath = filepath.Join(folderPath, filename)
	return folderPath, filename, fullPath
}

// ResolveEpisodeStorage inspects the season directory for either video files (.mp4, .mkv, etc.)
// or archive files (.7z, .zip, .tar.zst, including *.mp4.7z from external tools).
func (cs *CatalogService) ResolveEpisodeStorage(animeTitle string, season, episode int) EpisodeStorageInfo {
	safeTitle := sanitizeName(animeTitle)
	folderPath := filepath.Join(cs.basePath, safeTitle, fmt.Sprintf("Season %d", season))
	baseName := fmt.Sprintf("%s - S%02dE%02d", safeTitle, season, episode)
	defaultName := baseName + ".mp4"
	defaultPath := filepath.Join(folderPath, defaultName)

	for _, ext := range videoExts {
		name := baseName + ext
		p := filepath.Join(folderPath, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return EpisodeStorageInfo{
				FolderPath:    folderPath,
				BaseName:      baseName,
				Filename:      name,
				FullPath:      p,
				StorageStatus: model.StorageVideo,
				IsDownloaded:  true,
				IsArchived:    false,
				FileSize:      info.Size(),
			}
		}
	}

	for _, ext := range archiveExts {
		name := baseName + ext
		p := filepath.Join(folderPath, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return EpisodeStorageInfo{
				FolderPath:    folderPath,
				BaseName:      baseName,
				Filename:      name,
				FullPath:      p,
				StorageStatus: model.StorageArchived,
				IsDownloaded:  true,
				IsArchived:    true,
				FileSize:      info.Size(),
			}
		}
	}

	return EpisodeStorageInfo{
		FolderPath:    folderPath,
		BaseName:      baseName,
		Filename:      defaultName,
		FullPath:      defaultPath,
		StorageStatus: model.StorageMissing,
		IsDownloaded:  false,
		IsArchived:    false,
		FileSize:      0,
	}
}

// GetAllAnime returns a summary list of all anime with downloaded counts
func (cs *CatalogService) GetAllAnime() []model.AnimeSummary {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	if cs.data == nil {
		return []model.AnimeSummary{}
	}

	summaries := make([]model.AnimeSummary, 0, len(cs.data.Anime))

	for _, a := range cs.data.Anime {
		totalEpisodes := 0
		downloadedCount := 0

		for _, s := range a.Seasons {
			seasonTotal := s.TotalEpisodes
			if len(s.Episodes) > seasonTotal {
				seasonTotal = len(s.Episodes)
			}
			totalEpisodes += seasonTotal

			for _, ep := range s.Episodes {
				if storage := cs.ResolveEpisodeStorage(a.Title, s.Season, ep.Number); storage.IsDownloaded {
					downloadedCount++
				}
			}
		}

		summaries = append(summaries, model.AnimeSummary{
			ID:                 a.ID,
			Title:              a.Title,
			TotalSeasons:       len(a.Seasons),
			TotalEpisodes:      totalEpisodes,
			DownloadedEpisodes: downloadedCount,
		})
	}

	return summaries
}

// GetAnimeDetail returns detailed season and episode info for a given anime ID
func (cs *CatalogService) GetAnimeDetail(id string) (*model.AnimeDetail, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	return cs.getAnimeDetailLocked(id)
}

func (cs *CatalogService) getAnimeDetailLocked(id string) (*model.AnimeDetail, error) {
	if cs.data == nil {
		return nil, fmt.Errorf("catalog is empty")
	}

	for _, a := range cs.data.Anime {
		if a.ID == id {
			detail := &model.AnimeDetail{
				ID:      a.ID,
				Title:   a.Title,
				Seasons: make([]model.SeasonDetail, 0, len(a.Seasons)),
			}

			for _, s := range a.Seasons {
				totalEps := s.TotalEpisodes
				if len(s.Episodes) > totalEps {
					totalEps = len(s.Episodes)
				}

				sDetail := model.SeasonDetail{
					Season:          s.Season,
					Title:           s.Title,
					TotalEpisodes:   totalEps,
					DownloadedCount: 0,
					Episodes:        make([]model.EpisodeDetail, 0, len(s.Episodes)),
				}

				for _, ep := range s.Episodes {
					storage := cs.ResolveEpisodeStorage(a.Title, s.Season, ep.Number)
					if storage.IsDownloaded {
						sDetail.DownloadedCount++
					}

					sDetail.Episodes = append(sDetail.Episodes, model.EpisodeDetail{
						Number:        ep.Number,
						URL:           ep.URL,
						IsDownloaded:  storage.IsDownloaded,
						IsArchived:    storage.IsArchived,
						StorageStatus: storage.StorageStatus,
						Filename:      storage.Filename,
						FileSize:      storage.FileSize,
					})
				}

				detail.Seasons = append(detail.Seasons, sDetail)
			}

			return detail, nil
		}
	}

	return nil, fmt.Errorf("anime with id %q not found", id)
}

// AddOrUpdateAnime adds or updates an anime, season, and episodes in memory and persists to disk
func (cs *CatalogService) AddOrUpdateAnime(req model.ImportAnimeRequest) (*model.AnimeDetail, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	if cs.data == nil {
		return nil, fmt.Errorf("catalog data is not loaded")
	}

	cleanAnimeID := strings.TrimSpace(req.AnimeID)
	cleanAnimeTitle := strings.TrimSpace(req.AnimeTitle)

	if cleanAnimeID == "" && cleanAnimeTitle == "" {
		return nil, fmt.Errorf("animeTitle or animeId is required")
	}

	if req.SeasonNumber <= 0 {
		req.SeasonNumber = 1
	}

	if len(req.Episodes) == 0 {
		return nil, fmt.Errorf("at least one episode is required")
	}

	// Validate episodes
	for _, ep := range req.Episodes {
		if ep.Number <= 0 {
			return nil, fmt.Errorf("invalid episode number: %d (must be > 0)", ep.Number)
		}
		u := strings.TrimSpace(ep.URL)
		if u == "" {
			return nil, fmt.Errorf("episode %d URL cannot be empty", ep.Number)
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return nil, fmt.Errorf("episode %d URL must start with http:// or https://", ep.Number)
		}
	}

	// 1. Find or create anime
	animeIdx := -1
	if cleanAnimeID != "" {
		for i, a := range cs.data.Anime {
			if a.ID == cleanAnimeID {
				animeIdx = i
				break
			}
		}
		if animeIdx == -1 {
			return nil, fmt.Errorf("anime with id %q not found", cleanAnimeID)
		}
	} else {
		// Match by title case-insensitive
		for i, a := range cs.data.Anime {
			if strings.EqualFold(a.Title, cleanAnimeTitle) {
				animeIdx = i
				break
			}
		}
		if animeIdx == -1 {
			// Generate new unique ID
			baseSlug := slugifyTitle(cleanAnimeTitle)
			finalID := baseSlug
			counter := 1
			for {
				exists := false
				for _, a := range cs.data.Anime {
					if a.ID == finalID {
						exists = true
						break
					}
				}
				if !exists {
					break
				}
				counter++
				finalID = fmt.Sprintf("%s-%d", baseSlug, counter)
			}

			newAnime := model.AnimeData{
				ID:      finalID,
				Title:   cleanAnimeTitle,
				Seasons: []model.SeasonData{},
			}
			cs.data.Anime = append(cs.data.Anime, newAnime)
			animeIdx = len(cs.data.Anime) - 1
		}
	}

	targetAnime := &cs.data.Anime[animeIdx]

	// 2. Find or create season
	seasonIdx := -1
	for i, s := range targetAnime.Seasons {
		if s.Season == req.SeasonNumber {
			seasonIdx = i
			break
		}
	}

	if seasonIdx == -1 {
		sTitle := strings.TrimSpace(req.SeasonTitle)
		if sTitle == "" {
			sTitle = fmt.Sprintf("Season %d", req.SeasonNumber)
		}
		newSeason := model.SeasonData{
			Season:        req.SeasonNumber,
			Title:         sTitle,
			TotalEpisodes: 0,
			Episodes:      []model.EpisodeData{},
		}
		targetAnime.Seasons = append(targetAnime.Seasons, newSeason)
		seasonIdx = len(targetAnime.Seasons) - 1
	} else if strings.TrimSpace(req.SeasonTitle) != "" {
		targetAnime.Seasons[seasonIdx].Title = strings.TrimSpace(req.SeasonTitle)
	}

	targetSeason := &targetAnime.Seasons[seasonIdx]

	// 3. Add or overwrite episodes
	for _, epItem := range req.Episodes {
		cleanURL := strings.TrimSpace(epItem.URL)
		found := false
		for i := range targetSeason.Episodes {
			if targetSeason.Episodes[i].Number == epItem.Number {
				// Overwrite existing episode URL as requested
				targetSeason.Episodes[i].URL = cleanURL
				found = true
				break
			}
		}
		if !found {
			targetSeason.Episodes = append(targetSeason.Episodes, model.EpisodeData{
				Number: epItem.Number,
				URL:    cleanURL,
			})
		}
	}

	// 4. Sort episodes ascending
	sort.Slice(targetSeason.Episodes, func(i, j int) bool {
		return targetSeason.Episodes[i].Number < targetSeason.Episodes[j].Number
	})

	if len(targetSeason.Episodes) > targetSeason.TotalEpisodes {
		targetSeason.TotalEpisodes = len(targetSeason.Episodes)
	}

	// 5. Sort seasons ascending
	sort.Slice(targetAnime.Seasons, func(i, j int) bool {
		return targetAnime.Seasons[i].Season < targetAnime.Seasons[j].Season
	})

	// 6. Persist to disk atomically
	if err := cs.saveToFileLocked(); err != nil {
		return nil, fmt.Errorf("failed to save catalog: %w", err)
	}

	// 7. Return detailed anime snapshot
	return cs.getAnimeDetailLocked(targetAnime.ID)
}

// FindEpisode finds the specific episode URL and title
func (cs *CatalogService) FindEpisode(animeID string, seasonNumber, episodeNumber int) (animeTitle string, epURL string, err error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	if cs.data == nil {
		return "", "", fmt.Errorf("catalog is empty")
	}

	for _, a := range cs.data.Anime {
		if a.ID == animeID {
			for _, s := range a.Seasons {
				if s.Season == seasonNumber {
					for _, ep := range s.Episodes {
						if ep.Number == episodeNumber {
							return a.Title, ep.URL, nil
						}
					}
					return "", "", fmt.Errorf("episode %d not found in season %d", episodeNumber, seasonNumber)
				}
			}
			return "", "", fmt.Errorf("season %d not found for anime %s", seasonNumber, animeID)
		}
	}

	return "", "", fmt.Errorf("anime %s not found", animeID)
}

// UpdateEpisodeURL updates the direct download URL of a specific episode in an anime season.
func (cs *CatalogService) UpdateEpisodeURL(animeID string, seasonNumber, episodeNumber int, newURL string) (*model.EpisodeDetail, error) {
	cleanURL := strings.TrimSpace(newURL)
	if cleanURL == "" {
		return nil, fmt.Errorf("url cannot be empty")
	}
	if !strings.HasPrefix(cleanURL, "http://") && !strings.HasPrefix(cleanURL, "https://") {
		return nil, fmt.Errorf("url must start with http:// or https://")
	}

	cs.mu.Lock()
	defer cs.mu.Unlock()

	if cs.data == nil {
		return nil, fmt.Errorf("catalog data is not loaded")
	}

	var targetAnime *model.AnimeData
	for i := range cs.data.Anime {
		if cs.data.Anime[i].ID == animeID {
			targetAnime = &cs.data.Anime[i]
			break
		}
	}
	if targetAnime == nil {
		return nil, fmt.Errorf("anime with id %q not found", animeID)
	}

	var targetSeason *model.SeasonData
	for i := range targetAnime.Seasons {
		if targetAnime.Seasons[i].Season == seasonNumber {
			targetSeason = &targetAnime.Seasons[i]
			break
		}
	}
	if targetSeason == nil {
		return nil, fmt.Errorf("season %d not found for anime %q", seasonNumber, animeID)
	}

	epIdx := -1
	for i := range targetSeason.Episodes {
		if targetSeason.Episodes[i].Number == episodeNumber {
			epIdx = i
			break
		}
	}
	if epIdx == -1 {
		return nil, fmt.Errorf("episode %d not found in season %d", episodeNumber, seasonNumber)
	}

	targetSeason.Episodes[epIdx].URL = cleanURL

	if err := cs.saveToFileLocked(); err != nil {
		return nil, fmt.Errorf("failed to save catalog: %w", err)
	}

	storage := cs.ResolveEpisodeStorage(targetAnime.Title, seasonNumber, episodeNumber)

	return &model.EpisodeDetail{
		Number:        episodeNumber,
		URL:           cleanURL,
		IsDownloaded:  storage.IsDownloaded,
		IsArchived:    storage.IsArchived,
		StorageStatus: storage.StorageStatus,
		Filename:      storage.Filename,
		FileSize:      storage.FileSize,
	}, nil
}

// EpisodeTarget represents an episode coordinate within a season.
type EpisodeTarget struct {
	Season  int
	Episode int
}

// ListAnimeEpisodeTargets returns the anime title and matching episodes for batch operations.
// If seasonFilter > 0, only episodes from that season are included.
// If episodeFilter is non-empty, only episodes in that slice are included.
func (cs *CatalogService) ListAnimeEpisodeTargets(animeID string, seasonFilter int, episodeFilter []int) (string, []EpisodeTarget, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	if cs.data == nil {
		return "", nil, fmt.Errorf("catalog is empty")
	}

	var epSet map[int]bool
	if len(episodeFilter) > 0 {
		epSet = make(map[int]bool, len(episodeFilter))
		for _, ep := range episodeFilter {
			epSet[ep] = true
		}
	}

	for _, a := range cs.data.Anime {
		if a.ID != animeID {
			continue
		}
		var targets []EpisodeTarget
		for _, s := range a.Seasons {
			if seasonFilter > 0 && s.Season != seasonFilter {
				continue
			}
			for _, ep := range s.Episodes {
				if epSet != nil && !epSet[ep.Number] {
					continue
				}
				targets = append(targets, EpisodeTarget{
					Season:  s.Season,
					Episode: ep.Number,
				})
			}
		}
		return a.Title, targets, nil
	}

	return "", nil, fmt.Errorf("anime with id %q not found", animeID)
}

// BasePath returns the configured root storage path.
func (cs *CatalogService) BasePath() string {
	return cs.basePath
}

// FindAnimeByTitle performs a case-insensitive lookup by title or slugified ID.
func (cs *CatalogService) FindAnimeByTitle(title string) (id, canonicalTitle string, exists bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	if cs.data == nil {
		return "", "", false
	}

	targetSlug := slugifyTitle(title)
	for _, a := range cs.data.Anime {
		if strings.EqualFold(strings.TrimSpace(a.Title), strings.TrimSpace(title)) || a.ID == targetSlug {
			return a.ID, a.Title, true
		}
	}
	return "", "", false
}

// HasEpisode checks whether an anime/season/episode exists in the catalog.
func (cs *CatalogService) HasEpisode(animeTitle string, season, episode int) bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	if cs.data == nil {
		return false
	}
	targetSlug := slugifyTitle(animeTitle)
	for _, a := range cs.data.Anime {
		if strings.EqualFold(strings.TrimSpace(a.Title), strings.TrimSpace(animeTitle)) || a.ID == targetSlug {
			for _, s := range a.Seasons {
				if s.Season == season {
					for _, ep := range s.Episodes {
						if ep.Number == episode {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// RegisterLocalEpisodes ensures anime, seasons, and episodes from organized local files exist in anime_list.json.
func (cs *CatalogService) RegisterLocalEpisodes(items []model.LibraryOrganizeItem) (addedAnime int, addedEpisodes int, err error) {
	if len(items) == 0 {
		return 0, 0, nil
	}

	cs.mu.Lock()
	defer cs.mu.Unlock()

	if cs.data == nil {
		return 0, 0, fmt.Errorf("catalog data is not loaded")
	}

	changed := false
	for _, item := range items {
		cleanTitle := strings.TrimSpace(item.AnimeTitle)
		if cleanTitle == "" || item.SeasonNumber <= 0 || item.EpisodeNumber <= 0 {
			continue
		}

		targetSlug := slugifyTitle(cleanTitle)
		animeIdx := -1
		for i, a := range cs.data.Anime {
			if strings.EqualFold(strings.TrimSpace(a.Title), cleanTitle) || a.ID == targetSlug {
				animeIdx = i
				break
			}
		}

		if animeIdx == -1 {
			cs.data.Anime = append(cs.data.Anime, model.AnimeData{
				ID:      targetSlug,
				Title:   cleanTitle,
				Seasons: []model.SeasonData{},
			})
			animeIdx = len(cs.data.Anime) - 1
			addedAnime++
			changed = true
		}

		anime := &cs.data.Anime[animeIdx]
		seasonIdx := -1
		for i, s := range anime.Seasons {
			if s.Season == item.SeasonNumber {
				seasonIdx = i
				break
			}
		}

		if seasonIdx == -1 {
			anime.Seasons = append(anime.Seasons, model.SeasonData{
				Season:        item.SeasonNumber,
				Title:         fmt.Sprintf("Season %d", item.SeasonNumber),
				TotalEpisodes: 0,
				Episodes:      []model.EpisodeData{},
			})
			seasonIdx = len(anime.Seasons) - 1
			changed = true
		}

		season := &anime.Seasons[seasonIdx]
		epExists := false
		for _, ep := range season.Episodes {
			if ep.Number == item.EpisodeNumber {
				epExists = true
				break
			}
		}

		if !epExists {
			season.Episodes = append(season.Episodes, model.EpisodeData{
				Number: item.EpisodeNumber,
				URL:    "",
			})
			sort.Slice(season.Episodes, func(i, j int) bool {
				return season.Episodes[i].Number < season.Episodes[j].Number
			})
			if len(season.Episodes) > season.TotalEpisodes {
				season.TotalEpisodes = len(season.Episodes)
			}
			addedEpisodes++
			changed = true
		}
	}

	if changed {
		sort.Slice(cs.data.Anime, func(i, j int) bool {
			return cs.data.Anime[i].Title < cs.data.Anime[j].Title
		})
		for i := range cs.data.Anime {
			sort.Slice(cs.data.Anime[i].Seasons, func(a, b int) bool {
				return cs.data.Anime[i].Seasons[a].Season < cs.data.Anime[i].Seasons[b].Season
			})
		}
		if err := cs.saveToFileLocked(); err != nil {
			return 0, 0, fmt.Errorf("save catalog after registering local episodes: %w", err)
		}
	}

	return addedAnime, addedEpisodes, nil
}
