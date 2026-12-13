import type { ReferenceItem } from '@/api/item-reference';
import type { ItemInfo } from '@/api/types';

export function toReferenceItem(item: ItemInfo): ReferenceItem {
  return {
    id: item.id!,
    base: item.base ?? '',
    category: item.category ?? '',
    subcategory: item.subcategory,
    name: item.name ?? '',
    title: item.title ?? '',
    thumbnail: item.thumbnail,
    tags: (item.tagList ?? []).filter((tag) => tag.type === 'tag')
      .map((tag) => tag.value ?? tag.name ?? '').filter(Boolean),
  };
}
