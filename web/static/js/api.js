// API Client Module (Native ES Module)

export const API = {
  async get(url) {
    const res = await fetch(url);
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}));
      throw new Error(errData.error || `HTTP error ${res.status}`);
    }
    const json = await res.json();
    return json.data;
  },

  async post(url, body = {}) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}));
      throw new Error(errData.error || `HTTP error ${res.status}`);
    }
    const json = await res.json();
    return json.data;
  },

  async put(url, body = {}) {
    const res = await fetch(url, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}));
      throw new Error(errData.error || `HTTP error ${res.status}`);
    }
    const json = await res.json();
    return json.data;
  },

  async delete(url) {
    const res = await fetch(url, { method: 'DELETE' });
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}));
      throw new Error(errData.error || `HTTP error ${res.status}`);
    }
    const json = await res.json();
    return json.data;
  },

  // Anime Endpoints
  async getAnimeList() {
    return this.get('/api/anime');
  },

  async getAnimeDetail(animeId) {
    return this.get(`/api/anime/${animeId}`);
  },

  async reloadCatalog() {
    return this.post('/api/anime/reload');
  },

  async importAnime(payload) {
    return this.post('/api/anime', payload);
  },

  async updateEpisodeUrl(animeId, seasonNumber, episodeNumber, url) {
    return this.put(`/api/anime/${animeId}/seasons/${seasonNumber}/episodes/${episodeNumber}`, { url });
  },

  // Library Scan & Organize Endpoints
  async scanLibrary() {
    return this.post('/api/library/scan', {});
  },

  async organizeLibrary(items) {
    return this.post('/api/library/organize', { items });
  },

  // Archive / Extract Endpoints
  async getArchiveFormats() {
    return this.get('/api/archive/formats');
  },

  async archiveEpisode(animeId, seasonNumber, episodeNumber, format = '') {
    return this.post(`/api/anime/${animeId}/seasons/${seasonNumber}/episodes/${episodeNumber}/archive`, {
      format,
    });
  },

  async extractEpisode(animeId, seasonNumber, episodeNumber) {
    return this.post(`/api/anime/${animeId}/seasons/${seasonNumber}/episodes/${episodeNumber}/extract`, {});
  },

  async batchArchive(animeId, seasonNumber = 0, episodeNumbers = [], format = '') {
    return this.post(`/api/anime/${animeId}/archive`, {
      seasonNumber,
      episodeNumbers,
      format,
    });
  },

  async batchExtract(animeId, seasonNumber = 0, episodeNumbers = []) {
    return this.post(`/api/anime/${animeId}/extract`, {
      seasonNumber,
      episodeNumbers,
    });
  },

  // Download Endpoints
  async enqueueDownloads(animeId, seasonNumber, episodeNumbers, autoArchive = false, archiveFormat = '') {
    return this.post('/api/downloads', {
      animeId,
      seasonNumber,
      episodeNumbers,
      autoArchive,
      archiveFormat,
    });
  },

  async getDownloads() {
    return this.get('/api/downloads');
  },

  async cancelDownload(jobId) {
    return this.delete(`/api/downloads/${jobId}`);
  },

  // Server-Sent Events (SSE) Listener
  connectSSE(eventCallbacks = {}) {
    const eventSource = new EventSource('/api/downloads/events');

    eventSource.onopen = () => {
      console.log('[SSE] Connected to download event stream');
      if (eventCallbacks.onOpen) eventCallbacks.onOpen();
    };

    eventSource.onerror = (err) => {
      console.warn('[SSE] Connection error/reconnecting...', err);
      if (eventCallbacks.onError) eventCallbacks.onError(err);
    };

    // Standard events
    [
      'progress',
      'completed',
      'failed',
      'canceled',
      'enqueued',
      'archive_started',
      'archive_completed',
      'archive_failed',
    ].forEach((evtType) => {
      eventSource.addEventListener(evtType, (e) => {
        try {
          const data = JSON.parse(e.data);
          if (eventCallbacks[evtType]) {
            eventCallbacks[evtType](data);
          }
        } catch (err) {
          console.error('[SSE] Failed to parse event data:', e.data, err);
        }
      });
    });

    return eventSource;
  },
};

export default API;
