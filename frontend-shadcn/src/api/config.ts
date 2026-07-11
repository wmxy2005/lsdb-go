import type { ApiResult } from '@/api/types';
import { apiRequest } from '@/api/client';
import { CONFIG } from '@/constants';
import { setResLists, type ResBaseItem, type ResTypeItem } from '@/lib/res-lists';

type ConfigResponse = {
  resBaseList: ResBaseItem[];
  resTypeList: ResTypeItem[];
};

/** Fetch the server-owned resource base/type lists. Public endpoint (no auth). */
export async function fetchConfig(): Promise<ConfigResponse> {
  const res = await apiRequest<ApiResult<ConfigResponse>>(`${CONFIG.apiUrl}/api/config`, {
    method: 'GET',
    auth: false,
  });
  return (res.data ?? {}) as ConfigResponse;
}

/**
 * Background refresh: pull the latest lists from the DB and update the cache +
 * store. Failures are swallowed so the cached / bundled fallback stays in place.
 */
export async function refreshResListsFromServer(): Promise<void> {
  try {
    const data = await fetchConfig();
    const next: Partial<ConfigResponse> = {};
    if (Array.isArray(data.resBaseList) && data.resBaseList.length > 0) next.resBaseList = data.resBaseList;
    if (Array.isArray(data.resTypeList) && data.resTypeList.length > 0) next.resTypeList = data.resTypeList;
    if (next.resBaseList || next.resTypeList) setResLists(next);
  } catch {
    /* keep cache / bundled fallback */
  }
}
