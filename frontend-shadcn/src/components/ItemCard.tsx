import type { ItemInfo } from '@/api/types';
import { faviItem } from '@/api/items';
import { getBaseLabel, getDisplayTags, getTagName } from '@/components/item-display-utils';
import { ItemThumbnail } from '@/components/ItemThumbnail';
import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { CONFIG } from '@/constants';
import { resolveBaseColor, resolveTagColor, resolveTagUrl, resolveUrl } from '@/lib/resource-url';
import { cn } from '@/lib/utils';
import { motion } from 'framer-motion';
import { Calendar, Heart, Loader2, Pencil } from 'lucide-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

function ItemCardComponent({
  item,
  index = 0,
  onFaviChange,
  onEdit,
  animateEntry = true,
}: {
  item: ItemInfo;
  index?: number;
  onFaviChange?: (itemId: number, isFavi: boolean) => void;
  onEdit?: (itemId: number) => void;
  animateEntry?: boolean;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [isFavi, setIsFavi] = useState(item.isFavi ?? false);
  const [faviLoading, setFaviLoading] = useState(false);

  const thumbUrl = resolveUrl(item.base ?? '', item.category ?? '', item.subcategory ?? '', item.name ?? '', item.thumbnail ?? '');
  const rollUrl = item.roll?.trim()
    ? resolveUrl(item.base ?? '', item.category ?? '', item.subcategory ?? '', item.name ?? '', item.roll)
    : undefined;

  const tags = getDisplayTags(item);
  const visibleTags = tags.slice(0, 3);
  const baseLabel = getBaseLabel(item.base);
  const avatarUrl = item.avatarSrc ? `${CONFIG.apiUrl}${item.avatarSrc}` : undefined;
  const hasThumbDimensions = (item.thumbnailW ?? 0) > 0 && (item.thumbnailH ?? 0) > 0;

  const handleFavi = async (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (!item.id || faviLoading) return;
    setFaviLoading(true);
    const res = await faviItem(item.id, isFavi);
    if (res.success) {
      const nextFavi = !isFavi;
      setIsFavi(nextFavi);
      onFaviChange?.(item.id, nextFavi);
    } else {
      toast.error(res.message ?? t('toast.operationFailed'));
    }
    setFaviLoading(false);
  };

  const handleTagClick = (e: React.MouseEvent, tagType: string, tagName: string) => {
    e.preventDefault();
    e.stopPropagation();
    navigate(resolveTagUrl(tagType, tagName));
  };

  const handleAvatarClick = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (item.base) navigate(resolveTagUrl('base', item.base));
  };

  const handleCopyName = async (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    if (!item.name) return;
    try {
      await navigator.clipboard.writeText(item.name);
      toast.success(t('toast.copied'));
    } catch {
      toast.error(t('toast.operationFailed'));
    }
  };

  return (
    <motion.div
      initial={animateEntry ? { opacity: 0, y: 12 } : false}
      animate={{ opacity: 1, y: 0 }}
      transition={{ delay: Math.min(index * 0.03, 0.3), ease: 'easeOut' }}
      className="h-full"
    >
      {/* Keep entry staggering separate from hover transitions. */}
      <motion.div
        whileHover={{ y: -4 }}
        transition={{ duration: 0.2, ease: 'easeOut' }}
        className="h-full"
      >
        <Card className="group/item-card flex h-full flex-col overflow-hidden border-border bg-card py-0 gap-0 shadow-sm transition-all duration-300 hover:shadow-md hover:border-border/85">
          {/* Thumbnail area */}
          <Link
            to={`/items/${item.id}`}
            className={cn(
              'thumbnail__link @container relative block w-full overflow-hidden bg-muted',
              !hasThumbDimensions && 'aspect-video',
            )}
          >
            <ItemThumbnail
              src={thumbUrl}
              rollSrc={rollUrl}
              srcW={item.thumbnailW}
              srcH={item.thumbnailH}
            />
            {item.isMatched === true && (
              <div
                aria-hidden="true"
                className={cn(
                  'pointer-events-none absolute right-0 top-0 z-10 h-12 w-12 bg-primary text-white sm:h-14 sm:w-14',
                  'origin-top-right translate-x-0 translate-y-0 scale-100 opacity-100 transition-[translate,scale,opacity] duration-300 ease-out',
                  'group-hover/item-card:opacity-0 group-hover/item-card:duration-200 group-hover/item-card:ease-in motion-safe:group-hover/item-card:translate-x-1/2 motion-safe:group-hover/item-card:-translate-y-1/2 motion-safe:group-hover/item-card:scale-50',
                  'motion-reduce:transition-none',
                )}
                style={{ clipPath: 'polygon(0 0, 100% 0, 100% 100%)' }}
              >
                <span className="absolute left-2/3 top-1/3 -translate-x-1/2 -translate-y-1/2 rotate-45 whitespace-nowrap text-[10px] font-semibold leading-none sm:text-[11px]">
                  {t('items.matched')}
                </span>
              </div>
            )}
          </Link>

          {/* Content Details */}
          <div className="flex flex-1 flex-col px-3 pt-2 pb-1">
            <div className="flex items-center gap-2">
              <button
                type="button"
                className="shrink-0 cursor-pointer rounded-full transition-transform duration-200 hover:scale-105"
                title={baseLabel}
                onClick={handleAvatarClick}
              >
                <Avatar className="h-8 w-8 ring-2 ring-background shadow-sm">
                  {avatarUrl && <AvatarImage src={avatarUrl} alt={item.avatar ?? item.base} />}
                  <AvatarFallback
                    className="text-[10px] font-semibold text-white"
                    style={{ backgroundColor: resolveBaseColor(item.base ?? '') }}
                  >
                    {item.avatar ?? item.base?.slice(0, 3)?.toUpperCase()}
                  </AvatarFallback>
                </Avatar>
              </button>
              <div className="flex h-[2.5rem] flex-1 items-center sm:h-[2.75rem]">
                <Link
                  to={`/items/${item.id}`}
                  className="line-clamp-2 w-full text-left text-sm font-semibold leading-snug tracking-tight text-foreground transition-colors group-hover/item-card:text-primary sm:text-base"
                >
                  {item.title || item.name}
                </Link>
              </div>
            </div>

            <div className="mt-auto flex flex-col gap-1.5">
              {tags.length > 0 && (
                <div className="flex min-w-0 grid-cols-3 items-center gap-1.5 overflow-hidden py-1.5">
                  {visibleTags.map((tag, i) => {
                    const tagName = getTagName(tag);
                    return (
                      <Badge
                        key={`${tag.type}-${tag.tagIndex ?? i}`}
                        variant="secondary"
                        title={tagName}
                        className={`flex min-w-0 cursor-pointer items-center rounded-md border-none px-2 py-1 text-xs font-normal transition-all duration-200 hover:scale-[1.02] ${resolveTagColor(tag.type ?? 'tag', tag.index ?? tag.tagIndex ?? i)}`}
                        onClick={(e) => handleTagClick(e, tag.type ?? 'tag', tagName)}
                      >
                        <span className="block min-w-0 truncate">{tagName}</span>
                      </Badge>
                    );
                  })}
                </div>
              )}

              {/* Card Footer Divider */}
              <div className="flex items-center justify-between gap-2 border-t pt-1">
                {item.isMatched === true && (
                  <span className="sr-only">{t('items.localFolderMatched')}</span>
                )}
                <div className="flex min-w-0 items-center gap-0.5">
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-7 w-7 shrink-0 text-muted-foreground hover:text-destructive hover:bg-destructive/5"
                    onClick={handleFavi}
                    disabled={faviLoading}
                  >
                    {faviLoading ? (
                      <Loader2 className="h-4 w-4 animate-spin" />
                    ) : (
                      <Heart className={`h-4 w-4 transition-transform duration-200 active:scale-125 ${isFavi ? 'fill-destructive text-destructive' : ''}`} />
                    )}
                  </Button>
                  <div className="group/name flex min-w-0 items-center gap-0.5">
                    {item.name && (
                      <button
                        type="button"
                        className="min-w-0 cursor-pointer truncate text-left text-[11px] font-mono text-muted-foreground transition-colors hover:text-foreground"
                        title={item.name}
                        onClick={handleCopyName}
                      >
                        {item.name}
                      </button>
                    )}
                    {onEdit && (
                      <Button
                        variant="ghost"
                        size="icon"
                        className="h-7 w-7 shrink-0 text-muted-foreground opacity-0 transition-opacity hover:bg-primary/5 hover:text-primary group-hover/name:opacity-100 focus-visible:opacity-100"
                        title={t('action.edit')}
                        aria-label={t('action.edit')}
                        onClick={(e) => {
                          e.preventDefault();
                          e.stopPropagation();
                          if (item.id) onEdit(item.id);
                        }}
                      >
                        <Pencil className="h-4 w-4" />
                      </Button>
                    )}
                  </div>
                </div>
                {item.date && (
                  <div className="text-muted-foreground flex shrink-0 items-center gap-1.5 text-[11px] font-medium">
                    <Calendar className="h-3.5 w-3.5 opacity-70" />
                    <span>{String(item.date).slice(0, 10)}</span>
                  </div>
                )}
              </div>
            </div>
          </div>
        </Card>
      </motion.div>
    </motion.div>
  );
}

// Memoized: the items grid re-renders on favorite toggles / data refreshes, but
// only the card whose `item` reference actually changed needs to re-render.
export const ItemCard = memo(ItemCardComponent);
