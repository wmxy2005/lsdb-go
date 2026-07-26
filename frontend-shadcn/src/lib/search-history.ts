const SEARCH_HISTORY_KEY = 'lsdb-search-history';
const SEARCH_HISTORY_LIMIT = 10;

export function loadSearchHistory(): string[] {
  try {
    const raw = localStorage.getItem(SEARCH_HISTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter((entry): entry is string => typeof entry === 'string' && entry.trim().length > 0)
      .slice(0, SEARCH_HISTORY_LIMIT);
  } catch {
    return [];
  }
}

function saveSearchHistory(entries: string[]) {
  try {
    localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(entries));
  } catch {
    // localStorage unavailable
  }
}

export function addSearchHistoryEntry(keyword: string): string[] {
  const normalized = keyword.trim();
  if (!normalized) return loadSearchHistory();
  const entries = [
    normalized,
    ...loadSearchHistory().filter((entry) => entry !== normalized),
  ].slice(0, SEARCH_HISTORY_LIMIT);
  saveSearchHistory(entries);
  return entries;
}

export function removeSearchHistoryEntry(keyword: string): string[] {
  const entries = loadSearchHistory().filter((entry) => entry !== keyword);
  saveSearchHistory(entries);
  return entries;
}

export function clearSearchHistory() {
  try {
    localStorage.removeItem(SEARCH_HISTORY_KEY);
  } catch {
    // localStorage unavailable
  }
}
