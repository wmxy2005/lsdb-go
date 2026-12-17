import type { ReferenceItem } from '@/api/item-reference';
import { getBaseLabel } from '@/components/item-display-utils';
import { badgeVariants } from '@/components/ui/badge';
import { CopyableBadge } from '@/components/CopyableBadge';
import { Skeleton } from '@/components/ui/skeleton';
import { resolveTagColor, resolveUrl } from '@/lib/resource-url';
import { cn } from '@/lib/utils';
import { Image as ImageIcon } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';

function ReferenceCover({ src }: { src?: string }) {
  const { t } = useTranslation();
  const imgRef = useRef<HTMLImageElement>(null);
  const [isLoading, setIsLoading] = useState(Boolean(src));
  const [isError, setIsError] = useState(false);

  useLayoutEffect(() => {
    setIsError(false);
    if (!src) {
      setIsLoading(false);
      return;
    }
    const img = imgRef.current;
    if (!img) {
      setIsLoading(true);
      return;
    }
    if (img.complete) {
      setIsLoading(false);
      setIsError(img.naturalWidth === 0);
    } else {
      setIsLoading(true);
    }
  }, [src]);

  if (!src) {
    return (
      <span className="relative flex h-16 w-24 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-border/50 bg-muted/50 text-muted-foreground/50">
        <ImageIcon className="size-5" aria-hidden="true" />
      </span>
    );
  }

  if (isError) {
    return (
      <span className="relative flex h-16 w-24 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-border/50 bg-zinc-100 px-1 text-center text-[10px] font-medium leading-tight text-zinc-400 dark:bg-zinc-900 dark:text-zinc-500">
        {t('common.loadFailed')}
      </span>
    );
  }

  return (
    <span className="relative block h-16 w-24 shrink-0 overflow-hidden rounded-lg border border-border/50 bg-muted">
      {isLoading && (
        <span
          aria-hidden="true"
          className="thumbnail__skeleton bg-accent animate-pulse absolute inset-0 block"
        />
      )}
      <img
        ref={imgRef}
        src={src}
        alt=""
        loading="lazy"
        width={96}
        height={64}
        className={cn(
          'absolute inset-0 size-full object-cover',
          isLoading && 'opacity-0',
        )}
        onLoad={() => {
          setIsLoading(false);
          setIsError(false);
        }}
        onError={() => {
          setIsLoading(false);
          setIsError(true);
        }}
      />
    </span>
  );
}

export function ReferenceItemSummarySkeleton({
  className,
  interactive = true,
}: {
  className?: string;
  interactive?: boolean;
}) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        'grid grid-cols-[96px_minmax(0,1fr)] items-start gap-x-3 gap-y-1 py-1',
        interactive ? 'min-w-[220px] max-w-80' : 'w-full min-w-0',
        className,
      )}
    >
      <Skeleton className="thumbnail__skeleton relative h-16 w-24 shrink-0 rounded-lg" />
      <div className="min-w-0 space-y-1.5">
        <Skeleton className="h-4 w-11/12 rounded" />
        <Skeleton className="h-4 w-2/3 rounded" />
        <Skeleton className="h-5 w-24 rounded-md" />
      </div>
      <div className="col-span-2 flex items-center gap-1">
        <Skeleton className="h-5 w-10 rounded" />
        <Skeleton className="h-5 w-12 rounded" />
        <Skeleton className="h-5 w-16 rounded" />
      </div>
    </div>
  );
}

type ReferenceItemSummaryProps = {
  item: ReferenceItem | null;
  id: number;
  className?: string;
  fullText?: boolean;
} & ({
  interactive?: true;
  onNavigate: () => void;
  onCopy: (name: string) => Promise<void>;
} | {
  interactive: false;
  onNavigate?: never;
  onCopy?: never;
});

