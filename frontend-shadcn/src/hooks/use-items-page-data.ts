import { queryItemList } from '@/api/items';
import type { ApiResult, PageInfo } from '@/api/types';
import {
  clearItemsPageCacheOnUnload,
  buildItemsSearch,
  getItemsScrollContainer,
  itemsParamsToApiParams,
  loadItemsPageCache,
  loadItemsScrollState,
  saveItemsPageCache,
  takeItemsPageSeed,
  type ItemsUrlParams,
} from '@/lib/items-page-cache';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { Location } from 'react-router-dom';
import { useNavigationType } from 'react-router-dom';

function computeShouldRestoreCache(
  fromPopState: boolean,
  navigationType: ReturnType<typeof useNavigationType>,
): boolean {
  return fromPopState || navigationType === 'POP';
}

// Serializes the visit-tracked filter subset of the params (the dimensions the
// backend counts). null when no filter is set — a bare /items view is not a
// tracked visit.
function trackedFilterKey(urlParams: ItemsUrlParams): string | null {
  const filters: Record<string, string> = {};
  for (const key of ['keyword', 'base', 'category', 'subcategory', 'tag'] as const) {
    const value = urlParams[key]?.trim();
    if (value) filters[key] = value;
  }
  return Object.keys(filters).length > 0 ? JSON.stringify(filters) : null;
}

