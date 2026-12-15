import {
  clearVisitStats,
  fetchVisitLogs,
  fetchVisitStats,
  type ClearScope,
  type VisitRange,
  type VisitStatEntry,
  type VisitStatKind,
  type VisitStatUser,
} from '@/api/stats';
import { PageHeader } from '@/components/common/PageHeader';
import { ItemsPagination } from '@/components/ItemsPagination';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAuth } from '@/hooks/use-auth';
import {
  useHistoryPageScroll,
  type HistoryPageScroll,
  type HistoryPageScrollAdapter,
} from '@/hooks/use-history-page-scroll';
import { usePageTitle } from '@/hooks/use-page-title-context';
import { getResBaseList } from '@/lib/config-store';
import { buildItemsKeywordSearch } from '@/lib/items-page-cache';
import { resolveTagUrl } from '@/lib/resource-url';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { BarElement, CategoryScale, Chart as ChartJS, LinearScale, Tooltip } from 'chart.js';
import { BarChart3, CalendarDays, Loader2, RotateCcw, Trash2, User } from 'lucide-react';
import { parseAsInteger, parseAsString, useQueryStates } from 'nuqs';
import { useMemo, useRef, useState } from 'react';
import { Bar } from 'react-chartjs-2';
import { useTranslation } from 'react-i18next';
import { useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';

ChartJS.register(CategoryScale, LinearScale, BarElement, Tooltip);

const KINDS: VisitStatKind[] = ['keyword', 'base', 'category', 'subcategory', 'tag', 'item'];

const TAB_VALUES = new Set<string>(KINDS);

const KIND_FILTER_VALUES = new Set<string>(['all', ...KINDS]);

const RANGE_VALUES = ['all', 'today', '7d', '30d', '90d', '6m', '1y'] as const;
const STATS_PATH = '/stats';
const statsScrollStates = new Map<string, HistoryPageScroll>();

function canonicalizeStatsSearch(search: string): string {
  const params = new URLSearchParams(search);
  const next = new URLSearchParams();
  const mode = params.get('mode') === 'logs' ? 'logs' : 'stats';
  const rawTab = params.get('tab') ?? '';
  const tab = TAB_VALUES.has(rawTab) ? rawTab : 'keyword';
  const rawKind = params.get('kind') ?? '';
  const kind = KIND_FILTER_VALUES.has(rawKind) ? rawKind : 'all';
  const user = (params.get('user') ?? '').trim();
  const rawRange = params.get('range') ?? '';
  const range = (RANGE_VALUES as readonly string[]).includes(rawRange) ? rawRange : '6m';
  const page = Number(params.get('page'));
  const size = Number(params.get('size'));
  if (mode !== 'stats') next.set('mode', mode);
  if (tab !== 'keyword') next.set('tab', tab);
  if (kind !== 'all') next.set('kind', kind);
  if (user && user !== 'me') next.set('user', user);
  if (range !== '6m') next.set('range', range);
  if (Number.isSafeInteger(page) && page > 1) next.set('page', String(page));
  if (Number.isSafeInteger(size) && size > 0 && size !== 20) next.set('size', String(size));
  return next.size ? `?${next}` : '';
}

const statsScrollAdapter: HistoryPageScrollAdapter = {
  pathname: STATS_PATH,
  canonicalizeSearch: canonicalizeStatsSearch,
  loadScroll: (key) => statsScrollStates.get(key),
  saveScroll: (key, value) => {
    statsScrollStates.set(key, { ...value });
  },
};

/** Segmented control styles aligned with ItemsPage resource-type switch. */
const statsSegmentListClass =
  'h-auto min-h-9 flex-wrap justify-start gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30';
const statsSegmentTriggerClass =
  'h-7 rounded-md px-3 text-xs font-medium transition-all duration-200 active:scale-95 data-[state=active]:font-semibold data-[state=active]:text-primary data-[state=inactive]:text-muted-foreground hover:data-[state=inactive]:text-foreground';

// View state (stats/logs mode, active tab, kind filter, user selection and
// logs pagination) lives in the URL (history: push) so browser back returns to
// the previous page/view and restores its scroll position.
const statsViewParsers = {
  mode: parseAsString.withDefault('stats'),
  tab: parseAsString.withDefault('keyword'),
  kind: parseAsString.withDefault('all'),
  // 'me' (default) = the signed-in user, 'all' = every user, or a numeric id.
  user: parseAsString.withDefault('me'),
  range: parseAsString.withDefault('6m'),
  page: parseAsInteger.withDefault(1),
  size: parseAsInteger.withDefault(20),
};

function displayLabel(
  kind: VisitStatKind,
  entry: { value: string; label?: string | null },
): string {
  if (kind === 'base') {
    return getResBaseList().find((b) => b.name === entry.value)?.label ?? entry.value;
  }
  if (kind === 'item') {
    return entry.label ?? `#${entry.value}`;
  }
  return entry.value;
}

function statsEntryUrl(kind: VisitStatKind, value: string): string {
  if (kind === 'keyword') return `/items${buildItemsKeywordSearch(value)}`;
  if (kind === 'item') return `/items/${value}`;
  return resolveTagUrl(kind, value);
}

// The backend stores times as "YYYY-MM-DD HH:mm:ss" in server-local time (no
// offset). Swap the space for a "T" so Date parses it as spec-compliant local
// time in every browser.
function parseVisitTime(value: string): Date {
  return new Date(value.includes(' ') ? value.replace(' ', 'T') : value);
}

function formatVisitTime(lastVisitAt?: string | null): string {
  if (!lastVisitAt) return '-';
  const date = parseVisitTime(lastVisitAt);
  return Number.isNaN(date.getTime()) ? lastVisitAt : date.toLocaleString();
}

// Compact variant for narrow screens: "MM-DD HH:mm" style via the locale.
function formatVisitTimeShort(lastVisitAt?: string | null): string {
  if (!lastVisitAt) return '-';
  const date = parseVisitTime(lastVisitAt);
  if (Number.isNaN(date.getTime())) return lastVisitAt;
  return date.toLocaleString(undefined, {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function VisitStatsSection({
  kind,
  entries,
  onNavigate,
}: {
  kind: VisitStatKind;
  entries: VisitStatEntry[];
  onNavigate: () => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  if (entries.length === 0) {
    return (
      <div className="text-muted-foreground py-16 text-center text-sm">{t('stats.empty')}</div>
    );
  }

  const top = entries.slice(0, 10);
  const chartData = {
    labels: top.map((entry) => displayLabel(kind, entry)),
    datasets: [
      {
        data: top.map((entry) => entry.count),
        backgroundColor: 'rgba(214, 93, 58, 0.7)',
        borderRadius: 4,
        maxBarThickness: 24,
      },
    ],
  };

  return (
    <div className="space-y-6">
      <Card className="border-border/40 bg-card/40 rounded-xl shadow-sm backdrop-blur-sm">
        <CardHeader>
          <CardTitle className="text-base">{t('stats.chartTitle')}</CardTitle>
        </CardHeader>
        <CardContent>
          <div className="w-full min-w-0" style={{ height: `${top.length * 32 + 48}px` }}>
            <Bar
              data={chartData}
              options={{
                indexAxis: 'y',
                responsive: true,
                maintainAspectRatio: false,
                plugins: { legend: { display: false } },
                scales: {
                  x: { beginAtZero: true, ticks: { precision: 0 } },
                  y: {
                    grid: { display: false },
                    ticks: {
                      font: { size: 10 },
                      callback(value) {
                        const label = this.getLabelForValue(Number(value));
                        return label.length > 12 ? `${label.slice(0, 12)}…` : label;
                      },
                    },
                  },
                },
              }}
            />
          </div>
        </CardContent>
      </Card>

      <Card className="border-border/40 bg-card/40 rounded-xl shadow-sm backdrop-blur-sm">
        <CardContent className="px-2 sm:px-4">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-8 sm:w-12">{t('stats.table.rank')}</TableHead>
                <TableHead>{t('stats.table.value')}</TableHead>
                <TableHead className="w-16 text-right sm:w-24">{t('stats.table.count')}</TableHead>
                <TableHead className="hidden w-48 sm:table-cell">
                  {t('stats.table.lastVisitAt')}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {entries.map((entry, index) => (
                <TableRow
                  key={entry.value}
                  className="cursor-pointer"
                  onClick={() => {
                    onNavigate();
                    navigate(statsEntryUrl(kind, entry.value));
                  }}
                >
                  <TableCell className="text-muted-foreground">{index + 1}</TableCell>
                  <TableCell className="max-w-0 truncate font-medium">
                    {displayLabel(kind, entry)}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">{entry.count}</TableCell>
                  <TableCell className="text-muted-foreground hidden text-xs sm:table-cell">
                    {formatVisitTime(entry.lastVisitAt)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}

function userDisplayName(
  user: { userId?: number; id?: number; username?: string | null },
  unknownLabel: string,
): string {
  const id = user.userId ?? user.id ?? 0;
  return user.username ?? `${unknownLabel} (#${id})`;
}

function VisitLogsSection({
  data,
  isLoading,
  isError,
  onRetry,
  userId,
  kind,
  onPageChange,
  onPageSizeChange,
  onNavigate,
}: {
  data: Awaited<ReturnType<typeof fetchVisitLogs>> | undefined;
  isLoading: boolean;
  isError: boolean;
  onRetry: () => void;
  userId: number;
  kind: string;
  onPageChange: (page: number) => void;
  onPageSizeChange: (pageSize: number) => void;
  onNavigate: () => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();

  const logs = data?.success ? data.data : undefined;
  const showKindColumn = kind === 'all';
  const showUserColumn = userId === 0;

  if (isLoading) {
    return (
      <div className="text-muted-foreground flex items-center justify-center gap-2 py-16 text-sm">
        <Loader2 className="size-4 animate-spin" />
        {t('common.loading')}
      </div>
    );
  }
  if (isError || (data && !data.success) || !logs) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 py-16 text-center text-sm text-muted-foreground">
        <span>{t('stats.loadError')}</span>
        <Button variant="outline" size="sm" onClick={onRetry}>
          {t('common.retry')}
        </Button>
      </div>
    );
  }
  if (logs.list.length === 0) {
    return (
      <div className="text-muted-foreground py-16 text-center text-sm">{t('stats.empty')}</div>
    );
  }

  return (
    <Card className="border-border/40 bg-card/40 rounded-xl shadow-sm backdrop-blur-sm">
      <CardContent className="px-2 sm:px-4">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-24 sm:w-44">{t('stats.table.time')}</TableHead>
              {showUserColumn && (
                <TableHead className="w-20 sm:w-32">{t('stats.table.user')}</TableHead>
              )}
              {showKindColumn && (
                <TableHead className="hidden w-24 sm:table-cell">
                  {t('stats.table.kind')}
                </TableHead>
              )}
              <TableHead>{t('stats.table.value')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {logs.list.map((entry, index) => (
              <TableRow
                key={`${entry.visitedAt}-${entry.kind}-${entry.value}-${index}`}
                className="cursor-pointer"
                onClick={() => {
                  onNavigate();
                  navigate(statsEntryUrl(entry.kind, entry.value));
                }}
              >
                <TableCell className="text-muted-foreground text-xs">
                  <span className="sm:hidden">{formatVisitTimeShort(entry.visitedAt)}</span>
                  <span className="hidden sm:inline">{formatVisitTime(entry.visitedAt)}</span>
                </TableCell>
                {showUserColumn && (
                  <TableCell className="max-w-0 truncate text-xs">
                    {userDisplayName(entry, t('stats.unknownUser'))}
                  </TableCell>
                )}
                {showKindColumn && (
                  <TableCell className="text-muted-foreground hidden text-xs sm:table-cell">
                    {t(`stats.kind.${entry.kind}`)}
                  </TableCell>
                )}
                <TableCell className="max-w-0 font-medium">
                  <div className="truncate">{displayLabel(entry.kind, entry)}</div>
                  {showKindColumn && (
                    <div className="text-muted-foreground text-[10px] font-normal sm:hidden">
                      {t(`stats.kind.${entry.kind}`)}
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {logs.pages > 1 && (
          <div className="mt-2 pb-2">
            <ItemsPagination
              page={logs.page}
              pageSize={logs.pageSize}
              totalPages={logs.pages}
              onPageChange={onPageChange}
              onPageSizeChange={onPageSizeChange}
              pageSizeOptions={[10, 20, 50, 100]}
            />
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function UserSelect({
  users,
  userId,
  onChange,
}: {
  users: VisitStatUser[];
  userId: number;
  onChange: (userId: number) => void;
}) {
  const { t } = useTranslation();

  return (
    <Select
      value={String(userId)}
      onValueChange={(value) => onChange(Number(value) || 0)}
    >
      <SelectTrigger className="h-9 w-auto max-w-40 rounded-lg text-xs sm:max-w-52">
        <User className="size-3.5 shrink-0 text-zinc-400" />
        <SelectValue className="truncate" />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="0" className="text-xs">
          {t('stats.allUsers')}
        </SelectItem>
        {users.map((user) => (
          <SelectItem key={user.id} value={String(user.id)} className="text-xs">
            {userDisplayName(user, t('stats.unknownUser'))}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function RangeSelect({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();

  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger className="h-9 w-auto rounded-lg text-xs">
        <CalendarDays className="size-3.5 shrink-0 text-zinc-400" />
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {RANGE_VALUES.map((range) => (
          <SelectItem key={range} value={range} className="text-xs">
            {t(`stats.range.${range}`)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

export default function StatsPage() {
  const { t } = useTranslation();
  usePageTitle(t('stats.title'));
  const [clearOpen, setClearOpen] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [clearScope, setClearScope] = useState<'all' | ClearScope>('1y');
  const queryClient = useQueryClient();
  const location = useLocation();
  const contentRef = useRef<HTMLDivElement>(null);
  const [
    { mode, tab, kind, user: userParam, range, page: logPage, size: logPageSize },
    setViewParams,
  ] = useQueryStates(statsViewParsers, {
    history: 'push',
  });
  const { user: authUser } = useAuth();
  const currentUserId = authUser?.id ?? 0;
  const activeMode = mode === 'logs' ? 'logs' : 'stats';
  const activeTab = TAB_VALUES.has(tab) ? tab : 'keyword';
  const activeKind = KIND_FILTER_VALUES.has(kind) ? kind : 'all';
  const activeRange = (RANGE_VALUES as readonly string[]).includes(range) ? range : '6m';
  const rangeFilter = activeRange === 'all' ? undefined : (activeRange as VisitRange);
  const userId =
    userParam === 'all' ? 0 : userParam === 'me' ? currentUserId : Number(userParam) || 0;
  const kindFilter = activeKind === 'all' ? undefined : (activeKind as VisitStatKind);

  const { data, isLoading, isPending, isFetching, isError, refetch } = useQuery({
    queryKey: ['visit-stats', userId, activeRange],
    queryFn: ({ signal }) => fetchVisitStats(userId || undefined, rangeFilter, undefined, signal),
  });
  const logsQuery = useQuery({
    queryKey: ['visit-logs', userId, activeKind, rangeFilter ?? 'all', logPage, logPageSize],
    queryFn: ({ signal }) =>
      fetchVisitLogs(userId || undefined, kindFilter, rangeFilter, logPage, logPageSize, signal),
    enabled: activeMode === 'logs',
  });

  const activeViewKey = useMemo(
    () =>
      JSON.stringify([
        activeMode,
        activeMode === 'stats' ? activeTab : activeKind,
        userId,
        activeRange,
        activeMode === 'logs' ? logPage : 1,
        activeMode === 'logs' ? logPageSize : 20,
      ]),
    [activeMode, activeTab, activeKind, userId, activeRange, logPage, logPageSize],
  );
  const scrollReady =
    !isPending &&
    !isFetching &&
    (activeMode !== 'logs' || (!logsQuery.isPending && !logsQuery.isFetching));
  const captureScroll = useHistoryPageScroll(
    statsScrollAdapter,
    location,
    activeViewKey,
    scrollReady,
    contentRef,
  );

  const stats = data?.success ? data.data : undefined;

  const selectUsers = (() => {
    const list = stats?.users ?? [];
    if (currentUserId > 0 && !list.some((u) => u.id === currentUserId)) {
      return [{ id: currentUserId, username: authUser?.username }, ...list];
    }
    return list;
  })();

  const handleClear = async () => {
    setClearing(true);
    try {
      const res = await clearVisitStats(clearScope === 'all' ? undefined : clearScope);
      setClearOpen(false);
      if (res.success) {
        toast.success(t('stats.cleared'));
        void queryClient.invalidateQueries({ queryKey: ['visit-stats'] });
        void queryClient.invalidateQueries({ queryKey: ['visit-logs'] });
      } else {
        toast.error(res.message ?? t('toast.operationFailed'));
      }
    } catch {
      toast.error(t('toast.apiUnreachable'));
    } finally {
      setClearing(false);
    }
  };

  const openClearDialog = () => {
    setClearScope('1y');
    setClearOpen(true);
  };

  return (
    <div ref={contentRef} className="animate-fade-in-up space-y-6">
      <PageHeader
        title={t('stats.title')}
        description={t('stats.description')}
        icon={<BarChart3 className="text-primary size-6" />}
        actions={
          <>
            <UserSelect
              users={selectUsers}
              userId={userId}
              onChange={(id) =>
                void setViewParams({
                  user: id === 0 ? 'all' : id === currentUserId ? null : String(id),
                  page: null,
                })
              }
            />
            <RangeSelect
              value={activeRange}
              onChange={(value) =>
                void setViewParams({ range: value === '6m' ? null : value, page: null })
              }
            />
            <Button
              variant="outline"
              size="sm"
              className="h-9 text-xs"
              aria-label={t('stats.refresh')}
              onClick={() => void refetch()}
            >
              <RotateCcw className="size-3.5" />
              <span className="hidden sm:inline">{t('stats.refresh')}</span>
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-9 text-xs text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-950/20"
              aria-label={t('stats.clear')}
              onClick={openClearDialog}
            >
              <Trash2 className="size-3.5" />
              <span className="hidden sm:inline">{t('stats.clear')}</span>
            </Button>
          </>
        }
      />

      {isLoading ? (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-24 text-sm">
          <Loader2 className="size-4 animate-spin" />
          {t('common.loading')}
        </div>
      ) : isError || !stats ? (
        <div className="text-muted-foreground py-24 text-center text-sm">
          {t('stats.loadError')}
        </div>
      ) : (
        <div>
          {(() => {
            const modeSwitch = (
              <Tabs
                value={activeMode}
                onValueChange={(value) =>
                  void setViewParams({ mode: value === 'stats' ? null : value, page: null })
                }
              >
                <TabsList className={statsSegmentListClass}>
                  <TabsTrigger value="stats" className={statsSegmentTriggerClass}>
                    {t('stats.mode.stats')}
                  </TabsTrigger>
                  <TabsTrigger value="logs" className={statsSegmentTriggerClass}>
                    {t('stats.mode.logs')}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            );

            if (activeMode === 'stats') {
              const handleTabChange = (value: string) => {
                void setViewParams({ tab: value === 'keyword' ? null : value });
              };
              return (
                <div>
                  <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
                    <Tabs value={activeTab} onValueChange={handleTabChange}>
                      <TabsList className={statsSegmentListClass}>
                        {KINDS.map((kind) => (
                          <TabsTrigger key={kind} value={kind} className={statsSegmentTriggerClass}>
                            {t(`stats.kind.${kind}`)}
                          </TabsTrigger>
                        ))}
                      </TabsList>
                    </Tabs>
                    {modeSwitch}
                  </div>
                  <Tabs value={activeTab} onValueChange={handleTabChange}>
                    {KINDS.map((kind) => (
                      <TabsContent key={kind} value={kind}>
                        <VisitStatsSection
                          kind={kind}
                          entries={stats.kinds[kind] ?? []}
                          onNavigate={captureScroll}
                        />
                      </TabsContent>
                    ))}
                  </Tabs>
                </div>
              );
            }

            return (
              <div>
                <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
                  <Tabs
                    value={activeKind}
                    onValueChange={(value) =>
                      void setViewParams({ kind: value === 'all' ? null : value, page: null })
                    }
                  >
                    <TabsList className={statsSegmentListClass}>
                      <TabsTrigger value="all" className={statsSegmentTriggerClass}>
                        {t('stats.allKinds')}
                      </TabsTrigger>
                      {KINDS.map((kind) => (
                        <TabsTrigger key={kind} value={kind} className={statsSegmentTriggerClass}>
                          {t(`stats.kind.${kind}`)}
                        </TabsTrigger>
                      ))}
                    </TabsList>
                  </Tabs>
                  {modeSwitch}
                </div>
                <VisitLogsSection
                  data={logsQuery.data}
                  isLoading={logsQuery.isLoading}
                  isError={logsQuery.isError}
                  onRetry={() => void logsQuery.refetch()}
                  userId={userId}
                  kind={activeKind}
                  onPageChange={(page) => void setViewParams({ page: page === 1 ? null : page })}
                  onPageSizeChange={(size) =>
                    void setViewParams({ size: size === 20 ? null : size, page: null })
                  }
                  onNavigate={captureScroll}
                />
              </div>
            );
          })()}
        </div>
      )}

      <Dialog open={clearOpen} onOpenChange={setClearOpen}>
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('stats.clearConfirmTitle')}</DialogTitle>
            <DialogDescription>
              {t('stats.clearConfirmBody', { scope: t(`stats.clearScope.${clearScope}`) })}
            </DialogDescription>
          </DialogHeader>
          <div>
            <Select
              value={clearScope}
              onValueChange={(value) => setClearScope(value as 'all' | ClearScope)}
            >
              <SelectTrigger className="h-9 w-full rounded-lg text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(['6m', '1y', 'all'] as const).map((scope) => (
                  <SelectItem key={scope} value={scope} className="text-xs">
                    {t(`stats.clearScope.${scope}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="outline" size="sm" onClick={() => setClearOpen(false)}>
              {t('common.cancel')}
            </Button>
            <Button variant="destructive" size="sm" disabled={clearing} onClick={handleClear}>
              {clearing && <Loader2 className="size-3.5 animate-spin" />}
              {t('stats.clear')}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
