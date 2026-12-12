import { deleteMatchRecord, getMatchPaths, getMatchRecords, importMatchFolders, openMatchFolder, saveMatchPaths, scanMatchFolders, updateMatchRecord, type MatchCandidate, type MatchRecord, type MatchScan } from '@/api/item-match';
import { PageHeader } from '@/components/common/PageHeader';
import { ItemsPagination } from '@/components/ItemsPagination';
import { ReferenceItemPicker } from '@/components/edit/ReferenceItemPicker';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ClearableInput } from '@/components/ui/clearable-input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { useItemMatchPageScroll } from '@/hooks/use-item-match-page-scroll';
import { apiErrorMessage } from '@/lib/api-error';
import { ITEM_MATCH_PATH, ITEM_MATCH_PAGE_SIZES, buildItemMatchSearch, itemMatchActiveViewKey, itemMatchViewParsers, loadItemMatchSession, parseItemMatchSearch, saveItemMatchSession, type ItemMatchView } from '@/lib/item-match-page-state';
import { invalidateItemsPageData } from '@/lib/items-page-cache';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { FolderCog, FolderOpen, Loader2, Pencil, Plus, RefreshCw, Save, Search, Trash2, X } from 'lucide-react';
import { useQueryStates } from 'nuqs';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

type ScanRow = { key: string; folder: string; sources: string[]; item: MatchCandidate | null };
const ROW_ACTION_CLASS = 'opacity-0 pointer-events-none transition-opacity group-hover/match-row:opacity-100 group-hover/match-row:pointer-events-auto group-focus-within/match-row:opacity-100 group-focus-within/match-row:pointer-events-auto [@media(hover:none)]:opacity-100 [@media(hover:none)]:pointer-events-auto';
export default function ItemMatchSettingsPage() {
  const { t } = useTranslation();
  usePageTitle(t('matchSettings.title'));
  const queryClient = useQueryClient();
  const location = useLocation();
  const navigate = useNavigate();
  const [params] = useQueryStates(itemMatchViewParsers, { history: 'push' });
  const view = useMemo(() => {
    const routerView = parseItemMatchSearch(location.search);
    const queryView = { ...params, keyword: params.keyword.trim() };
    // nuqs and the router can publish a navigation in separate renders.
    // Never combine the new history key with the previous query parameters.
    return buildItemMatchSearch(queryView) === buildItemMatchSearch(routerView) ? queryView : routerView;
  }, [params, location.search]);
  const { tab, page: recordPage, pageSize: recordPageSize, keyword: search, scanPage, scanPageSize } = view;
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
  const [scan, setScan] = useState<MatchScan | null>(session?.scan ?? null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set(session?.selected));
  const pathsQuery = useQuery({ queryKey: ['items-match-paths'], queryFn: getMatchPaths });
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
    if (pathsBase !== null) saveItemMatchSession({ pathsBase, pathDraft: pathRows.map((row) => row.value), scan, selected: [...selected] });
  }, [pathsBase, pathRows, scan, selected]);
  const dirty = JSON.stringify(pathRows.map((row) => row.value.trim())) !== JSON.stringify(pathsQuery.data?.paths ?? []);
  const [keyword, setKeyword] = useState(search);
  const searchTimer = useRef<ReturnType<typeof setTimeout>>();
  useLayoutEffect(() => {
    clearTimeout(searchTimer.current);
    setKeyword(search);
    return () => clearTimeout(searchTimer.current);
  }, [search, location.key]);
  const changeKeyword = (value: string) => {
    setKeyword(value); clearTimeout(searchTimer.current);
    searchTimer.current = setTimeout(() => {
      if (window.location.pathname === ITEM_MATCH_PATH && (window.history.state?.key ?? 'default') === location.key) {
        updateView({ keyword: value.trim(), page: 1 }, true);
      }
    }, 300);
  };
  const recordsQuery = useQuery({ queryKey: ['items-match', search, recordPage, recordPageSize], queryFn: () => getMatchRecords(search, recordPage, recordPageSize), enabled: tab === 'existing' });
  useEffect(() => {
    if (recordsQuery.data && !recordsQuery.isFetching && !recordsQuery.error) {
      const lastPage = Math.max(1, Math.ceil(recordsQuery.data.total / recordPageSize));
      if (recordPage > lastPage) updateView({ page: lastPage }, true);
    }
  }, [recordsQuery.data, recordsQuery.isFetching, recordsQuery.error, recordPage, recordPageSize, updateView]);
  const [editing, setEditing] = useState<MatchRecord | null>(null);
  const [editItemId, setEditItemId] = useState<number | null>(null);
  const [editFolder, setEditFolder] = useState('');
  const [deleting, setDeleting] = useState<MatchRecord | null>(null);
  const rows = useMemo<ScanRow[]>(() => (scan?.folders ?? []).flatMap<ScanRow>((folder) => folder.candidates.length
    ? folder.candidates.map((item) => ({ key: JSON.stringify([folder.folder, item.id]), folder: folder.folder, sources: folder.sources, item }))
    : [{ key: JSON.stringify([folder.folder, null]), folder: folder.folder, sources: folder.sources, item: null }]), [scan]);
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
  useEffect(() => { if (allCheckboxRef.current) allCheckboxRef.current.indeterminate = selected.size > 0 && !allSelected; }, [selected, allSelected, tab]);
  const resetScan = () => { setScan(null); setSelected(new Set()); updateView({ scanPage: 1 }, true); };
  const invalidateItems = () => {
    invalidateItemsPageData();
    void queryClient.invalidateQueries({ queryKey: ['item'] });
    void queryClient.invalidateQueries({ queryKey: ['item-edit'] });
    void queryClient.invalidateQueries({ queryKey: ['reference-item'] });
  };
  const perform = async (name: string, action: () => Promise<void>) => {
    setBusy(name);
    try { await action(); }
    catch (error) { toast.error(apiErrorMessage(t, error instanceof Error ? error.message : undefined, 'toast.operationFailed')); }
    finally { setBusy(''); }
  };
  const savePaths = () => perform('paths', async () => {
    const result = await saveMatchPaths(pathRows.map((row) => row.value.trim()).filter(Boolean));
    setPathsBase(result.paths);
    setPathRows(result.paths.map((value) => ({ id: ++nextPathId.current, value })));
    queryClient.setQueryData(['items-match-paths'], result);
    resetScan(); invalidateItems(); toast.success(t('toast.saveSuccess'));
  });
  const runScan = () => perform('scan', async () => { const result = await scanMatchFolders(); setScan(result); setSelected(new Set()); updateView({ scanPage: 1 }, true); });
  const importSelected = () => perform('import', async () => {
    const chosen = rows.filter((row) => row.item && selected.has(row.key));
    const result = await importMatchFolders(chosen.map((row) => ({ folder: row.folder, itemId: row.item!.id })));
    const folders = new Set(chosen.map((row) => row.folder));
    setScan((current) => current ? { ...current, folders: current.folders.filter((folder) => !folders.has(folder.folder)) } : null);
    setSelected(new Set()); updateView({ scanPage: 1 }, true); invalidateItems();
    void queryClient.invalidateQueries({ queryKey: ['items-match'] });
    toast.success(t('matchSettings.imported', result));
  });
  const saveRecord = () => perform('edit', async () => {
    if (!editing || !editItemId) return;
    await updateMatchRecord(editing, editItemId, editFolder);
    setEditing(null); resetScan(); invalidateItems();
    await queryClient.invalidateQueries({ queryKey: ['items-match'] }); toast.success(t('toast.saveSuccess'));
  });
  const removeRecord = () => perform('delete', async () => {
    if (!deleting) return;
    await deleteMatchRecord(deleting); setDeleting(null); resetScan(); invalidateItems();
    await queryClient.invalidateQueries({ queryKey: ['items-match'] }); toast.success(t('matchSettings.deleted'));
  });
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
  const itemCell = (item: MatchCandidate | NonNullable<MatchRecord['item']> | null, id: number | null) => (
    <div className="max-w-80 space-y-1 text-xs">
      {item ? <>
        <Link to={`/items/${item.id}`} onClick={captureScroll} className="block rounded-sm font-medium break-all transition-colors hover:text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50">{`#${item.id} · ${item.title || item.name}`}</Link>
        <p className="text-muted-foreground break-all">{item.base} / {item.category}</p><p className="break-all">{item.name}</p>
      </> : <p className="font-medium break-all">{`#${id ?? '—'} · ${t('matchSettings.missingItem')}`}</p>}
    </div>
  );
  const errorBlock = (error: Error | null, retry: () => void) => error && <div role="alert" className="flex items-center gap-3 text-sm text-destructive"><span>{apiErrorMessage(t, error.message, 'toast.operationFailed')}</span><Button variant="outline" size="sm" onClick={retry}>{t('common.retry')}</Button></div>;

  return <div ref={contentRef} className="min-w-0 space-y-6">
    <PageHeader title={t('matchSettings.title')} description={t('matchSettings.description')} icon={<FolderCog className="size-6" />} />
    <Tabs value={tab} onValueChange={(tab) => updateView({ tab: tab as ItemMatchView['tab'] })}>
      <TabsList>
        <TabsTrigger value="paths">{t('matchSettings.paths')}</TabsTrigger>
        <TabsTrigger value="scan">{t('matchSettings.scanTab')}</TabsTrigger>
        <TabsTrigger value="existing">{t('matchSettings.existingTab')}</TabsTrigger>
      </TabsList>
      <TabsContent value="paths" className="mt-3">
        <Card className="min-w-0">
          <CardHeader className="flex-row items-center justify-between gap-3"><CardTitle>{t('matchSettings.paths')}</CardTitle><Button disabled={!!busy || pathsQuery.isPending || !!pathsQuery.error || !dirty} onClick={savePaths}><Save className="size-4" />{t('matchSettings.savePaths')}</Button></CardHeader>
          <CardContent className="space-y-3">
            <p className="text-sm text-muted-foreground">{t('matchSettings.pathsHint')}</p>
            {errorBlock(pathsQuery.error, () => { void pathsQuery.refetch(); })}
            {pathsQuery.isPending ? <Loader2 className="size-5 animate-spin" /> : pathRows.map((row, index) => <div key={row.id} className="flex min-w-0 items-center gap-2">
              <ClearableInput className="min-w-0 flex-1 text-sm" value={row.value} aria-label={t('matchSettings.pathLabel', { index: index + 1 })} placeholder={t('matchSettings.pathPlaceholder')} clearLabel={t('common.clear')} disabled={!!busy}
                onChange={(event) => setPathRows((current) => current.map((entry) => entry.id === row.id ? { ...entry, value: event.target.value } : entry))} />
              <Button size="icon" variant="ghost" disabled={!!busy} aria-label={t('matchSettings.removePath', { index: index + 1 })} onClick={() => setPathRows((current) => current.filter((entry) => entry.id !== row.id))}><X className="size-4" /></Button>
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
            <Button disabled={!!busy || dirty || selected.size === 0} onClick={importSelected}>{t('matchSettings.import', { count: selected.size })}</Button>
          </div></CardHeader>
          <CardContent className="space-y-4">
            <p className="text-sm text-muted-foreground">{t('matchSettings.scanHint')}</p>
            {dirty && <p className="text-xs text-muted-foreground">{t('matchSettings.unsaved')}</p>}
            {scan && <p className="text-xs text-muted-foreground">{t('matchSettings.scanSummary', { count: scan.folders.length, skipped: scan.skipped })}</p>}
            {scan?.warnings.map((warning) => <p key={warning.path} role="alert" className="break-all text-sm text-amber-600 dark:text-amber-400">{t('matchSettings.unavailable', { path: warning.path })}</p>)}
            {scan ? <>
              <div className="flex gap-2"><Button size="sm" variant="outline" disabled={!!busy || !validRows.length} onClick={() => setSelected(new Set(validRows.map((row) => row.key)))}>{t('matchSettings.selectAll')}</Button><Button size="sm" variant="ghost" disabled={!!busy || selected.size === 0} onClick={() => setSelected(new Set())}>{t('matchSettings.clearSelection')}</Button></div>
              <Table className="min-w-[680px]"><TableHeader><TableRow>
                <TableHead><input ref={allCheckboxRef} type="checkbox" className="size-4 accent-primary" checked={allSelected} disabled={!!busy || !validRows.length} aria-label={t('matchSettings.selectAll')} onChange={(event) => setSelected(event.target.checked ? new Set(validRows.map((row) => row.key)) : new Set())} /></TableHead>
                <TableHead>{t('matchSettings.folder')}</TableHead><TableHead>{t('matchSettings.item')}</TableHead><TableHead>{t('matchSettings.reason')}</TableHead>
              </TableRow></TableHeader><TableBody>
                {rows.slice((scanPage - 1) * scanPageSize, scanPage * scanPageSize).map((row) => <TableRow key={row.key} className="group/match-row" data-state={selected.has(row.key) ? 'selected' : undefined}>
                  <TableCell><input type="checkbox" className="size-4 accent-primary" aria-label={t('matchSettings.selectRow', { folder: row.folder, id: row.item?.id ?? '' })} checked={selected.has(row.key)} disabled={!!busy || !row.item} onChange={(event) => setSelected((current) => { const next = new Set(current); if (event.target.checked) next.add(row.key); else next.delete(row.key); return next; })} /></TableCell>
                  <TableCell>{folderCell(row.folder)}<p className="max-w-72 break-all text-xs text-muted-foreground" title={row.sources.join('\n')}>{row.sources.join(' · ')}</p></TableCell>
                  <TableCell>{row.item ? itemCell(row.item, row.item.id) : <span className="text-xs text-muted-foreground">{t('matchSettings.unmatched')}</span>}</TableCell>
                  <TableCell className="text-xs">{row.item && <>{t(`matchSettings.reason_${row.item.matchedBy}`)}{row.item.categoryMatched && <p className="mt-1 text-muted-foreground">{t('matchSettings.categoryMatched')}</p>}</>}</TableCell>
                </TableRow>)}
                {!rows.length && <TableRow><TableCell colSpan={4} className="text-center text-muted-foreground">{t('matchSettings.emptyScan')}</TableCell></TableRow>}
              </TableBody></Table>
              {rows.length > 0 && <ItemsPagination page={scanPage} pageSize={scanPageSize} totalPages={Math.ceil(rows.length / scanPageSize)} onPageChange={(scanPage) => updateView({ scanPage })} onPageSizeChange={(scanPageSize) => updateView({ scanPageSize, scanPage: 1 })} pageSizeOptions={ITEM_MATCH_PAGE_SIZES} />}
            </> : <p className="text-sm text-muted-foreground">{t('matchSettings.startScan')}</p>}
          </CardContent>
        </Card>
      </TabsContent>
      <TabsContent value="existing" className="mt-3">
        <Card className="min-w-0"><CardHeader className="flex-row flex-wrap items-center justify-between gap-3"><CardTitle>{t('matchSettings.existingTab')}</CardTitle><Button variant="outline" size="sm" disabled={!!busy || recordsQuery.isFetching} onClick={() => { void recordsQuery.refetch(); }}><RefreshCw className="size-4" />{t('matchSettings.refresh')}</Button></CardHeader>
          <CardContent className="space-y-4">
            <ClearableInput value={keyword} onChange={(event) => changeKeyword(event.target.value)} placeholder={t('matchSettings.searchPlaceholder')} aria-label={t('matchSettings.searchPlaceholder')} clearLabel={t('common.clear')} />
            {errorBlock(recordsQuery.error, () => { void recordsQuery.refetch(); })}
            {recordsQuery.isPending ? <Loader2 className="size-5 animate-spin" /> : <Table className="min-w-[680px]"><TableHeader><TableRow><TableHead>{t('matchSettings.folder')}</TableHead><TableHead>{t('matchSettings.item')}</TableHead><TableHead>{t('matchSettings.filesInside')}</TableHead><TableHead>{t('matchSettings.actions')}</TableHead></TableRow></TableHeader><TableBody>
              {recordsQuery.data?.list.map((record) => <TableRow key={record.id} className="group/match-row"><TableCell>{folderCell(record.folder)}</TableCell><TableCell>{itemCell(record.item, record.itemId)}</TableCell><TableCell>{record.filesInside ?? '—'}</TableCell><TableCell><div className={`flex gap-1 ${ROW_ACTION_CLASS}`}>
                <Button size="icon" variant="ghost" disabled={!!busy} aria-label={t('matchSettings.editRow', { id: record.id })} onClick={() => { setEditing(record); setEditItemId(record.itemId); setEditFolder(record.folder ?? ''); }}><Pencil className="size-4" /></Button>
                <Button size="icon" variant="ghost" disabled={!!busy} className="text-destructive" aria-label={t('matchSettings.deleteRow', { id: record.id })} onClick={() => setDeleting(record)}><Trash2 className="size-4" /></Button>
              </div></TableCell></TableRow>)}
              {!recordsQuery.data?.list.length && <TableRow><TableCell colSpan={4} className="text-center text-muted-foreground">{t('matchSettings.emptyRecords')}</TableCell></TableRow>}
            </TableBody></Table>}
            {recordsQuery.data && <ItemsPagination page={recordPage} pageSize={recordPageSize} totalPages={Math.max(1, Math.ceil(recordsQuery.data.total / recordPageSize))} onPageChange={(page) => updateView({ page })} onPageSizeChange={(pageSize) => updateView({ pageSize, page: 1 })} pageSizeOptions={ITEM_MATCH_PAGE_SIZES} />}
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>
    <Dialog open={editing !== null} onOpenChange={(open) => { if (!open && !busy) setEditing(null); }}><DialogContent className="grid-cols-1 w-[calc(100vw-2rem)] max-h-[calc(100svh-2rem)] overflow-y-auto"><DialogHeader><DialogTitle>{t('matchSettings.editTitle')}</DialogTitle><DialogDescription>{t('matchSettings.editHint')}</DialogDescription></DialogHeader>
      <div className="min-w-0 space-y-2"><Label htmlFor="match-record-folder">{t('matchSettings.folder')}</Label><ClearableInput id="match-record-folder" className="min-w-0" value={editFolder} onChange={(event) => setEditFolder(event.target.value)} clearLabel={t('common.clear')} disabled={!!busy} /></div>
      <div className="min-w-0 space-y-2"><Label htmlFor="match-record-item">{t('matchSettings.item')}</Label><ReferenceItemPicker id="match-record-item" value={editItemId} currentItemId={0} onValueChange={setEditItemId} active={editing !== null} disabled={!!busy} /></div>
      <p className="text-sm text-muted-foreground">{t('matchSettings.filesInside')}: {editing?.filesInside ?? '—'}</p>
      <div className="flex flex-wrap justify-end gap-2"><Button variant="outline" disabled={!!busy} onClick={() => setEditing(null)}>{t('common.cancel')}</Button><Button disabled={!!busy || !editItemId || !editFolder.trim()} onClick={saveRecord}>{t('matchSettings.saveRecord')}</Button></div>
    </DialogContent></Dialog>
    <Dialog open={deleting !== null} onOpenChange={(open) => { if (!open && !busy) setDeleting(null); }}><DialogContent><DialogHeader><DialogTitle>{t('matchSettings.deleteTitle')}</DialogTitle><DialogDescription>{t('matchSettings.deleteHint', { folder: deleting?.folder ?? '—', id: deleting?.itemId ?? '—' })}</DialogDescription></DialogHeader>
      <div className="flex justify-end gap-2"><Button variant="outline" disabled={!!busy} onClick={() => setDeleting(null)}>{t('common.cancel')}</Button><Button variant="destructive" disabled={!!busy} onClick={removeRecord}>{t('matchSettings.confirmDelete')}</Button></div>
    </DialogContent></Dialog>
  </div>;
}
