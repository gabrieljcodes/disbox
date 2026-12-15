import { apiFetch } from './client';
import type { QueueStatus, QueueItem } from '../types/downloads';

export async function fetchQueueStatus() {
  return apiFetch<QueueStatus>('/api/v1/relay/queue-status');
}

export async function fetchQueueItems() {
  return apiFetch<QueueItem[]>('/api/v1/relay/queue');
}

export async function removeQueueItem(id: string) {
  return apiFetch(`/api/v1/relay/queue/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function moveQueueItem(id: string, newPosition: number) {
  return apiFetch(`/api/v1/relay/queue/${encodeURIComponent(id)}/position`, {
    method: 'PATCH',
    body: JSON.stringify({ new_position: newPosition }),
  });
}
