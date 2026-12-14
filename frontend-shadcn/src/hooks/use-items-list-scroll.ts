import {
  getItemsMaxScroll,
  getItemsScrollContainer,
  loadItemsScrollState,
  saveItemsScroll,
  type ItemsScrollState,
} from '@/lib/items-page-cache';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';

const ZERO_SAVE_DELAY_MS = 300;
const SCROLL_SAVE_THROTTLE_MS = 150;
const RESTORE_TIMEOUT_MS = 5000;
const LAYOUT_STABLE_FRAMES = 4;
// Cap how long the visual cover (page hidden + spinner) may stay up; the
// restore mechanism itself keeps converging via refs until stop()/timeout.
const RESTORE_COVER_MAX_MS = 1500;
// With deterministic card layout the restore settles in a few frames; only
// show the cover when it is genuinely still chasing after this delay.
const RESTORE_COVER_DELAY_MS = 150;

function canSaveItemsListScroll(): boolean {
  return window.location.pathname === '/items';
}

function resolveScrollTarget(
  container: HTMLElement,
  state: ItemsScrollState,
): number {
  const maxScroll = getItemsMaxScroll(container);
  if (maxScroll <= 0) return 0;

  if (state.ratio > 0) {
    return Math.min(maxScroll, Math.round(state.ratio * maxScroll));
  }

  return Math.min(maxScroll, state.top);
}

function bindImageLoadListeners(
  root: ParentNode,
  handler: () => void,
  observedImages: WeakSet<Element>,
): void {
  root.querySelectorAll('img').forEach((img) => {
    if (img.complete || observedImages.has(img)) return;
    observedImages.add(img);
    img.addEventListener('load', handler, { once: true });
  });
}

