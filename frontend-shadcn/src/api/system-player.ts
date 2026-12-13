import { apiRequest } from '@/api/client';
import type { ApiResult } from '@/api/types';
import { CONFIG } from '@/constants';

export type SystemPlayTarget = { source: 'matched'; root: number; folder: string; filename: string } | { source: 'trailer' };

export async function getSystemPlayerAvailability() {
  const result = await apiRequest<ApiResult<{ available: boolean }>>(`${CONFIG.apiUrl}/api/system-player/availability`);
  if (!result.success || !result.data) throw new Error(result.message || 'api unreachable');
  return result.data;
}

export function playSystemVideo(itemId: number, target: SystemPlayTarget) {
  return apiRequest<ApiResult<{ started: boolean }>>(`${CONFIG.apiUrl}/api/items/${itemId}/system-play`, { method: 'POST', data: target });
}
