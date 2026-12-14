import { useHistoryPageScroll, type HistoryPageScrollAdapter } from '@/hooks/use-history-page-scroll';
import {
  ITEM_MATCH_PATH,
  buildItemMatchSearch,
  loadItemMatchScroll,
  parseItemMatchSearch,
  saveItemMatchScroll,
} from '@/lib/item-match-page-state';
import type { RefObject } from 'react';
import type { Location } from 'react-router-dom';

const itemMatchScrollAdapter: HistoryPageScrollAdapter = {
  pathname: ITEM_MATCH_PATH,
  canonicalizeSearch: (search) => buildItemMatchSearch(parseItemMatchSearch(search)),
  loadScroll: loadItemMatchScroll,
  saveScroll: saveItemMatchScroll,
};

export function useItemMatchPageScroll(
  location: Location,
  activeViewKey: string,
  ready: boolean,
  contentRef: RefObject<HTMLDivElement>,
) {
  return useHistoryPageScroll(itemMatchScrollAdapter, location, activeViewKey, ready, contentRef);
}
