import type { PageInfo, RoleListItem } from '@/api/types';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorState } from '@/components/common/ErrorState';
import { ItemCard } from '@/components/ItemCard';
import { ItemListRow } from '@/components/ItemListRow';
import { ItemsPagination } from '@/components/ItemsPagination';
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { CopyableBadge } from '@/components/CopyableBadge';
import { Button } from '@/components/ui/button';
import { ClearableInput, clearNativeInput } from '@/components/ui/clearable-input';
import { Label } from '@/components/ui/label';
import { Combobox, type ComboboxEntry } from '@/components/ui/combobox';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { DatePicker } from '@/components/ui/date-picker';
import { CONFIG } from '@/constants';
import { useResLists, type ResBaseItem as ResBaseListItem } from '@/lib/config-store';
import { useItemsListScroll } from '@/hooks/use-items-list-scroll';
import { useItemsPageData } from '@/hooks/use-items-page-data';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { resBaseLabel, resTypeLabel } from '@/lib/i18n-labels';
import { cn } from '@/lib/utils';
import { copyToClipboard } from '@/lib/clipboard';
import {
  buildItemsSearch,
  loadItemsPageSizePreference,
  loadItemsSortPreference,
  loadItemsViewPreference,
  normalizeItemsPageSizePreference,
  normalizeItemsSort,
  parseItemsParamsFromSearch,
  resolveItemsParamsWithPreferences,
  saveItemsPageSizePreference,
  saveItemsSortPreference,
  saveItemsViewPreference,
  type ItemsViewMode,
  type ItemsUrlParams,
} from '@/lib/items-page-cache';
import { parseAsInteger, parseAsString, useQueryStates } from 'nuqs';
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import { SlidersHorizontal, Tag, Filter, Search, RotateCcw, Folder, FolderTree, X, LayoutGrid, List, Plus, Loader2 } from 'lucide-react';
import { toast } from 'sonner';

// Lazy so the sheet's heavy media deps (PhotoSwipe/video) stay out of the
// eagerly-loaded items list bundle; the chunk loads on first "New archive" click.
const EditItemSheet = lazy(() =>
  import('@/components/EditItemSheet').then((m) => ({ default: m.EditItemSheet })),
);

const filterFieldFocus =
  'focus-visible:ring-inset focus-visible:ring-2 focus-visible:ring-primary/40 focus-visible:ring-offset-0';

const filterInputClass = `h-9 bg-background/50 border-border/60 rounded-lg text-xs shadow-none ${filterFieldFocus}`;

const filterInputIconClass = `pl-8 ${filterInputClass}`;

const filterSelectClass = `h-9 bg-background/50 border-border/60 rounded-lg text-xs font-medium shadow-none ${filterFieldFocus}`;

const filterChipClass = 'h-6 text-[10px] font-medium px-2.5 rounded-md';

const itemsSegmentListClass =
  'h-auto min-h-9 flex-wrap justify-start gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30';
const itemsSegmentTriggerClass =
  'h-7 rounded-md px-3 text-xs font-medium transition-all duration-200 active:scale-95 data-[state=active]:font-semibold data-[state=active]:text-primary data-[state=inactive]:text-muted-foreground hover:data-[state=inactive]:text-foreground';

type ResBaseItem = ResBaseListItem;

function getGroupedResBases(resBaseList: ResBaseItem[]) {
  const childMap = new Map<string, ResBaseItem[]>();
  for (const item of resBaseList) {
    if (!item.parent) continue;
    const children = childMap.get(item.parent) ?? [];
    children.push(item);
    childMap.set(item.parent, children);
  }

  return resBaseList
    .filter((item) => !item.parent)
    .map((item) => ({
      item,
      children: item.name ? childMap.get(item.name) ?? [] : [],
    }));
}

function hasFilterChips(pageInfo: PageInfo) {
  return (
    (pageInfo.keyword?.length ?? 0) > 0 ||
    (pageInfo.category?.length ?? 0) > 0 ||
    (pageInfo.subcategory?.length ?? 0) > 0 ||
    (pageInfo.tag?.length ?? 0) > 0
  );
}

