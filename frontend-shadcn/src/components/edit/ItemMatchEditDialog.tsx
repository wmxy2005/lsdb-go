import { getMatchFolderStats } from '@/api/item-match';
import type { ReferenceItem } from '@/api/item-reference';
import { ReferenceItemPicker } from '@/components/edit/ReferenceItemPicker';
import { Button } from '@/components/ui/button';
import { ClearableInput } from '@/components/ui/clearable-input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { apiErrorMessage } from '@/lib/api-error';
import { formatMatchFolderModifiedAt, matchMetadataForDisplay } from '@/lib/item-match-scan';
import { useQuery } from '@tanstack/react-query';
import { Loader2 } from 'lucide-react';
import { useEffect, useId, useLayoutEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

export type ItemMatchEditInitialValues = {
  folder: string | null;
  itemId: number | null;
  item: ReferenceItem | null;
  filesInside: number | null;
  modifiedAt: string | null;
};

export type ItemMatchEditValues = { folder: string; itemId: number; item: ReferenceItem | null };

type ItemMatchEditDialogProps = {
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

export function ItemMatchEditDialog({ mode, open, initialValues, busy, disabled = false, error, onOpenChange, onSubmit }: ItemMatchEditDialogProps) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const folderId = `${id}-folder`;
  const itemId = `${id}-item`;
  const [draft, setDraft] = useState<EditDraft>(EMPTY_DRAFT);
  const [statsFolder, setStatsFolder] = useState('');
  const controlsDisabled = busy || disabled;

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

  return <Dialog open={open} onOpenChange={changeOpen}>
    <DialogContent className="grid-cols-1 w-[calc(100vw-2rem)] max-h-[calc(100svh-2rem)] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{t(mode === 'scan' ? 'matchSettings.selectItemTitle' : 'matchSettings.editTitle')}</DialogTitle>
        <DialogDescription>{t(mode === 'scan' ? 'matchSettings.selectItemHint' : 'matchSettings.editHint')}</DialogDescription>
      </DialogHeader>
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
      {statsCurrent && statsQuery.error && <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
        <span>{apiErrorMessage(t, statsQuery.error.message, 'toast.operationFailed')}</span>
        <Button variant="outline" size="sm" disabled={controlsDisabled} onClick={() => { void statsQuery.refetch(); }}>{t('common.retry')}</Button>
      </div>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="outline" disabled={busy} onClick={() => changeOpen(false)}>{t('common.cancel')}</Button>
        <Button disabled={submitDisabled} onClick={submit}>{t(mode === 'scan' ? 'matchSettings.saveScanCandidate' : 'matchSettings.saveRecord')}</Button>
      </div>
    </DialogContent>
  </Dialog>;
}
