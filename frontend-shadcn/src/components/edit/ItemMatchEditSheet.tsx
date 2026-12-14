import { getMatchFolderStats } from '@/api/item-match';
import type { ReferenceItem } from '@/api/item-reference';
import { ReferenceItemPicker } from '@/components/edit/ReferenceItemPicker';
import { Button } from '@/components/ui/button';
import { ClearableInput } from '@/components/ui/clearable-input';
import { Label } from '@/components/ui/label';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { apiErrorMessage } from '@/lib/api-error';
import { formatMatchFolderModifiedAt, matchMetadataForDisplay } from '@/lib/item-match-scan';
import { cn } from '@/lib/utils';
import { useQuery } from '@tanstack/react-query';
import { Loader2, Maximize2, Minimize2, X } from 'lucide-react';
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

export type ItemMatchEditInitialValues = {
  folder: string | null;
  itemId: number | null;
  item: ReferenceItem | null;
  filesInside: number | null;
  modifiedAt: string | null;
};

export type ItemMatchEditValues = { folder: string; itemId: number; item: ReferenceItem | null };

type ItemMatchEditSheetProps = {
  mode: 'scan' | 'existing';
  open: boolean;
  initialValues: ItemMatchEditInitialValues | null;
  busy: boolean;
  disabled?: boolean;
  error: string | null;
  onOpenChange: (open: boolean) => void;
  onSubmit: (values: ItemMatchEditValues) => Promise<void>;
};

type EditDraft = { folder: string; itemId: number | null; item: ReferenceItem | null };
const EMPTY_DRAFT: EditDraft = { folder: '', itemId: null, item: null };

