import type { ItemInfo } from '@/api/types';
import { faviItem } from '@/api/items';
import { getBaseLabel, getDisplayTags, getTagName } from '@/components/item-display-utils';
import { LocalFolderMatchBadge } from '@/components/LocalFolderMatchBadge';
import { Avatar, AvatarFallback } from '@/components/ui/avatar';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { resolveBaseColor, resolveTagColor, resolveTagUrl } from '@/lib/resource-url';
import { motion } from 'framer-motion';
import { Calendar, Heart, Loader2, Pencil } from 'lucide-react';
import { memo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

function ItemListRowComponent({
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

  const tags = getDisplayTags(item);
  const mobileTags = tags.slice(0, 3);
  const wideTags = tags.slice(0, 6);
  const baseLabel = getBaseLabel(item.base);
  const title = item.title || item.name || '-';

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

  const renderTags = (tagItems: typeof tags) =>
    tagItems.map((tag, i) => {
      const tagName = getTagName(tag);
      return (
        <Badge
          key={`${tag.type}-${tag.tagIndex ?? tag.index ?? i}-${tagName}`}
          variant="secondary"
          title={tagName}
          className={`max-w-full cursor-pointer rounded-md border-none px-2 py-0.5 text-[11px] font-normal transition-all duration-200 hover:scale-[1.02] ${resolveTagColor(tag.type ?? 'tag', tag.index ?? tag.tagIndex ?? i)}`}
          onClick={(e) => handleTagClick(e, tag.type ?? 'tag', tagName)}
        >
          <span className="block min-w-0 truncate">{tagName}</span>
        </Badge>
      );
    });

  return (
    <motion.div
      initial={animateEntry ? { opacity: 0, y: 8 } : false}
      animate={{ opacity: 1, y: 0 }}
      transition={{ delay: Math.min(index * 0.02, 0.2), ease: 'easeOut' }}
      whileHover={{ y: -1 }}
      className="min-w-0"
    >
      <Card className="group gap-0 overflow-hidden border-border bg-card/90 px-3 py-3 shadow-sm transition-all duration-200 hover:border-border/85 hover:shadow-md sm:px-4">
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex min-w-0 items-center gap-3">
            <button
              type="button"
              className="shrink-0 cursor-pointer rounded-full transition-transform duration-200 hover:scale-105"
              title={baseLabel}
              onClick={handleAvatarClick}
            >
              <Avatar className="h-9 w-9 ring-2 ring-background shadow-sm">
                <AvatarFallback
                  className="text-[10px] font-semibold text-white"
                  style={{ backgroundColor: resolveBaseColor(item.base ?? '') }}
                >
                  {item.avatar ?? item.base?.slice(0, 3)?.toUpperCase()}
                </AvatarFallback>
              </Avatar>
            </button>

            <Link
              to={`/items/${item.id}`}
              className="line-clamp-2 min-w-0 flex-1 text-left text-sm font-semibold leading-snug tracking-tight text-foreground transition-colors group-hover:text-primary sm:text-base"
            >
              {title}
            </Link>
          </div>

          {mobileTags.length > 0 && (
            <div className="flex min-w-0 flex-wrap items-center gap-1.5 py-0.5 md:hidden">{renderTags(mobileTags)}</div>
          )}

          <div className="flex items-center justify-between gap-4 pt-1">
            <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
              {item.date && (
                <div className="flex shrink-0 items-center gap-1.5 font-medium">
                  <Calendar className="h-3.5 w-3.5 opacity-70" />
                  <span>{String(item.date).slice(0, 10)}</span>
                </div>
              )}
              {item.date && item.name && (
                <span aria-hidden="true" className="text-zinc-300 dark:text-zinc-700">
                  |
                </span>
              )}
              {(item.name || onEdit) && (
                <span className="group/name flex min-w-0 items-center gap-0.5">
                  {item.name && (
                    <button
                      type="button"
                      className="min-w-0 max-w-[8rem] cursor-pointer truncate text-left font-mono transition-colors hover:text-foreground sm:max-w-[10rem] lg:max-w-[13rem]"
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
                      className="h-6 w-6 shrink-0 text-muted-foreground opacity-0 transition-opacity hover:bg-primary/5 hover:text-primary group-hover/name:opacity-100 focus-visible:opacity-100"
                      title={t('action.edit')}
                      aria-label={t('action.edit')}
                      onClick={(e) => {
                        e.preventDefault();
                        e.stopPropagation();
                        if (item.id) onEdit(item.id);
                      }}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                  )}
                </span>
              )}
              <LocalFolderMatchBadge isMatched={item.isMatched} compact className="text-[11px]" />
              {wideTags.length > 0 && (
                <div className="hidden min-w-0 flex-wrap items-center gap-1.5 md:flex">{renderTags(wideTags)}</div>
              )}
            </div>
            <Button
              variant="ghost"
              size="icon"
              className="h-7 w-7 shrink-0 text-muted-foreground hover:bg-destructive/5 hover:text-destructive"
              onClick={handleFavi}
              disabled={!item.id || faviLoading}
            >
              {faviLoading ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Heart className={`h-4 w-4 transition-transform duration-200 active:scale-125 ${isFavi ? 'fill-destructive text-destructive' : ''}`} />
              )}
            </Button>
          </div>
        </div>
      </Card>
    </motion.div>
  );
}

export const ItemListRow = memo(ItemListRowComponent);
