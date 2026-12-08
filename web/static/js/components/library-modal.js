// Local Library Scanner & Organizer Modal Component (Native ES Module)

import { API } from '../api.js';
import { escapeHtml, formatBytes } from '../utils.js';
import { showToast } from '../services/toast.js';

let modalEl;
let btnOpenEl;
let btnCloseEl;
let btnCancelEl;
let btnRescanEl;
let btnRunOrganizeEl;
let selectAllCheckboxEl;
let selectedCountEl;
let containerEl;

let scannedItems = [];
let selectedIndices = new Set();
let onOrganizeSuccessCb = null;

export function initLibraryModal({ onOrganizeSuccess } = {}) {
  modalEl = document.getElementById('libraryScanModal');
  btnOpenEl = document.getElementById('btnOpenLibraryScanModal');
  btnCloseEl = document.getElementById('btnCloseLibraryScanModal');
  btnCancelEl = document.getElementById('btnCancelLibraryScan');
  btnRescanEl = document.getElementById('btnRescanLibrary');
  btnRunOrganizeEl = document.getElementById('btnRunLibraryOrganize');
  selectAllCheckboxEl = document.getElementById('librarySelectAllCheckbox');
  selectedCountEl = document.getElementById('librarySelectedCount');
  containerEl = document.getElementById('libraryScanContainer');

  onOrganizeSuccessCb = onOrganizeSuccess;

  if (btnOpenEl) btnOpenEl.addEventListener('click', openLibraryModal);
  if (btnCloseEl) btnCloseEl.addEventListener('click', closeLibraryModal);
  if (btnCancelEl) btnCancelEl.addEventListener('click', closeLibraryModal);
  if (btnRescanEl) btnRescanEl.addEventListener('click', runScan);
  if (btnRunOrganizeEl) btnRunOrganizeEl.addEventListener('click', runOrganize);

  if (modalEl) {
    modalEl.addEventListener('click', (e) => {
      if (e.target === modalEl) closeLibraryModal();
    });
  }

  if (selectAllCheckboxEl) {
    selectAllCheckboxEl.addEventListener('change', (e) => {
      selectedIndices.clear();
      if (e.target.checked) {
        scannedItems.forEach((item, idx) => {
          if (!item.alreadyExistsInTarget) {
            selectedIndices.add(idx);
          }
        });
      }
      document.querySelectorAll('.library-item-checkbox').forEach((cb) => {
        if (!cb.disabled) cb.checked = e.target.checked;
      });
      updateSelectedState();
    });
  }
}

export async function openLibraryModal() {
  if (!modalEl) return;
  modalEl.style.display = 'flex';
  await runScan();
}

export function closeLibraryModal() {
  if (modalEl) modalEl.style.display = 'none';
}

async function runScan() {
  if (!containerEl) return;
  scannedItems = [];
  selectedIndices.clear();
  updateSelectedState();

  containerEl.innerHTML = `
    <div class="loading-state" style="padding: 32px 0;">
      <div class="spinner"></div>
      <p>Memindai folder penyimpanan...</p>
    </div>
  `;

  try {
    const res = await API.scanLibrary();
    scannedItems = Array.isArray(res?.items) ? res.items : [];

    scannedItems.forEach((item, idx) => {
      if (!item.alreadyExistsInTarget) {
        selectedIndices.add(idx);
      }
    });

    renderScanResults();
  } catch (err) {
    containerEl.innerHTML = `
      <div class="empty-state" style="padding: 28px 0;">
        <div class="empty-state-title">Gagal Memindai Folder</div>
        <div class="empty-state-desc">${escapeHtml(err.message)}</div>
      </div>
    `;
  }
}

