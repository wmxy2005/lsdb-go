import {
  createCmdSchedule,
  deleteCmdSchedule,
  listCmdSchedules,
  getCmdScheduleResult,
  runCmdScheduleNow,
  updateCmdSchedule,
  type CmdSchedule,
} from '@/api/cmd';
import { ConsoleDialog, type CommandTaskRef, type ConsoleHistory } from '@/components/ConsoleDialog';
import { PageHeader } from '@/components/common/PageHeader';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { EditSection } from '@/components/edit/EditSection';
import { ClearableInput } from '@/components/ui/clearable-input';
import { DatePicker } from '@/components/ui/date-picker';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Card } from '@/components/ui/card';
import { cn } from '@/lib/utils';
import {
  PRESET_NAMES,
  emptyForm,
  buildCronExpr,
  formToInput,
  scheduleToForm,
  scheduleTimingLabel,
  formatDateTime,
  type CronPreset,
  type FormState,
} from '@/lib/schedule-form';
import {
  CalendarClock,
  Loader2,
  Maximize2,
  Minimize2,
  Pencil,
  Play,
  Plus,
  Save,
  Trash2,
  X,
  Power,
  RotateCcw,
  Folder,
  RefreshCw,
  Terminal,
  CheckCircle2,
  AlertCircle,
  Clock,
  CircleHelp,
} from 'lucide-react';
import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

const FIELD_CONTROL =
  'h-9 w-full min-w-0 bg-background/50 border-border/60 rounded-lg text-xs shadow-none';
const FIELD_LABEL = 'text-xs font-semibold text-zinc-500 dark:text-zinc-400';
const PARAM_BADGE_CLASS =
  'rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5 lg:min-w-0 lg:max-w-[60%] lg:shrink-0 lg:truncate';

const HOURS = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, '0'));
const MINUTES = Array.from({ length: 60 }, (_, i) => String(i).padStart(2, '0'));

function splitDateTimeLocal(local: string) {
  if (!local || !local.includes('T')) return { date: '', hour: '03', minute: '00' };
  const [date, time = '03:00'] = local.split('T');
  const [hour = '03', minute = '00'] = time.split(':');
  return { date, hour: hour.padStart(2, '0'), minute: minute.padStart(2, '0') };
}

function joinDateTimeLocal(date: string, hour: string, minute: string) {
  if (!date) return '';
  return `${date}T${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`;
}

function splitTimeOfDay(time: string) {
  const [hour = '03', minute = '00'] = (time || '03:00').split(':');
  return { hour: hour.padStart(2, '0'), minute: minute.padStart(2, '0') };
}

function joinTimeOfDay(hour: string, minute: string) {
  return `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`;
}

const SEGMENT_TRIGGER_CLASS =
  'h-7 min-w-0 flex-1 rounded-md px-2 text-xs font-semibold data-[state=active]:text-primary data-[state=inactive]:text-muted-foreground hover:data-[state=inactive]:text-foreground';

function ScheduleHelp({ label, text, descriptionId }: {
  label: string;
  text: string;
  descriptionId?: string;
}) {
  const { t } = useTranslation();
  const generatedId = useId();
  const hintId = descriptionId ?? generatedId;
  const helpLabel = t('tool.schedule.helpLabel', { label });
  return (
    <>
      <span id={hintId} className="sr-only">{text}</span>
      <Popover>
        <PopoverTrigger asChild>
          <button
            type="button"
            aria-label={helpLabel}
            aria-describedby={hintId}
            className="inline-flex size-5 shrink-0 items-center justify-center rounded-md text-muted-foreground/70 transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
          >
            <CircleHelp className="size-3.5" />
          </button>
        </PopoverTrigger>
        <PopoverContent aria-label={helpLabel} className="w-72 max-w-[calc(100vw-2rem)] text-xs leading-relaxed">
          {text}
        </PopoverContent>
      </Popover>
    </>
  );
}

