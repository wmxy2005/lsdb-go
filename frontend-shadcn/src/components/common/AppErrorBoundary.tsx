import { Button } from '@/components/ui/button';
import i18n from '@/i18n';
import { ShieldAlert } from 'lucide-react';
import { Component, type ErrorInfo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useRouteError } from 'react-router-dom';

function isChunkLoadError(error: unknown): boolean {
  const message =
    error instanceof Error
      ? `${error.name} ${error.message}`
      : typeof error === 'string'
        ? error
        : '';
  return /ChunkLoadError|Loading chunk|Failed to fetch dynamically imported module|Importing a module script failed/i.test(
    message,
  );
}

function ErrorFallbackView({
  error,
  onReset,
}: {
  error: unknown;
  onReset?: () => void;
}) {
  const { t } = useTranslation();
  const isChunk = isChunkLoadError(error);

  return (
    <div className="flex min-h-[50vh] flex-col items-center justify-center gap-4 px-6 py-16 text-center">
      <ShieldAlert className="size-12 text-destructive" aria-hidden="true" />
      <h2 className="text-lg font-semibold tracking-tight">
        {t('common.error.unexpectedTitle')}
      </h2>
      <p className="max-w-md text-sm text-muted-foreground">
        {isChunk
          ? t('common.error.chunkDescription')
          : t('common.error.unexpectedDescription')}
      </p>
      <div className="flex flex-wrap items-center justify-center gap-2">
        <Button type="button" onClick={() => window.location.reload()}>
          {t('common.reload')}
        </Button>
        {onReset && !isChunk ? (
          <Button type="button" variant="outline" onClick={onReset}>
            {t('common.retry')}
          </Button>
        ) : (
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              window.location.assign('/items');
            }}
          >
            {t('common.backHome')}
          </Button>
        )}
      </div>
    </div>
  );
}

type AppErrorBoundaryProps = {
  children: ReactNode;
  resetKey?: string;
};

type AppErrorBoundaryState = {
  error: unknown;
};

export class AppErrorBoundary extends Component<
  AppErrorBoundaryProps,
  AppErrorBoundaryState
> {
  state: AppErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: unknown): AppErrorBoundaryState {
    return { error };
  }

  componentDidUpdate(prevProps: AppErrorBoundaryProps) {
    if (this.state.error !== null && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ error: null });
    }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('[AppErrorBoundary]', error, info.componentStack);
  }

  render() {
    if (this.state.error !== null) {
      return (
        <ErrorFallbackView
          error={this.state.error}
          onReset={() => this.setState({ error: null })}
        />
      );
    }
    return this.props.children;
  }
}

export function RouteErrorFallback() {
  const error = useRouteError();
  // Ensure translations work even if thrown before child hooks mount.
  void i18n;
  return <ErrorFallbackView error={error} />;
}
