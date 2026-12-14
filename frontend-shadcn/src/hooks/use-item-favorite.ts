import { faviItem } from '@/api/items';
import type { ApiResult, ItemInfo } from '@/api/types';
import { updateItemsPageFavorite } from '@/lib/items-page-cache';
import { useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

export function useItemFavorite(
  itemId: number | undefined,
  initialValue: boolean | undefined,
  onChange: (itemId: number, isFavi: boolean) => void,
) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const isFavi = initialValue ?? false;
  const [faviLoading, setFaviLoading] = useState(false);
  const busyRef = useRef(false);

  const toggleFavorite = async () => {
    if (!itemId || busyRef.current) return;
    busyRef.current = true;
    setFaviLoading(true);
    try {
      const result = await faviItem(itemId, isFavi);
      if (result.success) {
        const next = !isFavi;
        for (const key of ['item', 'item-edit']) {
          await queryClient.cancelQueries({ queryKey: [key, itemId], exact: true });
          queryClient.setQueryData<ApiResult<ItemInfo>>([key, itemId], (current) =>
            current?.success && current.data ? { ...current, data: { ...current.data, isFavi: next } } : current,
          );
        }
        updateItemsPageFavorite(itemId, next);
        onChange(itemId, next);
      } else {
        toast.error(result.message ?? t('toast.operationFailed'));
      }
    } catch {
      toast.error(t('toast.apiUnreachable'));
    } finally {
      busyRef.current = false;
      setFaviLoading(false);
    }
  };

  return { isFavi, faviLoading, toggleFavorite };
}
