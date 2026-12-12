import { Badge } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import { FolderCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export function LocalFolderMatchBadge({
  isMatched,
  compact = false,
  className,
}: {
  isMatched?: boolean;
  compact?: boolean;
  className?: string;
}) {
  const { t } = useTranslation();
  if (isMatched !== true) return null;

  const label = t('items.localFolderMatched');

  return (
    <Badge
      variant="default"
      title={label}
      aria-label={label}
      className={cn(
        'shrink-0 gap-1 whitespace-nowrap rounded-md px-2 py-0.5 text-xs font-medium',
        className,
      )}
    >
      <FolderCheck className="size-3.5 shrink-0" aria-hidden="true" />
      <span>{compact ? t('items.matched') : label}</span>
    </Badge>
  );
}
