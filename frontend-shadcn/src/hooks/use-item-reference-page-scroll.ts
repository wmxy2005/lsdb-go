import { ITEM_REFERENCE_PATH, buildItemReferenceSearch, loadItemReferenceScroll, parseItemReferenceSearch, saveItemReferenceScroll, type ItemReferenceScroll } from '@/lib/item-reference-page-state';
import { getItemsMaxScroll, getItemsScrollContainer } from '@/lib/items-page-cache';
import { useCallback, useLayoutEffect, useRef, type RefObject } from 'react';
import { useNavigationType, type Location } from 'react-router-dom';

export function useItemReferencePageScroll(location: Location, activeViewKey: string, ready: boolean, contentRef: RefObject<HTMLDivElement>) {
  const search = buildItemReferenceSearch(parseItemReferenceSearch(location.search));
  const entryKey = JSON.stringify([location.key, search]);
  const navigation = useNavigationType();
  const navigationRef = useRef(navigation);
  navigationRef.current = navigation;
  const previousRef = useRef<{ entryKey: string; viewKey: string }>();
  const pendingRef = useRef<{ key: string; target: ItemReferenceScroll; done: boolean }>();
  const canSaveRef = useRef(false);

  const currentLocationMatches = useCallback(() => window.location.pathname === ITEM_REFERENCE_PATH
    && (window.history.state?.key ?? 'default') === location.key
    && buildItemReferenceSearch(parseItemReferenceSearch(window.location.search)) === search, [location.key, search]);
  const readScroll = useCallback((): ItemReferenceScroll => {
    const container = getItemsScrollContainer();
    const top = container?.scrollTop ?? window.scrollY;
    const max = container ? getItemsMaxScroll(container) : 0;
    return { top, ratio: max > 0 ? top / max : 0 };
  }, []);
  const captureScroll = useCallback(() => {
    if (currentLocationMatches()) saveItemReferenceScroll(entryKey, readScroll());
  }, [currentLocationMatches, entryKey, readScroll]);

  useLayoutEffect(() => {
    const previous = previousRef.current;
    const saved = navigationRef.current === 'POP' ? loadItemReferenceScroll(entryKey) : undefined;
    const oldPending = pendingRef.current;
    const target = saved ?? (previous?.viewKey === activeViewKey && navigationRef.current === 'REPLACE'
      ? oldPending && !oldPending.done ? oldPending.target : readScroll()
      : { top: 0, ratio: 0 });
    previousRef.current = { entryKey, viewKey: activeViewKey };
    pendingRef.current = { key: entryKey, target, done: false };
    canSaveRef.current = false;
    if (target.top === 0 && target.ratio === 0) {
      getItemsScrollContainer()?.scrollTo({ top: 0, behavior: 'auto' });
      window.scrollTo({ top: 0, behavior: 'auto' });
    }
  }, [entryKey, activeViewKey, readScroll]);

  useLayoutEffect(() => {
    const container = getItemsScrollContainer();
    const onScroll = () => { if (canSaveRef.current) captureScroll(); };
    container?.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      container?.removeEventListener('scroll', onScroll);
      window.removeEventListener('scroll', onScroll);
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
      const top = pending.target.ratio > 0 ? Math.round(pending.target.ratio * max) : pending.target.top;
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
