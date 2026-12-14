import { apiRequest } from '@/api/client';
import type { ApiResult } from '@/api/types';
import { CONFIG } from '@/constants';
import type { ReferenceItem } from '@/api/item-reference';

export interface MatchItem { id: number; base: string; category: string; name: string; title: string }
export interface MatchCandidate extends ReferenceItem { matchedBy: 'name' | 'code' | 'nameWords' | 'manual'; categoryMatched: boolean }
export interface MatchFolder { folder: string; sources: string[]; modifiedAt: string; filesInside: number; candidates: MatchCandidate[] }
export interface MatchFolderStats { folder: string; filesInside: number | null; modifiedAt: string | null; warnings: { path: string; message: string }[] }
export interface MatchScan { folders: MatchFolder[]; warnings: { path: string; message: string }[]; skipped: number }
export interface MatchRecord { id: number; itemId: number | null; folder: string | null; filesInside: number | null; modifiedAt: string | null; item: ReferenceItem | null }
export interface MatchPage { list: MatchRecord[]; total: number; page: number; pageSize: number }
export interface MatchPaths { paths: string[] }

async function request<T>(path: string, method = 'GET', data?: unknown, signal?: AbortSignal): Promise<T> {
  const result = await apiRequest<ApiResult<T>>(`${CONFIG.apiUrl}${path}`, { method, data, signal });
  if (!result.success || result.data === undefined) throw new Error(result.message || 'api unreachable');
  return result.data;
}
export const getMatchPaths = (signal?: AbortSignal) => request<MatchPaths>('/api/settings/items-match', 'GET', undefined, signal);
export const saveMatchPaths = (paths: string[]) => request<MatchPaths>('/api/settings/items-match', 'PUT', { paths });
export const scanMatchFolders = () => request<MatchScan>('/api/items-match/scan', 'POST');
export const getMatchFolderStats = (folder: string) => request<MatchFolderStats>('/api/items-match/folder-stats', 'POST', { folder });
export const openMatchFolder = (folder: string) => request<{ path: string }>('/api/items-match/open-folder', 'POST', { folder });
export const importMatchFolders = (matches: { folder: string; itemId: number; manual?: boolean }[]) => request<{ added: number; skipped: number }>('/api/items-match/import', 'POST', { matches });
export const getMatchRecords = (keyword: string, page: number, pageSize = 20, signal?: AbortSignal) => request<MatchPage>(`/api/items-match?${new URLSearchParams({ keyword, page: String(page), pageSize: String(pageSize) })}`, 'GET', undefined, signal);
export const updateMatchRecord = (record: MatchRecord, itemId: number, folder: string) => request<MatchRecord>(`/api/items-match/${record.id}`, 'PUT', { itemId, folder, original: { itemId: record.itemId, folder: record.folder } });
export const deleteMatchRecord = (record: MatchRecord) => request<{ deleted: number }>(`/api/items-match/${record.id}`, 'DELETE', { original: { itemId: record.itemId, folder: record.folder } });
export const deleteMatchRecords = (records: MatchRecord[]) => request<{ deleted: number }>('/api/items-match/batch-delete', 'POST', {
  records: records.map((record) => ({ id: record.id, original: { itemId: record.itemId, folder: record.folder } })),
});
