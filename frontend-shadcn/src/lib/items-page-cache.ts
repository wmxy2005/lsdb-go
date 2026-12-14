import type { ApiResult, PageInfo } from '@/api/types';

const PAGE_PREFIX = 'lsdb-items-page:v4:';
const SCROLL_PREFIX = 'lsdb-items-scroll:';
const SEARCH_PREFIX = 'lsdb-items-search:';
const SORT_PREF_KEY = 'lsdb-items-sort';
const VIEW_PREF_KEY = 'lsdb-items-view';
const PAGE_SIZE_PREF_KEY = 'lsdb-items-page-size';

const DEFAULT_PAGE_SIZE = 20;
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100] as const;
let favoriteVersion = 0;
const favoriteChanges = new Map<number, { version: number; isFavi: boolean }>();

export const getItemFavoriteVersion = () => favoriteVersion;

// Preserve saves completed after a list request started. Later requests remain
// authoritative, including favorites changed by another session or client.
export function reconcileItemListFavorites(result: ApiResult<PageInfo>, startedAt: number): ApiResult<PageInfo> {
  if (!result.success || !Array.isArray(result.data?.list)) return result;
  let changed = false;
  const list = result.data.list.map((item) => {
    const favorite = item.id === undefined ? undefined : favoriteChanges.get(item.id);
    if (!favorite || favorite.version <= startedAt || favorite.isFavi === item.isFavi) return item;
    changed = true;
    return { ...item, isFavi: favorite.isFavi };
  });
  return changed ? { ...result, data: { ...result.data, list } } : result;
}

export type ItemsViewMode = 'card' | 'list';

export type ItemsUrlParams = {
  keyword: string | null;
  category: string | null;
  subcategory: string | null;
  tag: string | null;
  dateFrom: string | null;
  dateTo: string | null;
  matchMode: string | null;
  base: string | null;
  type: string | null;
  favi: string | null;
  matched: string | null;
  primary: string | null;
  sort: string | null;
  page: number;
  pageSize: number;
};

export function getItemsScrollContainer(): HTMLElement | null {
  return document.querySelector('main');
}

export function normalizeItemsSort(sort: string | null | undefined): string | null {
  return sort === 'date' ? sort : null;
}

export function normalizeItemsViewPreference(view: string | null | undefined): ItemsViewMode {
  return view === 'list' ? 'list' : 'card';
}

export function normalizeItemsPageSizePreference(
  pageSize: number | string | null | undefined,
): number {
  const normalized = Number(pageSize);
  return PAGE_SIZE_OPTIONS.includes(normalized as (typeof PAGE_SIZE_OPTIONS)[number])
    ? normalized
    : DEFAULT_PAGE_SIZE;
}

export function loadItemsSortPreference(): string | null {
  try {
    return normalizeItemsSort(localStorage.getItem(SORT_PREF_KEY));
  } catch {
    return null;
  }
}

export function saveItemsSortPreference(sort: string | null | undefined) {
  const normalized = normalizeItemsSort(sort);
  try {
    if (normalized) localStorage.setItem(SORT_PREF_KEY, normalized);
    else localStorage.removeItem(SORT_PREF_KEY);
  } catch {
    // localStorage unavailable
  }
}

export function loadItemsViewPreference(): ItemsViewMode {
  try {
    return normalizeItemsViewPreference(localStorage.getItem(VIEW_PREF_KEY));
  } catch {
    return 'card';
  }
}

export function saveItemsViewPreference(view: string | null | undefined) {
  const normalized = normalizeItemsViewPreference(view);
  try {
    if (normalized === 'card') localStorage.removeItem(VIEW_PREF_KEY);
    else localStorage.setItem(VIEW_PREF_KEY, normalized);
  } catch {
    // localStorage unavailable
  }
}

export function loadItemsPageSizePreference(): number {
  try {
    return normalizeItemsPageSizePreference(localStorage.getItem(PAGE_SIZE_PREF_KEY));
  } catch {
    return DEFAULT_PAGE_SIZE;
  }
}

export function saveItemsPageSizePreference(pageSize: number | string | null | undefined) {
  const normalized = normalizeItemsPageSizePreference(pageSize);
  try {
    if (normalized === DEFAULT_PAGE_SIZE) localStorage.removeItem(PAGE_SIZE_PREF_KEY);
    else localStorage.setItem(PAGE_SIZE_PREF_KEY, String(normalized));
  } catch {
    // localStorage unavailable
  }
}

