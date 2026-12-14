import { getItemsMaxScroll, getItemsScrollContainer } from '@/lib/items-page-cache';
import { useCallback, useLayoutEffect, useRef, type RefObject } from 'react';
import { useNavigationType, type Location } from 'react-router-dom';

export type HistoryPageScroll = { top: number; ratio: number };

export type HistoryPageScrollAdapter = {
  pathname: string;
  canonicalizeSearch: (search: string) => string;
  loadScroll: (key: string) => HistoryPageScroll | undefined;
  saveScroll: (key: string, value: HistoryPageScroll) => void;
};

export function useHistoryPageScroll(
  adapter: HistoryPageScrollAdapter,
  location: Location,
  activeViewKey: string,
  ready: boolean,
  contentRef: RefObject<HTMLDivElement>,
) {
  const { pathname, canonicalizeSearch, loadScroll, saveScroll } = adapter;
  const search = canonicalizeSearch(location.search);
  const entryKey = JSON.stringify([location.key, search]);
  const navigation = useNavigationType();
  const navigationRef = useRef(navigation);
  navigationRef.current = navigation;
  const previousRef = useRef<{ entryKey: string; viewKey: string }>();
  const pendingRef = useRef<{ key: string; target: HistoryPageScroll; done: boolean }>();
  const canSaveRef = useRef(false);

  const currentLocationMatches = useCallback(
    () =>
      window.location.pathname === pathname &&
      (window.history.state?.key ?? 'default') === location.key &&
      canonicalizeSearch(window.location.search) === search,
    [pathname, canonicalizeSearch, location.key, search],
  );

  const readScroll = useCallback((): HistoryPageScroll => {
    const container = getItemsScrollContainer();
    const top = container?.scrollTop ?? window.scrollY;
    const max = container ? getItemsMaxScroll(container) : 0;
    return { top, ratio: max > 0 ? top / max : 0 };
  }, []);

  const captureScroll = useCallback(() => {
    if (currentLocationMatches()) saveScroll(entryKey, readScroll());
  }, [currentLocationMatches, saveScroll, entryKey, readScroll]);

  useLayoutEffect(() => {
    const previous = previousRef.current;
    const saved = navigationRef.current === 'POP' ? loadScroll(entryKey) : undefined;
    const oldPending = pendingRef.current;
    const target =
      saved ??
      (previous?.viewKey === activeViewKey && navigationRef.current === 'REPLACE'
        ? oldPending && !oldPending.done
          ? oldPending.target
          : readScroll()
        : { top: 0, ratio: 0 });
    previousRef.current = { entryKey, viewKey: activeViewKey };
    pendingRef.current = { key: entryKey, target, done: false };
    canSaveRef.current = false;
    if (target.top === 0 && target.ratio === 0) {
      getItemsScrollContainer()?.scrollTo({ top: 0, behavior: 'auto' });
      window.scrollTo({ top: 0, behavior: 'auto' });
    }
  }, [entryKey, activeViewKey, loadScroll, readScroll]);

  useLayoutEffect(() => {
    const container = getItemsScrollContainer();
    let rafId: number | null = null;
    const onScroll = () => {
      if (!canSaveRef.current || rafId !== null) return;
      rafId = requestAnimationFrame(() => {
        rafId = null;
        if (canSaveRef.current) captureScroll();
      });
    };
    container?.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      container?.removeEventListener('scroll', onScroll);
      window.removeEventListener('scroll', onScroll);
      if (rafId !== null) {
        cancelAnimationFrame(rafId);
        if (canSaveRef.current) captureScroll();
      }
    };
  }, [captureScroll]);

  useLayoutEffect(() => {
    const pending = pendingRef.current;
    if (!ready || !pending || pending.key !== entryKey || pending.done) return;
    const container = getItemsScrollContainer();
    if (!container) {
      window.scrollTo({ top: pending.target.top, behavior: 'auto' });
      pending.done = true;
      canSaveRef.current = true;
      captureScroll();
      return;
    }
    let stopped = false;
    let frame = 0;
    let lastMax = -1;
    let stableFrames = 0;
    const restore = () => {
      if (stopped || !currentLocationMatches()) return;
      const max = getItemsMaxScroll(container);
      const top =
        pending.target.ratio > 0
          ? Math.round(pending.target.ratio * max)
          : pending.target.top;
      container.scrollTo({ top: Math.min(max, Math.max(0, top)), behavior: 'auto' });
      stableFrames = max === lastMax ? stableFrames + 1 : 0;
      lastMax = max;
    };
    const stop = () => {
      if (stopped) return;
      stopped = true;
      cancelAnimationFrame(frame);
      observer.disconnect();
      clearTimeout(timeout);
    };
    const finish = () => {
      pending.done = true;
      canSaveRef.current = true;
      captureScroll();
      stop();
    };
    const tick = () => {
      restore();
      if (stopped) return;
      if (stableFrames >= 4) finish();
      else frame = requestAnimationFrame(tick);
    };
    const observer = new ResizeObserver(restore);
    observer.observe(container);
    if (contentRef.current) observer.observe(contentRef.current);
    const timeout = setTimeout(finish, 5000);
    restore();
    frame = requestAnimationFrame(tick);
    return stop;
  }, [entryKey, activeViewKey, ready, captureScroll, contentRef, currentLocationMatches]);

  return captureScroll;
}
