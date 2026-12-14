import { deleteMatchRecord, deleteMatchRecords, getMatchFolderStats, getMatchPaths, getMatchRecords, importMatchFolders, openMatchFolder, saveMatchPaths, scanMatchFolders, updateMatchRecord, type MatchCandidate, type MatchRecord, type MatchScan } from '@/api/item-match';
import { PageHeader } from '@/components/common/PageHeader';
import { ItemsPagination } from '@/components/ItemsPagination';
import { ItemMatchEditDialog, type ItemMatchEditInitialValues, type ItemMatchEditValues } from '@/components/edit/ItemMatchEditDialog';
import { ReferenceItemSummary, ReferenceItemSummarySkeleton } from '@/components/ReferenceItemSummary';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ClearableInput } from '@/components/ui/clearable-input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useItemMatchPageScroll } from '@/hooks/use-item-match-page-scroll';
import { apiErrorMessage } from '@/lib/api-error';
import { copyToClipboard } from '@/lib/clipboard';
import { ITEM_MATCH_PATH, ITEM_MATCH_PAGE_SIZES, buildItemMatchSearch, itemMatchActiveViewKey, itemMatchViewParsers, loadItemMatchSession, parseItemMatchSearch, saveItemMatchSession, type ItemMatchView } from '@/lib/item-match-page-state';
import { filterMatchFolders, formatMatchFolderModifiedAt, matchScanRowKey, replaceScanCandidate } from '@/lib/item-match-scan';
import { invalidateItemReferenceData } from '@/lib/item-reference-cache';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { FolderCog, FolderOpen, Loader2, Pencil, Plus, RefreshCw, Save, Search, Trash2 } from 'lucide-react';
import { useQueryStates } from 'nuqs';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

type ScanRow = { key: string; folder: string; sources: string[]; modifiedAt: string; filesInside: number; item: MatchCandidate | null };
type MatchEditTarget = { mode: 'scan'; row: ScanRow } | { mode: 'existing'; record: MatchRecord };
const ROW_ACTION_CLASS = 'opacity-0 pointer-events-none transition-opacity group-hover/match-row:opacity-100 group-hover/match-row:pointer-events-auto group-focus-within/match-row:opacity-100 group-focus-within/match-row:pointer-events-auto [@media(hover:none)]:opacity-100 [@media(hover:none)]:pointer-events-auto';

function MatchScanRowSkeleton() {
  return (
    <TableRow aria-hidden="true">
      <TableCell><Skeleton className="size-4 rounded" /></TableCell>
      <TableCell>
        <div className="max-w-72 space-y-1.5 py-1">
          <Skeleton className="h-4 w-44 max-w-full rounded" />
          <Skeleton className="h-3 w-36 max-w-full rounded" />
          <Skeleton className="h-3 w-20 max-w-full rounded" />
          <Skeleton className="h-3 w-48 max-w-full rounded" />
        </div>
      </TableCell>
      <TableCell><ReferenceItemSummarySkeleton /></TableCell>
      <TableCell><Skeleton className="h-3.5 w-20 rounded" /></TableCell>
      <TableCell><Skeleton className="size-8 rounded-md" /></TableCell>
    </TableRow>
  );
}

