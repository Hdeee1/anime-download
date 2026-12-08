package model

// Data structs representing raw anime_list.json
type CatalogFile struct {
	Anime []AnimeData `json:"anime"`
}

type AnimeData struct {
	ID      string       `json:"id"`
	Title   string       `json:"title"`
	Seasons []SeasonData `json:"seasons"`
}

type SeasonData struct {
	Season        int           `json:"season"`
	Title         string        `json:"title"`
	TotalEpisodes int           `json:"totalEpisodes"`
	Episodes      []EpisodeData `json:"episodes"`
}

type EpisodeData struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// API Models for UI rendering
type AnimeSummary struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	TotalSeasons       int    `json:"totalSeasons"`
	TotalEpisodes      int    `json:"totalEpisodes"`
	DownloadedEpisodes int    `json:"downloadedEpisodes"`
}

type AnimeDetail struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Seasons []SeasonDetail `json:"seasons"`
}

type SeasonDetail struct {
	Season          int             `json:"season"`
	Title           string          `json:"title"`
	TotalEpisodes   int             `json:"totalEpisodes"`
	DownloadedCount int             `json:"downloadedCount"`
	Episodes        []EpisodeDetail `json:"episodes"`
}

type EpisodeDetail struct {
	Number        int    `json:"number"`
	URL           string `json:"url"`
	IsDownloaded  bool   `json:"isDownloaded"`
	IsArchived    bool   `json:"isArchived"`
	StorageStatus string `json:"storageStatus"`
	Filename      string `json:"filename"`
	FileSize      int64  `json:"fileSize"`
}

const (
	StorageMissing  = "missing"
	StorageVideo    = "video"
	StorageArchived = "archived"
)

// Download Models
type JobStatus string

const (
	StatusQueued      JobStatus = "QUEUED"
	StatusDownloading JobStatus = "DOWNLOADING"
	StatusCompleted   JobStatus = "COMPLETED"
	StatusFailed      JobStatus = "FAILED"
	StatusCanceled    JobStatus = "CANCELED"
)

type DownloadRequest struct {
	AnimeID        string `json:"animeId"`
	SeasonNumber   int    `json:"seasonNumber"`
	EpisodeNumbers []int  `json:"episodeNumbers"`
	AutoArchive    bool   `json:"autoArchive,omitempty"`
	ArchiveFormat  string `json:"archiveFormat,omitempty"`
}

type DownloadJob struct {
	JobID           string    `json:"jobId"`
	AnimeID         string    `json:"animeId"`
	AnimeTitle      string    `json:"animeTitle"`
	Season          int       `json:"season"`
	Episode         int       `json:"episode"`
	URL             string    `json:"url,omitempty"`
	TargetPath      string    `json:"targetPath,omitempty"`
	PartPath        string    `json:"partPath,omitempty"`
	Filename        string    `json:"filename"`
	Status          JobStatus `json:"status"`
	Progress        float64   `json:"progress"`
	DownloadedBytes int64     `json:"downloadedBytes"`
	TotalBytes      int64     `json:"totalBytes"`
	Speed           string    `json:"speed"`
	Error           *string   `json:"error"`
	AutoArchive     bool      `json:"autoArchive,omitempty"`
	ArchiveFormat   string    `json:"archiveFormat,omitempty"`
}

type APIResponse struct {
	Success bool    `json:"success"`
	Data    any     `json:"data"`
	Error   *string `json:"error"`
}

// Import Models
type ImportEpisodeItem struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

type ImportAnimeRequest struct {
	AnimeID      string              `json:"animeId,omitempty"`
	AnimeTitle   string              `json:"animeTitle,omitempty"`
	SeasonNumber int                 `json:"seasonNumber"`
	SeasonTitle  string              `json:"seasonTitle,omitempty"`
	Episodes     []ImportEpisodeItem `json:"episodes"`
}

type UpdateEpisodeURLRequest struct {
	URL string `json:"url"`
}

// Archive / Extract Models
type ArchiveActionRequest struct {
	Format         string `json:"format,omitempty"`
	SeasonNumber   int    `json:"seasonNumber,omitempty"`
	EpisodeNumbers []int  `json:"episodeNumbers,omitempty"`
}

type ArchiveActionResult struct {
	AnimeID       string `json:"animeId"`
	Season        int    `json:"season"`
	Episode       int    `json:"episode"`
	Action        string `json:"action"`
	Format        string `json:"format,omitempty"`
	Filename      string `json:"filename"`
	FileSize      int64  `json:"fileSize"`
	OldSize       int64  `json:"oldSize"`
	SavedBytes    int64  `json:"savedBytes"`
	StorageStatus string `json:"storageStatus"`
	Error         string `json:"error,omitempty"`
}

// Library Scan & Organize Models
type LibraryScanItem struct {
	SourcePath            string `json:"sourcePath"`
	RelativeSource        string `json:"relativeSource"`
	AnimeTitle            string `json:"animeTitle"`
	SeasonNumber          int    `json:"seasonNumber"`
	EpisodeNumber         int    `json:"episodeNumber"`
	TargetPath            string `json:"targetPath"`
	RelativeTarget        string `json:"relativeTarget"`
	FileSize              int64  `json:"fileSize"`
	AlreadyExistsInTarget bool   `json:"alreadyExistsInTarget"`
	InCatalog             bool   `json:"inCatalog"`
	ConflictReason        string `json:"conflictReason,omitempty"`
}

type LibraryOrganizeItem struct {
	SourcePath    string `json:"sourcePath"`
	AnimeTitle    string `json:"animeTitle"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
}

type LibraryOrganizeRequest struct {
	Items []LibraryOrganizeItem `json:"items"`
}

type LibraryOrganizeResult struct {
	MovedCount      int      `json:"movedCount"`
	SkippedCount    int      `json:"skippedCount"`
	RemovedDirs     int      `json:"removedDirs"`
	RegisteredAnime int      `json:"registeredAnime"`
	RegisteredEps   int      `json:"registeredEpisodes"`
	Errors          []string `json:"errors,omitempty"`
}
