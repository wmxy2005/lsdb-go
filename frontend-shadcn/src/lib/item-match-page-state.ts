import type { MatchScan } from '@/api/item-match';
import { createParser, parseAsString, parseAsStringLiteral } from 'nuqs';

export const ITEM_MATCH_PATH = '/settings/items-match';
export const ITEM_MATCH_TABS = ['paths', 'scan', 'existing'] as const;
export const ITEM_MATCH_SCAN_STATUSES = ['all', 'matched', 'unmatched'] as const;
export const ITEM_MATCH_PAGE_SIZES = [20, 50];

const pageParser = createParser({
  parse: (value) => /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : null,
  serialize: String,
}).withDefault(1);
const sizeParser = createParser({
  parse: (value) => ITEM_MATCH_PAGE_SIZES.includes(Number(value)) && /^(20|50)$/.test(value) ? Number(value) : null,
  serialize: String,
}).withDefault(20);

export const itemMatchViewParsers = {
  tab: parseAsStringLiteral(ITEM_MATCH_TABS).withDefault('paths'),
  page: pageParser,
  pageSize: sizeParser,
  keyword: parseAsString.withDefault(''),
  scanKeyword: parseAsString.withDefault(''),
  scanStatus: parseAsStringLiteral(ITEM_MATCH_SCAN_STATUSES).withDefault('all'),
  scanPage: pageParser,
  scanPageSize: sizeParser,
};

export type ItemMatchView = {
  tab: typeof ITEM_MATCH_TABS[number];
  page: number;
  pageSize: number;
  keyword: string;
  scanKeyword: string;
  scanStatus: typeof ITEM_MATCH_SCAN_STATUSES[number];
  scanPage: number;
  scanPageSize: number;
};

export function parseItemMatchSearch(search: string): ItemMatchView {
  const params = new URLSearchParams(search);
  return {
    tab: itemMatchViewParsers.tab.parse(params.get('tab') ?? '') ?? 'paths',
    page: pageParser.parse(params.get('page') ?? '') ?? 1,
    pageSize: sizeParser.parse(params.get('pageSize') ?? '') ?? 20,
    keyword: (params.get('keyword') ?? '').trim(),
    scanKeyword: (params.get('scanKeyword') ?? '').trim(),
    scanStatus: itemMatchViewParsers.scanStatus.parse(params.get('scanStatus') ?? '') ?? 'all',
    scanPage: pageParser.parse(params.get('scanPage') ?? '') ?? 1,
    scanPageSize: sizeParser.parse(params.get('scanPageSize') ?? '') ?? 20,
  };
}

export function buildItemMatchSearch(view: ItemMatchView): string {
  const params = new URLSearchParams();
  if (view.tab !== 'paths') params.set('tab', view.tab);
  if (view.page !== 1) params.set('page', String(view.page));
  if (view.pageSize !== 20) params.set('pageSize', String(view.pageSize));
  if (view.keyword.trim()) params.set('keyword', view.keyword.trim());
  if (view.scanKeyword.trim()) params.set('scanKeyword', view.scanKeyword.trim());
  if (view.scanStatus !== 'all') params.set('scanStatus', view.scanStatus);
  if (view.scanPage !== 1) params.set('scanPage', String(view.scanPage));
  if (view.scanPageSize !== 20) params.set('scanPageSize', String(view.scanPageSize));
  return params.size ? `?${params}` : '';
}

export function itemMatchActiveViewKey(view: ItemMatchView): string {
  if (view.tab === 'scan') return JSON.stringify([view.tab, view.scanKeyword, view.scanStatus, view.scanPage, view.scanPageSize]);
  if (view.tab === 'existing') return JSON.stringify([view.tab, view.keyword, view.page, view.pageSize]);
  return view.tab;
}

type ItemMatchSession = {
  pathsBase: string[];
  pathDraft: string[];
  scan: MatchScan | null;
  scanKeyword: string;
  scanStatus: ItemMatchView['scanStatus'];
  selected: string[];
};
export type ItemMatchScroll = { top: number; ratio: number };

// Memory only: browser history returns retain the session, while reload starts fresh.
let session: ItemMatchSession | undefined;
const scrollStates = new Map<string, ItemMatchScroll>();

export const loadItemMatchSession = () => session;
export function saveItemMatchSession(value: ItemMatchSession) {
  session = { ...value, pathsBase: [...value.pathsBase], pathDraft: [...value.pathDraft], selected: [...value.selected] };
}
export const loadItemMatchScroll = (key: string) => scrollStates.get(key);
export function saveItemMatchScroll(key: string, value: ItemMatchScroll) {
  scrollStates.set(key, { ...value });
}
