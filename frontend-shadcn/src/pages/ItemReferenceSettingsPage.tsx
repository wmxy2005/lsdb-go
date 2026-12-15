import { createReferenceRecord, deleteReferenceRecord, deleteReferenceRecords, getReferenceRecords, updateReferenceRecord, type ReferenceRecord } from '@/api/item-reference';
import { PageHeader } from '@/components/common/PageHeader';
import { ItemsPagination } from '@/components/ItemsPagination';
import { ReferenceItemPicker } from '@/components/edit/ReferenceItemPicker';
import { ReferenceItemSummary, ReferenceItemSummarySkeleton } from '@/components/ReferenceItemSummary';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ClearableInput } from '@/components/ui/clearable-input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useItemReferencePageScroll } from '@/hooks/use-item-reference-page-scroll';
import { apiErrorMessage } from '@/lib/api-error';
import { copyToClipboard } from '@/lib/clipboard';
import { invalidateItemReferenceData } from '@/lib/item-reference-cache';
import { ITEM_REFERENCE_PATH, ITEM_REFERENCE_PAGE_SIZES, buildItemReferenceSearch, itemReferenceViewParsers, parseItemReferenceSearch, type ItemReferenceView } from '@/lib/item-reference-page-state';
import { cn } from '@/lib/utils';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link2, Loader2, Maximize2, Minimize2, Pencil, Plus, RefreshCw, Trash2, X } from 'lucide-react';
import { useQueryStates } from 'nuqs';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

const ROW_ACTION_CLASS = 'opacity-0 pointer-events-none transition-opacity group-hover/reference-row:opacity-100 group-hover/reference-row:pointer-events-auto group-focus-within/reference-row:opacity-100 group-focus-within/reference-row:pointer-events-auto [@media(hover:none)]:opacity-100 [@media(hover:none)]:pointer-events-auto';

function ReferenceRecordRowSkeleton({ batchMode }: { batchMode: boolean }) {
  return (
    <TableRow aria-hidden="true">
      {batchMode && <TableCell><Skeleton className="size-4 rounded" /></TableCell>}
      <TableCell><Skeleton className="h-3.5 w-6 rounded" /></TableCell>
      <TableCell><ReferenceItemSummarySkeleton /></TableCell>
      <TableCell><ReferenceItemSummarySkeleton /></TableCell>
      {!batchMode && (
        <TableCell>
          <div className="flex gap-1">
            <Skeleton className="size-8 rounded-md" />
            <Skeleton className="size-8 rounded-md" />
          </div>
        </TableCell>
      )}
    </TableRow>
  );
}