function RelatedRoleButtons({ roleList }: { roleList: RoleListItem[] }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {roleList.map((role) => {
        const label = role.name ?? role.title ?? '';
        const imageSrc = role.imageSrc ?? role.avatarSrc;
        const avatarUrl = imageSrc ? `${CONFIG.apiUrl}${imageSrc}` : undefined;
        return (
          <Button
            key={`${role.id}-${role.tagIndex ?? 0}`}
            variant="outline"
            className="rounded-full h-9 pl-1 pr-3 gap-2 font-semibold"
            asChild
          >
            <Link to={`/items/role/${role.id}`}>
              <Avatar className="size-7">
                {avatarUrl && <AvatarImage src={avatarUrl} alt={label} />}
                <AvatarFallback className="text-[10px] font-semibold">{label.charAt(0).toUpperCase() || '?'}</AvatarFallback>
              </Avatar>
              {label}
            </Link>
          </Button>
        );
      })}
    </div>
  );
}

function FilterChips({ pageInfo }: { pageInfo: PageInfo }) {
  const { t } = useTranslation();

  const handleCopy = async (text: string) => {
    if (!text) return;
    if (await copyToClipboard(text)) toast.success(t('toast.copied'));
    else toast.error(t('toast.operationFailed'));
  };

  const copyableChipClass = `${filterChipClass} cursor-pointer transition-colors hover:bg-muted`;

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {pageInfo.keyword?.map((kw) => (
        <CopyableBadge
          copyText={kw}
          key={`keyword-${kw}`}
          variant="outline"
          className={copyableChipClass}
          title={t('common.clickToCopy')}
        >
          <button type="button" onClick={() => { void handleCopy(kw); }}>{kw}</button>
        </CopyableBadge>
      ))}
      {pageInfo.category?.map((cat) => (
        <CopyableBadge
          copyText={cat}
          key={`category-${cat}`}
          variant="outline"
          className={`${copyableChipClass} border-red-500/30 text-red-600 dark:text-red-400`}
          title={cat}
        >
          <button type="button" onClick={() => { void handleCopy(cat); }}>{cat}</button>
        </CopyableBadge>
      ))}
      {pageInfo.tag?.map((tag) => (
        <CopyableBadge
          copyText={tag}
          key={`tag-${tag}`}
          variant="outline"
          className={`${copyableChipClass} border-emerald-500/30 text-emerald-600 dark:text-emerald-400`}
          title={tag}
        >
          <button type="button" onClick={() => { void handleCopy(tag); }}>{tag}</button>
        </CopyableBadge>
      ))}
      {pageInfo.subcategory?.map((sub) => (
        <CopyableBadge
          copyText={sub}
          key={`subcategory-${sub}`}
          variant="outline"
          className={copyableChipClass}
          title={sub}
        >
          <button type="button" onClick={() => { void handleCopy(sub); }}>{sub}</button>
        </CopyableBadge>
      ))}
    </div>
  );
}

