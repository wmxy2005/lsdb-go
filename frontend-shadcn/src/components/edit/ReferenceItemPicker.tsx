import { queryItem, queryItemList } from '@/api/items';
import type { ReferenceItem } from '@/api/item-reference';
import type { ItemInfo } from '@/api/types';
import { ReferenceItemSummary, ReferenceItemSummarySkeleton } from '@/components/ReferenceItemSummary';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useOverlayOpen } from '@/hooks/use-overlay-open';
import { apiErrorMessage } from '@/lib/api-error';
import { toReferenceItem } from '@/lib/item-reference';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import { Check, ChevronDown, Loader2, X } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

async function fetchReferenceItem(id: number): Promise<ItemInfo | null> {
  const result = await queryItem(id, { noTrack: '1' });
  if (result.success && result.data) return result.data;
  if (Number(result.errorCode) === 404) return null;
  throw new Error(result.message || 'api unreachable');
}

function itemLabel(item: ItemInfo) {
  const name = item.title?.trim() || item.name?.trim();
  return name ? `#${item.id} · ${name}` : `#${item.id}`;
}

export function ReferenceItemPicker({
  id,
  value,
  currentItemId,
  onValueChange,
  onItemChange,
  active = true,
  disabled = false,
}: {
  id: string;
  value: number | null;
  currentItemId: number;
  onValueChange: (value: number | null) => void;
  onItemChange?: (item: ReferenceItem | null) => void;
  active?: boolean;
  disabled?: boolean;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const hasSearch = search.trim().length > 0;
  const isDebouncing = search.trim() !== debouncedSearch;
  const searchReady = active && !disabled && open && hasSearch && !isDebouncing;
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  useEffect(() => {
    if (!active || disabled) {
      setOpen(false);
      setSearch('');
      setDebouncedSearch('');
    }
  }, [active, disabled]);

  const selected = useQuery({
    queryKey: ['reference-item', value],
    queryFn: () => fetchReferenceItem(value!),
    enabled: active && value !== null,
    staleTime: 30_000,
  });
  const exactID = /^\d+$/.test(debouncedSearch) && Number.isSafeInteger(Number(debouncedSearch)) && Number(debouncedSearch) > 0 && Number(debouncedSearch) !== currentItemId
    ? Number(debouncedSearch) : null;
  const exact = useQuery({
    queryKey: ['reference-item', exactID],
    queryFn: () => fetchReferenceItem(exactID!),
    enabled: searchReady && exactID !== null,
    staleTime: 30_000,
  });
  const results = useInfiniteQuery({
    queryKey: ['reference-search', debouncedSearch],
    enabled: searchReady,
    initialPageParam: 1,
    queryFn: async ({ pageParam }) => {
      const result = await queryItemList({
        keyword: debouncedSearch,
        primary: 'false',
        noTrack: '1',
        page: String(pageParam),
        pageSize: '20',
      });
      if (!result.success || !result.data) throw new Error(result.message || 'api unreachable');
      return result.data;
    },
    getNextPageParam: (last) => {
      const page = last.current ?? last.page ?? 1;
      return page < (last.pages ?? 0) ? page + 1 : undefined;
    },
    staleTime: 30_000,
  });

  const loading = hasSearch && (isDebouncing || results.isPending || (exactID !== null && exact.isPending));
  const candidates = useMemo(() => {
    if (!searchReady) return [];
    const items = new Map<number, ItemInfo>();
    if (exactID !== null && exact.data?.id) items.set(exact.data.id, exact.data);
    for (const page of results.data?.pages ?? []) {
      for (const item of page.list ?? []) {
        if (item.id && item.id !== currentItemId && !items.has(item.id)) items.set(item.id, item);
      }
    }
    return [...items.values()];
  }, [searchReady, currentItemId, exactID, exact.data, results.data]);
  const error = searchReady ? results.error ?? (exactID !== null ? exact.error : null) : null;
  const display = value === null ? '' : selected.data ? itemLabel(selected.data) : `#${value}`;
  const changeOpen = (next: boolean) => {
    if (next && (!active || disabled)) return;
    setSearch('');
    setDebouncedSearch('');
    setOpen(next);
  };
  const overlay = useOverlayOpen({ open, onOpenChange: changeOpen });

  return (
    <Popover {...overlay} modal>
      <div className="relative min-w-0">
        <PopoverTrigger asChild>
          <button
            id={id}
            type="button"
            role="combobox"
            aria-expanded={open}
            aria-haspopup="listbox"
            aria-controls={open ? `${id}-list` : undefined}
            aria-label={display || t('edit.reference.placeholder')}
            disabled={disabled}
            title={display || undefined}
            className={`relative flex min-h-9 w-full min-w-0 cursor-pointer items-center gap-2 rounded-lg border border-border/60 bg-background/50 px-3 text-xs outline-none focus-visible:ring-[3px] focus-visible:ring-primary/40 disabled:cursor-not-allowed disabled:opacity-50 ${value !== null ? 'py-2 pr-16' : 'h-9 pr-9'}`}
            onKeyDown={(event) => {
              if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                changeOpen(true);
              }
            }}
          >
            <span className={`min-w-0 flex-1 text-left ${value === null ? 'truncate text-muted-foreground' : ''}`}>
              {value === null ? t('edit.reference.placeholder') : selected.isPending ? (
                <span className="flex items-center gap-2"><span>#{value}</span><Loader2 className="size-3.5 animate-spin" aria-hidden="true" /></span>
              ) : <ReferenceItemSummary item={selected.data ? toReferenceItem(selected.data) : null} id={value} interactive={false} fullText />}
            </span>
            <ChevronDown className="pointer-events-none absolute right-3 top-1/2 size-4 -translate-y-1/2 opacity-50" aria-hidden="true" />
          </button>
        </PopoverTrigger>
        {value !== null && (
          <button
            type="button"
            disabled={disabled}
            aria-label={t('edit.reference.clear')}
            title={t('edit.reference.clear')}
            className="absolute right-9 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground disabled:opacity-50"
            onPointerDown={(event) => event.preventDefault()}
            onClick={() => { onValueChange(null); onItemChange?.(null); }}
          >
            <X className="size-3.5" />
          </button>
        )}
      </div>
      <PopoverContent align="start" className="w-[var(--radix-popover-trigger-width)] min-w-64 max-w-[calc(100vw-2rem)] rounded-lg p-0">
        <Command shouldFilter={false}>
          <CommandInput
            value={search}
            onValueChange={(next) => {
              setSearch(next);
              if (!next.trim()) setDebouncedSearch('');
            }}
            placeholder={t('edit.reference.searchPlaceholder')}
            aria-label={t('edit.reference.searchPlaceholder')}
          />
          <CommandList id={`${id}-list`} className="max-h-[min(24rem,calc(var(--radix-popover-content-available-height)-4rem))] p-1">
            {!hasSearch ? (
              <div className="py-5 text-center text-xs text-muted-foreground">{t('edit.reference.searchHint')}</div>
            ) : loading ? (
              <div role="status" aria-label={t('common.loading')} className="space-y-1 p-1">
                {Array.from({ length: 3 }).map((_, index) => (
                  <div key={index} className="rounded-sm px-2 py-1">
                    <ReferenceItemSummarySkeleton interactive={false} />
                  </div>
                ))}
              </div>
            ) : (
              <>
                {error && (
                  <div role="alert" className="space-y-2 p-3 text-center text-xs text-destructive">
                    <p>{apiErrorMessage(t, error.message, 'edit.reference.searchFailed')}</p>
                    <Button type="button" variant="outline" size="sm" onClick={() => {
                      void results.refetch();
                      if (exactID !== null) void exact.refetch();
                    }}>{t('common.retry')}</Button>
                  </div>
                )}
                {!error && <CommandEmpty>{t('edit.reference.empty')}</CommandEmpty>}
                <CommandGroup>
                  {candidates.map((item) => (
                    <CommandItem
                      key={item.id}
                      value={String(item.id)}
                      className="cursor-pointer items-start gap-2 text-xs"
                      onSelect={() => {
                        queryClient.setQueryData(['reference-item', item.id], item);
                        onValueChange(item.id!);
                        onItemChange?.(toReferenceItem(item));
                        changeOpen(false);
                      }}
                    >
                      <ReferenceItemSummary item={toReferenceItem(item)} id={item.id!} interactive={false} fullText />
                      {item.id === value && <Check className="absolute right-2 top-2 size-3.5" />}
                    </CommandItem>
                  ))}
                </CommandGroup>
                {results.hasNextPage && (
                  <Button type="button" variant="ghost" size="sm" className="w-full text-xs" disabled={results.isFetchingNextPage} onClick={() => void results.fetchNextPage()}>
                    {results.isFetchingNextPage && <Loader2 className="mr-2 size-3.5 animate-spin" />}
                    {t('edit.reference.loadMore')}
                  </Button>
                )}
              </>
            )}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}
