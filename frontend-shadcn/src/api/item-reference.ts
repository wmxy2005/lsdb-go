import { apiRequest } from '@/api/client';
import type { ApiResult } from '@/api/types';
import type { MatchItem } from '@/api/item-match';
import { CONFIG } from '@/constants';

export interface ReferenceItem extends MatchItem {
  subcategory?: string;
  thumbnail?: string | null;
  tags?: string[];
}

export interface ReferenceRecord {
  item_id: number;
  reference_id: number;
  item: ReferenceItem | null;
  reference_item: ReferenceItem | null;
}

export interface ReferencePage {
  list: ReferenceRecord[];
  total: number;
  page: number;
  pageSize: number;
}

async function request<T>(path: string, method = 'GET', data?: unknown, signal?: AbortSignal): Promise<T> {
  const result = await apiRequest<ApiResult<T>>(`${CONFIG.apiUrl}${path}`, { method, data, signal });
  if (!result.success || result.data === undefined) throw new Error(result.message || 'api unreachable');
  return result.data;
}

export const getReferenceRecords = (keyword: string, page: number, pageSize: number, signal?: AbortSignal) =>
  request<ReferencePage>(`/api/items-reference?${new URLSearchParams({ keyword, page: String(page), pageSize: String(pageSize) })}`, 'GET', undefined, signal);
export const createReferenceRecord = (itemId: number, referenceId: number) =>
  request<ReferenceRecord>('/api/items-reference', 'POST', { item_id: itemId, reference_id: referenceId });
export const updateReferenceRecord = (record: ReferenceRecord, referenceId: number) =>
  request<ReferenceRecord>(`/api/items-reference/${record.item_id}`, 'PUT', { reference_id: referenceId, original_reference_id: record.reference_id });
export const deleteReferenceRecord = (record: ReferenceRecord) =>
  request<{ deleted: number }>(`/api/items-reference/${record.item_id}`, 'DELETE', { original_reference_id: record.reference_id });
export const deleteReferenceRecords = (records: ReferenceRecord[]) =>
  request<{ deleted: number }>('/api/items-reference/batch-delete', 'POST', {
    records: records.map((record) => ({ item_id: record.item_id, original_reference_id: record.reference_id })),
  });
