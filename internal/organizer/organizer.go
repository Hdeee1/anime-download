package organizer

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"anime-download/internal/catalog"
	"anime-download/internal/model"
)

var (
	reFolderSeason     = regexp.MustCompile(`(?i)^(.+?)\s+(?:season|s)\s*0*(\d+)$`)
	reExactSeasonDir   = regexp.MustCompile(`(?i)^season\s*0*(\d+)$`)
	reStandardSE       = regexp.MustCompile(`(?i)\bS0*(\d{1,2})E0*(\d{1,4})\b`)
	reLegacyUnderscore = regexp.MustCompile(`_0*(\d{1,4})(?:-(?:2160|1080|720|480|360)p)?(?:-\d{8,})?$`)
	reExplicitEpisode  = regexp.MustCompile(`(?i)(?:episode|ep|e)\s*0*(\d{1,4})\b`)
	reTrailingNumber   = regexp.MustCompile(`(?:^|[\s_-])0*(\d{1,4})(?:\s*v\d+)?$`)
	reBracketTags      = regexp.MustCompile(`\[[^\]]*\]|\([^\)]*\)`)
	reResolutionTag    = regexp.MustCompile(`(?i)(?:^|[-_\s])(?:2160|1080|720|480|360)p\b`)
	reTimestampSuffix  = regexp.MustCompile(`-\d{8,}$`)
)

var supportedExts = []string{
	".tar.zst",
	".mp4",
	".mkv",
	".webm",
	".avi",
	".7z",
	".zip",
}

// ScanLibrary inspects basePath for non-standard or unregistered anime files and returns a preview list.
func ScanLibrary(cs *catalog.CatalogService) ([]model.LibraryScanItem, error) {
	basePath := filepath.Clean(cs.BasePath())
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		return []model.LibraryScanItem{}, nil
	}

	var items []model.LibraryScanItem
	walkErr := filepath.WalkDir(basePath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != basePath && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".tmp") {
			return nil
		}

		ext := matchSupportedExt(name)
		if ext == "" {
			return nil
		}

		info, statErr := d.Info()
		if statErr != nil || info.Size() == 0 {
			return nil
		}

		rel, relErr := filepath.Rel(basePath, path)
		if relErr != nil {
			return nil
		}

		title, season, episode, ok := ParseLibraryPath(rel, name, ext)
		if !ok {
			return nil
		}

		if _, canonicalTitle, exists := cs.FindAnimeByTitle(title); exists {
			title = canonicalTitle
		}

		targetFolder, defaultFilename, _ := cs.GetStoragePath(title, season, episode)
		stem := strings.TrimSuffix(defaultFilename, filepath.Ext(defaultFilename))
		targetPath := filepath.Join(targetFolder, stem+ext)
		relTarget, _ := filepath.Rel(basePath, targetPath)

		inCatalog := cs.HasEpisode(title, season, episode)
		// Skip files that are already in exact canonical location and registered in catalog
		if filepath.Clean(path) == filepath.Clean(targetPath) && inCatalog {
			return nil
		}

		alreadyExists := false
		conflictReason := ""
		if filepath.Clean(path) != filepath.Clean(targetPath) {
			if tInfo, tErr := os.Stat(targetPath); tErr == nil && !tInfo.IsDir() && tInfo.Size() > 0 {
				alreadyExists = true
				conflictReason = "File standar tujuan sudah ada"
			}
		}

		items = append(items, model.LibraryScanItem{
			SourcePath:            path,
			RelativeSource:        filepath.ToSlash(rel),
			AnimeTitle:            title,
			SeasonNumber:          season,
			EpisodeNumber:         episode,
			TargetPath:            targetPath,
			RelativeTarget:        filepath.ToSlash(relTarget),
			FileSize:              info.Size(),
			AlreadyExistsInTarget: alreadyExists,
			InCatalog:             inCatalog,
			ConflictReason:        conflictReason,
		})
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("scan library %q: %w", basePath, walkErr)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].AnimeTitle != items[j].AnimeTitle {
			return items[i].AnimeTitle < items[j].AnimeTitle
		}
		if items[i].SeasonNumber != items[j].SeasonNumber {
			return items[i].SeasonNumber < items[j].SeasonNumber
		}
		return items[i].EpisodeNumber < items[j].EpisodeNumber
	})

	return items, nil
}

