import type { ApiResult, ItemInfo, ItemSearchParams, PageInfo } from '@/api/types';
import { apiRequest } from '@/api/client';
import { CONFIG } from '@/constants';

export async function queryItemList(params: ItemSearchParams) {
  return apiRequest<ApiResult<PageInfo>>(`${CONFIG.apiUrl}/api/items`, {
    method: 'GET',
    params: params as Record<string, string | undefined>,
  });
}

export async function queryItem(itemId: number, params?: { noTrack?: string }) {
  return apiRequest<ApiResult<ItemInfo>>(`${CONFIG.apiUrl}${CONFIG.detailUrl}${itemId}`, {
    method: 'GET',
    params,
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