export function resolveItemsParamsWithPreferences(
  params: ItemsUrlParams,
  sortPreference = loadItemsSortPreference(),
): ItemsUrlParams {
  return {
    ...params,
    sort: normalizeItemsSort(params.sort) ?? normalizeItemsSort(sortPreference),
    pageSize: normalizeItemsPageSizePreference(params.pageSize),
  };
}

export function parseItemsParamsFromSearch(search: string): ItemsUrlParams {
  const sp = new URLSearchParams(search);
  const page = Number(sp.get('page'));
  const pageSize = Number(sp.get('pageSize'));
  return {
    keyword: sp.get('keyword'),
    category: sp.get('category'),
    subcategory: sp.get('subcategory'),
    tag: sp.get('tag'),
    dateFrom: sp.get('dateFrom'),
    dateTo: sp.get('dateTo'),
    matchMode: sp.get('matchMode'),
    base: sp.get('base'),
    type: sp.get('type'),
    favi: sp.get('favi'),
    matched: sp.get('matched'),
    primary: sp.get('primary'),
    sort: normalizeItemsSort(sp.get('sort')),
    page: Number.isFinite(page) && page > 0 ? page : 1,
    pageSize: Number.isFinite(pageSize) && pageSize > 0 ? pageSize : 20,
  };
}

export function buildItemsSearch(params: ItemsUrlParams): string {
  const sp = new URLSearchParams();
  const fields: Array<[string, string | null]> = [
    ['keyword', params.keyword],
    ['category', params.category],
    ['subcategory', params.subcategory],
    ['tag', params.tag],
    ['dateFrom', params.dateFrom],
    ['dateTo', params.dateTo],
    ['matchMode', params.matchMode],
    ['base', params.base],
    ['type', params.type],
    ['favi', params.favi],
    ['matched', params.matched],
    ['primary', params.primary],
    ['sort', normalizeItemsSort(params.sort)],
  ];
  for (const [key, value] of fields) {
    if (value != null && value !== '') sp.set(key, value);
  }
  if (params.page !== 1) sp.set('page', String(params.page));
  if (params.pageSize !== 20) sp.set('pageSize', String(params.pageSize));
  const query = sp.toString();
  return query ? `?${query}` : '';
}

// Builds the `/items` query string for a bare keyword search, honoring the
// user's saved sort/page-size preferences. Shared by the header search box,
// the SearchBar, and the command menu so they stay in sync.
export function buildItemsKeywordSearch(keyword: string): string {
  const params = new URLSearchParams({ keyword });
  const sort = loadItemsSortPreference();
  const pageSize = loadItemsPageSizePreference();
  if (sort) params.set('sort', sort);
  if (pageSize !== DEFAULT_PAGE_SIZE) params.set('pageSize', String(pageSize));
  return `?${params.toString()}`;
}

export function itemsParamsToApiParams(params: ItemsUrlParams) {
  return {
    keyword: params.keyword ?? undefined,
    category: params.category ?? undefined,
    subcategory: params.subcategory ?? undefined,
    tag: params.tag ?? undefined,
    dateFrom: params.dateFrom ?? undefined,
    dateTo: params.dateTo ?? undefined,
    matchMode: params.matchMode ?? undefined,
    base: params.base ?? undefined,
    type: params.type ?? undefined,
    favi: params.favi ?? undefined,
    matched: params.matched ?? undefined,
    primary: params.primary ?? 'true',
    sort: normalizeItemsSort(params.sort) ?? undefined,
    page: String(params.page),
    pageSize: String(params.pageSize),
  };
}

export function loadItemsPageCache(
  locationKey: string,
  search = '',
): ApiResult<PageInfo> | undefined {
  try {
    const cachedSearch = sessionStorage.getItem(SEARCH_PREFIX + locationKey);
    if (cachedSearch !== search) return undefined;
    const raw = sessionStorage.getItem(PAGE_PREFIX + locationKey);
    if (!raw || raw === 'undefined') return undefined;
    const parsed = JSON.parse(raw) as ApiResult<PageInfo>;
    return parsed?.success ? parsed : undefined;
  } catch {
    return undefined;
  }
}

export function saveItemsPageCache(
  locationKey: string,
  data: ApiResult<PageInfo>,
  search = '',
) {
  if (!data.success) return;
  try {
    sessionStorage.setItem(PAGE_PREFIX + locationKey, JSON.stringify(data));
    sessionStorage.setItem(SEARCH_PREFIX + locationKey, search);
  } catch {
    // sessionStorage full or unavailable
  }
}

