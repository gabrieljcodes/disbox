import { apiFetch } from './client';
import type { HosterItem } from '../types/hosters';

export async function fetchHosters() {
  return apiFetch<HosterItem[]>('/api/v1/relay/hosters');
}