function MatchRecordRowSkeleton({ batchMode }: { batchMode: boolean }) {
  return (
    <TableRow aria-hidden="true">
      {batchMode && <TableCell><Skeleton className="size-4 rounded" /></TableCell>}
      <TableCell><Skeleton className="h-3.5 w-6 rounded" /></TableCell>
      <TableCell>
        <div className="max-w-72 space-y-1.5 py-1">
          <Skeleton className="h-4 w-44 max-w-full rounded" />
          <Skeleton className="h-3 w-36 max-w-full rounded" />
        </div>
      </TableCell>
      <TableCell><ReferenceItemSummarySkeleton /></TableCell>
      <TableCell><Skeleton className="h-4 w-8 rounded" /></TableCell>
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
export default function ItemMatchSettingsPage() {
  const { t, i18n } = useTranslation();
  usePageTitle(t('matchSettings.title'));
  const queryClient = useQueryClient();
  const location = useLocation();
  const navigate = useNavigate();
  const [params] = useQueryStates(itemMatchViewParsers, { history: 'push' });
  const view = useMemo(() => {
    const routerView = parseItemMatchSearch(location.search);
    const queryView = { ...params, keyword: params.keyword.trim(), scanKeyword: params.scanKeyword.trim() };
    // nuqs and the router can publish a navigation in separate renders.
    // Never combine the new history key with the previous query parameters.
    return buildItemMatchSearch(queryView) === buildItemMatchSearch(routerView) ? queryView : routerView;
  }, [params, location.search]);
  const { tab, page: recordPage, pageSize: recordPageSize, keyword: search, scanKeyword: scanSearch, scanStatus, scanPage, scanPageSize } = view;
  const updateView = useCallback((updates: Partial<ItemMatchView>, replace = false) => {
    if (window.location.pathname !== ITEM_MATCH_PATH) return;
    const search = buildItemMatchSearch({ ...parseItemMatchSearch(window.location.search), ...updates });
    if (search !== window.location.search) navigate({ pathname: ITEM_MATCH_PATH, search }, { replace });
  }, [navigate]);
  useLayoutEffect(() => {
    const canonical = buildItemMatchSearch(parseItemMatchSearch(location.search));
    if (window.location.pathname === ITEM_MATCH_PATH && window.location.search === location.search && canonical !== location.search) {
      navigate({ pathname: ITEM_MATCH_PATH, search: canonical }, { replace: true });
    }
  }, [location.search, navigate]);
  const session = useRef(loadItemMatchSession()).current;
  const contentRef = useRef<HTMLDivElement>(null);
  const nextPathId = useRef(0);
  const [pathsBase, setPathsBase] = useState<string[] | null>(session?.pathsBase ?? null);
  const [pathRows, setPathRows] = useState<{ id: number; value: string }[]>(() =>
    (session?.pathDraft ?? []).map((value) => ({ id: ++nextPathId.current, value })));
  const [busy, setBusy] = useState('');
  const busyRef = useRef(false);
  const [mutationError, setMutationError] = useState<string | null>(null);
  const [scan, setScan] = useState<MatchScan | null>(session?.scan ?? null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set((session?.scanKeyword ?? '') === scanSearch && (session?.scanStatus ?? 'all') === scanStatus ? session?.selected : []));
  const [editTarget, setEditTarget] = useState<MatchEditTarget | null>(null);
  const initialEditValues = useMemo<ItemMatchEditInitialValues | null>(() => {
    if (!editTarget) return null;
    if (editTarget.mode === 'existing') return editTarget.record;
    const row = editTarget.row;
    return { folder: row.folder, itemId: row.item?.id ?? null, item: row.item, filesInside: row.filesInside, modifiedAt: row.modifiedAt };
  }, [editTarget]);
  const pathsQuery = useQuery({ queryKey: ['items-match-paths'], queryFn: ({ signal }) => getMatchPaths(signal) });
  useEffect(() => {
    if (!pathsQuery.data || pathsQuery.isFetching || pathsQuery.error) return;
    if (pathsBase === null || JSON.stringify(pathsBase) !== JSON.stringify(pathsQuery.data.paths)) {
      setPathsBase(pathsQuery.data.paths);
      setPathRows(pathsQuery.data.paths.map((value) => ({ id: ++nextPathId.current, value })));
      setScan(null); setSelected(new Set());
      if (pathsBase !== null) updateView({ scanPage: 1 }, true);
    }
  }, [pathsQuery.data, pathsQuery.isFetching, pathsQuery.error, pathsBase, updateView]);
  useLayoutEffect(() => {
    if (pathsBase !== null) saveItemMatchSession({ pathsBase, pathDraft: pathRows.map((row) => row.value), scan, scanKeyword: scanSearch, scanStatus, selected: [...selected] });
  }, [pathsBase, pathRows, scan, scanSearch, scanStatus, selected]);
  const dirty = JSON.stringify(pathRows.map((row) => row.value.trim())) !== JSON.stringify(pathsQuery.data?.paths ?? []);
  const [keyword, setKeyword] = useState(search);
  const searchTimer = useRef<ReturnType<typeof setTimeout>>();
  useLayoutEffect(() => {
    clearTimeout(searchTimer.current);
    setKeyword(search);
    return () => clearTimeout(searchTimer.current);
  }, [search, location.key]);
  const changeKeyword = (value: string) => {
    clearBatchSelection();
    setKeyword(value); clearTimeout(searchTimer.current);
    searchTimer.current = setTimeout(() => {
      if (window.location.pathname === ITEM_MATCH_PATH && (window.history.state?.key ?? 'default') === location.key) {
        updateView({ keyword: value.trim(), page: 1 }, true);
      }
    }, 300);
  };
  const [scanKeyword, setScanKeyword] = useState(scanSearch);
  const scanSearchTimer = useRef<ReturnType<typeof setTimeout>>();
  const previousScanFilter = useRef({ search: scanSearch, status: scanStatus });
  useLayoutEffect(() => {
    clearTimeout(scanSearchTimer.current);
    setScanKeyword(scanSearch);
    if (previousScanFilter.current.search !== scanSearch || previousScanFilter.current.status !== scanStatus) {
      setSelected(new Set());
      previousScanFilter.current = { search: scanSearch, status: scanStatus };
    }
    return () => clearTimeout(scanSearchTimer.current);
  }, [scanSearch, scanStatus, location.key]);
  const changeScanKeyword = (value: string) => {
    setSelected(new Set());
    setScanKeyword(value);
    clearTimeout(scanSearchTimer.current);
    scanSearchTimer.current = setTimeout(() => {
      if (window.location.pathname === ITEM_MATCH_PATH && (window.history.state?.key ?? 'default') === location.key) {
        updateView({ scanKeyword: value.trim(), scanPage: 1 }, true);
      }
    }, 300);
  };
  const scanSelectionDisabled = !!busy || scanKeyword.trim() !== scanSearch;
  const changeScanStatus = (status: ItemMatchView['scanStatus']) => {
    clearTimeout(scanSearchTimer.current);
    setSelected(new Set());
    updateView({ scanStatus: status, scanKeyword: scanKeyword.trim(), scanPage: 1 });
  };
  const recordsQuery = useQuery({
    queryKey: ['items-match', search, recordPage, recordPageSize],
    queryFn: ({ signal }) => getMatchRecords(search, recordPage, recordPageSize, signal),
    placeholderData: (previous, query) => query?.queryKey[1] === search ? previous : undefined,
    enabled: tab === 'existing',
  });
  useEffect(() => {
    if (recordsQuery.data && !recordsQuery.isFetching && !recordsQuery.error) {
      const lastPage = Math.max(1, Math.ceil(recordsQuery.data.total / recordPageSize));
      if (recordPage > lastPage) updateView({ page: lastPage }, true);
    }
  }, [recordsQuery.data, recordsQuery.isFetching, recordsQuery.error, recordPage, recordPageSize, updateView]);
  const [deleting, setDeleting] = useState<MatchRecord | null>(null);
  const [batchMode, setBatchMode] = useState(false);
  const [batchSelected, setBatchSelected] = useState<Map<number, MatchRecord>>(() => new Map());
  const [batchDeleting, setBatchDeleting] = useState<MatchRecord[] | null>(null);
  const batchCheckboxRef = useRef<HTMLInputElement>(null);
  const pageRecords = recordsQuery.data?.list ?? [];
  const existingLoading = recordsQuery.isPending || recordsQuery.isFetching;
  const scanLoading = busy === 'scan';
  const pageSelectedCount = pageRecords.filter((record) => batchSelected.has(record.id)).length;
  const allPageSelected = pageRecords.length > 0 && pageSelectedCount === pageRecords.length;
  const selectionDisabled = !!busy || recordsQuery.isFetching || !!recordsQuery.error || keyword.trim() !== search;
  useEffect(() => {
    if (batchCheckboxRef.current) batchCheckboxRef.current.indeterminate = pageSelectedCount > 0 && !allPageSelected;
  }, [batchMode, pageSelectedCount, allPageSelected]);
  useLayoutEffect(() => {
    setBatchSelected(new Map());
    setBatchDeleting(null);
    setMutationError(null);
  }, [search]);
  useLayoutEffect(() => {
    if (tab !== 'existing') {
      setBatchMode(false);
      setBatchSelected(new Map());
      setBatchDeleting(null);
      setMutationError(null);
    }
  }, [tab]);
  const clearBatchSelection = () => {
    setBatchSelected(new Map());
    setBatchDeleting(null);
    setMutationError(null);
  };
  const exitBatchMode = () => { clearBatchSelection(); setBatchMode(false); };
  const selectRecord = (record: MatchRecord, checked: boolean) => {
    setBatchSelected((current) => {
      const next = new Map(current);
      if (checked) next.set(record.id, record);
      else next.delete(record.id);
      return next;
    });
  };
  const selectPage = (checked: boolean) => {
    setBatchSelected((current) => {
      const next = new Map(current);
      for (const record of pageRecords) {
        if (checked) next.set(record.id, record);
        else next.delete(record.id);
      }
      return next;
    });
  };
  const openBatchDelete = () => {
    if (selectionDisabled || !batchSelected.size) return;
    setMutationError(null);
    setBatchDeleting([...batchSelected.values()].sort((a, b) => b.id - a.id));
  };
  const filteredFolders = useMemo(() => filterMatchFolders(scan?.folders ?? [], scanSearch, scanStatus), [scan, scanSearch, scanStatus]);
  const rows = useMemo<ScanRow[]>(() => filteredFolders.flatMap<ScanRow>((folder) => folder.candidates.length
    ? folder.candidates.map((item) => ({ key: matchScanRowKey(folder.folder, item.id), folder: folder.folder, sources: folder.sources, modifiedAt: folder.modifiedAt, filesInside: folder.filesInside, item }))
    : [{ key: matchScanRowKey(folder.folder, null), folder: folder.folder, sources: folder.sources, modifiedAt: folder.modifiedAt, filesInside: folder.filesInside, item: null }]), [filteredFolders]);
  useEffect(() => {
    if (scan && scanPage > Math.max(1, Math.ceil(rows.length / scanPageSize))) {
      updateView({ scanPage: Math.max(1, Math.ceil(rows.length / scanPageSize)) }, true);
    }
  }, [scan, rows.length, scanPage, scanPageSize, updateView]);
  const ready = !pathsQuery.isPending && !pathsQuery.isFetching
    && (tab !== 'existing' || (!recordsQuery.isPending && !recordsQuery.isFetching));
  const captureScroll = useItemMatchPageScroll(location, itemMatchActiveViewKey(view), ready, contentRef);
  const validRows = rows.filter((row) => row.item !== null);
  const allSelected = validRows.length > 0 && validRows.every((row) => selected.has(row.key));
  const allCheckboxRef = useRef<HTMLInputElement>(null);
  useEffect(() => { if (allCheckboxRef.current) allCheckboxRef.current.indeterminate = validRows.some((row) => selected.has(row.key)) && !allSelected; }, [selected, allSelected, tab, validRows]);
  const resetScan = () => { setScan(null); setSelected(new Set()); updateView({ scanPage: 1 }, true); };
  const invalidateItems = () => {
    return invalidateItemReferenceData(queryClient, true);
  };
  const perform = async (name: string, action: () => Promise<void>) => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusy(name);
    setMutationError(null);
    try { await action(); }
    catch (error) {
      const message = apiErrorMessage(t, error instanceof Error ? error.message : undefined, 'toast.operationFailed');
      setMutationError(message);
      toast.error(message);
    }
    finally { busyRef.current = false; setBusy(''); }
  };
  const savePaths = () => perform('paths', async () => {
    const result = await saveMatchPaths(pathRows.map((row) => row.value.trim()).filter(Boolean));
    setPathsBase(result.paths);
    setPathRows(result.paths.map((value) => ({ id: ++nextPathId.current, value })));
    queryClient.setQueryData(['items-match-paths'], result);
    resetScan(); invalidateItems(); toast.success(t('toast.saveSuccess'));
  });
  const runScan = () => perform('scan', async () => { const result = await scanMatchFolders(); setScan(result); setSelected(new Set()); updateView({ scanPage: 1 }, true); invalidateItems(); });
  const importSelected = () => perform('import', async () => {
    if (scanSelectionDisabled) return;
    const chosen = rows.filter((row) => row.item && selected.has(row.key));
    if (!chosen.length) return;
    const result = await importMatchFolders(chosen.map((row) => ({ folder: row.folder, itemId: row.item!.id, manual: row.item!.matchedBy === 'manual' })));
    const folders = new Set(chosen.map((row) => row.folder));
    setScan((current) => current ? { ...current, folders: current.folders.filter((folder) => !folders.has(folder.folder)) } : null);
    setSelected(new Set()); updateView({ scanPage: 1 }, true); invalidateItems();
    toast.success(t('matchSettings.imported', result));
  });
  const startScanEdit = (row: ScanRow) => {
    setEditTarget({ mode: 'scan', row });
    setMutationError(null);
  };
  const saveMatchEdit = (values: ItemMatchEditValues) => perform(editTarget?.mode === 'scan' ? 'scan-edit' : 'edit', async () => {
    if (!editTarget) return;
    if (editTarget.mode === 'scan') {
      if (!values.item || scanSelectionDisabled) return;
      const row = editTarget.row;
      const item = values.item;
      const stats = await getMatchFolderStats(row.folder);
      const metadata = stats.filesInside !== null && stats.modifiedAt !== null ? { filesInside: stats.filesInside, modifiedAt: stats.modifiedAt } : undefined;
      setScan((current) => current ? replaceScanCandidate(current, row.folder, row.item?.id ?? null, item, metadata) : null);
      setSelected((current) => {
        const next = new Set(current);
        next.delete(row.key);
        next.delete(matchScanRowKey(row.folder, item.id));
        return next;
      });
    } else {
      await updateMatchRecord(editTarget.record, values.itemId, values.folder);
      resetScan(); await invalidateItems(); toast.success(t('toast.saveSuccess'));
    }
    setEditTarget(null);
  });
  const removeRecord = () => perform('delete', async () => {
    if (!deleting) return;
    await deleteMatchRecord(deleting); setDeleting(null); resetScan(); await invalidateItems(); toast.success(t('matchSettings.deleted'));
  });
  const removeRecords = () => perform('batch-delete', async () => {
    if (!batchDeleting?.length) return;
    const result = await deleteMatchRecords(batchDeleting);
    exitBatchMode(); resetScan(); await invalidateItems();
    toast.success(t('matchSettings.batchDeleted', { count: result.deleted }));
  });
  const copyName = async (name: string) => {
    if (await copyToClipboard(name)) toast.success(t('toast.copied'));
    else toast.error(t('toast.operationFailed'));
  };
  const openFolder = (folder: string) => perform('open-folder', async () => {
    await openMatchFolder(folder);
    toast.success(t('toast.openFolderSuccess'));
  });
  const folderCell = (folder: string | null) => (
    <div className="flex max-w-72 items-center gap-1">
      <span className="min-w-0 break-all text-xs font-medium leading-5">{folder ?? '—'}</span>
      {folder && <span className={`inline-flex shrink-0 ${ROW_ACTION_CLASS}`}>
        <Button size="icon" variant="ghost" className="size-6" disabled={!!busy}
          aria-label={t('matchSettings.openFolder', { folder })} title={t('matchSettings.openFolder', { folder })}
          onClick={(event) => { event.stopPropagation(); void openFolder(folder); }}><FolderOpen className="size-3.5" /></Button>
      </span>}
    </div>
  );
  const folderModifiedAt = (value?: string | null) => {
    return formatMatchFolderModifiedAt(value, i18n.language);
  };
  const itemCell = (item: MatchCandidate | NonNullable<MatchRecord['item']> | null, id: number | null) => (
    id !== null ? <ReferenceItemSummary item={item} id={id} onNavigate={captureScroll} onCopy={copyName} />
      : <p className="text-xs font-medium break-all">{`#— · ${t('matchSettings.missingItem')}`}</p>
  );
  const errorBlock = (error: Error | null, retry: () => void) => error && <div role="alert" className="flex items-center gap-3 text-sm text-destructive"><span>{apiErrorMessage(t, error.message, 'toast.operationFailed')}</span><Button variant="outline" size="sm" onClick={retry}>{t('common.retry')}</Button></div>;

  return <div ref={contentRef} className="min-w-0 space-y-6">
    <PageHeader title={t('matchSettings.title')} description={t('matchSettings.description')} icon={<FolderCog className="size-6" />} />
    <Tabs value={tab} onValueChange={(tab) => updateView({ tab: tab as ItemMatchView['tab'] })}>
      <TabsList>
        <TabsTrigger value="paths" disabled={!!busy}>{t('matchSettings.paths')}</TabsTrigger>
        <TabsTrigger value="scan" disabled={!!busy}>{t('matchSettings.scanTab')}</TabsTrigger>
        <TabsTrigger value="existing" disabled={!!busy}>{t('matchSettings.existingTab')}</TabsTrigger>
      </TabsList>
      <TabsContent value="paths" className="mt-3">
        <Card className="min-w-0">
          <CardHeader className="flex-row items-center justify-between gap-3"><CardTitle>{t('matchSettings.paths')}</CardTitle><Button disabled={!!busy || pathsQuery.isPending || !!pathsQuery.error || !dirty} onClick={savePaths}><Save className="size-4" />{t('matchSettings.savePaths')}</Button></CardHeader>
          <CardContent className="space-y-3">
            <p className="text-sm text-muted-foreground">{t('matchSettings.pathsHint')}</p>
            {errorBlock(pathsQuery.error, () => { void pathsQuery.refetch(); })}
            {pathsQuery.isPending ? (
              <div role="status" aria-label={t('common.loading')} className="space-y-3">
                {Array.from({ length: 3 }).map((_, index) => (
                  <div key={index} className="flex min-w-0 items-center gap-2">
                    <Skeleton className="h-9 min-w-0 flex-1 rounded-md" />
                    <Skeleton className="size-9 shrink-0 rounded-md" />
                  </div>
                ))}
              </div>
            ) : pathRows.map((row, index) => <div key={row.id} className="flex min-w-0 items-center gap-2">
              <ClearableInput className="min-w-0 flex-1 text-sm" value={row.value} aria-label={t('matchSettings.pathLabel', { index: index + 1 })} placeholder={t('matchSettings.pathPlaceholder')} clearLabel={t('common.clear')} disabled={!!busy}
                onChange={(event) => setPathRows((current) => current.map((entry) => entry.id === row.id ? { ...entry, value: event.target.value } : entry))} />
              <Button size="icon" variant="ghost" disabled={!!busy} className="text-destructive" aria-label={t('matchSettings.removePath', { index: index + 1 })} onClick={() => setPathRows((current) => current.filter((entry) => entry.id !== row.id))}><Trash2 className="size-4" /></Button>
            </div>)}
            <Button variant="outline" size="sm" disabled={!!busy || pathsQuery.isPending || !!pathsQuery.error} onClick={() => setPathRows((current) => [...current, { id: ++nextPathId.current, value: '' }])}><Plus className="size-4" />{t('matchSettings.addPath')}</Button>
            {dirty && <p className="text-xs text-muted-foreground">{t('matchSettings.unsaved')}</p>}
          </CardContent>
        </Card>
      </TabsContent>
      <TabsContent value="scan" className="mt-3">
        <Card className="min-w-0">
          <CardHeader className="flex-row flex-wrap items-center justify-between gap-3"><CardTitle>{t('matchSettings.scanTab')}</CardTitle><div className="flex flex-wrap gap-2">
            <Button variant="outline" disabled={!!busy || dirty || !pathsQuery.data?.paths.length} onClick={runScan}>{busy === 'scan' ? <Loader2 className="size-4 animate-spin" /> : <Search className="size-4" />}{t('matchSettings.scan')}</Button>
            <Button disabled={scanSelectionDisabled || dirty || selected.size === 0} onClick={importSelected}>{t('matchSettings.import', { count: selected.size })}</Button>
          </div></CardHeader>
          <CardContent className="space-y-4">
            <p className="text-sm text-muted-foreground">{t('matchSettings.scanHint')}</p>
            {dirty && <p className="text-xs text-muted-foreground">{t('matchSettings.unsaved')}</p>}
            {scan && <p className="text-xs text-muted-foreground">{t('matchSettings.scanSummary', { count: scan.folders.length, skipped: scan.skipped })}</p>}
            {scan?.warnings.map((warning) => <p key={warning.path} role="alert" className="break-all text-sm text-amber-600 dark:text-amber-400">{t('matchSettings.unavailable', { path: warning.path })}</p>)}
            <div className="flex flex-col gap-2 sm:flex-row">
              <Select value={scanStatus} onValueChange={(value) => changeScanStatus(value as ItemMatchView['scanStatus'])} disabled={!!busy || !scan}>
                <SelectTrigger className="sm:w-36" aria-label={t('matchSettings.scanStatusFilter')}><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t('matchSettings.scanStatusAll')}</SelectItem>
                  <SelectItem value="matched">{t('matchSettings.scanStatusMatched')}</SelectItem>
                  <SelectItem value="unmatched">{t('matchSettings.scanStatusUnmatched')}</SelectItem>
                </SelectContent>
              </Select>
              <ClearableInput className="min-w-0 flex-1" value={scanKeyword} onChange={(event) => changeScanKeyword(event.target.value)} disabled={!!busy || !scan} placeholder={t('matchSettings.scanSearchPlaceholder')} aria-label={t('matchSettings.scanSearchPlaceholder')} clearLabel={t('common.clear')} />
            </div>
            {scanLoading ? (
              <Table busy className="min-w-[680px]">
                <TableHeader><TableRow>
                  <TableHead><input type="checkbox" className="size-4 accent-primary" checked={false} disabled aria-label={t('matchSettings.selectAll')} readOnly /></TableHead>
                  <TableHead>{t('matchSettings.folder')}</TableHead><TableHead>{t('matchSettings.item')}</TableHead><TableHead>{t('matchSettings.reason')}</TableHead><TableHead>{t('matchSettings.actions')}</TableHead>
                </TableRow></TableHeader>
                <TableBody>
                  {Array.from({ length: scanPageSize }).map((_, index) => <MatchScanRowSkeleton key={index} />)}
                </TableBody>
              </Table>
            ) : scan ? <>
              {(scanSearch || scanStatus !== 'all') && <p className="text-xs text-muted-foreground">{t('matchSettings.scanSearchSummary', { count: filteredFolders.length })}</p>}
              <div className="flex gap-2"><Button size="sm" variant="outline" disabled={scanSelectionDisabled || !validRows.length} onClick={() => setSelected(new Set(validRows.map((row) => row.key)))}>{t('matchSettings.selectAll')}</Button><Button size="sm" variant="ghost" disabled={scanSelectionDisabled || selected.size === 0} onClick={() => setSelected(new Set())}>{t('matchSettings.clearSelection')}</Button></div>
              <Table className="min-w-[680px]"><TableHeader><TableRow>
                <TableHead><input ref={allCheckboxRef} type="checkbox" className="size-4 accent-primary" checked={allSelected} disabled={scanSelectionDisabled || !validRows.length} aria-label={t('matchSettings.selectAll')} onChange={(event) => setSelected(event.target.checked ? new Set(validRows.map((row) => row.key)) : new Set())} /></TableHead>
                <TableHead>{t('matchSettings.folder')}</TableHead><TableHead>{t('matchSettings.item')}</TableHead><TableHead>{t('matchSettings.reason')}</TableHead><TableHead>{t('matchSettings.actions')}</TableHead>
              </TableRow></TableHeader><TableBody>
                {rows.slice((scanPage - 1) * scanPageSize, scanPage * scanPageSize).map((row) => <TableRow key={row.key} className="group/match-row" data-state={selected.has(row.key) ? 'selected' : undefined}>
                  <TableCell><input type="checkbox" className="size-4 accent-primary" aria-label={t('matchSettings.selectRow', { folder: row.folder, id: row.item?.id ?? '' })} checked={selected.has(row.key)} disabled={scanSelectionDisabled || !row.item} onChange={(event) => setSelected((current) => { const next = new Set(current); if (event.target.checked) next.add(row.key); else next.delete(row.key); return next; })} /></TableCell>
                  <TableCell>{folderCell(row.folder)}<p className="max-w-72 text-xs text-muted-foreground">{t('matchSettings.folderModifiedAt', { time: folderModifiedAt(row.modifiedAt) })}</p><p className="text-xs text-muted-foreground">{t('matchSettings.filesInside')}: {row.filesInside ?? '—'}</p><p className="max-w-72 break-all text-xs text-muted-foreground" title={row.sources.join('\n')}>{row.sources.join(' · ')}</p></TableCell>
                  <TableCell>{row.item ? itemCell(row.item, row.item.id) : <span className="text-xs text-muted-foreground">{t('matchSettings.unmatched')}</span>}</TableCell>
                  <TableCell className="text-xs">{row.item && <>{t(`matchSettings.reason_${row.item.matchedBy}`)}{row.item.categoryMatched && <p className="mt-1 text-muted-foreground">{t('matchSettings.categoryMatched')}</p>}</>}</TableCell>
                  <TableCell><div className={`flex gap-1 ${ROW_ACTION_CLASS}`}><Button size="icon" variant="ghost" disabled={scanSelectionDisabled} aria-label={t('matchSettings.editScanRow', { folder: row.folder, id: row.item?.id ?? '—' })} title={t('matchSettings.selectItemTitle')} onClick={() => startScanEdit(row)}><Pencil className="size-4" /></Button></div></TableCell>
                </TableRow>)}
                {!rows.length && <TableRow><TableCell colSpan={5} className="text-center text-muted-foreground">{t(scan.folders.length && (scanSearch || scanStatus !== 'all') ? 'matchSettings.emptyScanSearch' : 'matchSettings.emptyScan')}</TableCell></TableRow>}
              </TableBody></Table>
              {rows.length > 0 && <ItemsPagination page={scanPage} pageSize={scanPageSize} totalPages={Math.ceil(rows.length / scanPageSize)} onPageChange={(scanPage) => updateView({ scanPage })} onPageSizeChange={(scanPageSize) => updateView({ scanPageSize, scanPage: 1 })} pageSizeOptions={ITEM_MATCH_PAGE_SIZES} />}
            </> : <p className="text-sm text-muted-foreground">{t('matchSettings.startScan')}</p>}
          </CardContent>
        </Card>
      </TabsContent>
      <TabsContent value="existing" className="mt-3">
        <Card className="min-w-0"><CardHeader className="flex-row flex-wrap items-center justify-between gap-3"><CardTitle>{t('matchSettings.existingTab')}</CardTitle><div className="flex flex-wrap gap-2">
          <Button variant="outline" size="sm" disabled={!!busy || recordsQuery.isFetching} onClick={() => { if (batchMode) clearBatchSelection(); void recordsQuery.refetch(); }}><RefreshCw className="size-4" />{t('matchSettings.refresh')}</Button>
          {batchMode ? <>
            <Button variant="destructive" size="sm" disabled={selectionDisabled || !batchSelected.size} onClick={openBatchDelete}><Trash2 className="size-4" />{t('matchSettings.deleteSelected', { count: batchSelected.size })}</Button>
            <Button variant="outline" size="sm" disabled={!!busy} onClick={exitBatchMode}>{t('common.cancel')}</Button>
          </> : <Button variant="outline" size="sm" disabled={selectionDisabled || !pageRecords.length} onClick={() => { clearBatchSelection(); setBatchMode(true); }}><Trash2 className="size-4" />{t('matchSettings.batchDelete')}</Button>}
        </div></CardHeader>
          <CardContent className="space-y-4">
            <ClearableInput value={keyword} onChange={(event) => changeKeyword(event.target.value)} disabled={!!busy} placeholder={t('matchSettings.searchPlaceholder')} aria-label={t('matchSettings.searchPlaceholder')} clearLabel={t('common.clear')} />
            {batchMode && <p className="text-xs text-muted-foreground">{t('matchSettings.selectionHint', { count: batchSelected.size })}</p>}
            {errorBlock(recordsQuery.error, () => { if (batchMode) clearBatchSelection(); void recordsQuery.refetch(); })}
            <Table busy={existingLoading} className="min-w-[680px]"><TableHeader><TableRow>
              {batchMode && <TableHead className="w-10"><input ref={batchCheckboxRef} type="checkbox" className="size-4 accent-primary" checked={allPageSelected} disabled={selectionDisabled || !pageRecords.length} aria-label={t('matchSettings.selectPage')} onChange={(event) => selectPage(event.target.checked)} /></TableHead>}
              <TableHead className="w-16 whitespace-nowrap">{t('matchSettings.rowNumber')}</TableHead><TableHead>{t('matchSettings.folder')}</TableHead><TableHead>{t('matchSettings.item')}</TableHead><TableHead>{t('matchSettings.filesInside')}</TableHead>{!batchMode && <TableHead>{t('matchSettings.actions')}</TableHead>}
            </TableRow></TableHeader><TableBody>
              {existingLoading ? Array.from({ length: recordPageSize }).map((_, index) => (
                <MatchRecordRowSkeleton key={index} batchMode={batchMode} />
              )) : <>
                {pageRecords.map((record, index) => <TableRow key={record.id} className="group/match-row" data-state={batchMode && batchSelected.has(record.id) ? 'selected' : undefined}>
                  {batchMode && <TableCell><input type="checkbox" className="size-4 accent-primary" checked={batchSelected.has(record.id)} disabled={selectionDisabled} aria-label={t('matchSettings.selectRecord', { id: record.id })} onChange={(event) => selectRecord(record, event.target.checked)} /></TableCell>}
                  <TableCell className="whitespace-nowrap text-xs tabular-nums text-muted-foreground">{(recordPage - 1) * recordPageSize + index + 1}</TableCell><TableCell>{folderCell(record.folder)}<p className="max-w-72 text-xs text-muted-foreground">{t('matchSettings.folderModifiedAt', { time: folderModifiedAt(record.modifiedAt) })}</p></TableCell><TableCell>{itemCell(record.item, record.itemId)}</TableCell><TableCell>{record.filesInside ?? '—'}</TableCell>
                  {!batchMode && <TableCell><div className={`flex gap-1 ${ROW_ACTION_CLASS}`}>
                    <Button size="icon" variant="ghost" disabled={!!busy} aria-label={t('matchSettings.editRow', { id: record.id })} onClick={() => { setMutationError(null); setEditTarget({ mode: 'existing', record }); }}><Pencil className="size-4" /></Button>
                    <Button size="icon" variant="ghost" disabled={!!busy} className="text-destructive" aria-label={t('matchSettings.deleteRow', { id: record.id })} onClick={() => { setMutationError(null); setDeleting(record); }}><Trash2 className="size-4" /></Button>
                  </div></TableCell>}
                </TableRow>)}
                {!recordsQuery.data?.list.length && !recordsQuery.error && <TableRow><TableCell colSpan={5} className="text-center text-muted-foreground">{t('matchSettings.emptyRecords')}</TableCell></TableRow>}
              </>}
            </TableBody></Table>
            {recordsQuery.data && <ItemsPagination page={recordPage} pageSize={recordPageSize} totalPages={Math.max(1, Math.ceil(recordsQuery.data.total / recordPageSize))} onPageChange={(page) => { if (!busy) updateView({ page }); }} onPageSizeChange={(pageSize) => { if (!busy) updateView({ pageSize, page: 1 }); }} pageSizeOptions={ITEM_MATCH_PAGE_SIZES} />}
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>
    <ItemMatchEditDialog mode={editTarget?.mode ?? 'existing'} open={editTarget !== null} initialValues={initialEditValues}
      busy={!!busy} disabled={editTarget?.mode === 'scan' && scanSelectionDisabled} error={mutationError}
      onOpenChange={(open) => { if (!open) { setEditTarget(null); setMutationError(null); } }} onSubmit={saveMatchEdit} />
    <Dialog open={deleting !== null} onOpenChange={(open) => { if (!open && !busy) setDeleting(null); }}><DialogContent><DialogHeader><DialogTitle>{t('matchSettings.deleteTitle')}</DialogTitle><DialogDescription>{t('matchSettings.deleteHint', { folder: deleting?.folder ?? '—', id: deleting?.itemId ?? '—' })}</DialogDescription></DialogHeader>
      {mutationError && <p role="alert" className="text-sm text-destructive">{mutationError}</p>}
      <div className="flex justify-end gap-2"><Button variant="outline" disabled={!!busy} onClick={() => setDeleting(null)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={!!busy} onClick={removeRecord}>{t('matchSettings.confirmDelete')}</Button></div>
    </DialogContent></Dialog>
    <Dialog open={batchDeleting !== null} onOpenChange={(open) => { if (!open && !busy) setBatchDeleting(null); }}>
      <DialogContent className="grid-cols-1 w-[calc(100vw-2rem)] max-h-[calc(100svh-2rem)] overflow-y-auto">
        <DialogHeader><DialogTitle>{t('matchSettings.batchDeleteTitle')}</DialogTitle><DialogDescription>{t('matchSettings.batchDeleteHint', { count: batchDeleting?.length ?? 0 })}</DialogDescription></DialogHeader>
        <ul className="max-h-64 min-w-0 divide-y overflow-y-auto rounded-lg border px-3">
          {batchDeleting?.map((record) => <li key={record.id} className="break-all py-2 text-xs">
            {`#${record.id} · ${record.folder ?? '—'} → #${record.itemId ?? '—'} · ${record.item?.title || record.item?.name || t('matchSettings.missingItem')}`}
          </li>)}
        </ul>
        {mutationError && <p role="alert" className="text-sm text-destructive">{mutationError}</p>}
        <div className="flex justify-end gap-2"><Button variant="outline" disabled={!!busy} onClick={() => setBatchDeleting(null)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={!!busy || !batchDeleting?.length} onClick={removeRecords}>{busy === 'batch-delete' && <Loader2 className="size-4 animate-spin" />}{t('matchSettings.confirmBatchDelete')}</Button></div>
      </DialogContent>
    </Dialog>
  </div>;
}