export function ReferenceItemSummary({ item, id, className, fullText = false, interactive = true, onNavigate, onCopy }: ReferenceItemSummaryProps) {
  const { t } = useTranslation();
  const title = item?.title?.trim() || item?.name?.trim() || `#${id}`;
  const base = item?.base?.trim();
  const category = item?.category?.trim();
  const baseLabel = getBaseLabel(base);
  const thumbnail = item?.thumbnail?.trim()
    ? resolveUrl(item.base ?? '', item.category ?? '', item.subcategory ?? '', item.name ?? '', item.thumbnail)
    : undefined;
  const cover = <ReferenceCover key={thumbnail ?? 'no-thumbnail'} src={thumbnail} />;
  const Container = interactive ? 'div' : 'span';
  const titleClassName = cn('rounded-sm text-sm font-semibold leading-5 break-words [overflow-wrap:anywhere] text-foreground',
    fullText ? 'block whitespace-normal' : 'line-clamp-2',
    interactive && 'transition-colors hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50');
  const nameClassName = cn('inline-flex min-w-0 max-w-full items-center rounded-md bg-primary px-2 py-0.5 text-left text-[11px] leading-4 text-primary-foreground',
    interactive && 'cursor-pointer transition-colors hover:bg-primary/90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50');
  const badgeClassName = cn(badgeVariants({ variant: 'secondary' }), 'min-w-0 max-w-full rounded px-1.5 py-0.5 text-[10px] font-medium leading-4');
  const textClassName = fullText ? 'whitespace-normal break-words [overflow-wrap:anywhere]' : 'truncate';
  const renderTag = (text: string, type: string, index = 0) => {
    const className = cn(badgeClassName, resolveTagColor(type, index));
    const content = <span className={textClassName}>{text}</span>;
    return interactive ? (
      <CopyableBadge key={`${type}-${text}`} copyText={text} title={text} variant="secondary" className={className}>
        {content}
      </CopyableBadge>
    ) : <span key={`${type}-${text}`} title={text} className={className}>{content}</span>;
  };

  return (
    <Container className={cn('grid grid-cols-[96px_minmax(0,1fr)] items-start gap-x-3 gap-y-1 py-1', interactive && !fullText ? 'min-w-[220px] max-w-80' : 'w-full min-w-0', className)}>
      {item && interactive ? <Link to={`/items/${id}`} onClick={onNavigate} title={title} aria-label={`${title} (#${id})`}
        className="shrink-0 rounded-lg transition-opacity hover:opacity-85 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50">{cover}</Link> : cover}
      <span className="block min-w-0 space-y-1.5">
        {item ? <>
          {interactive ? <Link to={`/items/${id}`} onClick={onNavigate} title={title} className={titleClassName}>{title}</Link>
            : <span title={title} className={titleClassName}>{title}</span>}
          <span className="flex min-w-0 items-center gap-1.5">
            {item.name && (interactive ? <button type="button" title={item.name} aria-label={`${t('common.clickToCopy')}: ${item.name}`}
              className={nameClassName}
              onClick={(event) => { event.stopPropagation(); void onCopy?.(item.name); }}>
              <span className={cn('min-w-0 font-mono font-bold', textClassName)}>{item.name}</span>
            </button> : <span title={item.name} className={nameClassName}>
              <span className={cn('min-w-0 font-mono font-bold', textClassName)}>{item.name}</span>
            </span>)}
          </span>
        </> : <>
          <span className="block text-xs leading-5 text-amber-700 dark:text-amber-400">{t('referenceSettings.missingItem')}</span>
        </>}
      </span>
      <span className="col-span-2 flex min-w-0 flex-wrap items-center gap-1">
        <span className="shrink-0 rounded bg-blue-100 px-1.5 py-0.5 font-mono text-[10px] leading-4 text-blue-800 dark:bg-blue-900/30 dark:text-blue-300">#{id}</span>
        {base && renderTag(baseLabel, 'base')}
        {category && renderTag(category, 'category')}
        {item?.tags?.slice(0, 1).map((tag, index) => renderTag(tag, 'tag', index))}
      </span>
    </Container>
  );
}