export function useItemsListScroll(
  scrollKey: string,
  ready: boolean,
  shouldRestore: boolean,
) {
  // Mirrors isRestoringRef for rendering: drives the ItemsPage cover+spinner.
  const [isRestoring, setIsRestoring] = useState(false);
  const scrollStateRef = useRef<ItemsScrollState>({ top: 0, ratio: 0 });
  const hadPositiveScrollRef = useRef(false);
  const isRestoringRef = useRef(false);
  const saveEnabledRef = useRef(false);
  const zeroSaveTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(
    undefined,
  );

  useEffect(() => {
    const container = getItemsScrollContainer();
    if (!container) return;

    const syncState = () => {
      const top = container.scrollTop;
      const maxScroll = getItemsMaxScroll(container);
      scrollStateRef.current = {
        top,
        ratio: maxScroll > 0 ? top / maxScroll : 0,
      };
      return scrollStateRef.current;
    };

    syncState();
    if (scrollStateRef.current.top > 0) {
      hadPositiveScrollRef.current = true;
    }

    let saveTimer: ReturnType<typeof setTimeout> | undefined;
    let dirty = false;

    const persistState = () => {
      if (!saveEnabledRef.current) return;
      if (!canSaveItemsListScroll()) return;
      dirty = false;
      const state = scrollStateRef.current;
      saveItemsScroll(scrollKey, state.top, state.ratio);
    };

    const schedulePersist = () => {
      dirty = true;
      if (saveTimer !== undefined) return;
      saveTimer = setTimeout(() => {
        saveTimer = undefined;
        if (dirty) persistState();
      }, SCROLL_SAVE_THROTTLE_MS);
    };

    const flushPendingPersist = () => {
      if (saveTimer !== undefined) {
        clearTimeout(saveTimer);
        saveTimer = undefined;
      }
      if (dirty && !isRestoringRef.current) {
        persistState();
      }
    };

    const onVisibilityChange = () => {
      if (document.visibilityState === 'hidden') flushPendingPersist();
    };

    const onScroll = () => {
      if (isRestoringRef.current) return;

      syncState();

      if (scrollStateRef.current.top > 0) {
        hadPositiveScrollRef.current = true;
        clearTimeout(zeroSaveTimerRef.current);
        schedulePersist();
        return;
      }

      if (!hadPositiveScrollRef.current) return;

      dirty = false;
      clearTimeout(saveTimer);
      saveTimer = undefined;
      clearTimeout(zeroSaveTimerRef.current);
      zeroSaveTimerRef.current = setTimeout(() => {
        if (!saveEnabledRef.current) return;
        if (!canSaveItemsListScroll()) return;
        saveItemsScroll(scrollKey, 0, 0);
      }, ZERO_SAVE_DELAY_MS);
    };

    container.addEventListener('scroll', onScroll, { passive: true });
    document.addEventListener('visibilitychange', onVisibilityChange);
    window.addEventListener('pagehide', flushPendingPersist);

    return () => {
      container.removeEventListener('scroll', onScroll);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      window.removeEventListener('pagehide', flushPendingPersist);
      clearTimeout(saveTimer);
      clearTimeout(zeroSaveTimerRef.current);
      if (scrollStateRef.current.top > 0 && !isRestoringRef.current) {
        persistState();
      }
    };
  }, [scrollKey]);

  useLayoutEffect(() => {
    saveEnabledRef.current = false;
    clearTimeout(zeroSaveTimerRef.current);

    if (!ready) return;

    if (!shouldRestore) {
      const container = getItemsScrollContainer();
      const top = container?.scrollTop ?? window.scrollY;
      const maxScroll = container ? getItemsMaxScroll(container) : 0;
      scrollStateRef.current = {
        top,
        ratio: maxScroll > 0 ? top / maxScroll : 0,
      };
      hadPositiveScrollRef.current = top > 0;
      saveEnabledRef.current = true;
      return;
    }

    const savedState = loadItemsScrollState(scrollKey);
    const container = getItemsScrollContainer();

    if (savedState.top <= 0 && savedState.ratio <= 0) {
      if (container) {
        container.scrollTo({ top: 0, behavior: 'auto' });
        scrollStateRef.current = { top: 0, ratio: 0 };
        hadPositiveScrollRef.current = false;
      } else {
        window.scrollTo({ top: 0, behavior: 'auto' });
      }
      saveEnabledRef.current = true;
      return;
    }

    if (!container) {
      window.scrollTo({ top: savedState.top, behavior: 'auto' });
      scrollStateRef.current = savedState;
      hadPositiveScrollRef.current = savedState.top > 0;
      saveEnabledRef.current = true;
      return;
    }

    isRestoringRef.current = true;
    let stopped = false;
    let lastMaxScroll = -1;
    let stableFrames = 0;
    let coverCapTimerId: ReturnType<typeof setTimeout> | undefined;
    const observedImages = new WeakSet<Element>();

    const tryRestore = () => {
      if (stopped) return;

      const maxScroll = getItemsMaxScroll(container);
      const target = resolveScrollTarget(container, savedState);
      container.scrollTo({ top: target, behavior: 'auto' });
      scrollStateRef.current = {
        top: container.scrollTop,
        ratio: maxScroll > 0 ? container.scrollTop / maxScroll : 0,
      };

      if (maxScroll === lastMaxScroll) {
        stableFrames += 1;
      } else {
        stableFrames = 0;
        lastMaxScroll = maxScroll;
      }

      const atTarget = Math.abs(container.scrollTop - target) <= 2;
      if (atTarget && stableFrames >= LAYOUT_STABLE_FRAMES) {
        stop();
      }
    };

    const stop = () => {
      if (stopped) return;
      stopped = true;
      isRestoringRef.current = false;
      // Safe as effect cleanup: setState after unmount is a no-op in React 18.
      setIsRestoring(false);
      hadPositiveScrollRef.current = scrollStateRef.current.top > 0;
      saveEnabledRef.current = true;
      resizeObserver.disconnect();
      mutationObserver.disconnect();
      clearTimeout(timeoutId);
      clearTimeout(coverDelayTimerId);
      clearTimeout(coverCapTimerId);
    };

    const resizeObserver = new ResizeObserver(() => tryRestore());
    resizeObserver.observe(container);

    const listRoot = container.querySelector('.grid');
    if (listRoot) resizeObserver.observe(listRoot);

    bindImageLoadListeners(container, tryRestore, observedImages);

    const mutationObserver = new MutationObserver(() => {
      bindImageLoadListeners(container, tryRestore, observedImages);
      tryRestore();
    });
    mutationObserver.observe(container, { childList: true, subtree: true });

    let burstAttempts = 0;
    const burst = () => {
      if (stopped) return;
      tryRestore();
      if (stableFrames >= LAYOUT_STABLE_FRAMES || burstAttempts >= 60) return;
      burstAttempts += 1;
      requestAnimationFrame(burst);
    };

    requestAnimationFrame(burst);

    const timeoutId = setTimeout(stop, RESTORE_TIMEOUT_MS);
    const coverDelayTimerId = setTimeout(() => {
      setIsRestoring(true);
      // Reveal the page after a bounded time even if layout is still settling.
      coverCapTimerId = setTimeout(() => setIsRestoring(false), RESTORE_COVER_MAX_MS);
    }, RESTORE_COVER_DELAY_MS);

    return stop;
  }, [scrollKey, ready, shouldRestore]);

  return isRestoring;
}
