import { apiRequest } from '@/api/client';
import type { ApiResult } from '@/api/types';
import { CONFIG } from '@/constants';

export type VisitStatKind =
  | 'keyword'
  | 'base'
  | 'category'
  | 'subcategory'
  | 'tag'
  | 'item';

export type VisitStatEntry = {
  value: string;
  label?: string | null;
  count: number;
  lastVisitAt?: string | null;
};

export type VisitStatUser = {
  id: number;
  username?: string | null;
};

export type VisitStatsData = {
  kinds: Record<VisitStatKind, VisitStatEntry[]>;
  users: VisitStatUser[];
};

export type VisitLogEntry = {
  visitedAt: string;
  userId: number;
  username?: string | null;
  kind: VisitStatKind;
  value: string;
  label?: string | null;
};

export type VisitLogsData = {
  list: VisitLogEntry[];
  total: number;
  page: number;
  pageSize: number;
  pages: number;
};

export type VisitRange = 'today' | '7d' | '30d' | '90d' | '6m' | '1y';

export async function fetchVisitStats(
  userId?: number,
  range?: VisitRange,
  limit?: number,
  signal?: AbortSignal,
) {
  return apiRequest<ApiResult<VisitStatsData>>(`${CONFIG.apiUrl}/api/stats/visits`, {
    method: 'GET',
    params: { userId: userId || undefined, range, limit },
    signal,
  });
}

export async function fetchVisitLogs(
  userId?: number,
  kind?: VisitStatKind,
  range?: VisitRange,
  page?: number,
  pageSize?: number,
  signal?: AbortSignal,
) {
  return apiRequest<ApiResult<VisitLogsData>>(`${CONFIG.apiUrl}/api/stats/logs`, {
    method: 'GET',
    params: { userId: userId || undefined, kind, range, page, pageSize },
    signal,
  });
}

export type ClearScope = '6m' | '1y';

export async function clearVisitStats(before?: ClearScope) {
  return apiRequest<ApiResult<string>>(`${CONFIG.apiUrl}/api/stats/visits`, {
    method: 'DELETE',
    params: { before },
  });
}
