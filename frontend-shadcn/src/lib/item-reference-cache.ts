import type { QueryClient } from '@tanstack/react-query';
import { invalidateItemsPageData } from '@/lib/items-page-cache';

export function invalidateItemReferenceData(queryClient: QueryClient, refetchItems = false) {
  invalidateItemsPageData();
  return Promise.all(['items-reference', 'items-match', 'item', 'item-edit', 'reference-item', 'reference-search', 'item-detail-reference'].map((key) => {
    // Detail callers already refresh after saving; avoid duplicate tracked requests.
    return queryClient.invalidateQueries({ queryKey: [key], refetchType: !refetchItems && (key === 'item' || key === 'item-edit') ? 'none' : 'active' });
  }));
}
