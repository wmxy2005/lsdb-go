import { queryItem, queryItemList } from '@/api/items';
import type { ItemInfo } from '@/api/types';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { apiErrorMessage } from '@/lib/api-error';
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
  const name = item.title || item.name;
  return name ? `#${item.id} · ${name}` : `#${item.id}`;
}

export function ReferenceItemPicker({
  id,
  value,
  currentItemId,
  onValueChange,
  active = true,
  disabled = false,
}: {
  id: string;
  value: number | null;
  currentItemId: number;
  onValueChange: (value: number | null) => void;
  active?: boolean;
  disabled?: boolean;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  useEffect(() => {
    if (!active || disabled) setOpen(false);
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
    enabled: active && open && exactID !== null,
    staleTime: 30_000,
  });
  const results = useInfiniteQuery({
    queryKey: ['reference-search', debouncedSearch],
    enabled: active && open,
    initialPageParam: 1,
    queryFn: async ({ pageParam }) => {
      const result = await queryItemList({
        keyword: debouncedSearch || undefined,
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

  const isDebouncing = search.trim() !== debouncedSearch;
  const loading = isDebouncing || results.isPending || (exactID !== null && exact.isPending);
  const candidates = useMemo(() => {
    const items = new Map<number, ItemInfo>();
    if (exactID !== null && exact.data?.id) items.set(exact.data.id, exact.data);
    for (const page of results.data?.pages ?? []) {
      for (const item of page.list ?? []) {
        if (item.id && item.id !== currentItemId && !items.has(item.id)) items.set(item.id, item);
      }
    }
    return [...items.values()];
  }, [currentItemId, exactID, exact.data, results.data]);
  const error = results.error ?? (exactID !== null ? exact.error : null);
  const display = value === null ? '' : selected.data ? itemLabel(selected.data) : `#${value}`;
  const changeOpen = (next: boolean) => {
    setOpen(next);
    if (!next) setSearch('');
  };

  return (
    <Popover open={open} onOpenChange={changeOpen} modal>
      <div className="relative min-w-0">
        <PopoverTrigger asChild>
          <button
            id={id}
            type="button"
            role="combobox"
            aria-expanded={open}
            disabled={disabled}
            title={display || undefined}
            className="flex h-9 w-full min-w-0 items-center gap-2 rounded-lg border border-border/60 bg-background/50 px-3 pr-9 text-xs outline-none focus-visible:ring-[3px] focus-visible:ring-primary/40 disabled:cursor-not-allowed disabled:opacity-50"
          >
            <span className={`min-w-0 flex-1 truncate text-left ${display ? '' : 'text-muted-foreground'}`}>
              {display || t('edit.reference.placeholder')}
            </span>
            <ChevronDown className="size-4 shrink-0 opacity-50" />
          </button>
        </PopoverTrigger>
        {value !== null && (
          <button
            type="button"
            disabled={disabled}
            aria-label={t('edit.reference.clear')}
            title={t('edit.reference.clear')}
            className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground disabled:opacity-50"
            onPointerDown={(event) => event.preventDefault()}
            onClick={() => onValueChange(null)}
          >
            <X className="size-3.5" />
          </button>
        )}
      </div>
      <PopoverContent align="start" className="w-[var(--radix-popover-trigger-width)] min-w-64 max-w-[calc(100vw-2rem)] rounded-lg p-0">
        <Command shouldFilter={false}>
          <CommandInput
            value={search}
            onValueChange={setSearch}
            placeholder={t('edit.reference.searchPlaceholder')}
            aria-label={t('edit.reference.searchPlaceholder')}
          />
          <CommandList className="max-h-[min(24rem,calc(var(--radix-popover-content-available-height)-4rem))] p-1">
            {loading ? (
              <div role="status" className="flex items-center justify-center gap-2 py-5 text-xs text-muted-foreground">
                <Loader2 className="size-4 animate-spin" />{t('common.loading')}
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
                      className="items-start gap-2 text-xs"
                      onSelect={() => {
                        queryClient.setQueryData(['reference-item', item.id], item);
                        onValueChange(item.id!);
                        changeOpen(false);
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <p className="break-words">{itemLabel(item)}</p>
                        {item.base && <p className="mt-1 truncate text-[11px] text-muted-foreground">{[item.base, item.category, item.subcategory].filter(Boolean).join(' / ')}</p>}
                      </div>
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
