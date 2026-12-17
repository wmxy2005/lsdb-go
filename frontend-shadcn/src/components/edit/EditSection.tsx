import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { cn } from '@/lib/utils';
import type { ReactNode } from 'react';

export function EditSection({
  title,
  action,
  compact = false,
  children,
}: {
  title: string;
  action?: ReactNode;
  compact?: boolean;
  children: ReactNode;
}) {
  return (
    <Card className={cn(
      'gap-0 border-border/40 bg-card/40 p-0 shadow-sm backdrop-blur-sm rounded-xl overflow-hidden',
      compact && 'min-w-0 bg-card/20 shadow-none',
    )}>
      <CardHeader className={cn(
        'pb-3 pt-4 px-5 border-b border-border/30 bg-zinc-50/30 dark:bg-zinc-900/10',
        compact && 'px-4 py-2.5 bg-muted/20 dark:bg-muted/10',
      )}>
        <div className="flex items-center justify-between gap-3">
          <CardTitle className="text-xs font-semibold text-zinc-500 dark:text-zinc-400 uppercase tracking-wider">
            {title}
          </CardTitle>
          {action ? <div className="shrink-0">{action}</div> : null}
        </div>
      </CardHeader>
      <CardContent className={cn('space-y-4 p-5', compact && 'space-y-3 p-4')}>{children}</CardContent>
    </Card>
  );
}
