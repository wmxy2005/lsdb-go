import { useSyncExternalStore } from 'react';
import { CONFIG } from '@/constants';

export type ResBaseItem = { name: string; label: string; parent?: string };
export type ResTypeItem = { name: string; label: string };

export type ResLists = {
  resBaseList: ResBaseItem[];
  resTypeList: ResTypeItem[];
};

const STORAGE_KEY_BASE = 'lsdb:resBaseList';
const STORAGE_KEY_TYPE = 'lsdb:resTypeList';

// The bundled CONFIG is the last-resort fallback (offline / empty cache / API down).
// Spread into mutable copies so a readonly (`as const`) CONFIG still satisfies the type.
const FALLBACK: ResLists = {
  resBaseList: [...CONFIG.resBaseList] as ResBaseItem[],
  resTypeList: [...CONFIG.resTypeList] as ResTypeItem[],
};

function readCachedArray<T>(key: string): T[] | null {
  if (typeof localStorage === 'undefined') return null;
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) && parsed.length > 0 ? (parsed as T[]) : null;
  } catch {
    return null;
  }
}

// Cache-first: hydrate synchronously from localStorage so the first render already
// uses the last DB values; fall back to the bundled CONFIG when the cache is absent.
let state: ResLists = {
  resBaseList: readCachedArray<ResBaseItem>(STORAGE_KEY_BASE) ?? FALLBACK.resBaseList,
  resTypeList: readCachedArray<ResTypeItem>(STORAGE_KEY_TYPE) ?? FALLBACK.resTypeList,
};

const listeners = new Set<() => void>();

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function getSnapshot(): ResLists {
  return state;
}

/** Replace the lists, persist to localStorage, and notify React subscribers. */
export function setResLists(next: Partial<ResLists>): void {
  const resBaseList = next.resBaseList ?? state.resBaseList;
  const resTypeList = next.resTypeList ?? state.resTypeList;
  state = { resBaseList, resTypeList };
  if (typeof localStorage !== 'undefined') {
    try {
      if (next.resBaseList) localStorage.setItem(STORAGE_KEY_BASE, JSON.stringify(resBaseList));
      if (next.resTypeList) localStorage.setItem(STORAGE_KEY_TYPE, JSON.stringify(resTypeList));
    } catch {
      /* storage full / disabled — keep the in-memory value */
    }
  }
  for (const listener of listeners) listener();
}

// Non-React readers (pure helpers) call these at use-time so they pick up the
// latest values after a background refresh without needing to re-render.
export function getResBaseList(): ResBaseItem[] {
  return state.resBaseList;
}

export function getResTypeList(): ResTypeItem[] {
  return state.resTypeList;
}

/** React hook: re-renders the caller when the lists change. */
export function useResLists(): ResLists {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