// Favorite changes also affect list snapshots restored from other history entries.
export function updateItemsPageFavorite(itemId: number, isFavi: boolean) {
  favoriteChanges.set(itemId, { version: ++favoriteVersion, isFavi });
  const update = (data: ApiResult<PageInfo>) => ({
    ...data,
    data: data.data ? { ...data.data, list: data.data.list.map((item) => item.id === itemId ? { ...item, isFavi } : item) } : undefined,
  });
  try {
    const keys = Array.from({ length: sessionStorage.length }, (_, index) => sessionStorage.key(index));
    for (const key of keys) {
      if (!key?.startsWith(PAGE_PREFIX)) continue;
      try {
        const data = JSON.parse(sessionStorage.getItem(key) ?? 'null') as ApiResult<PageInfo> | null;
        if (!data?.success || !Array.isArray(data.data?.list)) continue;
        // Membership and pagination of favorites-only lists need a fresh query.
        const search = sessionStorage.getItem(SEARCH_PREFIX + key.slice(PAGE_PREFIX.length)) ?? '';
        if (data.data.favi || new URLSearchParams(search).get('favi') === 'true') sessionStorage.removeItem(key);
        else if (data.data.list.some((item) => item.id === itemId)) sessionStorage.setItem(key, JSON.stringify(update(data)));
      } catch { /* Ignore a malformed snapshot without losing the other entries. */ }
    }
  } catch { /* Storage may be unavailable. */ }
  if (pendingSeed) {
    if (pendingSeed.data.data?.favi || new URLSearchParams(pendingSeed.search).get('favi') === 'true') pendingSeed = null;
    else pendingSeed = { ...pendingSeed, data: update(pendingSeed.data) };
  }
}

// One-shot in-memory seed: lets a fresh navigation reuse data already fetched
// elsewhere (e.g. the command-menu search) instead of re-calling the API.
// Keyed by the exact `location.search` string the items page will see.
let pendingSeed: { search: string; data: ApiResult<PageInfo> } | null = null;

export function invalidateItemsPageData() {
  pendingSeed = null;
  try {
    const keys = Array.from({ length: sessionStorage.length }, (_, index) => sessionStorage.key(index));
    keys.forEach((key) => { if (key?.startsWith(PAGE_PREFIX)) sessionStorage.removeItem(key); });
  } catch { /* storage may be unavailable */ }
}

export function seedItemsPageData(search: string, data: ApiResult<PageInfo>) {
  if (!data.success) return;
  pendingSeed = { search, data };
}

export function takeItemsPageSeed(
  search: string,
): ApiResult<PageInfo> | undefined {
  if (pendingSeed?.search === search) {
    const { data } = pendingSeed;
    pendingSeed = null; // consume once
    return data;
  }
  return undefined;
}

export type ItemsScrollState = {
  top: number;
  ratio: number;
};

export function getItemsMaxScroll(container: HTMLElement): number {
  return Math.max(0, container.scrollHeight - container.clientHeight);
}

export function loadItemsScrollState(locationKey: string): ItemsScrollState {
  try {
    const raw = sessionStorage.getItem(SCROLL_PREFIX + locationKey);
    if (raw == null) return { top: 0, ratio: 0 };
    if (raw.startsWith('{')) {
      const parsed = JSON.parse(raw) as Partial<ItemsScrollState>;
      const top = Number(parsed.top);
      const ratio = Number(parsed.ratio);
      return {
        top: Number.isFinite(top) ? top : 0,
        ratio: Number.isFinite(ratio) ? ratio : 0,
      };
    }
    const top = Number(raw);
    return { top: Number.isFinite(top) ? top : 0, ratio: 0 };
  } catch {
    return { top: 0, ratio: 0 };
  }
}

export function loadItemsScroll(locationKey: string): number {
  return loadItemsScrollState(locationKey).top;
}

export function saveItemsScroll(
  locationKey: string,
  scrollTop: number,
  ratio = 0,
) {
  try {
    const state: ItemsScrollState = {
      top: scrollTop,
      ratio: Number.isFinite(ratio) ? ratio : 0,
    };
    sessionStorage.setItem(SCROLL_PREFIX + locationKey, JSON.stringify(state));
  } catch {
    // sessionStorage full or unavailable
  }
}

export function clearItemsPageCacheOnUnload() {
  try {
    const keysToRemove: string[] = [];
    for (let i = 0; i < sessionStorage.length; i++) {
      const key = sessionStorage.key(i);
      if (
        key?.startsWith(PAGE_PREFIX) ||
        key?.startsWith(SCROLL_PREFIX) ||
        key?.startsWith(SEARCH_PREFIX)
      ) {
        keysToRemove.push(key);
      }
    }
    keysToRemove.forEach((key) => sessionStorage.removeItem(key));
  } catch {
    // sessionStorage unavailable
  }
}
