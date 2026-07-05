import { PageActions } from '@/components/common/PageActions';
import type { ReactNode } from 'react';

export function PageHeader({
  title,
  description,
  actions,
  icon,
}: {
  title: string;
  description?: string;
  actions?: ReactNode;
  icon?: ReactNode;
}) {
  return (
    <div className="mb-6 flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <h1 className="flex min-w-0 items-center gap-2 text-2xl font-semibold tracking-tight">
          {icon && <span className="shrink-0">{icon}</span>}
          <span className="min-w-0 truncate">{title}</span>
        </h1>
        {description && <p className="text-muted-foreground text-sm">{description}</p>}
      </div>
      {actions && <PageActions>{actions}</PageActions>}
    </div>
  );
}
