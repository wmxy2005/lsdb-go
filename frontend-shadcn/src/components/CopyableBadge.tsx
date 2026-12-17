import { badgeVariants } from '@/components/ui/badge';
import { copyToClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import type { VariantProps } from 'class-variance-authority';
import { Copy } from 'lucide-react';
import type { ComponentPropsWithoutRef } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

type CopyableBadgeProps = ComponentPropsWithoutRef<'span'> & VariantProps<typeof badgeVariants> & {
  copyText: string;
  contentClassName?: string;
};

export function CopyableBadge({ copyText, variant, className, contentClassName, children, ...props }: CopyableBadgeProps) {
  const { t } = useTranslation();

  return (
    <span className={cn(badgeVariants({ variant }), 'copyable-badge min-w-0 max-w-full', className)} {...props}>
      <span className={cn('copyable-badge__content', contentClassName)}>{children}</span>
      {copyText && (
        <button
          type="button"
          className="copyable-badge__copy rounded-sm hover:bg-foreground/10"
          title={t('common.clickToCopy')}
          aria-label={`${t('common.clickToCopy')}: ${copyText}`}
          onClick={async (event) => {
            event.preventDefault();
            event.stopPropagation();
            if (await copyToClipboard(copyText)) toast.success(t('toast.copied'));
            else toast.error(t('toast.operationFailed'));
          }}
        >
          <Copy className="size-3 shrink-0" aria-hidden="true" />
        </button>
      )}
    </span>
  );
}
