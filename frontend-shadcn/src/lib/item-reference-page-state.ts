import { createParser, parseAsString } from 'nuqs';
import type { ItemMatchScroll } from '@/lib/item-match-page-state';

export const ITEM_REFERENCE_PATH = '/settings/items-reference';
export const ITEM_REFERENCE_PAGE_SIZES = [20, 50];
const pageParser = createParser({
  parse: (value) => /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : null,
  serialize: String,
}).withDefault(1);
const sizeParser = createParser({
  parse: (value) => /^(20|50)$/.test(value) ? Number(value) : null,
  serialize: String,
}).withDefault(20);

export const itemReferenceViewParsers = {
  page: pageParser,
  pageSize: sizeParser,
  keyword: parseAsString.withDefault(''),
};

export type ItemReferenceView = { page: number; pageSize: number; keyword: string };
export type ItemReferenceScroll = ItemMatchScroll;

export function parseItemReferenceSearch(search: string): ItemReferenceView {
  const params = new URLSearchParams(search);
  return {
    page: pageParser.parse(params.get('page') ?? '') ?? 1,
    pageSize: sizeParser.parse(params.get('pageSize') ?? '') ?? 20,
    keyword: (params.get('keyword') ?? '').trim(),
  };
}

export function buildItemReferenceSearch(view: ItemReferenceView): string {
  const params = new URLSearchParams();
  if (view.page !== 1) params.set('page', String(view.page));
  if (view.pageSize !== 20) params.set('pageSize', String(view.pageSize));
  if (view.keyword.trim()) params.set('keyword', view.keyword.trim());
  return params.size ? `?${params}` : '';
}

const scrollStates = new Map<string, ItemReferenceScroll>();
export const loadItemReferenceScroll = (key: string) => scrollStates.get(key);
export const saveItemReferenceScroll = (key: string, value: ItemReferenceScroll) => { scrollStates.set(key, value); };
