import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { buildPaginationItems } from '@/lib/pagination';
import { cn } from '@/lib/utils';
import {
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
} from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

interface ItemsPaginationProps {
  page: number;
  pageSize: number;
  totalPages: number;
  onPageChange: (page: number) => void;
  onPageSizeChange: (pageSize: number) => void;
  pageSizeOptions?: number[];
}

const DEFAULT_PAGE_SIZE_OPTIONS = [10, 20, 50, 100];

const navButtonClass =
  'h-9 cursor-pointer rounded-lg border-border/60 hover:bg-zinc-100 dark:hover:bg-zinc-800/60 shadow-none text-xs font-medium';

const pageButtonClass =
  'h-9 min-w-9 cursor-pointer rounded-lg shadow-none text-xs font-medium px-2.5';

export function ItemsPagination({
  page,
  pageSize,
  totalPages,
  onPageChange,
  onPageSizeChange,
  pageSizeOptions = DEFAULT_PAGE_SIZE_OPTIONS,
}: ItemsPaginationProps) {
  const { t } = useTranslation();
  const pageItems = useMemo(
    () => buildPaginationItems(page, totalPages),
    [page, totalPages],
  );

  const isFirstPage = page <= 1;
  const isLastPage = page >= totalPages;

  const renderPageSizeSelect = () => (
    <div className="flex items-center gap-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">
      <span>{t('items.pagination.pageSize')}</span>
      <Select value={String(pageSize)} onValueChange={(value) => onPageSizeChange(Number(value))}>
        <SelectTrigger className="h-9 w-[112px] rounded-lg border-border/60 bg-background/60 text-xs shadow-none">
          <SelectValue />
        </SelectTrigger>
        <SelectContent className="rounded-lg border-border/40">
          {pageSizeOptions.map((size) => (
            <SelectItem key={size} value={String(size)} className="text-xs rounded-md">
              {t('items.pagination.pageSizeOption', { size })}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );

  return (
    <div className="flex flex-col items-center justify-center gap-4 border-t border-border/40 pt-6">
      {/* Narrow: prev + page info + next */}
      <div className="flex md:hidden flex-col items-center justify-center gap-3">
        <div className="flex items-center justify-center gap-4">
          <Button
            variant="outline"
            size="sm"
            className={navButtonClass}
            disabled={isFirstPage}
            onClick={() => onPageChange(page - 1)}
          >
            <ChevronLeft className="mr-1 size-4" />
            {t('items.pagination.prev')}
          </Button>
          <span className="text-zinc-500 dark:text-zinc-400 text-xs font-semibold">
            {t('items.pagination.pageInfo', { page, totalPages })}
          </span>
          <Button
            variant="outline"
            size="sm"
            className={navButtonClass}
            disabled={isLastPage}
            onClick={() => onPageChange(page + 1)}
          >
            {t('items.pagination.next')}
            <ChevronRight className="ml-1 size-4" />
          </Button>
        </div>
        {renderPageSizeSelect()}
      </div>

      {/* Wide: prev + [first + pages + last] + next */}
      <div className="hidden md:flex items-center gap-4">
        <Button
          variant="outline"
          size="sm"
          className={navButtonClass}
          disabled={isFirstPage}
          onClick={() => onPageChange(page - 1)}
        >
          <ChevronLeft className="mr-1 size-4" />
          {t('items.pagination.prev')}
        </Button>

        <div className="flex items-center gap-1">
          <Button
            variant="outline"
            size="sm"
            className={navButtonClass}
            disabled={isFirstPage}
            aria-label={t('items.pagination.first')}
            onClick={() => onPageChange(1)}
          >
            <ChevronsLeft className="mr-1 size-4" />
            {t('items.pagination.first')}
          </Button>

          {pageItems.map((item, index) =>
            item.type === 'ellipsis' ? (
              <span
                key={`ellipsis-${index}`}
                className="px-1 text-xs font-medium text-zinc-400 dark:text-zinc-500"
                aria-hidden
              >
                …
              </span>
            ) : (
              <Button
                key={item.value}
                variant={item.value === page ? 'default' : 'outline'}
                size="sm"
                className={cn(
                  pageButtonClass,
                  item.value !== page &&
                    'border-border/60 hover:bg-zinc-100 dark:hover:bg-zinc-800/60',
                )}
                aria-label={t('items.pagination.gotoPage', { page: item.value })}
                aria-current={item.value === page ? 'page' : undefined}
                onClick={() => onPageChange(item.value)}
              >
                {item.value}
              </Button>
            ),
          )}

          <Button
            variant="outline"
            size="sm"
            className={navButtonClass}
            disabled={isLastPage}
            aria-label={t('items.pagination.last')}
            onClick={() => onPageChange(totalPages)}
          >
            {t('items.pagination.last')}
            <ChevronsRight className="ml-1 size-4" />
          </Button>
        </div>

        <Button
          variant="outline"
          size="sm"
          className={navButtonClass}
          disabled={isLastPage}
          onClick={() => onPageChange(page + 1)}
        >
          {t('items.pagination.next')}
          <ChevronRight className="ml-1 size-4" />
        </Button>

        {renderPageSizeSelect()}
      </div>
    </div>
  );
}