export default function ItemReferenceSettingsPage() {
  const { t } = useTranslation();
  usePageTitle(t('referenceSettings.title'));
  const queryClient = useQueryClient();
  const location = useLocation();
  const navigate = useNavigate();
  const [params] = useQueryStates(itemReferenceViewParsers, { history: 'push' });
  const view = useMemo(() => {
    const routerView = parseItemReferenceSearch(location.search);
    const queryView = { ...params, keyword: params.keyword.trim() };
    return buildItemReferenceSearch(queryView) === buildItemReferenceSearch(routerView) ? queryView : routerView;
  }, [params, location.search]);
  const { page, pageSize, keyword: search } = view;
  const updateView = useCallback((updates: Partial<ItemReferenceView>, replace = false) => {
    if (window.location.pathname !== ITEM_REFERENCE_PATH) return;
    const nextSearch = buildItemReferenceSearch({ ...parseItemReferenceSearch(window.location.search), ...updates });
    if (nextSearch !== window.location.search) navigate({ pathname: ITEM_REFERENCE_PATH, search: nextSearch }, { replace });
  }, [navigate]);
  useLayoutEffect(() => {
    const canonical = buildItemReferenceSearch(parseItemReferenceSearch(location.search));
    if (window.location.pathname === ITEM_REFERENCE_PATH && window.location.search === location.search && canonical !== location.search) {
      navigate({ pathname: ITEM_REFERENCE_PATH, search: canonical }, { replace: true });
    }
  }, [location.search, navigate]);

  const [keyword, setKeyword] = useState(search);
  const searchTimer = useRef<ReturnType<typeof setTimeout>>();
  useLayoutEffect(() => {
    clearTimeout(searchTimer.current);
    setKeyword(search);
    return () => clearTimeout(searchTimer.current);
  }, [search, location.key]);
  const changeKeyword = (value: string) => {
    clearBatchSelection();
    setKeyword(value);
    clearTimeout(searchTimer.current);
    searchTimer.current = setTimeout(() => {
      if (window.location.pathname === ITEM_REFERENCE_PATH && (window.history.state?.key ?? 'default') === location.key) {
        updateView({ keyword: value.trim(), page: 1 }, true);
      }
    }, 300);
  };
  const recordsQuery = useQuery({
    queryKey: ['items-reference', search, page, pageSize],
    queryFn: ({ signal }) => getReferenceRecords(search, page, pageSize, signal),
    placeholderData: (previous, query) => query?.queryKey[1] === search ? previous : undefined,
  });
  useEffect(() => {
    if (!recordsQuery.data || recordsQuery.isFetching || recordsQuery.error) return;
    const lastPage = Math.max(1, Math.ceil(recordsQuery.data.total / pageSize));
    if (page > lastPage) updateView({ page: lastPage }, true);
  }, [recordsQuery.data, recordsQuery.isFetching, recordsQuery.error, page, pageSize, updateView]);
  const contentRef = useRef<HTMLDivElement>(null);
  const captureScroll = useItemReferencePageScroll(location, JSON.stringify([search, page, pageSize]), !recordsQuery.isPending && !recordsQuery.isFetching, contentRef);

  const [editOpen, setEditOpen] = useState(false);
  const [isMaximized, setIsMaximized] = useState(false);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const [editing, setEditing] = useState<ReferenceRecord | null>(null);
  const [sourceId, setSourceId] = useState<number | null>(null);
  const [referenceId, setReferenceId] = useState<number | null>(null);
  const [deleting, setDeleting] = useState<ReferenceRecord | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!editOpen) setIsMaximized(false);
  }, [editOpen]);
  const changeEditOpen = (open: boolean) => { if (!busy) setEditOpen(open); };
  const [mutationError, setMutationError] = useState<string | null>(null);
  const [batchMode, setBatchMode] = useState(false);
  const [selected, setSelected] = useState<Map<number, ReferenceRecord>>(() => new Map());
  const [batchDeleting, setBatchDeleting] = useState<ReferenceRecord[] | null>(null);
  const allCheckboxRef = useRef<HTMLInputElement>(null);
  const pageRecords = recordsQuery.data?.list ?? [];
  const recordsLoading = recordsQuery.isPending || recordsQuery.isFetching;
  const pageSelectedCount = pageRecords.filter((record) => selected.has(record.item_id)).length;
  const allPageSelected = pageRecords.length > 0 && pageSelectedCount === pageRecords.length;
  const selectionDisabled = busy || recordsQuery.isFetching || !!recordsQuery.error || keyword.trim() !== search;
  useEffect(() => {
    if (allCheckboxRef.current) allCheckboxRef.current.indeterminate = pageSelectedCount > 0 && !allPageSelected;
  }, [batchMode, pageSelectedCount, allPageSelected]);
  useLayoutEffect(() => {
    setSelected(new Map());
    setBatchDeleting(null);
  }, [search]);
  const clearBatchSelection = () => {
    setSelected(new Map());
    setBatchDeleting(null);
    setMutationError(null);
  };
  const exitBatchMode = () => {
    clearBatchSelection();
    setBatchMode(false);
  };
  const selectRecord = (record: ReferenceRecord, checked: boolean) => {
    setSelected((current) => {
      const next = new Map(current);
      if (checked) next.set(record.item_id, record);
      else next.delete(record.item_id);
      return next;
    });
  };
  const selectPage = (checked: boolean) => {
    setSelected((current) => {
      const next = new Map(current);
      for (const record of pageRecords) {
        if (checked) next.set(record.item_id, record);
        else next.delete(record.item_id);
      }
      return next;
    });
  };
  const openBatchDelete = () => {
    if (selectionDisabled || selected.size === 0) return;
    setMutationError(null);
    setBatchDeleting([...selected.values()].sort((a, b) => b.item_id - a.item_id));
  };
  const startEdit = (record: ReferenceRecord | null) => {
    setEditing(record);
    setSourceId(record?.item_id ?? null);
    setReferenceId(record?.reference_id ?? null);
    setMutationError(null);
    setEditOpen(true);
  };
  const perform = async (action: () => Promise<void>) => {
    setBusy(true);
    setMutationError(null);
    try { await action(); }
    catch (error) {
      const message = apiErrorMessage(t, error instanceof Error ? error.message : undefined, 'toast.operationFailed');
      setMutationError(message);
      toast.error(message);
    } finally { setBusy(false); }
  };
  const saveRecord = () => perform(async () => {
    if (!sourceId || !referenceId || sourceId === referenceId) return;
    if (editing) await updateReferenceRecord(editing, referenceId);
    else await createReferenceRecord(sourceId, referenceId);
    setEditOpen(false);
    invalidateItemReferenceData(queryClient, true);
    toast.success(t('toast.saveSuccess'));
  });
  const removeRecord = () => perform(async () => {
    if (!deleting) return;
    await deleteReferenceRecord(deleting);
    setDeleting(null);
    invalidateItemReferenceData(queryClient, true);
    toast.success(t('referenceSettings.deleted'));
  });
  const removeRecords = () => perform(async () => {
    if (!batchDeleting?.length) return;
    const result = await deleteReferenceRecords(batchDeleting);
    exitBatchMode();
    invalidateItemReferenceData(queryClient, true);
    toast.success(t('referenceSettings.batchDeleted', { count: result.deleted }));
  });
  const copyName = async (name: string) => {
    if (await copyToClipboard(name)) toast.success(t('toast.copied'));
    else toast.error(t('toast.operationFailed'));
  };
  const maximizeLabel = t(isMaximized ? 'common.restore' : 'common.maximize');
  const closeLabel = t('common.close');

  return <div ref={contentRef} className="min-w-0 space-y-6">
    <PageHeader title={t('referenceSettings.title')} description={t('referenceSettings.description')} icon={<Link2 className="size-6" />} />
    <Card className="min-w-0">
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-3">
        <CardTitle>{t('referenceSettings.records')}</CardTitle>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" disabled={busy || recordsQuery.isFetching} onClick={() => { if (batchMode) clearBatchSelection(); void recordsQuery.refetch(); }}><RefreshCw className="size-4" />{t('matchSettings.refresh')}</Button>
          {batchMode ? <>
            <Button variant="destructive" size="sm" disabled={selectionDisabled || selected.size === 0} onClick={openBatchDelete}><Trash2 className="size-4" />{t('referenceSettings.deleteSelected', { count: selected.size })}</Button>
            <Button variant="outline" size="sm" disabled={busy} onClick={exitBatchMode}>{t('common.cancel')}</Button>
          </> : <>
            <Button variant="outline" size="sm" disabled={busy || recordsQuery.isFetching || !pageRecords.length} onClick={() => { clearBatchSelection(); setBatchMode(true); }}><Trash2 className="size-4" />{t('referenceSettings.batchDelete')}</Button>
            <Button size="sm" disabled={busy} onClick={() => startEdit(null)}><Plus className="size-4" />{t('referenceSettings.add')}</Button>
          </>}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <ClearableInput value={keyword} onChange={(event) => changeKeyword(event.target.value)} disabled={busy} placeholder={t('referenceSettings.searchPlaceholder')} aria-label={t('referenceSettings.searchPlaceholder')} clearLabel={t('common.clear')} />
        {batchMode && <p className="text-xs text-muted-foreground">{t('referenceSettings.selectionHint', { count: selected.size })}</p>}
        {recordsQuery.error && <div role="alert" className="flex items-center gap-3 text-sm text-destructive"><span>{apiErrorMessage(t, recordsQuery.error.message, 'toast.operationFailed')}</span><Button variant="outline" size="sm" onClick={() => { void recordsQuery.refetch(); }}>{t('common.retry')}</Button></div>}
        <Table busy={recordsLoading} className="min-w-[680px]">
          <TableHeader><TableRow>
            {batchMode && <TableHead className="w-10"><input ref={allCheckboxRef} type="checkbox" className="size-4 accent-primary" checked={allPageSelected} disabled={selectionDisabled || !pageRecords.length} aria-label={t('referenceSettings.selectPage')} onChange={(event) => selectPage(event.target.checked)} /></TableHead>}
            <TableHead className="w-16 whitespace-nowrap">{t('matchSettings.rowNumber')}</TableHead>
            <TableHead>{t('referenceSettings.source')}</TableHead><TableHead>{t('referenceSettings.target')}</TableHead>{!batchMode && <TableHead>{t('matchSettings.actions')}</TableHead>}
          </TableRow></TableHeader>
          <TableBody>
            {recordsLoading ? Array.from({ length: pageSize }).map((_, index) => (
              <ReferenceRecordRowSkeleton key={index} batchMode={batchMode} />
            )) : <>
              {pageRecords.map((record, index) => <TableRow key={record.item_id} className="group/reference-row" data-state={batchMode && selected.has(record.item_id) ? 'selected' : undefined}>
                {batchMode && <TableCell><input type="checkbox" className="size-4 accent-primary" checked={selected.has(record.item_id)} disabled={selectionDisabled} aria-label={t('referenceSettings.selectRow', { id: record.item_id })} onChange={(event) => selectRecord(record, event.target.checked)} /></TableCell>}
                <TableCell className="whitespace-nowrap text-xs tabular-nums text-muted-foreground">{(page - 1) * pageSize + index + 1}</TableCell>
                <TableCell><ReferenceItemSummary item={record.item} id={record.item_id} onNavigate={captureScroll} onCopy={copyName} /></TableCell>
                <TableCell><ReferenceItemSummary item={record.reference_item} id={record.reference_id} onNavigate={captureScroll} onCopy={copyName} /></TableCell>
                {!batchMode && <TableCell><div className={`flex gap-1 ${ROW_ACTION_CLASS}`}>
                  <Button size="icon" variant="ghost" disabled={busy || !record.item} aria-label={t('referenceSettings.editRow', { id: record.item_id })} onClick={() => startEdit(record)}><Pencil className="size-4" /></Button>
                  <Button size="icon" variant="ghost" disabled={busy} className="text-destructive" aria-label={t('referenceSettings.deleteRow', { id: record.item_id })} onClick={() => { setDeleting(record); setMutationError(null); }}><Trash2 className="size-4" /></Button>
                </div></TableCell>}
              </TableRow>)}
              {!recordsQuery.data?.list.length && !recordsQuery.error && <TableRow><TableCell colSpan={4} className="text-center text-muted-foreground">{t('referenceSettings.empty')}</TableCell></TableRow>}
            </>}
          </TableBody>
        </Table>
        {recordsQuery.data && <ItemsPagination page={page} pageSize={pageSize} totalPages={Math.max(1, Math.ceil(recordsQuery.data.total / pageSize))} onPageChange={(page) => updateView({ page })} onPageSizeChange={(pageSize) => updateView({ pageSize, page: 1 })} pageSizeOptions={ITEM_REFERENCE_PAGE_SIZES} />}
      </CardContent>
    </Card>
    <Sheet open={editOpen} onOpenChange={changeEditOpen}>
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
            onClick={() => changeEditOpen(false)}
            className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50"
          >
            <X className="size-3.5" />
          </button>
        </div>
        <SheetHeader className="shrink-0 space-y-1 border-b border-border/40 bg-zinc-50/50 px-6 py-5 pr-24 text-left dark:bg-zinc-900/10">
          <SheetTitle className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-50">{t(editing ? 'referenceSettings.editTitle' : 'referenceSettings.add')}</SheetTitle>
          <SheetDescription className="text-xs text-muted-foreground">{t(editing ? 'referenceSettings.editHint' : 'referenceSettings.addHint')}</SheetDescription>
        </SheetHeader>
        <div className="min-h-0 min-w-0 flex-1 space-y-6 overflow-y-auto px-6 py-6">
          <div className="min-w-0 space-y-2">
            {editing ? <><p className="text-sm font-medium">{t('referenceSettings.source')}</p><div className="min-w-0 px-3 py-2"><ReferenceItemSummary item={editing.item} id={editing.item_id} onNavigate={captureScroll} onCopy={copyName} fullText /></div></> : <>
              <Label htmlFor="reference-source">{t('referenceSettings.source')}</Label>
              <ReferenceItemPicker id="reference-source" value={sourceId} currentItemId={referenceId ?? 0} onValueChange={setSourceId} active={editOpen} disabled={busy} />
            </>}
          </div>
          <div className="min-w-0 space-y-2"><Label htmlFor="reference-target">{t('referenceSettings.target')}</Label><ReferenceItemPicker id="reference-target" value={referenceId} currentItemId={sourceId ?? 0} onValueChange={setReferenceId} active={editOpen} disabled={busy} /></div>
          {sourceId !== null && sourceId === referenceId && <p role="alert" className="break-all text-sm text-destructive">{t('edit.reference.selfTarget')}</p>}
          {mutationError && <p role="alert" className="break-all text-sm text-destructive">{mutationError}</p>}
        </div>
        <div className="flex shrink-0 flex-wrap justify-end gap-2.5 border-t border-border/40 bg-zinc-50/50 px-6 py-4 dark:bg-zinc-900/10"><Button variant="outline" disabled={busy} onClick={() => changeEditOpen(false)}>{t('common.cancel')}</Button><Button disabled={busy || !sourceId || !referenceId || sourceId === referenceId} onClick={saveRecord}>{busy && <Loader2 className="size-4 animate-spin" />}{t('matchSettings.saveRecord')}</Button></div>
      </SheetContent>
    </Sheet>
    <Dialog open={deleting !== null} onOpenChange={(open) => { if (!open && !busy) setDeleting(null); }}>
      <DialogContent><DialogHeader><DialogTitle>{t('referenceSettings.deleteTitle')}</DialogTitle><DialogDescription>{t('referenceSettings.deleteHint', { source: deleting?.item_id, target: deleting?.reference_id })}</DialogDescription></DialogHeader>
        {mutationError && <p role="alert" className="text-sm text-destructive">{mutationError}</p>}
        <div className="flex justify-end gap-2"><Button variant="outline" disabled={busy} onClick={() => setDeleting(null)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={busy} onClick={removeRecord}>{busy && <Loader2 className="size-4 animate-spin" />}{t('matchSettings.confirmDelete')}</Button></div>
      </DialogContent>
    </Dialog>
    <Dialog open={batchDeleting !== null} onOpenChange={(open) => { if (!open && !busy) setBatchDeleting(null); }}>
      <DialogContent className="grid-cols-1 w-[calc(100vw-2rem)] max-h-[calc(100svh-2rem)] overflow-y-auto">
        <DialogHeader><DialogTitle>{t('referenceSettings.batchDeleteTitle')}</DialogTitle><DialogDescription>{t('referenceSettings.batchDeleteHint', { count: batchDeleting?.length ?? 0 })}</DialogDescription></DialogHeader>
        <ul className="max-h-64 min-w-0 divide-y overflow-y-auto rounded-lg border px-3">
          {batchDeleting?.map((record) => <li key={record.item_id} className="break-all py-2 text-xs">
            {`#${record.item_id} · ${record.item?.title || record.item?.name || t('referenceSettings.missingItem')} → #${record.reference_id} · ${record.reference_item?.title || record.reference_item?.name || t('referenceSettings.missingItem')}`}
          </li>)}
        </ul>
        {mutationError && <p role="alert" className="text-sm text-destructive">{mutationError}</p>}
        <div className="flex justify-end gap-2"><Button variant="outline" disabled={busy} onClick={() => setBatchDeleting(null)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={busy || !batchDeleting?.length} onClick={removeRecords}>{busy && <Loader2 className="size-4 animate-spin" />}{t('referenceSettings.confirmBatchDelete')}</Button></div>
      </DialogContent>
    </Dialog>
  </div>;
}
