import { apiFetch } from './client';
import type { HistoryItem, ProgressMap, AddDownloadResult } from '../types/downloads';

export async function fetchHistory() {
  return apiFetch<HistoryItem[]>('/api/v1/transfers');
}

export async function fetchProgress(tokens: string[]) {
  if (tokens.length === 0) {
    return { success: true, data: {} as ProgressMap };
  }
  const query = encodeURIComponent(tokens.join(','));
  return apiFetch<ProgressMap>(`/api/v1/transfers/progress?tokens=${query}`);
}

export async function addTorrent(link: string) {
  return apiFetch<AddDownloadResult>('/api/v1/transfers/torrent', {
    method: 'POST',
    body: JSON.stringify({ link }),
  });
}

export async function addTorrentFile(file: File) {
  const formData = new FormData();
  formData.append('file', file);
  return apiFetch<AddDownloadResult>('/api/v1/transfers/torrent-file', {
    method: 'POST',
    body: formData,
  });
}

export async function addWebdl(link: string) {
  return apiFetch<AddDownloadResult>('/api/v1/transfers/webdl', {
    method: 'POST',
    body: JSON.stringify({ link }),
  });
}

export async function removeDownload(token: string) {
  return apiFetch('/api/v1/transfers/remove', {
    method: 'POST',
    body: JSON.stringify({ token }),
  });
}

export async function removeDownloads(tokens: string[]) {
  return apiFetch('/api/v1/transfers/remove-batch', {
    method: 'POST',
    body: JSON.stringify({ tokens }),
  });
}

export async function regenerateDownload(token: string) {
  return apiFetch<AddDownloadResult>('/api/v1/transfers/regenerate', {
    method: 'POST',
    body: JSON.stringify({ token }),
  });
}

export async function exportTorrentMagnet(token: string) {
  return apiFetch<string>(`/api/v1/transfers/export-data?token=${encodeURIComponent(token)}&type=magnet`);
}

export function getExportTorrentFileURL(token: string): string {
  return `/api/v1/transfers/export-data?token=${encodeURIComponent(token)}&type=file`;
}

export interface RenameDownloadResult {
  token: string;
  name: string;
  custom_name?: string;
}

export async function renameDownload(token: string, name: string) {
  return apiFetch<RenameDownloadResult>('/api/v1/transfers/rename', {
    method: 'POST',
    body: JSON.stringify({ token, name }),
  });
}