function renderScanResults() {
  if (!containerEl) return;

  if (scannedItems.length === 0) {
    containerEl.innerHTML = `
      <div class="empty-state" style="padding: 28px 0;">
        <div class="empty-state-title">Semua Folder Sudah Rapi</div>
        <div class="empty-state-desc">Tidak ditemukan file anime format lama atau yang belum terdaftar di katalog.</div>
      </div>
    `;
    updateSelectedState();
    return;
  }

  const listHtml = scannedItems
    .map((item, idx) => {
      const disabled = Boolean(item.alreadyExistsInTarget);
      const checked = selectedIndices.has(idx) && !disabled;
      const statusBadge = item.alreadyExistsInTarget
        ? `<span class="badge badge-amber">${escapeHtml(item.conflictReason || 'Konflik')}</span>`
        : item.inCatalog
        ? `<span class="badge badge-emerald">Ada di Katalog</span>`
        : `<span class="badge badge-purple">Anime/Ep Baru</span>`;

      return `
        <div class="library-scan-item ${disabled ? 'is-conflict' : ''}">
          <label class="custom-checkbox">
            <input type="checkbox" class="library-item-checkbox" data-idx="${idx}" ${disabled ? 'disabled' : ''} ${checked ? 'checked' : ''}>
            <span class="checkmark"></span>
          </label>
          <div class="library-scan-info">
            <div class="library-scan-meta">
              <strong>${escapeHtml(item.animeTitle)}</strong>
              <span class="badge badge-slate">S${String(item.seasonNumber).padStart(2, '0')}E${String(item.episodeNumber).padStart(2, '0')}</span>
              <span class="badge badge-gray">${formatBytes(item.fileSize)}</span>
              ${statusBadge}
            </div>
            <div class="library-scan-paths">
              <div class="path-from" title="${escapeHtml(item.relativeSource)}">Asal: <code>${escapeHtml(item.relativeSource)}</code></div>
              <div class="path-to" title="${escapeHtml(item.relativeTarget)}">Tujuan: <code>${escapeHtml(item.relativeTarget)}</code></div>
            </div>
          </div>
        </div>
      `;
    })
    .join('');

  containerEl.innerHTML = `<div class="library-scan-list">${listHtml}</div>`;

  containerEl.querySelectorAll('.library-item-checkbox').forEach((cb) => {
    cb.addEventListener('change', (e) => {
      const idx = parseInt(e.target.dataset.idx, 10);
      if (e.target.checked) {
        selectedIndices.add(idx);
      } else {
        selectedIndices.delete(idx);
      }
      updateSelectedState();
    });
  });

  updateSelectedState();
}

function updateSelectedState() {
  const selectableCount = scannedItems.filter((it) => !it.alreadyExistsInTarget).length;
  if (selectedCountEl) selectedCountEl.textContent = String(selectedIndices.size);
  if (btnRunOrganizeEl) btnRunOrganizeEl.disabled = selectedIndices.size === 0;
  if (selectAllCheckboxEl) {
    selectAllCheckboxEl.disabled = selectableCount === 0;
    selectAllCheckboxEl.checked = selectableCount > 0 && selectedIndices.size === selectableCount;
  }
}

async function runOrganize() {
  if (selectedIndices.size === 0) return;

  const payloadItems = Array.from(selectedIndices)
    .sort((a, b) => a - b)
    .map((idx) => {
      const it = scannedItems[idx];
      return {
        sourcePath: it.sourcePath,
        animeTitle: it.animeTitle,
        seasonNumber: it.seasonNumber,
        episodeNumber: it.episodeNumber,
      };
    });

  const originalHtml = btnRunOrganizeEl ? btnRunOrganizeEl.innerHTML : '';
  try {
    if (btnRunOrganizeEl) {
      btnRunOrganizeEl.disabled = true;
      btnRunOrganizeEl.innerHTML = '<span>Memproses...</span>';
    }

    const res = await API.organizeLibrary(payloadItems);
    showToast(
      `Berhasil merapikan ${res.movedCount} file (${res.registeredAnime} anime baru, ${res.registeredEpisodes} episode terdaftar).`,
      'success',
      5000
    );
    closeLibraryModal();
    if (onOrganizeSuccessCb) {
      await onOrganizeSuccessCb(res);
    }
  } catch (err) {
    showToast('Gagal merapikan folder lokal: ' + err.message, 'error');
  } finally {
    if (btnRunOrganizeEl) {
      btnRunOrganizeEl.disabled = false;
      btnRunOrganizeEl.innerHTML = originalHtml;
    }
  }
}
