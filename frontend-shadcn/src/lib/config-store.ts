import { useSyncExternalStore } from 'react';
import { CONFIG } from '@/constants';

export type ResBaseItem = { name: string; label: string; parent?: string };
export type ResTypeItem = { name: string; label: string };
export type ResLists = { resBaseList: ResBaseItem[]; resTypeList: ResTypeItem[] };

// Single source of truth for all client config fetched from GET /api/config,
// held in one useSyncExternalStore. To add a new option: add a field to AppConfig,
// hydrate/persist it below, map it in api/config.ts's refreshResListsFromServer,
// and add a selector if desired.
export type AppConfig = {
  resBaseList: ResBaseItem[];
  resTypeList: ResTypeItem[];
  // Tri-state: undefined = not yet determined (first load, nothing cached). Route
  // guards render a placeholder while undefined; menus treat it as falsy (hidden).
  cmdSkipAuth: boolean | undefined;
};

// The whole AppConfig is persisted as one JSON blob under this single key.
const STORAGE_KEY = 'lsdb:config';
// Previous per-field keys — migrated into STORAGE_KEY once, then removed.
const LEGACY_KEYS = ['lsdb:resBaseList', 'lsdb:resTypeList', 'lsdb:cmdSkipAuth'];

// The bundled CONFIG is the last-resort fallback (offline / empty cache / API down).
const FALLBACK: ResLists = {
  resBaseList: [...CONFIG.resBaseList] as ResBaseItem[],
  resTypeList: [...CONFIG.resTypeList] as ResTypeItem[],
};

function nonEmptyArray<T>(value: unknown): value is T[] {
  return Array.isArray(value) && value.length > 0;
}

// One-time migration from the previous per-field keys so an upgrade keeps its
// cached values instead of falling back to the bundled defaults.
function migrateLegacy(): Partial<AppConfig> {
  const out: Partial<AppConfig> = {};
  try {
    const base = localStorage.getItem('lsdb:resBaseList');
    if (base) {
      const parsed = JSON.parse(base);
      if (Array.isArray(parsed)) out.resBaseList = parsed as ResBaseItem[];
    }
    const type = localStorage.getItem('lsdb:resTypeList');
    if (type) {
      const parsed = JSON.parse(type);
      if (Array.isArray(parsed)) out.resTypeList = parsed as ResTypeItem[];
    }
    const flag = localStorage.getItem('lsdb:cmdSkipAuth');
    if (flag === 'true') out.cmdSkipAuth = true;
    else if (flag === 'false') out.cmdSkipAuth = false;
  } catch {
    /* corrupt legacy value — ignore */
  }
  return out;
}

// Read the consolidated config blob. On the first run after the split-key
// version, migrate from the old per-field keys and drop them.
function readStored(): Partial<AppConfig> {
  if (typeof localStorage === 'undefined') return {};
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) return JSON.parse(raw) as Partial<AppConfig>;
    const migrated = migrateLegacy();
    for (const key of LEGACY_KEYS) {
      try {
        localStorage.removeItem(key);
      } catch {
        /* ignore */
      }
    }
    return migrated;
  } catch {
    return {};
  }
}

// Cache-first: hydrate synchronously from the stored blob so the first render
// already uses the last known values; arrays fall back to the bundled CONFIG and
// cmdSkipAuth stays tri-state (undefined until determined).
const stored = readStored();
let state: AppConfig = {
  resBaseList: nonEmptyArray<ResBaseItem>(stored.resBaseList) ? stored.resBaseList : FALLBACK.resBaseList,
  resTypeList: nonEmptyArray<ResTypeItem>(stored.resTypeList) ? stored.resTypeList : FALLBACK.resTypeList,
  cmdSkipAuth: typeof stored.cmdSkipAuth === 'boolean' ? stored.cmdSkipAuth : undefined,
};

const listeners = new Set<() => void>();

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

function getSnapshot(): AppConfig {
  return state;
}

function persistState(): void {
  if (typeof localStorage === 'undefined') return;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
  } catch {
    /* storage full / disabled — keep the in-memory value */
  }
}

/** Merge a partial config, persist the provided fields, and notify subscribers. */
export function setConfig(next: Partial<AppConfig>): void {
  const resBaseList = next.resBaseList ?? state.resBaseList;
  const resTypeList = next.resTypeList ?? state.resTypeList;
  const cmdSkipAuth = next.cmdSkipAuth ?? state.cmdSkipAuth;

  if (
    resBaseList === state.resBaseList &&
    resTypeList === state.resTypeList &&
    cmdSkipAuth === state.cmdSkipAuth
  ) {
    return; // nothing changed — keep snapshot identity stable, skip re-render
  }

  state = { resBaseList, resTypeList, cmdSkipAuth };
  persistState();
  for (const listener of listeners) listener();
}

/** Non-React snapshot of the whole config. */
export function getConfig(): AppConfig {
  return state;
}

/** React hook: re-renders the caller when any config value changes. */
export function useConfig(): AppConfig {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

// ---- Convenience selectors (stable identities; keep existing call sites) ----

export function getResBaseList(): ResBaseItem[] {
  return state.resBaseList;
}

export function getResTypeList(): ResTypeItem[] {
  return state.resTypeList;
}

export function setResLists(next: Partial<ResLists>): void {
  setConfig(next);
}

export function useResLists(): ResLists {
  return useConfig();
}

export function getCmdSkipAuth(): boolean | undefined {
  return state.cmdSkipAuth;
}

export function setCmdSkipAuth(value: boolean): void {
  setConfig({ cmdSkipAuth: value });
}

export function useCmdSkipAuth(): boolean | undefined {
  return useConfig().cmdSkipAuth;
}