export function useItemsPageData(
  location: Location,
  urlParams: ItemsUrlParams,
  routerSearch: string,
) {
  const navigationType = useNavigationType();
  // Read the nav type via a ref so it decides restore-vs-fetch without being an
  // effect dependency: transient overlays (image/video preview, the edit sheet)
  // dismiss via the browser history guard, which fires a same-URL popstate that
  // flips navigationType to 'POP'. That must NOT re-run the fetch/restore effect
  // (it would needlessly reload/scroll the list) — only real navigations, which
  // also change location.key/routerSearch, should.
  const navigationTypeRef = useRef(navigationType);
  navigationTypeRef.current = navigationType;
  const isPopNavigationRef = useRef(false);
  const lastTrackedFilterRef = useRef<string | null>(null);
  const requestRef = useRef<AbortController | null>(null);

  const [data, setData] = useState<ApiResult<PageInfo> | undefined>();
  const [isFetching, setIsFetching] = useState(true);
  const [shouldRestoreCache, setShouldRestoreCache] = useState(false);
  const dataRef = useRef(data);
  dataRef.current = data;
  const resolvedViewRef = useRef<{ key: string; search: string; filters: string } | null>(null);
  const filters = buildItemsSearch({ ...urlParams, page: 1, pageSize: 20, sort: null });
  const setPageData = useCallback((value: ApiResult<PageInfo> | undefined) => {
    dataRef.current = value;
    setData(value);
  }, []);

  const pageInfo: PageInfo | undefined = data?.success ? data.data : undefined;
  const isError = !!data && !data.success;
  const isLoading = isFetching && !pageInfo;

  useEffect(() => {
    const onPopState = () => {
      isPopNavigationRef.current = true;
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    window.addEventListener('beforeunload', clearItemsPageCacheOnUnload);
    return () => {
      window.removeEventListener('beforeunload', clearItemsPageCacheOnUnload);
    };
  }, []);

  useLayoutEffect(() => {
    requestRef.current?.abort();
    const cancelRequest = () => requestRef.current?.abort();

    const fromPopState = isPopNavigationRef.current;
    isPopNavigationRef.current = false;

    const restore = computeShouldRestoreCache(fromPopState, navigationTypeRef.current);
    setShouldRestoreCache(restore);

    if (restore) {
      const stored = loadItemsPageCache(location.key, routerSearch);
      if (stored) {
        resolvedViewRef.current = { key: location.key, search: routerSearch, filters };
        setPageData(stored);
        setIsFetching(false);
        const savedScroll = loadItemsScrollState(`${location.key}${routerSearch}`);
        if (savedScroll.top <= 0 && savedScroll.ratio <= 0) {
          const mainEl = getItemsScrollContainer();
          mainEl?.scrollTo({ top: 0, behavior: 'auto' });
          window.scrollTo({ top: 0, behavior: 'auto' });
        }
        return cancelRequest;
      }
    }

    // Reuse data already fetched for this exact navigation instead of hitting
    // the API: either a one-shot seed handed over from elsewhere (e.g. the
    // command-menu search) or data this same history entry already cached.
    // Both are keyed strictly to this navigation, so there is no staleness
    // risk — and the cache lookup covers the React StrictMode dev double-mount,
    // where the throwaway first pass consumes the seed and writes it here.
    const reuse =
      loadItemsPageCache(location.key, routerSearch) ??
      takeItemsPageSeed(routerSearch);
    if (reuse) {
      resolvedViewRef.current = { key: location.key, search: routerSearch, filters };
      setPageData(reuse);
      saveItemsPageCache(location.key, reuse, routerSearch);
      setIsFetching(false);
      const mainEl = getItemsScrollContainer();
      mainEl?.scrollTo({ top: 0, behavior: 'auto' });
      window.scrollTo({ top: 0, behavior: 'auto' });
      return cancelRequest;
    }

    setIsFetching(true);
    if (!dataRef.current?.success || resolvedViewRef.current?.filters !== filters) setPageData(undefined);
    const mainEl = getItemsScrollContainer();
    mainEl?.scrollTo({ top: 0, behavior: 'auto' });
    window.scrollTo({ top: 0, behavior: 'auto' });

    // The backend counts this request toward visit stats unless noTrack is
    // set. Don't count fetches for back/forward restores whose cache was
    // evicted, filter-less views, or page/sort/pageSize changes on the same
    // filters (the filters were already counted).
    const filterKey = trackedFilterKey(urlParams);
    const shouldTrack =
      !restore && filterKey !== null && filterKey !== lastTrackedFilterRef.current;
    if (shouldTrack) lastTrackedFilterRef.current = filterKey;

    const controller = new AbortController();
    requestRef.current = controller;
    const isCurrentRequest = () => !controller.signal.aborted && requestRef.current === controller;
    void queryItemList({
      ...itemsParamsToApiParams(urlParams),
      ...(shouldTrack ? {} : { noTrack: '1' }),
    }, controller.signal).then((res) => {
      if (!isCurrentRequest()) return;
      if (res.success) {
        resolvedViewRef.current = { key: location.key, search: routerSearch, filters };
        saveItemsPageCache(location.key, res, routerSearch);
      }
      setPageData(res);
    }).catch(() => {
      if (isCurrentRequest()) {
        setPageData({ success: false, message: 'api unreachable', errorCode: 'NETWORK_ERROR' });
      }
    }).finally(() => {
      if (isCurrentRequest()) setIsFetching(false);
    });

    return cancelRequest;
  }, [location.key, routerSearch, urlParams, filters, setPageData]);

  const refetch = useCallback(async () => {
    requestRef.current?.abort();
    const controller = new AbortController();
    requestRef.current = controller;
    const isCurrentRequest = () => !controller.signal.aborted && requestRef.current === controller;
    setIsFetching(true);
    if (!dataRef.current?.success) setPageData(undefined);
    try {
      const res = await queryItemList({
        ...itemsParamsToApiParams(urlParams),
        noTrack: '1',
      }, controller.signal);
      if (!isCurrentRequest()) return { success: false };
      if (res.success) {
        resolvedViewRef.current = { key: location.key, search: routerSearch, filters };
        saveItemsPageCache(location.key, res, routerSearch);
      }
      setPageData(res);
      return res;
    } catch {
      const failure: ApiResult<PageInfo> = { success: false, message: 'api unreachable', errorCode: 'NETWORK_ERROR' };
      if (isCurrentRequest()) setPageData(failure);
      return failure;
    } finally {
      if (isCurrentRequest()) setIsFetching(false);
    }
  }, [location.key, routerSearch, urlParams, filters, setPageData]);

  const persistPageData = useCallback(
    (updater: (pageInfo: PageInfo) => PageInfo) => {
      const current = dataRef.current;
      const view = resolvedViewRef.current;
      if (!current?.success || !current.data || !view) return;
      const updated: ApiResult<PageInfo> = {
        ...current,
        data: updater(current.data),
      };
      setPageData(updated);
      saveItemsPageCache(view.key, updated, view.search);
    },
    [setPageData],
  );

  return {
    data,
    pageInfo,
    isLoading,
    isFetching,
    isError,
    shouldRestoreCache,
    refetch,
    persistPageData,
  };
}