function ItemCardSkeleton() {
  return (
    <div className="flex h-full flex-col overflow-hidden rounded-xl border border-border bg-card shadow-sm">
      {/* Thumbnail area */}
      <div className="aspect-video w-full overflow-hidden bg-muted">
        <Skeleton className="h-full w-full rounded-none" />
      </div>

      {/* Content Details */}
      <div className="flex flex-1 flex-col px-3 pt-2 pb-1.5 space-y-3">
        {/* Avatar + Title */}
        <div className="flex items-center gap-2">
          <Skeleton className="h-8 w-8 rounded-full shrink-0" />
          <div className="flex h-[2.5rem] flex-1 flex-col justify-center gap-1.5">
            <Skeleton className="h-3.5 w-11/12 rounded" />
            <Skeleton className="h-3 w-2/3 rounded" />
          </div>
        </div>

        {/* Badges */}
        <div className="mt-auto flex flex-col gap-1.5">
          <div className="flex items-center gap-1.5 py-1.5">
            <Skeleton className="h-5 w-12 rounded-md" />
            <Skeleton className="h-5 w-16 rounded-md" />
            <Skeleton className="h-5 w-10 rounded-md" />
          </div>

          {/* Footer Divider */}
          <div className="flex items-center justify-between border-t border-border/40 pt-1.5">
            <div className="flex items-center gap-1">
              <Skeleton className="h-5 w-5 rounded-full" />
              <Skeleton className="h-3 w-32 rounded" />
            </div>
            <div className="flex items-center gap-1">
              <Skeleton className="h-3 w-3 rounded" />
              <Skeleton className="h-3 w-16 rounded" />
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

function ItemListRowSkeleton() {
  return (
    <div className="rounded-xl border border-border bg-card/90 px-3 py-3 shadow-sm sm:px-4">
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex min-w-0 items-center gap-3">
          <Skeleton className="h-9 w-9 shrink-0 rounded-full" />
          <Skeleton className="h-4 w-10/12 rounded sm:w-6/12" />
        </div>
        <div className="flex flex-wrap items-center gap-2 md:hidden">
          <Skeleton className="h-5 w-14 rounded-md" />
          <Skeleton className="h-5 w-16 rounded-md" />
          <Skeleton className="h-5 w-12 rounded-md" />
        </div>
        <div className="flex items-center justify-between gap-4 pt-1">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Skeleton className="h-3 w-20 shrink-0 rounded" />
            <Skeleton className="h-3 w-1 shrink-0 rounded" />
            <Skeleton className="h-3 max-w-[8rem] flex-1 rounded sm:max-w-[10rem] lg:max-w-[13rem]" />
            <div className="hidden flex-wrap items-center gap-2 md:flex">
              <Skeleton className="h-5 w-14 rounded-md" />
              <Skeleton className="h-5 w-16 rounded-md" />
              <Skeleton className="h-5 w-12 rounded-md" />
              <Skeleton className="h-5 w-14 rounded-md" />
              <Skeleton className="h-5 w-16 rounded-md" />
              <Skeleton className="h-5 w-12 rounded-md" />
            </div>
          </div>
          <Skeleton className="h-7 w-7 shrink-0 rounded-md" />
        </div>
      </div>
    </div>
  );
}

function ResultsSummarySkeleton() {
  return (
    <div className="flex flex-col gap-3 rounded-xl bg-zinc-50/50 dark:bg-zinc-900/20 px-5 py-3 text-xs border border-border/40 backdrop-blur-sm">
      <div className="flex flex-wrap items-center gap-2">
        <Skeleton className="h-4 w-64 rounded" />
      </div>
    </div>
  );
}

const searchParsers = {
  keyword: parseAsString,
  category: parseAsString,
  subcategory: parseAsString,
  tag: parseAsString,
  dateFrom: parseAsString,
  dateTo: parseAsString,
  matchMode: parseAsString,
  base: parseAsString,
  type: parseAsString,
  favi: parseAsString,
  matched: parseAsString,
  primary: parseAsString,
  sort: parseAsString,
  page: parseAsInteger.withDefault(1),
  pageSize: parseAsInteger.withDefault(20),
};

export default function ItemsPage() {
  const { t, i18n } = useTranslation();
  const location = useLocation();
  const navigate = useNavigate();
  const [queryParams] = useQueryStates(searchParsers, { history: 'push' });
  const params = useMemo(() => {
    const search = new URLSearchParams(location.search);
    const routerParams = {
      ...parseItemsParamsFromSearch(location.search),
      page: searchParsers.page.parse(search.get('page') ?? '') ?? 1,
      pageSize: searchParsers.pageSize.parse(search.get('pageSize') ?? '') ?? 20,
    };
    // The router and nuqs can publish history updates in separate renders.
    // Keep the current history key paired with the parameters of that URL.
    return buildItemsSearch(queryParams) === buildItemsSearch(routerParams) ? queryParams : routerParams;
  }, [queryParams, location.search]);
  const [sortPreference, setSortPreference] = useState(() => loadItemsSortPreference());
  const [pageSizePreference, setPageSizePreference] = useState(() => loadItemsPageSizePreference());
  const [viewMode, setViewMode] = useState<ItemsViewMode>(() => loadItemsViewPreference());
  const hasPageSizeParam = useMemo(
    () => new URLSearchParams(location.search).has('pageSize'),
    [location.search],
  );
  const rawUrlParams: ItemsUrlParams = useMemo(
    () => ({
      keyword: params.keyword,
      category: params.category,
      subcategory: params.subcategory,
      tag: params.tag,
      dateFrom: params.dateFrom,
      dateTo: params.dateTo,
      matchMode: params.matchMode,
      base: params.base,
      type: params.type,
      favi: params.favi,
      matched: params.matched,
      primary: params.primary,
      sort: params.sort,
      page: params.page,
      pageSize: hasPageSizeParam
        ? normalizeItemsPageSizePreference(params.pageSize)
        : pageSizePreference,
    }),
    [
      params.keyword,
      params.category,
      params.subcategory,
      params.tag,
      params.dateFrom,
      params.dateTo,
      params.matchMode,
      params.base,
      params.type,
      params.favi,
      params.matched,
      params.primary,
      params.sort,
      params.page,
      params.pageSize,
      hasPageSizeParam,
      pageSizePreference,
    ],
  );
  const urlParams = useMemo(
    () => resolveItemsParamsWithPreferences(rawUrlParams, sortPreference),
    [rawUrlParams, sortPreference],
  );
  const effectiveSearch = useMemo(() => buildItemsSearch(urlParams), [urlParams]);
  const scrollKey = useMemo(
    () => `${location.key}${effectiveSearch}`,
    [location.key, effectiveSearch],
  );
  const { resBaseList, resTypeList } = useResLists();
  const groupedResBases = useMemo(() => getGroupedResBases(resBaseList), [resBaseList]);
  const baseComboOptions = useMemo<ComboboxEntry[]>(
    () =>
      groupedResBases.map(({ item, children }) =>
        children.length > 0
          ? {
              label: resBaseLabel(t, item.name),
              options: children.map((child) => ({ value: child.name, label: resBaseLabel(t, child.name) })),
            }
          : { value: item.name || '__all__', label: resBaseLabel(t, item.name) },
      ),
    [groupedResBases, t],
  );
  const [editingId, setEditingId] = useState<number | null>(null);

  // Date filters are controlled (custom locale-aware picker); seed from the URL
  // and resync whenever navigation changes them.
  const [dateFrom, setDateFrom] = useState(params.dateFrom ?? '');
  const [dateTo, setDateTo] = useState(params.dateTo ?? '');
  useEffect(() => setDateFrom(params.dateFrom ?? ''), [params.dateFrom]);
  useEffect(() => setDateTo(params.dateTo ?? ''), [params.dateTo]);

  const pushItemsSearch = useCallback(
    (updates: Partial<ItemsUrlParams>) => {
      const merged: ItemsUrlParams = { ...urlParams, ...updates };
      const search = buildItemsSearch(merged);
      navigate({ pathname: '/items', search }, { replace: false });
    },
    [navigate, urlParams],
  );

  const { data, pageInfo, isLoading, isFetching, isError, shouldRestoreCache, refetch, persistPageData } =
    useItemsPageData(location, urlParams, effectiveSearch);

  const refreshAfterEdit = useCallback(async () => {
    try {
      const result = await refetch();
      if (result.success && result.data) {
        const lastPage = Math.max(result.data.pages ?? 1, 1);
        if (urlParams.page > lastPage) {
          navigate({ pathname: '/items', search: buildItemsSearch({ ...urlParams, page: lastPage }) }, { replace: true });
        }
      }
    } catch {
      toast.error(t('toast.operationFailed'));
    }
  }, [refetch, urlParams, navigate, t]);

  // Remember the last resolved title so re-reads (pagination/filter changes,
  // which briefly clear pageInfo) keep showing it instead of flashing back to
  // the page default. The default is only used on the very first load.
  const lastDocumentTitleRef = useRef<string | null>(null);
  // Derive the title from the backend title, falling back through
  // subcategory -> category -> base (first non-empty wins) before the
  // generic "全部" default. Returns null when nothing applies (=> "全部").
  const documentTitleInfo = useMemo(() => {
    if (!pageInfo) return null;
    const rawTitle = pageInfo.title?.trim() ?? '';
    if (rawTitle && rawTitle !== 'all') return rawTitle;
    const sub = pageInfo.subcategory?.filter(Boolean).join(' ').trim();
    if (sub) return sub;
    const cat = pageInfo.category?.filter(Boolean).join(' ').trim();
    if (cat) return cat;
    const base = pageInfo.base?.trim();
    if (base) {
      const entry = resBaseList.find((b) => b.name === base);
      return entry?.label ?? base;
    }
    return null;
  }, [pageInfo, resBaseList]);
  const documentTitle = useMemo(() => {
    if (!pageInfo) return lastDocumentTitleRef.current ?? t('breadcrumb.itemsList');
    const info = documentTitleInfo ?? t('config.all');
    const title = t('page.documentTitle', {
      info,
      page: pageInfo.current ?? urlParams.page,
      pages: Math.max(pageInfo.pages ?? 1, 1),
    });
    lastDocumentTitleRef.current = title;
    return title;
  }, [pageInfo, documentTitleInfo, urlParams.page, t]);

  const breadcrumbLabel = documentTitleInfo;
  usePageTitle(documentTitle, breadcrumbLabel);

  const isRestoringScroll = useItemsListScroll(scrollKey, !!pageInfo && !isFetching, shouldRestoreCache);
  // After a restore has run, reveal with a quick fade instead of an instant pop.
  const wasRestoredRef = useRef(false);
  if (isRestoringScroll) wasRestoredRef.current = true;

  const handleFaviChange = useCallback(
    (itemId: number, isFavi: boolean) => {
      persistPageData((info) => ({
        ...info,
        list: info.list.map((item) =>
          item.id === itemId ? { ...item, isFavi } : item,
        ),
      }));
      if (urlParams.favi === 'true' && (window.history.state?.key ?? 'default') === location.key) {
        void refreshAfterEdit();
      }
    },
    [persistPageData, urlParams.favi, location.key, refreshAfterEdit],
  );

  const openEdit = useCallback((id: number) => setEditingId(id), []);

  if (isError || (data && !data.success)) {
    return <ErrorState
      description={data?.errorCode === 'NETWORK_ERROR' ? t('toast.apiUnreachable') : undefined}
      showLogin={data?.errorCode !== 'NETWORK_ERROR'}
      onRetry={() => { void refetch(); }}
    />;
  }

  const applyFilter = (updates: Partial<ItemsUrlParams>) => {
    pushItemsSearch({ ...updates, page: 1 });
  };

  const handleSortChange = (value: string) => {
    const sort = normalizeItemsSort(value === '__default__' ? null : value);
    saveItemsSortPreference(sort);
    setSortPreference(sort);
    applyFilter({ sort });
  };

  const handleViewModeChange = (mode: ItemsViewMode) => {
    if (mode === viewMode) return;
    setViewMode(mode);
    saveItemsViewPreference(mode);
  };

  const handlePageSizeChange = (pageSize: number) => {
    const normalized = normalizeItemsPageSizePreference(pageSize);
    saveItemsPageSizePreference(normalized);
    setPageSizePreference(normalized);
    pushItemsSearch({ page: 1, pageSize: normalized });
  };

  const resetFilter = () => {
    for (const id of ['filter-keyword', 'filter-tag', 'filter-category', 'filter-subcategory']) {
      const el = document.getElementById(id) as HTMLInputElement | null;
      clearNativeInput(el);
    }
    setDateFrom('');
    setDateTo('');
    applyFilter({
      keyword: null,
      tag: null,
      category: null,
      subcategory: null,
      matchMode: null,
      dateFrom: null,
      dateTo: null,
      favi: null,
      primary: null,
    });
  };

  return (
    <div
      className={cn(
        'w-full space-y-6',
        // visibility:hidden keeps layout (scrollHeight stays real for the
        // restore math; native lazy images keep loading) but hides the jumps.
        isRestoringScroll && 'invisible',
        !isRestoringScroll && wasRestoredRef.current && 'animate-fade-in',
      )}
    >
      {/* Control Bar */}
      <div className="flex flex-col gap-4 rounded-xl border border-border/40 bg-card/50 p-5 shadow-sm backdrop-blur-md">
        <div className="flex flex-wrap items-center justify-between gap-4">
          {/* Resource Types Buttons */}
          <div className="flex flex-col gap-1.5">
            <span className="text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider self-start">{t('items.filter.displayType')}</span>
            <Tabs
              value={params.type || '__all__'}
              onValueChange={(value) => applyFilter({ type: value === '__all__' ? null : value })}
            >
              <TabsList className={itemsSegmentListClass}>
                {resTypeList.map((typeItem) => (
                  <TabsTrigger
                    key={typeItem.name || '__all__'}
                    value={typeItem.name || '__all__'}
                    className={itemsSegmentTriggerClass}
                  >
                    {resTypeLabel(t, typeItem.name)}
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            {/* Base Categories */}
            <div className="flex flex-col gap-1.5">
              <span className="text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">{t('items.filter.resourceCategory')}</span>
              <Combobox
                className="w-[140px]"
                value={params.base ?? '__all__'}
                onValueChange={(v) => applyFilter({ base: v === '__all__' ? null : v })}
                options={baseComboOptions}
                placeholder={t('items.filter.allCategories')}
                searchPlaceholder={t('common.searchPlaceholder')}
                emptyText={t('common.noResults')}
              />
            </div>

            {/* Sort Selection */}
            <div className="flex flex-col gap-1.5">
              <span className="text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">{t('items.filter.sortBy')}</span>
              <Select value={urlParams.sort ?? '__default__'} onValueChange={handleSortChange}>
                <SelectTrigger className="w-[140px] h-9 bg-background/50 border-border/60 rounded-lg text-xs font-medium focus:ring-primary">
                  <SelectValue placeholder={t('items.filter.sortBy')} />
                </SelectTrigger>
                <SelectContent className="rounded-lg border-border/40">
                  <SelectItem value="__default__" className="text-xs rounded-md">{t('items.sort.createdAt')}</SelectItem>
                  <SelectItem value="date" className="text-xs rounded-md">{t('items.sort.date')}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            {/* Favorites Filter */}
            <div className="flex flex-col gap-1.5">
              <span className="text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">{t('items.filter.myFavorites')}</span>
              <div className="flex items-center gap-2.5 rounded-lg border border-border/60 bg-background/50 px-3 h-9 text-xs shadow-none">
                <Switch
                  id="favorites-toggle"
                  checked={params.favi === 'true'}
                  onCheckedChange={(c) => applyFilter({ favi: c ? 'true' : null })}
                  className="scale-90"
                />
                <Label htmlFor="favorites-toggle" className="cursor-pointer font-medium text-zinc-600 dark:text-zinc-300">
                  {t('items.filter.favoritesOnly')}
                </Label>
              </div>
            </div>

            {/* View Mode */}
            <div className="flex flex-col gap-1.5">
              <span className="text-[10px] font-semibold text-zinc-400 dark:text-zinc-500 uppercase tracking-wider">{t('items.view.mode')}</span>
              <Tabs
                value={viewMode}
                onValueChange={(value) => handleViewModeChange(value as ItemsViewMode)}
              >
                <TabsList className={itemsSegmentListClass}>
                  <TabsTrigger
                    value="card"
                    title={t('items.view.card')}
                    aria-label={t('items.view.card')}
                    className={cn(itemsSegmentTriggerClass, 'px-2')}
                  >
                    <LayoutGrid className="size-3.5" />
                  </TabsTrigger>
                  <TabsTrigger
                    value="list"
                    title={t('items.view.list')}
                    aria-label={t('items.view.list')}
                    className={cn(itemsSegmentTriggerClass, 'px-2')}
                  >
                    <List className="size-3.5" />
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>
          </div>
        </div>

        {/* Advanced Filters Accordion */}
        <Accordion type="single" collapsible className="border-t border-border/40 pt-2">
          <AccordionItem value="filters" className="border-none">
            <AccordionTrigger className="py-2 text-xs font-medium text-muted-foreground hover:text-foreground hover:no-underline [&[data-state=open]]:text-foreground transition-colors">
              <div className="flex items-center gap-2">
                <SlidersHorizontal className="size-3.5 text-zinc-400" />
                <span>{t('items.filter.advancedOptions')}</span>
              </div>
            </AccordionTrigger>
            <AccordionContent className="pt-4 pb-2 space-y-4">
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <div className="space-y-1.5">
                  <Label htmlFor="filter-keyword" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.keyword')}</Label>
                  <div className="relative">
                    <Search className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-zinc-400" />
                    <ClearableInput key={`filter-keyword-${params.keyword ?? ''}`} defaultValue={params.keyword ?? ''} id="filter-keyword" placeholder={t('items.filter.keywordPlaceholder')} className={filterInputIconClass} clearLabel={t('common.clear')} />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="filter-tag" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.tag')}</Label>
                  <div className="relative">
                    <Tag className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-zinc-400" />
                    <ClearableInput key={`filter-tag-${params.tag ?? ''}`} defaultValue={params.tag ?? ''} id="filter-tag" placeholder={t('items.filter.tagPlaceholder')} className={filterInputIconClass} clearLabel={t('common.clear')} />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="filter-category" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.category')}</Label>
                  <div className="relative">
                    <Folder className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-zinc-400" />
                    <ClearableInput key={`filter-category-${params.category ?? ''}`} defaultValue={params.category ?? ''} id="filter-category" placeholder={t('items.filter.categoryPlaceholder')} className={filterInputIconClass} clearLabel={t('common.clear')} />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="filter-subcategory" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.subcategory')}</Label>
                  <div className="relative">
                    <FolderTree className="absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-zinc-400" />
                    <ClearableInput key={`filter-subcategory-${params.subcategory ?? ''}`} defaultValue={params.subcategory ?? ''} id="filter-subcategory" placeholder={t('items.filter.subcategoryPlaceholder')} className={filterInputIconClass} clearLabel={t('common.clear')} />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="filter-date-from" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.dateFrom')}</Label>
                  <DatePicker
                    id="filter-date-from"
                    value={dateFrom}
                    onChange={setDateFrom}
                    locale={i18n.language}
                    placeholder={t('items.filter.datePlaceholder')}
                    todayLabel={t('items.filter.dateToday')}
                    clearLabel={t('items.filter.dateClear')}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="filter-date-to" className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.dateTo')}</Label>
                  <DatePicker
                    id="filter-date-to"
                    value={dateTo}
                    onChange={setDateTo}
                    locale={i18n.language}
                    placeholder={t('items.filter.datePlaceholder')}
                    todayLabel={t('items.filter.dateToday')}
                    clearLabel={t('items.filter.dateClear')}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label className="text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('items.filter.matchMode')}</Label>
                  <Select value={params.matchMode ?? '__and__'} onValueChange={(v) => pushItemsSearch({ matchMode: v === '__and__' ? null : v })}>
                    <SelectTrigger className={filterSelectClass}>
                      <SelectValue placeholder="AND" />
                    </SelectTrigger>
                    <SelectContent className="rounded-lg border-border/40">
                      <SelectItem value="__and__" className="text-xs rounded-md">{t('items.filter.matchAnd')}</SelectItem>
                      <SelectItem value="or" className="text-xs rounded-md">{t('items.filter.matchOr')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/40 pt-3">
                <div className="flex h-9 items-center gap-2.5 rounded-lg border border-border/60 bg-background/50 px-3 text-xs shadow-none">
                  <Switch
                    id="primary-toggle"
                    checked={params.primary == null || ['1', 'true', 'yes', 'y'].includes(params.primary.trim().toLowerCase())}
                    onCheckedChange={(c) => applyFilter({ primary: c ? null : 'false' })}
                    className="scale-90"
                  />
                  <Label htmlFor="primary-toggle" className="cursor-pointer font-medium text-zinc-600 dark:text-zinc-300">
                    {t('items.primary')}
                  </Label>
                </div>
                <div className="flex h-9 items-center gap-2.5 rounded-lg border border-border/60 bg-background/50 px-3 text-xs shadow-none">
                  <Switch
                    id="matched-toggle"
                    checked={params.matched === 'true'}
                    onCheckedChange={(c) => applyFilter({ matched: c ? 'true' : null })}
                    className="scale-90"
                  />
                  <Label htmlFor="matched-toggle" className="cursor-pointer font-medium text-zinc-600 dark:text-zinc-300">
                    {t('items.matched')}
                  </Label>
                </div>
                <div className="ml-auto flex items-center gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-8 text-xs font-medium"
                    onClick={resetFilter}
                  >
                    <RotateCcw className="mr-1.5 size-3.5" />
                    {t('items.filter.reset')}
                  </Button>
                  <Button
                    size="sm"
                    className="h-8 text-xs font-medium"
                    onClick={() => {
                      const keyword = (document.getElementById('filter-keyword') as HTMLInputElement)?.value;
                      const tag = (document.getElementById('filter-tag') as HTMLInputElement)?.value;
                      const category = (document.getElementById('filter-category') as HTMLInputElement)?.value;
                      const subcategory = (document.getElementById('filter-subcategory') as HTMLInputElement)?.value;
                      applyFilter({
                        keyword: keyword || null,
                        tag: tag || null,
                        category: category || null,
                        subcategory: subcategory || null,
                        dateFrom: dateFrom || null,
                        dateTo: dateTo || null,
                      });
                    }}
                  >
                    <Filter className="mr-1.5 size-3.5" />
                    {t('items.filter.apply')}
                  </Button>
                </div>
              </div>
            </AccordionContent>
          </AccordionItem>
        </Accordion>
      </div>

      {/* Metadata & Related Roles */}
      {isFetching ? (
        <ResultsSummarySkeleton />
      ) : pageInfo ? (
        <div className="flex flex-col gap-3 rounded-xl bg-zinc-50/50 dark:bg-zinc-900/20 px-5 py-3 text-xs border border-border/40 backdrop-blur-sm">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
            <div className="flex flex-wrap items-center gap-2 text-zinc-500 dark:text-zinc-400">
              {hasFilterChips(pageInfo) && (
                <>
                  <FilterChips pageInfo={pageInfo} />
                  <span className="text-zinc-300 dark:text-zinc-700">|</span>
                </>
              )}
              <span>{t('items.resultCount', { count: pageInfo.total ?? 0 })}</span>
              {pageInfo.costTime != null && (
                <>
                  <span className="text-zinc-300 dark:text-zinc-700">|</span>
                  <span>{t('items.queryTime', { ms: pageInfo.costTime })}</span>
                </>
              )}
            </div>
            {hasFilterChips(pageInfo) && (
              <Button
                size="sm"
                variant="ghost"
                className="h-6 shrink-0 self-start gap-1.5 rounded-md border border-border/60 bg-background/50 px-2 text-[10px] font-medium text-zinc-500 shadow-none transition-all duration-200 hover:border-border hover:bg-zinc-100/60 hover:text-foreground dark:text-zinc-400 dark:hover:bg-zinc-800/50"
                onClick={resetFilter}
              >
                <X className="size-3" />
                {t('common.clear')}
              </Button>
            )}
          </div>
          {pageInfo.roleList && pageInfo.roleList.length > 0 && (
            <RelatedRoleButtons roleList={pageInfo.roleList} />
          )}
        </div>
      ) : null}

      {/* Items Results */}
      <div aria-busy={isFetching}
        ref={(node) => { if (node) node.inert = isFetching; }}>
      {isFetching ? (
        viewMode === 'list' ? (
          <div className="flex flex-col gap-2">
            {Array.from({ length: urlParams.pageSize }).map((_, i) => (
              <div key={i}>
                <ItemListRowSkeleton />
              </div>
            ))}
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
            {Array.from({ length: urlParams.pageSize }).map((_, i) => (
              <div key={i}>
                <ItemCardSkeleton />
              </div>
            ))}
          </div>
        )
      ) : !pageInfo?.list?.length ? (
        <div className="rounded-xl border border-border/40 bg-card/30 py-12 backdrop-blur-sm">
          <EmptyState title={t('items.empty.title')} description={t('items.empty.description')} />
        </div>
      ) : viewMode === 'list' ? (
        <div className="flex flex-col gap-2">
          {pageInfo.list.map((item, i) => (
            <ItemListRow key={item.id} item={item} index={i} animateEntry={!shouldRestoreCache} onFaviChange={handleFaviChange} onEdit={openEdit} />
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
          {pageInfo.list.map((item, i) => (
            <ItemCard key={item.id} item={item} index={i} animateEntry={!shouldRestoreCache} onFaviChange={handleFaviChange} onEdit={openEdit} />
          ))}
        </div>
      )}
      </div>

      {/* Pagination */}
      {!isLoading && pageInfo && (pageInfo.pages ?? 0) > 0 && (
        <ItemsPagination
          page={urlParams.page}
          pageSize={urlParams.pageSize}
          totalPages={pageInfo.pages ?? 1}
          onPageChange={(page) => pushItemsSearch({ page })}
          onPageSizeChange={handlePageSizeChange}
        />
      )}

      {/* Floating "New Archive" action — portaled to body so it isn't trapped by the
          layout's `animate-fade-in-up` transform (which would break position: fixed).
          Sits above the global back-to-top button. */}
      {createPortal(
        <Button
          type="button"
          size="icon"
          onClick={() => setEditingId(0)}
          className="fixed right-5 bottom-20 z-50 size-11 rounded-full shadow-lg shadow-primary/25 transition-all duration-200 hover:shadow-xl active:scale-95 md:right-8 md:bottom-24"
          title={t('items.addNew')}
          aria-label={t('items.addNew')}
        >
          <Plus className="size-5" />
        </Button>,
        document.body,
      )}

      {/* Scroll-restore cover: page content above is `invisible`, so only the
          background shows; portaled to body for the same transform reason. */}
      {isRestoringScroll &&
        createPortal(
          <div
            role="status"
            aria-label={t('common.loading')}
            className="pointer-events-none fixed inset-0 z-40 flex items-center justify-center"
          >
            <Loader2 className="size-8 animate-spin text-muted-foreground" />
          </div>,
          document.body,
        )}

      {editingId !== null && (
        <Suspense fallback={null}>
          <EditItemSheet
            itemId={editingId}
            open
            onOpenChange={(o) => {
              if (!o) setEditingId(null);
            }}
            onSaved={refreshAfterEdit}
            onDeleted={refreshAfterEdit}
          />
        </Suspense>
      )}
    </div>
  );
}
