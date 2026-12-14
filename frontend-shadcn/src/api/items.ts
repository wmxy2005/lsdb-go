import type { ApiResult, ItemInfo, ItemSearchParams, PageInfo } from '@/api/types';
import { apiRequest } from '@/api/client';
import { CONFIG } from '@/constants';
import { getItemFavoriteVersion, reconcileItemListFavorites } from '@/lib/items-page-cache';

export async function queryItemList(params: ItemSearchParams, signal?: AbortSignal) {
  const startedAt = getItemFavoriteVersion();
  const result = await apiRequest<ApiResult<PageInfo>>(`${CONFIG.apiUrl}/api/items`, {
    method: 'GET',
    params: params as Record<string, string | undefined>,
    signal,
  });
  return reconcileItemListFavorites(result, startedAt);
}

export async function queryItem(itemId: number, params?: { noTrack?: string }, signal?: AbortSignal) {
  return apiRequest<ApiResult<ItemInfo>>(`${CONFIG.apiUrl}${CONFIG.detailUrl}${itemId}`, {
    method: 'GET',
    params,
    signal,
  });
}

// The backend responds with the full created item (service Create returns Get),
// so this is typed as the item, letting callers switch straight into edit mode.
export async function newItem(data: Record<string, unknown>) {
  return apiRequest<ApiResult<ItemInfo>>(`${CONFIG.apiUrl}${CONFIG.detailUrl}`, {
    method: 'POST',
    data,
  });
}

export async function updateItem(itemId: number, data: Record<string, unknown>) {
  return apiRequest<ApiResult<ItemInfo>>(`${CONFIG.apiUrl}${CONFIG.detailUrl}${itemId}`, {
    method: 'PUT',
    data,
  });
}

// Deletes the item and its resource folder on the server.
export async function deleteItem(itemId: number) {
  return apiRequest<ApiResult<string>>(`${CONFIG.apiUrl}${CONFIG.detailUrl}${itemId}`, {
    method: 'DELETE',
  });
}

export async function faviItem(itemId: number, remove: boolean) {
  return apiRequest<ApiResult<string>>(
    `${CONFIG.apiUrl}/api/items/${itemId}/favorite`,
    { method: remove ? 'DELETE' : 'POST' },
  );
}
