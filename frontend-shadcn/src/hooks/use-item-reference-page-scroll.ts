import { useHistoryPageScroll, type HistoryPageScrollAdapter } from '@/hooks/use-history-page-scroll';
import {
  ITEM_REFERENCE_PATH,
  buildItemReferenceSearch,
  loadItemReferenceScroll,
  parseItemReferenceSearch,
  saveItemReferenceScroll,
} from '@/lib/item-reference-page-state';
import type { RefObject } from 'react';
import type { Location } from 'react-router-dom';

const itemReferenceScrollAdapter: HistoryPageScrollAdapter = {
  pathname: ITEM_REFERENCE_PATH,
  canonicalizeSearch: (search) => buildItemReferenceSearch(parseItemReferenceSearch(search)),
  loadScroll: loadItemReferenceScroll,
  saveScroll: saveItemReferenceScroll,
};

export function useItemReferencePageScroll(
  location: Location,
  activeViewKey: string,
  ready: boolean,
  contentRef: RefObject<HTMLDivElement>,
) {
  return useHistoryPageScroll(
    itemReferenceScrollAdapter,
    location,
    activeViewKey,
    ready,
    contentRef,
  );
}
