import type { ItemInfo } from '@/api/types';
import { CONFIG } from '@/constants';

export function getBaseLabel(base?: string) {
  return CONFIG.resBaseList.find((b) => b.name === base)?.label ?? base ?? '';
}

export function getTagName(tag: NonNullable<ItemInfo['tagList']>[number]) {
  return tag.value ?? tag.name ?? '';
}

export function getDisplayTags(item: ItemInfo) {
  return (item.tagList ?? []).filter((tag) => !['base', 'tag2', 'tag3'].includes(tag.type ?? ''));
}
