import type { ApiResult } from '@/api/types';
import { apiRequest } from '@/api/client';
import { CONFIG } from '@/constants';
import {
  setConfig,
  getConfig,
  type AppConfig,
  type ResBaseItem,
  type ResTypeItem,
} from '@/lib/config-store';

type ConfigResponse = {
  resBaseList: ResBaseItem[];
  resTypeList: ResTypeItem[];
  cmdSkipAuth?: boolean;
};

/** Fetch the server-owned config. Public endpoint (no auth). */
export async function fetchConfig(): Promise<ConfigResponse> {
  const res = await apiRequest<ApiResult<ConfigResponse>>(`${CONFIG.apiUrl}/api/config`, {
    method: 'GET',
    auth: false,
  });
  return (res.data ?? {}) as ConfigResponse;
}

/**
 * Background refresh: pull the latest config from the server and merge it into the
 * unified store in one place. Failures are swallowed so the cached / bundled
 * fallback stays in place. To surface a new option, add one line to the merge below.
 */
export async function refreshResListsFromServer(): Promise<void> {
  try {
    const data = await fetchConfig();
    const next: Partial<AppConfig> = { cmdSkipAuth: data.cmdSkipAuth === true };
    // Only overwrite the lists when the server actually returned them, so an empty
    // response keeps the cached / bundled fallback.
    if (Array.isArray(data.resBaseList) && data.resBaseList.length > 0) next.resBaseList = data.resBaseList;
    if (Array.isArray(data.resTypeList) && data.resTypeList.length > 0) next.resTypeList = data.resTypeList;
    setConfig(next);
  } catch {
    // Fail closed: if the flag is still unknown (first load + config fetch failed),
    // resolve it to false so route guards stop showing a placeholder and block the
    // tool pages rather than hang. Keep res lists on their cached / bundled fallback.
    if (getConfig().cmdSkipAuth === undefined) setConfig({ cmdSkipAuth: false });
  }
}
