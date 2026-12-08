# Architectural Decision Records (ADR)

## ADR-001: Modularize Frontend Using Native ES Modules

- **Status:** Accepted & Implemented
- **Date:** 2026-11-09
- **Context:**
  The frontend Single Page Application (SPA) was previously authored in a single monolithic file `web/static/js/app.js` spanning 1,233 lines alongside a global `window.API` object in `web/static/js/api.js`. This mixed application state, DOM utilities, third-party AniList GraphQL queries, view rendering, toast notifications, SSE stream lifecycle, and modal import form logic in one closure, increasing regression risk when adding new features.
- **Decision:**
  Decompose frontend logic into self-contained Native ECMAScript Modules (ESM) (`services/`, `components/`, `utils.js`, `state.js`, `api.js`) served directly to modern browsers using `<script type="module" src="/static/js/app.js"></script>`.
- **Consequences:**
  - **Positive:**
    - Clean separation of concerns with isolated component scopes.
    - Reduced `app.js` footprint to ~150 lines as a pure orchestrator.
    - Preserved zero-dependency build architecture (*no node_modules, no bundlers*) adhering to project guidelines.
    - Enables per-module HTTP browser caching.
  - **Negative / Trade-off:**
    - Requires a modern browser supporting Native ES Modules (supported by >99% of global browsers since 2018).

## 2026-11-23 Endpoint and UI for Editing Episode URLs
Context: Users may enter incorrect, broken, or expired direct download URLs when adding new anime or appending episodes. Previously, modifying an episode URL required manual JSON editing or re-importing the episode with exact metadata.
Decision: Introduce a dedicated REST endpoint `PUT /api/anime/{id}/seasons/{season}/episodes/{episode}` backed by atomic catalog persistence and active download conflict checks, paired with an interactive modal and direct "Edit URL" action button on each episode row in the detail view.
Consequences: Users can immediately inspect and correct episode URLs directly in the UI without restarting the application or risking corruption, while concurrent downloads of the same episode are protected against in-flight race conditions.

## 2026-12-08 Episode Archive & Extract Support (Auto-Archive & External Detection)
Context: Downloaded `.mp4` episodes consume significant disk space over time. Users need a way to archive episodes (automatically after download or manually per episode/season) and extract them back when ready to watch, while also recognizing video/archive files processed manually by external tools.
Decision: Add `internal/archiver` supporting `.7z` (via `7z` CLI when installed), `.zip` (pure Go `archive/zip`), and `.tar.zst` (via `tar`/`zstd`), with atomic temp-file writes, Zip-Slip path traversal validation, and automatic removal of the source file only after verifying the output. Extend `CatalogService.ResolveEpisodeStorage` to detect `.mp4`, `.mkv`, `.webm`, `.avi` and `.7z`, `.zip`, `.tar.zst` (including `*.mp4.<ext>` / `*.mkv.<ext>` from external tools), add `autoArchive` support to `WorkerPool`, and expose `/api/archive/formats`, single-episode, and batch `/archive` & `/extract` endpoints plus UI controls.
Consequences: Both in-app and externally archived/extracted episodes are seamlessly tracked as downloaded without editing `anime_list.json`. Note that `.mp4` H.264/HEVC video is already compressed, so lossless archiving yields modest savings (~1–5%) compared to re-encoding, while preserving exact original video quality upon extraction.

## 2026-12-08 Local Library Scanner & Normalizer for Legacy Anime Folders
Context: Users may have existing anime folders downloaded prior to this application with non-standard directory layouts (e.g., `<Anime> Season 1/<file>` or `<Anime> Season 1/<Anime>/<file>`) and filenames (e.g., `<Title>_1-1080p-1738655905038.mp4` or fansub tags), which `CatalogService` could not detect without manual renaming.
Decision: Introduce `internal/organizer` (`ScanLibrary` & `OrganizeLibrary`) with `POST /api/library/scan` (non-destructive preview) and `POST /api/library/organize` (moves files to `<Title>/Season <N>/<Title> - SxxEyy.<ext>`, cleans up empty legacy folders, and registers missing anime/seasons/episodes in `anime_list.json` via `CatalogService.RegisterLocalEpisodes`), paired with a "Scan Lokal" preview modal in the UI.
Consequences: Legacy anime collections are normalized safely with user preview and conflict protection, immediately becoming compatible with download detection and archive/extract workflows.