// OrganizeLibrary moves selected files to the canonical folder/filename structure,
// removes empty legacy folders, and registers new anime/episodes in catalog.
func OrganizeLibrary(cs *catalog.CatalogService, items []model.LibraryOrganizeItem) (*model.LibraryOrganizeResult, error) {
	basePath := filepath.Clean(cs.BasePath())
	result := &model.LibraryOrganizeResult{}
	var movedForCatalog []model.LibraryOrganizeItem
	candidateEmptyDirs := make(map[string]struct{})

	for _, item := range items {
		cleanTitle := strings.TrimSpace(item.AnimeTitle)
		if cleanTitle == "" || item.SeasonNumber <= 0 || item.EpisodeNumber <= 0 {
			result.SkippedCount++
			continue
		}

		cleanSrc := filepath.Clean(item.SourcePath)
		relSrc, relErr := filepath.Rel(basePath, cleanSrc)
		if relErr != nil || relSrc == "." || relSrc == ".." || strings.HasPrefix(relSrc, ".."+string(os.PathSeparator)) {
			result.Errors = append(result.Errors, fmt.Sprintf("path %q is outside storage root", item.SourcePath))
			result.SkippedCount++
			continue
		}

		srcInfo, err := os.Stat(cleanSrc)
		if err != nil || srcInfo.IsDir() || srcInfo.Size() == 0 {
			result.Errors = append(result.Errors, fmt.Sprintf("source file %q not found or empty", relSrc))
			result.SkippedCount++
			continue
		}

		ext := matchSupportedExt(filepath.Base(cleanSrc))
		if ext == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("unsupported extension for %q", relSrc))
			result.SkippedCount++
			continue
		}

		if _, canonicalTitle, exists := cs.FindAnimeByTitle(cleanTitle); exists {
			cleanTitle = canonicalTitle
		}

		targetFolder, defaultFilename, _ := cs.GetStoragePath(cleanTitle, item.SeasonNumber, item.EpisodeNumber)
		stem := strings.TrimSuffix(defaultFilename, filepath.Ext(defaultFilename))
		targetPath := filepath.Clean(filepath.Join(targetFolder, stem+ext))

		if cleanSrc != targetPath {
			if tInfo, tErr := os.Stat(targetPath); tErr == nil && !tInfo.IsDir() && tInfo.Size() > 0 {
				result.SkippedCount++
				continue
			}

			if err := os.MkdirAll(targetFolder, 0755); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("create dir %q: %v", targetFolder, err))
				result.SkippedCount++
				continue
			}

			if err := moveFile(cleanSrc, targetPath); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("move %q: %v", relSrc, err))
				result.SkippedCount++
				continue
			}

			candidateEmptyDirs[filepath.Dir(cleanSrc)] = struct{}{}
			result.MovedCount++
		}

		movedForCatalog = append(movedForCatalog, model.LibraryOrganizeItem{
			SourcePath:    targetPath,
			AnimeTitle:    cleanTitle,
			SeasonNumber:  item.SeasonNumber,
			EpisodeNumber: item.EpisodeNumber,
		})
	}

	result.RemovedDirs = cleanupEmptyParentDirs(basePath, candidateEmptyDirs)

	if len(movedForCatalog) > 0 {
		addedAnime, addedEps, err := cs.RegisterLocalEpisodes(movedForCatalog)
		if err != nil {
			return result, fmt.Errorf("files moved, but failed to update catalog: %w", err)
		}
		result.RegisteredAnime = addedAnime
		result.RegisteredEps = addedEps
	}

	return result, nil
}