export function ItemMatchEditSheet({ mode, open, initialValues, busy, disabled = false, error, onOpenChange, onSubmit }: ItemMatchEditSheetProps) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const folderId = `${id}-folder`;
  const itemId = `${id}-item`;
  const [draft, setDraft] = useState<EditDraft>(EMPTY_DRAFT);
  const [statsFolder, setStatsFolder] = useState('');
  const [isMaximized, setIsMaximized] = useState(false);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const controlsDisabled = busy || disabled;

  useEffect(() => {
    if (!open) setIsMaximized(false);
  }, [open]);

  useLayoutEffect(() => {
    if (!open || !initialValues) { setDraft(EMPTY_DRAFT); setStatsFolder(''); return; }
    const folder = initialValues.folder ?? '';
    setDraft({ folder, itemId: initialValues.itemId, item: initialValues.item });
    setStatsFolder(folder.trim());
  }, [open, initialValues]);

  useEffect(() => {
    if (!open) return;
    const folder = draft.folder.trim();
    if (folder === initialValues?.folder?.trim()) { setStatsFolder(folder); return; }
    const timer = setTimeout(() => setStatsFolder(folder), 300);
    return () => clearTimeout(timer);
  }, [open, draft.folder, initialValues?.folder]);

  const statsQuery = useQuery({
    queryKey: ['items-match-folder-stats', statsFolder],
    queryFn: () => getMatchFolderStats(statsFolder),
    enabled: open && !!statsFolder && statsFolder === draft.folder.trim(),
  });
  const statsCurrent = statsFolder === draft.folder.trim();
  const stats = statsCurrent && !statsQuery.error ? statsQuery.data : undefined;
  const metadata = matchMetadataForDisplay(draft.folder, initialValues, stats);
  const statsPending = open && !!draft.folder.trim() && (!statsCurrent || statsQuery.isFetching);
  const submitDisabled = controlsDisabled || !draft.itemId || !draft.folder.trim() || (mode === 'scan' && !draft.item);
  const changeOpen = (next: boolean) => { if (!busy) onOpenChange(next); };
  const submit = () => {
    if (submitDisabled || draft.itemId === null) return;
    void onSubmit({ folder: draft.folder.trim(), itemId: draft.itemId, item: draft.item });
  };

  const maximizeLabel = t(isMaximized ? 'common.restore' : 'common.maximize');
  const closeLabel = t('common.close');

  return <Sheet open={open} onOpenChange={changeOpen}>
    <SheetContent
      side="right"
      showCloseButton={false}
      onOpenAutoFocus={() => {
        returnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      }}
      onCloseAutoFocus={(event) => {
        event.preventDefault();
        returnFocusRef.current?.focus();
        returnFocusRef.current = null;
      }}
      className={cn(
        'flex h-[100svh] w-full flex-col gap-0 overflow-hidden border-l border-border/40 bg-background/95 p-0 backdrop-blur-md sm:max-w-2xl',
        isMaximized && '!inset-0 !h-[100svh] !w-screen !max-w-none !border-0 sm:!max-w-none',
      )}
    >
      <div className="absolute right-4 top-4 z-20 flex items-center gap-0.5 rounded-md border border-border/50 bg-background/80 p-0.5 shadow-sm shadow-black/5 backdrop-blur-md dark:bg-zinc-950/70">
        <button
          type="button"
          aria-label={maximizeLabel}
          title={maximizeLabel}
          onClick={() => setIsMaximized((current) => !current)}
          className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          {isMaximized ? <Minimize2 className="size-3.5" /> : <Maximize2 className="size-3.5" />}
        </button>
        <button
          type="button"
          aria-label={closeLabel}
          title={closeLabel}
          disabled={busy}
          onClick={() => changeOpen(false)}
          className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50"
        >
          <X className="size-3.5" />
        </button>
      </div>
      <SheetHeader className="shrink-0 space-y-1 border-b border-border/40 bg-zinc-50/50 px-6 py-5 pr-24 text-left dark:bg-zinc-900/10">
        <SheetTitle className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-50">
          {t(mode === 'scan' ? 'matchSettings.selectItemTitle' : 'matchSettings.editTitle')}
        </SheetTitle>
        <SheetDescription className="text-xs text-muted-foreground">
          {t(mode === 'scan' ? 'matchSettings.selectItemHint' : 'matchSettings.editHint')}
        </SheetDescription>
      </SheetHeader>
      <div className="min-h-0 min-w-0 flex-1 space-y-6 overflow-y-auto px-6 py-6">
        <div className="min-w-0 space-y-2">
          <Label htmlFor={mode === 'existing' ? folderId : undefined}>{t('matchSettings.folder')}</Label>
          {mode === 'scan' ? <p className="break-all text-sm">{draft.folder}</p> : <ClearableInput id={folderId} className="min-w-0" value={draft.folder}
            onChange={(event) => setDraft((current) => ({ ...current, folder: event.target.value }))} clearLabel={t('common.clear')} disabled={controlsDisabled} />}
        </div>
        <div className="min-w-0 space-y-2">
          <Label htmlFor={itemId}>{t('matchSettings.item')}</Label>
          <ReferenceItemPicker id={itemId} value={draft.itemId} currentItemId={0} active={open} disabled={controlsDisabled}
            onValueChange={(value) => setDraft((current) => ({ ...current, itemId: value, item: current.item?.id === value ? current.item : null }))}
            onItemChange={(item) => setDraft((current) => ({ ...current, item, itemId: item?.id ?? null }))} />
        </div>
        {statsPending ? <Loader2 role="status" aria-label={t('common.loading')} className="size-4 animate-spin" /> : <div className="space-y-1 text-sm text-muted-foreground">
          <p>{t('matchSettings.filesInside')}: {metadata.filesInside ?? '—'}</p>
          <p>{t('matchSettings.folderModifiedAt', { time: formatMatchFolderModifiedAt(metadata.modifiedAt, i18n.language) })}</p>
        </div>}
        {stats?.warnings.map((warning) => <p key={warning.path} role="alert" className="break-all text-xs text-amber-600 dark:text-amber-400">{t('matchSettings.statsUnavailable', { path: warning.path })}</p>)}
        {statsCurrent && statsQuery.error && <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-destructive">
          <span className="min-w-0 break-all">{apiErrorMessage(t, statsQuery.error.message, 'toast.operationFailed')}</span>
          <Button variant="outline" size="sm" disabled={controlsDisabled} onClick={() => { void statsQuery.refetch(); }}>{t('common.retry')}</Button>
        </div>}
        {error && <p role="alert" className="break-all text-sm text-destructive">{error}</p>}
      </div>
      <div className="flex shrink-0 flex-wrap justify-end gap-2.5 border-t border-border/40 bg-zinc-50/50 px-6 py-4 dark:bg-zinc-900/10">
        <Button variant="outline" disabled={busy} onClick={() => changeOpen(false)}>{t('common.cancel')}</Button>
        <Button disabled={submitDisabled} onClick={submit}>{t(mode === 'scan' ? 'matchSettings.saveScanCandidate' : 'matchSettings.saveRecord')}</Button>
      </div>
    </SheetContent>
  </Sheet>;
}