function TimeSelectPair({
  hour,
  minute,
  onHourChange,
  onMinuteChange,
}: {
  hour: string;
  minute: string;
  onHourChange: (v: string) => void;
  onMinuteChange: (v: string) => void;
}) {
  return (
    <div className="flex h-9 items-center gap-1.5 rounded-lg border border-border/60 bg-background/50 px-2 shadow-none">
      <Clock className="size-3.5 shrink-0 text-zinc-400" />
      <Select value={hour} onValueChange={onHourChange}>
        <SelectTrigger className="h-7 w-[4.25rem] min-w-[4.25rem] shrink-0 border-0 bg-transparent px-1.5 text-xs shadow-none focus:ring-0">
          <SelectValue />
        </SelectTrigger>
        <SelectContent className="max-h-56 rounded-lg border-border/40">
          {HOURS.map((h) => (
            <SelectItem key={h} value={h} className="text-xs font-mono rounded-md">
              {h}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <span className="text-xs font-semibold text-muted-foreground">:</span>
      <Select value={minute} onValueChange={onMinuteChange}>
        <SelectTrigger className="h-7 w-[4.25rem] min-w-[4.25rem] shrink-0 border-0 bg-transparent px-1.5 text-xs shadow-none focus:ring-0">
          <SelectValue />
        </SelectTrigger>
        <SelectContent className="max-h-56 rounded-lg border-border/40">
          {MINUTES.map((m) => (
            <SelectItem key={m} value={m} className="text-xs font-mono rounded-md">
              {m}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

function getCommandStyle(name: string) {
  switch (name) {
    case 'shutdown':
      return {
        bg: 'bg-rose-500/10 text-rose-500 border-rose-500/20 dark:bg-rose-500/20',
        icon: Power,
      };
    case 'restart':
      return {
        bg: 'bg-amber-500/10 text-amber-500 border-amber-500/20 dark:bg-amber-500/20',
        icon: RotateCcw,
      };
    case 'opendir':
      return {
        bg: 'bg-blue-500/10 text-blue-500 border-blue-500/20 dark:bg-blue-500/20',
        icon: Folder,
      };
    case 'sync':
      return {
        bg: 'bg-emerald-500/10 text-emerald-500 border-emerald-500/20 dark:bg-emerald-500/20',
        icon: RefreshCw,
      };
    default:
      return {
        bg: 'bg-indigo-500/10 text-indigo-500 border-indigo-500/20 dark:bg-indigo-500/20',
        icon: Terminal,
      };
  }
}

function statusLabel(status: string, t: (key: string) => string) {
  if (status === 'running') return t('tool.schedule.statusRunning');
  if (status === 'ok') return t('tool.schedule.statusOk');
  if (status === 'error') return t('tool.schedule.statusError');
  return status;
}

export function SchedulePanel() {
  const { t, i18n } = useTranslation();
  const [rows, setRows] = useState<CmdSchedule[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [open, setOpen] = useState(false);
  const [isMaximized, setIsMaximized] = useState(false);
  const [editing, setEditing] = useState<CmdSchedule | null>(null);
  const [form, setForm] = useState<FormState>(emptyForm);
  const [extraArgsOpen, setExtraArgsOpen] = useState(false);
  const [consoleOpen, setConsoleOpen] = useState(false);
  const [consoleTask, setConsoleTask] = useState<CommandTaskRef | undefined>();
  const [consoleHistory, setConsoleHistory] = useState<ConsoleHistory | undefined>();
  const [runningScheduleId, setRunningScheduleId] = useState<number | null>(null);
  const [startingIds, setStartingIds] = useState<Set<number>>(() => new Set());
  const pendingRuns = useRef(new Set<number>());
  const loadRequest = useRef(0);
  const loadInFlight = useRef(false);
  const consoleRequest = useRef(0);

  const runAtParts = useMemo(() => splitDateTimeLocal(form.runAtLocal), [form.runAtLocal]);
  const dailyParts = useMemo(() => splitTimeOfDay(form.dailyTime), [form.dailyTime]);
  const maximizeLabel = t(isMaximized ? 'common.restore' : 'common.maximize');
  const closeLabel = t('common.close', 'Close');

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setIsMaximized(false);
  };

  const load = useCallback(async (opts?: { silent?: boolean; background?: boolean }) => {
    if (opts?.background && loadInFlight.current) return;
    loadInFlight.current = true;
    const request = ++loadRequest.current;
    if (!opts?.background) {
      if (opts?.silent) setRefreshing(true);
      else setLoading(true);
    }
    try {
      const res = await listCmdSchedules();
      if (request !== loadRequest.current) return;
      if (res.success && Array.isArray(res.data)) setRows(res.data);
      else if (!opts?.background) toast.error(res.message ?? t('toast.operationFailed'));
    } catch {
      if (request === loadRequest.current && !opts?.background) toast.error(t('toast.operationFailed'));
    } finally {
      if (request === loadRequest.current) {
        loadInFlight.current = false;
        setLoading(false);
        setRefreshing(false);
      }
    }
  }, [t]);

  useEffect(() => {
    void load();
    const refreshVisible = () => {
      if (document.visibilityState === 'visible') void load({ silent: true, background: true });
    };
    const timer = window.setInterval(refreshVisible, 3000);
    document.addEventListener('visibilitychange', refreshVisible);
    window.addEventListener('focus', refreshVisible);
    return () => {
      ++loadRequest.current;
      ++consoleRequest.current;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', refreshVisible);
      window.removeEventListener('focus', refreshVisible);
    };
  }, [load]);

  const patchRow = (id: number, next: CmdSchedule) => {
    setRows((prev) => prev.map((r) => (r.id === id ? next : r)));
  };

  const commandName = useMemo(
    () => (form.name === 'custom' ? form.customName : form.name),
    [form.name, form.customName],
  );

  const openCreate = () => {
    setEditing(null);
    setForm(emptyForm());
    setExtraArgsOpen(false);
    setOpen(true);
  };

  const openEdit = (row: CmdSchedule) => {
    setEditing(row);
    setForm(scheduleToForm(row));
    setExtraArgsOpen((row.extraArgs?.length ?? 0) > 0);
    setOpen(true);
  };

  const handleSave = async () => {
    const input = formToInput(form);
    if (!input.name) {
      toast.error(t('tool.schedule.nameRequired'));
      return;
    }
    if (input.kind === 'once' && !input.runAt) {
      toast.error(t('tool.schedule.runAtRequired'));
      return;
    }
    if (input.kind === 'cron' && !input.cronExpr) {
      toast.error(t('tool.schedule.cronRequired'));
      return;
    }
    setSaving(true);
    const res = editing
      ? await updateCmdSchedule(editing.id, input)
      : await createCmdSchedule(input);
    setSaving(false);
    if (!res.success) {
      toast.error(res.message ?? t('toast.operationFailed'));
      return;
    }
    toast.success(t('tool.schedule.saved'));
    handleOpenChange(false);
    if (res.data) {
      if (editing) {
        patchRow(editing.id, res.data);
      } else {
        setRows((prev) => [res.data!, ...prev]);
      }
    }
  };

  const handleToggle = async (row: CmdSchedule, enabled: boolean) => {
    const res = await updateCmdSchedule(row.id, {
      name: row.name,
      description: row.description,
      enabled,
      notifyEnabled: row.notifyEnabled ?? false,
      kind: row.kind,
      intervalHours: row.intervalHours ?? 0,
      runAt: row.runAt,
      cronExpr: row.cronExpr,
      path: row.path,
      base: row.base,
      category: row.category,
      item: row.item,
      extraArgs: row.extraArgs ?? [],
    });
    if (!res.success) {
      toast.error(res.message ?? t('toast.operationFailed'));
      return;
    }
    const next = res.data ?? { ...row, enabled };
    patchRow(row.id, next);
  };

  const handleDelete = async (row: CmdSchedule) => {
    const res = await deleteCmdSchedule(row.id);
    if (!res.success) {
      toast.error(res.message ?? t('toast.operationFailed'));
      return;
    }
    toast.success(t('tool.schedule.deleted'));
    setRows((prev) => prev.filter((r) => r.id !== row.id));
  };

  const openCommandConsole = (row: CmdSchedule, name: string, processId: string) => {
    setConsoleHistory(undefined);
    setRunningScheduleId(row.id);
    setConsoleTask({
      name, processId, scheduleId: row.id, label: row.name,
      path: row.path, base: row.base, category: row.category, item: row.item,
      extraArgs: row.extraArgs ?? [],
      syncTarget: name === 'sync' && row.base && row.item
        ? { base: row.base, category: row.category, item: row.item } : undefined,
    });
    setConsoleOpen(true);
  };

  const handleRunNow = async (row: CmdSchedule) => {
    if (pendingRuns.current.has(row.id)) return;
    if (row.running) { await openLastResult(row); return; }
    pendingRuns.current.add(row.id);
    setStartingIds(new Set(pendingRuns.current));
    const request = ++consoleRequest.current;
    try {
      const res = await runCmdScheduleNow(row.id);
      if (request !== consoleRequest.current) return;
      if (!res.success || !res.data?.processId || !res.data?.name) {
        toast.error(res.message ?? t('toast.operationFailed'));
        return;
      }
      setRows((prev) => prev.map((r) => r.id === row.id ? {
        ...r, running: true, processId: res.data!.processId,
      } : r));
      openCommandConsole(row, res.data.name, res.data.processId);
    } catch {
      if (request === consoleRequest.current) toast.error(t('toast.operationFailed'));
    } finally {
      pendingRuns.current.delete(row.id);
      setStartingIds(new Set(pendingRuns.current));
    }
  };

  const openLastResult = async (row: CmdSchedule, completedOnly = false) => {
    const request = ++consoleRequest.current;
    try {
      const res = await getCmdScheduleResult(row.id, completedOnly);
      if (request !== consoleRequest.current) return;
      if (!res.success) { toast.error(res.message ?? t('toast.operationFailed')); return; }
      if (!res.data) { toast.info(t('tool.schedule.noResult')); return; }
      if (res.data.status === 'running') {
        openCommandConsole(row, res.data.name, res.data.processId);
      } else {
        setConsoleTask(undefined);
        setRunningScheduleId(row.id);
        setConsoleHistory({
          name: res.data.name, status: res.data.status,
          output: res.data.output, message: res.data.message,
          lastRunAt: res.data.finishedAt || res.data.startedAt || undefined,
          path: row.path, base: row.base, category: row.category, item: row.item,
          extraArgs: row.extraArgs ?? [],
          syncTarget: res.data.name === 'sync' && row.base && row.item
            ? { base: row.base, category: row.category, item: row.item } : undefined,
        });
        setConsoleOpen(true);
      }
    } catch {
      if (request === consoleRequest.current) toast.error(t('toast.operationFailed'));
    }
  };

  const handleConsoleOpenChange = (next: boolean) => {
    setConsoleOpen(next);
    if (!next) {
      ++consoleRequest.current;
      setConsoleTask(undefined);
      setConsoleHistory(undefined);
      setRunningScheduleId(null);
      if (runningScheduleId != null) void load({ silent: true, background: true });
    }
  };

  const handleConsoleFinished = () => {
    void load({ silent: true, background: true });
    const task = consoleTask;
    if (!task?.scheduleId) return;
    const request = consoleRequest.current;
    void getCmdScheduleResult(task.scheduleId).then((res) => {
      if (request !== consoleRequest.current || !res.success || !res.data ||
          res.data.status === 'running' || res.data.processId !== task.processId) return;
      setConsoleTask(undefined);
      setConsoleHistory({
        ...task, name: res.data.name, status: res.data.status,
        output: res.data.output, message: res.data.message,
        lastRunAt: res.data.finishedAt || res.data.startedAt || undefined,
      });
    }).catch(() => { /* The live console remains available if this refresh fails. */ });
  };

  const addButton = (
    <Button size="sm" className="h-9 gap-1.5" onClick={openCreate}>
      <Plus className="size-3.5" />
      <span className="hidden sm:inline">{t('tool.schedule.add')}</span>
    </Button>
  );

  const refreshButton = (
    <Button
      size="sm"
      variant="outline"
      className="h-9 gap-1.5"
      disabled={loading || refreshing}
      onClick={() => void load({ silent: true })}
      title={t('common.refresh')}
      aria-label={t('common.refresh')}
    >
      <RefreshCw className={cn('size-3.5', refreshing && 'animate-spin')} />
      <span className="hidden sm:inline">{t('common.refresh')}</span>
    </Button>
  );

  return (
    <>
      <PageHeader
        title={t('schedule.pageTitle')}
        description={t('schedule.pageDescription')}
        icon={<CalendarClock className="size-6 text-primary" />}
        actions={
          <>
            {refreshButton}
            {addButton}
          </>
        }
      />

      <div className="space-y-4">
        {loading ? (
          <div className="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground">
            <Loader2 className="size-4 animate-spin" />
            {t('common.loading')}
          </div>
        ) : rows.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-4 rounded-xl border border-dashed border-border/60 bg-card/20 px-6 py-16 text-center">
            <CalendarClock className="size-10 text-muted-foreground/50" />
            <div className="space-y-1">
              <p className="font-medium">{t('tool.schedule.empty')}</p>
              <p className="text-sm text-muted-foreground max-w-sm">{t('tool.schedule.emptyHint')}</p>
            </div>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-3.5">
            {rows.map((row, index) => {
              const style = getCommandStyle(row.name);
              const IconComponent = style.icon;
              const parameters = [
                row.path ? `${t('tool.schedule.paramPath')}: ${row.path}` : '',
                row.base ? `${t('tool.schedule.paramBase')}: ${row.base}` : '',
                row.category ? `${t('tool.schedule.paramCategory')}: ${row.category}` : '',
                row.item ? `${t('tool.schedule.paramItem')}: ${row.item}` : '',
                ...(row.extraArgs ?? []).map((arg) => arg.name ? `${arg.name}=${arg.value}` : arg.value),
              ].filter(Boolean);
              const parameterSummary = parameters.join(' | ');
              const parameterBadgeClass = cn(PARAM_BADGE_CLASS, parameters.length === 1 && 'lg:max-w-full');
              return (
                <div
                  key={row.id}
                  className="motion-safe:animate-item-enter"
                  style={{ animationDelay: `${Math.min(index * 0.03, 0.3)}s` }}
                >
                  <Card className="group overflow-hidden border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl transition-all duration-200 hover:border-border/80 hover:shadow-md p-4 sm:p-5 lg:p-3">
                    <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between sm:gap-6 lg:gap-4">
                      {/* Left Section: Icon, Name, Timing, Params */}
                      <div className="flex min-w-0 flex-1 items-start gap-4 lg:items-center">
                        {/* Colored Command Avatar */}
                        <div className={cn(
                          "flex size-10 shrink-0 items-center justify-center rounded-xl border shadow-xs transition-transform duration-200 group-hover:scale-105",
                          style.bg
                        )}>
                          <IconComponent className="size-5" />
                        </div>

                        {/* Content Details */}
                        <div className="min-w-0 flex-1 space-y-2 lg:flex lg:flex-col lg:gap-1 lg:space-y-0">
                          <div className="space-y-2 lg:flex lg:h-6 lg:min-w-0 lg:items-center lg:gap-3 lg:space-y-0">
                            <div className={cn(
                              'flex min-w-0 items-center gap-2',
                              row.description ? 'lg:max-w-[60%] lg:shrink-0' : 'lg:flex-1',
                            )}>
                              <span className="min-w-0 truncate font-semibold text-sm sm:text-base tracking-tight text-foreground" title={row.name}>
                                {row.name}
                              </span>

                              {/* Schedule Type Badge */}
                              <Badge variant="secondary" className="shrink-0 rounded-md font-normal text-[10px] px-2 py-0.5">
                                {row.kind === 'once' ? t('tool.schedule.kindOnce') : t('tool.schedule.kindCron')}
                              </Badge>

                              {/* Last Run Status Badge */}
                              {row.running || row.lastStatus ? (
                                <button
                                  type="button"
                                  onClick={() => openLastResult(row)}
                                  title={t(row.running ? 'tool.schedule.viewExecution' : 'tool.schedule.viewLastResult')}
                                  aria-label={t(row.running ? 'tool.schedule.viewExecution' : 'tool.schedule.viewLastResult')}
                                  className="inline-flex shrink-0 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                                >
                                  <Badge
                                    variant={row.running ? 'secondary' : row.lastStatus === 'ok' ? 'default' : 'destructive'}
                                    className="rounded-md font-normal text-[10px] px-2 py-0.5 flex items-center gap-1 cursor-pointer hover:opacity-90"
                                  >
                                    {row.running ? (
                                      <Loader2 className="size-3 animate-spin" />
                                    ) : row.lastStatus === 'ok' ? (
                                      <CheckCircle2 className="size-3" />
                                    ) : (
                                      <AlertCircle className="size-3" />
                                    )}
                                    {statusLabel(row.running ? 'running' : row.lastStatus, t)}
                                  </Badge>
                                </button>
                              ) : null}
                            </div>

                            {row.description ? (
                              <p className="truncate text-xs text-muted-foreground lg:min-w-0 lg:flex-1" title={row.description}>
                                {row.description}
                              </p>
                            ) : null}
                          </div>

                          {/* Timing & last run — one line on wide screens */}
                          <div className="flex min-w-0 flex-col gap-1 text-xs text-muted-foreground sm:flex-row sm:flex-nowrap sm:items-center sm:gap-x-3 lg:h-5 lg:gap-x-2 lg:overflow-hidden">
                            <div className="flex shrink-0 items-center gap-1.5 lg:min-w-0 lg:max-w-[45%] lg:shrink">
                              <Clock className="size-3.5 text-muted-foreground/70 lg:shrink-0" />
                              <span className="font-medium lg:truncate" title={scheduleTimingLabel(row, t)}>{scheduleTimingLabel(row, t)}</span>
                            </div>

                            {row.intervalHours > 0 ? (
                              <Badge variant="outline" className="hidden shrink-0 rounded-md border-border/60 bg-background/50 px-2 py-0.5 text-[10px] text-muted-foreground lg:inline-flex">
                                {t('tool.schedule.intervalHours')}: {t('tool.schedule.intervalHourLabel', { hours: row.intervalHours })}
                              </Badge>
                            ) : null}

                            {row.lastRunAt || row.lastStartedAt ? (
                              <>
                                <span aria-hidden="true" className="hidden shrink-0 text-zinc-300 sm:inline dark:text-zinc-700">
                                  |
                                </span>
                                <button
                                  type="button"
                                  onClick={() => openLastResult(row, true)}
                                  disabled={!row.lastStatus}
                                  title={`${formatDateTime(row.lastRunAt || row.lastStartedAt)}${row.lastMessage ? ` | ${row.lastMessage}` : ''}`}
                                  aria-label={t('tool.schedule.viewLastResult')}
                                  className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap rounded-md text-left hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none sm:flex-1"
                                >
                                  <Badge
                                    asChild
                                    variant="outline"
                                    className="min-w-0 shrink-0 rounded-md border-border/60 bg-background/50 px-2 py-0.5 text-[10px] text-muted-foreground lg:shrink"
                                  >
                                    <span>
                                      <span className="truncate">
                                        {t('tool.schedule.lastRun')}: {formatDateTime(row.lastRunAt || row.lastStartedAt)}
                                      </span>
                                    </span>
                                  </Badge>
                                  {row.lastMessage ? (
                                    <span className="min-w-0 truncate text-muted-foreground/60 lg:flex-1">
                                      ({row.lastMessage})
                                    </span>
                                  ) : null}
                                </button>
                              </>
                            ) : null}
                          </div>

                          {/* Parameters Badges */}
                          {parameterSummary || row.intervalHours > 0 ? (
                            <div
                              className={cn(
                                'flex flex-wrap items-center gap-1.5 pt-1 lg:h-5 lg:flex-nowrap lg:overflow-hidden lg:pt-0',
                                !parameterSummary && 'lg:hidden',
                              )}
                              title={parameterSummary || undefined}
                            >
                              {row.intervalHours > 0 ? (
                                <Badge variant="outline" className="rounded-md border-border/60 bg-background/50 text-[10px] text-muted-foreground px-2 py-0.5 lg:hidden">
                                  {t('tool.schedule.intervalHours')}: {t('tool.schedule.intervalHourLabel', { hours: row.intervalHours })}
                                </Badge>
                              ) : null}
                              {row.path ? (
                                <Badge variant="outline" className={parameterBadgeClass}>
                                  {t('tool.schedule.paramPath')}: {row.path}
                                </Badge>
                              ) : null}
                              {row.base ? (
                                <Badge variant="outline" className={parameterBadgeClass}>
                                  {t('tool.schedule.paramBase')}: {row.base}
                                </Badge>
                              ) : null}
                              {row.category ? (
                                <Badge variant="outline" className={parameterBadgeClass}>
                                  {t('tool.schedule.paramCategory')}: {row.category}
                                </Badge>
                              ) : null}
                              {row.item ? (
                                <Badge variant="outline" className={parameterBadgeClass}>
                                  {t('tool.schedule.paramItem')}: {row.item}
                                </Badge>
                              ) : null}
                              {(row.extraArgs ?? []).map((arg, i) =>
                                arg.name || arg.value ? (
                                  <Badge
                                    key={`${arg.name}-${arg.value}-${i}`}
                                    variant="outline"
                                    className={parameterBadgeClass}
                                  >
                                    {arg.name ? `${arg.name}=${arg.value}` : arg.value}
                                  </Badge>
                                ) : null,
                              )}
                            </div>
                          ) : null}
                        </div>
                      </div>

                      {/* Right Section: Toggle & Actions */}
                      <div className="flex items-center justify-between border-t border-border/30 pt-3 sm:border-none sm:pt-0 sm:justify-end gap-4 lg:shrink-0">
                        {/* Enabled Switch */}
                        <div className="flex items-center gap-2">
                          <span className="text-xs text-muted-foreground sm:hidden font-medium">
                            {t('tool.schedule.enabled')}
                          </span>
                          <Switch
                            checked={row.enabled}
                            onCheckedChange={(v) => void handleToggle(row, v)}
                            aria-label={t('tool.schedule.enabled')}
                          />
                        </div>

                        {/* Action Buttons */}
                        <div className="flex items-center gap-1">
                          <Button
                            size="icon"
                            variant="ghost"
                            onClick={() => void handleRunNow(row)}
                            disabled={startingIds.has(row.id)}
                            title={t(row.running ? 'tool.schedule.viewExecution' : 'tool.schedule.runNow')}
                            aria-label={t(row.running ? 'tool.schedule.viewExecution' : 'tool.schedule.runNow')}
                            className="size-8 text-muted-foreground hover:bg-primary/5 hover:text-primary transition-colors"
                          >
                            <>{startingIds.has(row.id) || row.running ? <Loader2 className="size-4 animate-spin" /> : <Play className="size-4" />}</>
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
                            disabled={row.running}
                            onClick={() => openEdit(row)}
                            title={t('tool.schedule.edit')}
                            aria-label={t('tool.schedule.edit')}
                            className="size-8 text-muted-foreground hover:bg-muted hover:text-foreground transition-colors"
                          >
                            <Pencil className="size-4" />
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
                            disabled={row.running}
                            onClick={() => void handleDelete(row)}
                            title={t('tool.schedule.delete')}
                            aria-label={t('tool.schedule.delete')}
                            className="size-8 text-muted-foreground hover:bg-destructive/5 hover:text-destructive transition-colors"
                          >
                            <Trash2 className="size-4" />
                          </Button>
                        </div>
                      </div>
                    </div>
                  </Card>
                </div>
              );
            })}
          </div>
        )}
      </div>

      <Sheet open={open} onOpenChange={handleOpenChange}>
        <SheetContent
          showCloseButton={false}
          side="right"
          className={cn(
            'flex h-full w-full flex-col gap-0 p-0 sm:max-w-2xl border-l border-border/40 bg-background/95 backdrop-blur-md',
            isMaximized &&
              '!inset-0 !h-[100svh] !w-screen !max-w-none !border-0 sm:!max-w-none',
          )}
        >
          <div className="absolute right-4 top-4 z-20 flex items-center gap-0.5 rounded-md border border-border/50 bg-background/80 p-0.5 shadow-sm shadow-black/5 backdrop-blur-md dark:bg-zinc-950/70">
            <button
              type="button"
              aria-label={maximizeLabel}
              title={maximizeLabel}
              onClick={() => setIsMaximized((prev) => !prev)}
              className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
            >
              {isMaximized ? (
                <Minimize2 className="size-3.5" />
              ) : (
                <Maximize2 className="size-3.5" />
              )}
            </button>
            <button
              type="button"
              aria-label={closeLabel}
              title={closeLabel}
              onClick={() => handleOpenChange(false)}
              className="flex size-7 items-center justify-center rounded-[5px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
            >
              <X className="size-3.5" />
            </button>
          </div>

          <SheetHeader className="shrink-0 gap-1 border-b border-border/40 p-4 pr-24 text-left relative bg-zinc-50/50 dark:bg-zinc-900/10">
            <SheetTitle className="flex items-center gap-2 text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-50">
              <span>{editing ? t('tool.schedule.edit') : t('tool.schedule.add')}</span>
              {editing ? (
                <span className="font-mono text-sm font-normal text-muted-foreground">
                  #{editing.id}
                </span>
              ) : null}
            </SheetTitle>
            <SheetDescription className="text-xs text-muted-foreground">
              {t('tool.schedule.sheetDescription')}
            </SheetDescription>
          </SheetHeader>

          <div className="min-h-0 flex-1 overflow-y-auto p-4">
            <div className={cn(
              'grid min-w-0 grid-cols-1 items-start gap-4',
              isMaximized && 'mx-auto max-w-6xl lg:grid-cols-2',
            )}>
              <EditSection
                compact
                title={t('tool.schedule.sectionBasic')}
              >
                <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="schedule-command" className={FIELD_LABEL}>{t('tool.schedule.command')}</Label>
                    <Select
                      value={form.name}
                      onValueChange={(v) => setForm((f) => ({ ...f, name: v }))}
                    >
                      <SelectTrigger id="schedule-command" className={FIELD_CONTROL}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent className="rounded-lg border-border/40">
                        {PRESET_NAMES.map((n) => (
                          <SelectItem key={n} value={n} className="text-xs rounded-md">
                            {n}
                          </SelectItem>
                        ))}
                        <SelectItem value="custom" className="text-xs rounded-md">
                          {t('tool.schedule.customCommand')}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="schedule-description" className={FIELD_LABEL}>{t('tool.schedule.description')}</Label>
                    <ClearableInput
                      id="schedule-description"
                      value={form.description}
                      onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))}
                      placeholder={t('tool.schedule.descriptionPlaceholder')}
                      className={FIELD_CONTROL}
                      clearLabel={t('common.clear')}
                    />
                  </div>
                  {form.name === 'custom' ? (
                    <div className="space-y-1.5 sm:col-span-2">
                      <Label htmlFor="schedule-custom-name" className={FIELD_LABEL}>{t('tool.schedule.customCommand')}</Label>
                      <ClearableInput
                        id="schedule-custom-name"
                        value={form.customName}
                        onChange={(e) => setForm((f) => ({ ...f, customName: e.target.value }))}
                        placeholder="my-script"
                        className={FIELD_CONTROL}
                        clearLabel={t('common.clear')}
                      />
                    </div>
                  ) : null}
                  <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-t border-border/30 pt-3 sm:col-span-2">
                    <div className="flex min-h-7 items-center gap-2">
                      <Label htmlFor="schedule-enabled" className={cn(FIELD_LABEL, 'cursor-pointer')}>
                        {t('tool.schedule.enabled')}
                      </Label>
                      <Switch
                        id="schedule-enabled"
                        checked={form.enabled}
                        onCheckedChange={(v) => setForm((f) => ({ ...f, enabled: v }))}
                        className="scale-90"
                      />
                    </div>
                    <div className="flex min-h-7 items-center gap-2">
                      <Label htmlFor="schedule-notify-enabled" className={cn(FIELD_LABEL, 'cursor-pointer')}>
                        {t('tool.schedule.notifyEnabled')}
                      </Label>
                      <Switch
                        id="schedule-notify-enabled"
                        checked={form.notifyEnabled}
                        disabled={!!editing?.running}
                        onCheckedChange={(v) => setForm((f) => ({ ...f, notifyEnabled: v }))}
                        aria-describedby="schedule-notify-hint"
                        className="scale-90"
                      />
                      <ScheduleHelp
                        label={t('tool.schedule.notifyEnabled')}
                        text={t('tool.schedule.notifyHint')}
                        descriptionId="schedule-notify-hint"
                      />
                    </div>
                  </div>
                </div>
              </EditSection>

              <EditSection compact title={t('tool.schedule.sectionTiming')}>
                <div className="space-y-3">
                  <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label id="schedule-kind-label" className="flex h-5 items-center text-xs font-semibold text-zinc-500 dark:text-zinc-400">{t('tool.schedule.kind')}</Label>
                      <Tabs
                        value={form.kind}
                        onValueChange={(value) =>
                          setForm((f) => ({ ...f, kind: value as 'once' | 'cron' }))
                        }
                      >
                        <TabsList aria-labelledby="schedule-kind-label" className="flex h-9 w-full items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                          {([
                            ['once', t('tool.schedule.kindOnce')],
                            ['cron', t('tool.schedule.kindCron')],
                          ] as const).map(([value, label]) => (
                            <TabsTrigger
                              key={value}
                              value={value}
                              className={cn(SEGMENT_TRIGGER_CLASS, 'h-7')}
                            >
                              {label}
                            </TabsTrigger>
                          ))}
                        </TabsList>
                      </Tabs>
                    </div>

                    <div className="space-y-1.5">
                      <div className="flex h-5 items-center gap-1">
                        <Label htmlFor="schedule-interval" className={FIELD_LABEL}>{t('tool.schedule.intervalHours')}</Label>
                        <ScheduleHelp
                          label={t('tool.schedule.intervalHours')}
                          text={t('tool.schedule.intervalHint')}
                          descriptionId="schedule-interval-hint"
                        />
                      </div>
                      <Select
                        value={String(form.intervalHours)}
                        onValueChange={(value) => setForm((f) => ({ ...f, intervalHours: Number(value) }))}
                      >
                        <SelectTrigger id="schedule-interval" aria-describedby="schedule-interval-hint" className={FIELD_CONTROL}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent className="max-h-56 rounded-lg border-border/40">
                          {Array.from({ length: 25 }, (_, hours) => (
                            <SelectItem key={hours} value={String(hours)} className="text-xs rounded-md">
                              {hours === 0 ? t('tool.schedule.intervalUnlimited') : t('tool.schedule.intervalHourLabel', { hours })}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>

                  {form.kind === 'once' ? (
                    <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label className={FIELD_LABEL}>{t('tool.schedule.runAt')}</Label>
                        <DatePicker
                          value={runAtParts.date}
                          onChange={(date) =>
                            setForm((f) => {
                              const parts = splitDateTimeLocal(f.runAtLocal);
                              return {
                                ...f,
                                runAtLocal: joinDateTimeLocal(date, parts.hour, parts.minute),
                              };
                            })
                          }
                          locale={i18n.language}
                          placeholder={t('items.filter.datePlaceholder')}
                          todayLabel={t('items.filter.dateToday')}
                          clearLabel={t('items.filter.dateClear')}
                          triggerClassName={FIELD_CONTROL}
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label className={FIELD_LABEL}>{t('tool.schedule.timeOfDay')}</Label>
                        <TimeSelectPair
                          hour={runAtParts.hour}
                          minute={runAtParts.minute}
                          onHourChange={(hour) =>
                            setForm((f) => {
                              const parts = splitDateTimeLocal(f.runAtLocal);
                              const date = parts.date || new Date().toISOString().slice(0, 10);
                              return {
                                ...f,
                                runAtLocal: joinDateTimeLocal(date, hour, parts.minute),
                              };
                            })
                          }
                          onMinuteChange={(minute) =>
                            setForm((f) => {
                              const parts = splitDateTimeLocal(f.runAtLocal);
                              const date = parts.date || new Date().toISOString().slice(0, 10);
                              return {
                                ...f,
                                runAtLocal: joinDateTimeLocal(date, parts.hour, minute),
                              };
                            })
                          }
                        />
                      </div>
                    </div>
                  ) : (
                    <div className="space-y-3">
                      <div className="space-y-1.5">
                        <div className="flex h-5 items-center gap-1">
                          <Label id="schedule-preset-label" className={FIELD_LABEL}>{t('tool.schedule.cronPreset')}</Label>
                          {form.cronPreset === 'startup' && (
                            <ScheduleHelp label={t('tool.schedule.startup')} text={t('tool.schedule.startupHint')} />
                          )}
                        </div>
                        <Tabs
                          value={form.cronPreset}
                          onValueChange={(value) =>
                            setForm((f) => ({ ...f, cronPreset: value as CronPreset }))
                          }
                        >
                          <TabsList aria-labelledby="schedule-preset-label" className="flex h-auto min-h-9 w-full flex-wrap items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                            {(
                              [
                                ['daily', t('tool.schedule.daily')],
                                ['weekly', t('tool.schedule.weekly')],
                                ['monthly', t('tool.schedule.monthly')],
                                ['startup', t('tool.schedule.startup')],
                                ['custom', t('tool.schedule.cronCustom')],
                              ] as const
                            ).map(([value, label]) => (
                              <TabsTrigger
                                key={value}
                                value={value}
                                className={cn(SEGMENT_TRIGGER_CLASS, 'min-w-fit')}
                              >
                                {label}
                              </TabsTrigger>
                            ))}
                          </TabsList>
                        </Tabs>
                      </div>

                      {form.cronPreset === 'startup' ? null : form.cronPreset === 'custom' ? (
                        <div className="space-y-1.5">
                          <Label className={FIELD_LABEL}>{t('tool.schedule.cron')}</Label>
                          <ClearableInput
                            value={form.cronExpr}
                            onChange={(e) => setForm((f) => ({ ...f, cronExpr: e.target.value }))}
                            placeholder="0 3 * * *"
                            className={cn(FIELD_CONTROL, 'font-mono')}
                            clearLabel={t('common.clear')}
                          />
                        </div>
                      ) : (
                        <>
                          <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                            <div className="space-y-1.5">
                              <Label className={FIELD_LABEL}>{t('tool.schedule.timeOfDay')}</Label>
                              <TimeSelectPair
                                hour={dailyParts.hour}
                                minute={dailyParts.minute}
                                onHourChange={(hour) =>
                                  setForm((f) => ({
                                    ...f,
                                    dailyTime: joinTimeOfDay(hour, splitTimeOfDay(f.dailyTime).minute),
                                  }))
                                }
                                onMinuteChange={(minute) =>
                                  setForm((f) => ({
                                    ...f,
                                    dailyTime: joinTimeOfDay(splitTimeOfDay(f.dailyTime).hour, minute),
                                  }))
                                }
                              />
                            </div>
                            {form.cronPreset === 'weekly' ? (
                              <div className="space-y-1.5 sm:col-span-1">
                                <Label className={FIELD_LABEL}>{t('tool.schedule.weekday')}</Label>
                                <Tabs
                                  value={form.weekday}
                                  onValueChange={(value) =>
                                    setForm((f) => ({ ...f, weekday: value }))
                                  }
                                >
                                  <TabsList className="flex h-9 w-full items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                                    {['0', '1', '2', '3', '4', '5', '6'].map((d) => (
                                      <TabsTrigger
                                        key={d}
                                        value={d}
                                        title={t(`tool.schedule.dow.${d}`)}
                                        className={cn(SEGMENT_TRIGGER_CLASS, 'px-0 text-[10px] sm:text-xs')}
                                      >
                                        {t(`tool.schedule.dowShort.${d}`)}
                                      </TabsTrigger>
                                    ))}
                                  </TabsList>
                                </Tabs>
                              </div>
                            ) : null}
                            {form.cronPreset === 'monthly' ? (
                              <div className="space-y-1.5">
                                <Label className={FIELD_LABEL}>{t('tool.schedule.monthDay')}</Label>
                                <div className="flex h-9 items-center gap-1.5 rounded-lg border border-border/60 bg-background/50 px-2 shadow-none">
                                  <CalendarClock className="size-3.5 shrink-0 text-zinc-400" />
                                  <Select
                                    value={form.monthDay}
                                    onValueChange={(v) => setForm((f) => ({ ...f, monthDay: v }))}
                                  >
                                    <SelectTrigger className="h-7 min-w-0 flex-1 border-0 bg-transparent px-1.5 text-xs shadow-none focus:ring-0">
                                      <SelectValue>
                                        {t('tool.schedule.monthDayValue', { day: form.monthDay })}
                                      </SelectValue>
                                    </SelectTrigger>
                                    <SelectContent className="max-h-56 rounded-lg border-border/40">
                                      {Array.from({ length: 31 }, (_, i) => String(i + 1)).map((d) => (
                                        <SelectItem
                                          key={d}
                                          value={d}
                                          className="font-mono text-xs rounded-md"
                                        >
                                          {t('tool.schedule.monthDayValue', { day: d })}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                </div>
                              </div>
                            ) : null}
                          </div>
                          <div className="flex min-w-0 items-center gap-2 text-muted-foreground">
                            <CalendarClock className="size-3.5 shrink-0 text-muted-foreground/70" />
                            <p className="min-w-0 break-words font-mono text-xs">
                              {t('tool.schedule.cron')}: {buildCronExpr(form)}
                            </p>
                          </div>
                        </>
                      )}
                    </div>
                  )}
                </div>
              </EditSection>

              <div className={cn('min-w-0', isMaximized && 'lg:col-span-2')}>
                <EditSection compact title={t('tool.schedule.sectionParams')}>
                  <div className="space-y-3">
                    {commandName === 'opendir' ? (
                      <div className="space-y-1.5">
                        <Label className={FIELD_LABEL}>{t('tool.schedule.paramPath')}</Label>
                        <ClearableInput
                          value={form.path}
                          onChange={(e) => setForm((f) => ({ ...f, path: e.target.value }))}
                          placeholder="base/category/item"
                          className={FIELD_CONTROL}
                          clearLabel={t('common.clear')}
                        />
                      </div>
                    ) : null}
                    {commandName === 'sync' ? (
                      <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
                        <div className="space-y-1.5">
                          <Label className={FIELD_LABEL}>{t('tool.schedule.paramBase')}</Label>
                          <ClearableInput
                            value={form.base}
                            onChange={(e) => setForm((f) => ({ ...f, base: e.target.value }))}
                            className={FIELD_CONTROL}
                            clearLabel={t('common.clear')}
                          />
                        </div>
                        <div className="space-y-1.5">
                          <Label className={FIELD_LABEL}>{t('tool.schedule.paramCategory')}</Label>
                          <ClearableInput
                            value={form.category}
                            onChange={(e) => setForm((f) => ({ ...f, category: e.target.value }))}
                            className={FIELD_CONTROL}
                            clearLabel={t('common.clear')}
                          />
                        </div>
                        <div className="space-y-1.5 sm:col-span-2">
                          <Label className={FIELD_LABEL}>{t('tool.schedule.paramItem')}</Label>
                          <ClearableInput
                            value={form.item}
                            onChange={(e) => setForm((f) => ({ ...f, item: e.target.value }))}
                            className={FIELD_CONTROL}
                            clearLabel={t('common.clear')}
                          />
                        </div>
                      </div>
                    ) : null}

                    <Accordion
                      type="single"
                      collapsible
                      value={extraArgsOpen ? 'extra-args' : ''}
                      onValueChange={(value) => setExtraArgsOpen(value === 'extra-args')}
                    >
                      <AccordionItem value="extra-args" className="border-0">
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                          <AccordionTrigger className="min-w-0 flex-1 gap-2 py-1.5 text-xs font-semibold text-muted-foreground hover:no-underline">
                            <span className="flex min-w-0 items-center gap-2 text-left">
                              {t('tool.schedule.extraArgs')}
                              <span className="rounded-md bg-muted px-1.5 py-0.5 text-[10px] font-medium tabular-nums">
                                {form.extraArgs.length}
                              </span>
                            </span>
                          </AccordionTrigger>
                          <ScheduleHelp label={t('tool.schedule.extraArgs')} text={t('tool.schedule.extraArgsHint')} />
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 rounded-md text-[11px] font-semibold gap-1"
                            onClick={() => {
                              setForm((f) => ({
                                ...f,
                                extraArgs: [...f.extraArgs, { name: '', value: '' }],
                              }));
                              setExtraArgsOpen(true);
                            }}
                          >
                            <Plus className="size-3" />
                            {t('tool.schedule.addExtraArg')}
                          </Button>
                        </div>
                        <AccordionContent className="pb-0 pt-2">
                          {form.extraArgs.length === 0 ? (
                            <p className="text-xs text-muted-foreground">{t('tool.schedule.extraArgsEmpty')}</p>
                          ) : (
                            <div className="space-y-2">
                              {form.extraArgs.map((arg, index) => (
                                <div key={index} className="grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-2">
                                  <ClearableInput
                                    value={arg.name}
                                    onChange={(e) =>
                                      setForm((f) => {
                                        const next = [...f.extraArgs];
                                        next[index] = { ...next[index], name: e.target.value };
                                        return { ...f, extraArgs: next };
                                      })
                                    }
                                    placeholder={t('tool.schedule.extraArgName')}
                                    aria-label={t('tool.schedule.extraArgName')}
                                    className={FIELD_CONTROL}
                                    clearLabel={t('common.clear')}
                                  />
                                  <ClearableInput
                                    value={arg.value}
                                    onChange={(e) =>
                                      setForm((f) => {
                                        const next = [...f.extraArgs];
                                        next[index] = { ...next[index], value: e.target.value };
                                        return { ...f, extraArgs: next };
                                      })
                                    }
                                    placeholder={t('tool.schedule.extraArgValue')}
                                    aria-label={t('tool.schedule.extraArgValue')}
                                    className={FIELD_CONTROL}
                                    clearLabel={t('common.clear')}
                                  />
                                  <Button
                                    type="button"
                                    size="icon"
                                    variant="ghost"
                                    className="size-9 text-muted-foreground hover:bg-destructive/5 hover:text-destructive"
                                    title={t('tool.schedule.delete')}
                                    aria-label={t('tool.schedule.delete')}
                                    onClick={() =>
                                      setForm((f) => ({
                                        ...f,
                                        extraArgs: f.extraArgs.filter((_, i) => i !== index),
                                      }))
                                    }
                                  >
                                    <Trash2 className="size-3.5" />
                                  </Button>
                                </div>
                              ))}
                            </div>
                          )}
                        </AccordionContent>
                      </AccordionItem>
                    </Accordion>
                  </div>
                </EditSection>
              </div>
            </div>
          </div>

          <div className="flex shrink-0 items-center justify-end gap-2 border-t border-border/40 p-4 bg-zinc-50/50 dark:bg-zinc-900/10">
            <Button
              variant="outline"
              onClick={() => handleOpenChange(false)}
              disabled={saving}
              className="h-9 text-xs font-semibold"
            >
              {t('common.cancel')}
            </Button>
            <Button
              disabled={saving}
              onClick={() => void handleSave()}
              className="h-9 text-xs font-semibold flex items-center gap-2"
            >
              {saving ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  {t('tool.schedule.save')}
                </>
              ) : (
                <>
                  <Save className="size-3.5" />
                  {t('tool.schedule.save')}
                </>
              )}
            </Button>
          </div>
        </SheetContent>
      </Sheet>

      <ConsoleDialog
        open={consoleOpen}
        onOpenChange={handleConsoleOpenChange}
        commandTask={consoleTask}
        history={consoleHistory}
        onFinished={handleConsoleFinished}
      />
    </>
  );
}