// ParseLibraryPath extracts (animeTitle, seasonNumber, episodeNumber, ok) from a relative path.
func ParseLibraryPath(relPath, filename, ext string) (string, int, int, bool) {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	if len(parts) < 2 {
		// File sitting directly in root downloads folder without an anime folder
		return "", 0, 0, false
	}

	topFolder := strings.TrimSpace(parts[0])
	animeTitle := topFolder
	season := 1

	if m := reFolderSeason.FindStringSubmatch(topFolder); len(m) == 3 {
		animeTitle = strings.TrimSpace(m[1])
		if parsedSeason, err := strconv.Atoi(m[2]); err == nil && parsedSeason > 0 {
			season = parsedSeason
		}
	}

	// Check intermediate folders for explicit "Season N"
	for _, seg := range parts[1 : len(parts)-1] {
		if m := reExactSeasonDir.FindStringSubmatch(strings.TrimSpace(seg)); len(m) == 2 {
			if parsedSeason, err := strconv.Atoi(m[1]); err == nil && parsedSeason > 0 {
				season = parsedSeason
			}
		}
	}

	stem := strings.TrimSuffix(filename, ext)
	fileSeason, episode, ok := parseEpisodeFromStem(stem)
	if !ok {
		return "", 0, 0, false
	}
	if fileSeason > 0 {
		season = fileSeason
	}
	if animeTitle == "" {
		return "", 0, 0, false
	}

	return animeTitle, season, episode, true
}

func parseEpisodeFromStem(stem string) (season int, episode int, ok bool) {
	if m := reStandardSE.FindStringSubmatch(stem); len(m) == 3 {
		s, err1 := strconv.Atoi(m[1])
		e, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && e > 0 {
			return s, e, true
		}
	}

	if m := reLegacyUnderscore.FindStringSubmatch(stem); len(m) == 2 {
		if e, err := strconv.Atoi(m[1]); err == nil && e > 0 {
			return 0, e, true
		}
	}

	cleaned := reBracketTags.ReplaceAllString(stem, " ")
	cleaned = reTimestampSuffix.ReplaceAllString(cleaned, "")
	cleaned = reResolutionTag.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)

	if m := reExplicitEpisode.FindStringSubmatch(cleaned); len(m) == 2 {
		if e, err := strconv.Atoi(m[1]); err == nil && e > 0 {
			return 0, e, true
		}
	}

	if m := reTrailingNumber.FindStringSubmatch(cleaned); len(m) == 2 {
		if e, err := strconv.Atoi(m[1]); err == nil && e > 0 {
			return 0, e, true
		}
	}

	return 0, 0, false
}

func matchSupportedExt(filename string) string {
	lower := strings.ToLower(filename)
	for _, ext := range supportedExts {
		if strings.HasSuffix(lower, ext) {
			return filename[len(filename)-len(ext):]
		}
	}
	return ""
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device fallback: copy to temp then rename, then remove source
	tmpDst := dst + ".move.tmp"
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	return os.Remove(src)
}

func cleanupEmptyParentDirs(basePath string, dirs map[string]struct{}) int {
	removed := 0
	cleanBase := filepath.Clean(basePath)
	// Sort deepest paths first so child dirs are removed before parents
	dirList := make([]string, 0, len(dirs))
	for d := range dirs {
		dirList = append(dirList, filepath.Clean(d))
	}
	sort.Slice(dirList, func(i, j int) bool {
		return len(dirList[i]) > len(dirList[j])
	})

	for _, dir := range dirList {
		cur := dir
		for cur != cleanBase && strings.HasPrefix(cur, cleanBase+string(os.PathSeparator)) {
			if err := os.Remove(cur); err != nil {
				break // not empty or cannot remove
			}
			removed++
			cur = filepath.Dir(cur)
		}
	}
	return removed
}
