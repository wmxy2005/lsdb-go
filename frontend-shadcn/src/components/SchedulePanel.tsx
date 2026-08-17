import {
  createCmdSchedule,
  deleteCmdSchedule,
  listCmdSchedules,
  runCmdScheduleNow,
  updateCmdSchedule,
  type CmdSchedule,
  type CmdScheduleInput,
} from '@/api/cmd';
import { ConsoleDialog, type CommandTaskRef, type ConsoleHistory } from '@/components/ConsoleDialog';
import { PageHeader } from '@/components/common/PageHeader';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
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
import { Card } from '@/components/ui/card';
import { cn } from '@/lib/utils';
import { LayoutGroup, motion, type Variants } from 'framer-motion';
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
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

const FIELD_CONTROL =
  'h-9 w-full min-w-0 bg-background/50 border-border/60 rounded-lg text-xs shadow-none';
const FIELD_LABEL = 'text-xs font-semibold text-zinc-500 dark:text-zinc-400';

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

function SegmentedOption({
  selected,
  onClick,
  children,
  className,
}: {
  selected: boolean;
  onClick: () => void;
  children: ReactNode;
  className?: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        'relative z-0 h-8 flex-1 rounded-md px-2 text-xs font-semibold transition-colors duration-200',
        selected ? 'text-primary' : 'text-muted-foreground hover:text-foreground',
        className,
      )}
    >
      {selected && (
        <motion.span
          layoutId="segmented-indicator"
          className="absolute inset-0 -z-10 rounded-md bg-background shadow-sm ring-1 ring-primary/20"
          transition={{ type: 'spring', stiffness: 420, damping: 32 }}
        />
      )}
      {children}
    </button>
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

const containerVariants: Variants = {
  hidden: { opacity: 0 },
  show: {
    opacity: 1,
    transition: {
      staggerChildren: 0.03,
    },
  },
};

const itemVariants: Variants = {
  hidden: { opacity: 0, y: 8 },
  show: {
    opacity: 1,
    y: 0,
    transition: {
      type: 'spring',
      stiffness: 300,
      damping: 24,
    },
  },
};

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

const PRESET_NAMES = ['shutdown', 'restart', 'opendir', 'sync'] as const;

type CronPreset = 'daily' | 'weekly' | 'monthly' | 'custom';

type FormState = {
  name: string;
  customName: string;
  description: string;
  enabled: boolean;
  kind: 'once' | 'cron';
  runAtLocal: string;
  cronPreset: CronPreset;
  dailyTime: string;
  weekday: string;
  monthDay: string;
  cronExpr: string;
  path: string;
  base: string;
  category: string;
  item: string;
  extraArgs: { name: string; value: string }[];
};

const emptyForm = (): FormState => ({
  name: 'sync',
  customName: '',
  description: '',
  enabled: true,
  kind: 'once',
  runAtLocal: '',
  cronPreset: 'daily',
  dailyTime: '03:00',
  weekday: '1',
  monthDay: '1',
  cronExpr: '0 3 * * *',
  path: '',
  base: '',
  category: '',
  item: '',
  extraArgs: [],
});

function toLocalInputValue(iso: string) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function localInputToRFC3339(local: string) {
  const d = new Date(local);
  if (Number.isNaN(d.getTime())) return '';
  return d.toISOString();
}

function formatDateTime(iso: string) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString();
}

function buildCronExpr(form: FormState) {
  if (form.cronPreset === 'custom') return form.cronExpr.trim();
  const [hh, mm] = (form.dailyTime || '03:00').split(':');
  const minute = String(Number(mm) || 0);
  const hour = String(Number(hh) || 0);
  if (form.cronPreset === 'weekly') {
    return `${minute} ${hour} * * ${form.weekday}`;
  }
  if (form.cronPreset === 'monthly') {
    const day = Math.min(31, Math.max(1, Number(form.monthDay) || 1));
    return `${minute} ${hour} ${day} * *`;
  }
  return `${minute} ${hour} * * *`;
}

function formToInput(form: FormState): CmdScheduleInput {
  const name = form.name === 'custom' ? form.customName.trim() : form.name;
  const input: CmdScheduleInput = {
    name,
    description: form.description.trim(),
    enabled: form.enabled,
    kind: form.kind,
    path: form.path.trim(),
    base: form.base.trim(),
    category: form.category.trim(),
    item: form.item.trim(),
    extraArgs: form.extraArgs
      .map((a) => ({ name: a.name.trim(), value: a.value.trim() }))
      .filter((a) => a.name !== '' || a.value !== ''),
  };
  if (form.kind === 'once') {
    input.runAt = localInputToRFC3339(form.runAtLocal);
  } else {
    input.cronExpr = buildCronExpr(form);
  }
  return input;
}

function scheduleToForm(row: CmdSchedule): FormState {
  const preset = PRESET_NAMES.includes(row.name as (typeof PRESET_NAMES)[number]);
  const form = emptyForm();
  form.name = preset ? row.name : 'custom';
  form.customName = preset ? '' : row.name;
  form.description = row.description ?? '';
  form.enabled = row.enabled;
  form.kind = row.kind;
  form.runAtLocal = toLocalInputValue(row.runAt);
  form.path = row.path;
  form.base = row.base;
  form.category = row.category;
  form.item = row.item;
  form.extraArgs = Array.isArray(row.extraArgs)
    ? row.extraArgs.map((a) => ({ name: a.name ?? '', value: a.value ?? '' }))
    : [];
  if (row.kind === 'cron') {
    form.cronExpr = row.cronExpr;
    form.cronPreset = 'custom';
    const parts = row.cronExpr.trim().split(/\s+/);
    if (parts.length === 5) {
      const [minute, hour, dom, month, dow] = parts;
      form.dailyTime = `${String(hour).padStart(2, '0')}:${String(minute).padStart(2, '0')}`;
      if (month === '*' && dom === '*' && dow === '*') {
        form.cronPreset = 'daily';
      } else if (month === '*' && dom === '*' && /^[0-6]$/.test(dow)) {
        form.cronPreset = 'weekly';
        form.weekday = dow;
      } else if (month === '*' && /^\d{1,2}$/.test(dom) && dow === '*') {
        const day = Number(dom);
        if (day >= 1 && day <= 31) {
          form.cronPreset = 'monthly';
          form.monthDay = String(day);
        }
      }
    }
  }
  return form;
}

function scheduleTimingLabel(row: CmdSchedule, t: (key: string) => string) {
  if (row.kind === 'once') {
    const done = row.onceDone ? ` (${t('tool.schedule.done')})` : '';
    return `${formatDateTime(row.runAt)}${done}`;
  }
  return row.cronExpr || '—';
}

function statusLabel(status: string, t: (key: string) => string) {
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
  const [consoleOpen, setConsoleOpen] = useState(false);
  const [consoleTask, setConsoleTask] = useState<CommandTaskRef | undefined>();
  const [consoleHistory, setConsoleHistory] = useState<ConsoleHistory | undefined>();
  const [runningScheduleId, setRunningScheduleId] = useState<number | null>(null);

  const runAtParts = useMemo(() => splitDateTimeLocal(form.runAtLocal), [form.runAtLocal]);
  const dailyParts = useMemo(() => splitTimeOfDay(form.dailyTime), [form.dailyTime]);
  const maximizeLabel = t(isMaximized ? 'common.restore' : 'common.maximize');
  const closeLabel = t('common.close', 'Close');

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) setIsMaximized(false);
  };

  const load = useCallback(async (opts?: { silent?: boolean }) => {
    if (opts?.silent) setRefreshing(true);
    else setLoading(true);
    const res = await listCmdSchedules();
    if (res.success && Array.isArray(res.data)) setRows(res.data);
    else toast.error(res.message ?? t('toast.operationFailed'));
    if (opts?.silent) setRefreshing(false);
    else setLoading(false);
  }, [t]);

  useEffect(() => {
    void load();
  }, [load]);

  const patchRow = (id: number, next: CmdSchedule) => {
    setRows((prev) => prev.map((r) => (r.id === id ? next : r)));
  };

  const refreshRow = async (id: number) => {
    const res = await listCmdSchedules();
    if (!res.success || !Array.isArray(res.data)) return;
    const next = res.data.find((r) => r.id === id);
    if (next) patchRow(id, next);
  };

  const commandName = useMemo(
    () => (form.name === 'custom' ? form.customName : form.name),
    [form.name, form.customName],
  );

  const openCreate = () => {
    setEditing(null);
    setForm(emptyForm());
    setOpen(true);
  };

  const openEdit = (row: CmdSchedule) => {
    setEditing(row);
    setForm(scheduleToForm(row));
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
      kind: row.kind,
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

  const handleRunNow = async (row: CmdSchedule) => {
    const res = await runCmdScheduleNow(row.id);
    if (!res.success || !res.data?.processId || !res.data?.name) {
      toast.error(res.message ?? t('toast.operationFailed'));
      return;
    }
    const commandName = res.data.name;
    setConsoleHistory(undefined);
    setRunningScheduleId(row.id);
    setConsoleTask({
      name: commandName,
      processId: res.data.processId,
      label: row.name,
      path: row.path,
      base: row.base,
      category: row.category,
      item: row.item,
      extraArgs: row.extraArgs ?? [],
      syncTarget:
        commandName === 'sync' && row.base && row.item
          ? { base: row.base, category: row.category, item: row.item }
          : undefined,
    });
    setConsoleOpen(true);
  };

  const openLastResult = (row: CmdSchedule) => {
    if (!row.lastStatus) return;
    setConsoleTask(undefined);
    setConsoleHistory({
      name: row.name,
      status: row.lastStatus === 'ok' ? 'ok' : 'error',
      message: row.lastMessage ?? '',
      lastRunAt: row.lastRunAt || undefined,
      path: row.path,
      base: row.base,
      category: row.category,
      item: row.item,
      extraArgs: row.extraArgs ?? [],
      syncTarget:
        row.name === 'sync' && row.base && row.item
          ? { base: row.base, category: row.category, item: row.item }
          : undefined,
    });
    setConsoleOpen(true);
  };

  const handleConsoleOpenChange = (next: boolean) => {
    setConsoleOpen(next);
    if (!next) {
      const wasLive = Boolean(consoleTask);
      const scheduleId = runningScheduleId;
      setConsoleTask(undefined);
      setConsoleHistory(undefined);
      setRunningScheduleId(null);
      if (wasLive && scheduleId != null) void refreshRow(scheduleId);
    }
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
          <motion.div
            variants={containerVariants}
            initial="hidden"
            animate="show"
            className="grid grid-cols-1 gap-3.5"
          >
            {rows.map((row) => {
              const style = getCommandStyle(row.name);
              const IconComponent = style.icon;
              return (
                <motion.div key={row.id} variants={itemVariants}>
                  <Card className="group overflow-hidden border-border/40 bg-card/40 shadow-sm backdrop-blur-sm rounded-xl transition-all duration-200 hover:border-border/80 hover:shadow-md p-4 sm:p-5">
                    <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
                      {/* Left Section: Icon, Name, Timing, Params */}
                      <div className="flex min-w-0 flex-1 items-start gap-4">
                        {/* Colored Command Avatar */}
                        <div className={cn(
                          "flex size-10 shrink-0 items-center justify-center rounded-xl border shadow-xs transition-transform duration-200 group-hover:scale-105",
                          style.bg
                        )}>
                          <IconComponent className="size-5" />
                        </div>

                        {/* Content Details */}
                        <div className="min-w-0 flex-1 space-y-2">
                          <div className="flex min-w-0 items-center gap-2">
                            <span className="min-w-0 truncate font-semibold text-sm sm:text-base tracking-tight text-foreground" title={row.name}>
                              {row.name}
                            </span>
                            
                            {/* Schedule Type Badge */}
                            <Badge variant="secondary" className="shrink-0 rounded-md font-normal text-[10px] px-2 py-0.5">
                              {row.kind === 'once' ? t('tool.schedule.kindOnce') : t('tool.schedule.kindCron')}
                            </Badge>

                            {/* Last Run Status Badge */}
                            {row.lastStatus ? (
                              <button
                                type="button"
                                onClick={() => openLastResult(row)}
                                title={t('tool.schedule.viewLastResult')}
                                aria-label={t('tool.schedule.viewLastResult')}
                                className="inline-flex shrink-0 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                              >
                                <Badge
                                  variant={row.lastStatus === 'ok' ? 'default' : 'destructive'}
                                  className="rounded-md font-normal text-[10px] px-2 py-0.5 flex items-center gap-1 cursor-pointer hover:opacity-90"
                                >
                                  {row.lastStatus === 'ok' ? (
                                    <CheckCircle2 className="size-3" />
                                  ) : (
                                    <AlertCircle className="size-3" />
                                  )}
                                  {statusLabel(row.lastStatus, t)}
                                </Badge>
                              </button>
                            ) : null}
                          </div>

                          {row.description ? (
                            <p className="truncate text-xs text-muted-foreground" title={row.description}>
                              {row.description}
                            </p>
                          ) : null}

                          {/* Timing & last run — one line on wide screens */}
                          <div className="flex min-w-0 flex-col gap-1 text-xs text-muted-foreground sm:flex-row sm:flex-nowrap sm:items-center sm:gap-x-3">
                            <div className="flex shrink-0 items-center gap-1.5">
                              <Clock className="size-3.5 text-muted-foreground/70" />
                              <span className="font-medium">{scheduleTimingLabel(row, t)}</span>
                            </div>

                            {row.lastRunAt ? (
                              <>
                                <span aria-hidden="true" className="hidden shrink-0 text-zinc-300 sm:inline dark:text-zinc-700">
                                  |
                                </span>
                                <button
                                  type="button"
                                  onClick={() => openLastResult(row)}
                                  disabled={!row.lastStatus}
                                  title={row.lastMessage || t('tool.schedule.viewLastResult')}
                                  aria-label={t('tool.schedule.viewLastResult')}
                                  className="flex min-w-0 items-center gap-1.5 overflow-hidden whitespace-nowrap rounded-md text-left hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/50 disabled:pointer-events-none sm:flex-1"
                                >
                                  <span className="shrink-0 text-muted-foreground/80">
                                    {t('tool.schedule.lastRun')}: {formatDateTime(row.lastRunAt)}
                                  </span>
                                  {row.lastMessage ? (
                                    <span className="min-w-0 truncate text-muted-foreground/60">
                                      ({row.lastMessage})
                                    </span>
                                  ) : null}
                                </button>
                              </>
                            ) : null}
                          </div>

                          {/* Parameters Badges */}
                          {(row.path || row.base || row.category || row.item || (row.extraArgs?.length ?? 0) > 0) ? (
                            <div className="flex flex-wrap items-center gap-1.5 pt-1">
                              {row.path ? (
                                <Badge variant="outline" className="rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5">
                                  {t('tool.schedule.paramPath')}: {row.path}
                                </Badge>
                              ) : null}
                              {row.base ? (
                                <Badge variant="outline" className="rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5">
                                  {t('tool.schedule.paramBase')}: {row.base}
                                </Badge>
                              ) : null}
                              {row.category ? (
                                <Badge variant="outline" className="rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5">
                                  {t('tool.schedule.paramCategory')}: {row.category}
                                </Badge>
                              ) : null}
                              {row.item ? (
                                <Badge variant="outline" className="rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5">
                                  {t('tool.schedule.paramItem')}: {row.item}
                                </Badge>
                              ) : null}
                              {(row.extraArgs ?? []).map((arg, i) =>
                                arg.name || arg.value ? (
                                  <Badge
                                    key={`${arg.name}-${arg.value}-${i}`}
                                    variant="outline"
                                    className="rounded-md border-border/60 bg-background/50 font-mono text-[10px] text-muted-foreground px-2 py-0.5"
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
                      <div className="flex items-center justify-between border-t border-border/30 pt-3 sm:border-none sm:pt-0 sm:justify-end gap-4">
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
                            title={t('tool.schedule.runNow')}
                            aria-label={t('tool.schedule.runNow')}
                            className="size-8 text-muted-foreground hover:bg-primary/5 hover:text-primary transition-colors"
                          >
                            <Play className="size-4" />
                          </Button>
                          <Button
                            size="icon"
                            variant="ghost"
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
                </motion.div>
              );
            })}
          </motion.div>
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

          <SheetHeader className="shrink-0 space-y-1 border-b border-border/40 px-6 py-5 pr-24 text-left relative bg-zinc-50/50 dark:bg-zinc-900/10">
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

          <div className="flex-1 overflow-y-auto px-6 py-6 space-y-6">
            <div className="space-y-6">
              <EditSection
                title={t('tool.schedule.sectionBasic')}
                action={
                  <div className="flex items-center gap-2">
                    <Label
                      htmlFor="schedule-enabled"
                      className="cursor-pointer text-[11px] font-medium normal-case tracking-normal text-zinc-600 dark:text-zinc-300"
                    >
                      {t('tool.schedule.enabled')}
                    </Label>
                    <Switch
                      id="schedule-enabled"
                      checked={form.enabled}
                      onCheckedChange={(v) => setForm((f) => ({ ...f, enabled: v }))}
                      className="scale-90"
                    />
                  </div>
                }
              >
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label className={FIELD_LABEL}>{t('tool.schedule.command')}</Label>
                    <Select
                      value={form.name}
                      onValueChange={(v) => setForm((f) => ({ ...f, name: v }))}
                    >
                      <SelectTrigger className={FIELD_CONTROL}>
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
                  {form.name === 'custom' ? (
                    <div className="space-y-1.5 sm:col-span-2">
                      <Label className={FIELD_LABEL}>{t('tool.schedule.customCommand')}</Label>
                      <ClearableInput
                        value={form.customName}
                        onChange={(e) => setForm((f) => ({ ...f, customName: e.target.value }))}
                        placeholder="my-script"
                        className={FIELD_CONTROL}
                        clearLabel={t('common.clear')}
                      />
                    </div>
                  ) : null}
                  <div className="space-y-1.5 sm:col-span-2">
                    <Label className={FIELD_LABEL}>{t('tool.schedule.description')}</Label>
                    <ClearableInput
                      value={form.description}
                      onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))}
                      placeholder={t('tool.schedule.descriptionPlaceholder')}
                      className={FIELD_CONTROL}
                      clearLabel={t('common.clear')}
                    />
                  </div>
                </div>
              </EditSection>

              <EditSection title={t('tool.schedule.sectionTiming')}>
                <div className="space-y-4">
                  <div className="space-y-1.5">
                    <Label className={FIELD_LABEL}>{t('tool.schedule.kind')}</Label>
                    <LayoutGroup id="schedule-kind">
                    <div className="flex h-9 items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                      {([
                        ['once', t('tool.schedule.kindOnce')],
                        ['cron', t('tool.schedule.kindCron')],
                      ] as const).map(([value, label]) => {
                        const selected = form.kind === value;
                        return (
                          <button
                            key={value}
                            type="button"
                            onClick={() => setForm((f) => ({ ...f, kind: value }))}
                            className={cn(
                              'relative z-0 h-7 flex-1 rounded-md px-2 text-xs font-semibold transition-colors duration-200',
                              selected
                                ? 'text-primary'
                                : 'text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {selected && (
                              <motion.span
                                layoutId="schedule-kind-indicator"
                                className="absolute inset-0 -z-10 rounded-md bg-background shadow-sm ring-1 ring-primary/20"
                                transition={{ type: 'spring', stiffness: 420, damping: 32 }}
                              />
                            )}
                            {label}
                          </button>
                        );
                      })}
                    </div>
                    </LayoutGroup>
                  </div>

                  {form.kind === 'once' ? (
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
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
                    <div className="space-y-4">
                      <div className="space-y-1.5">
                        <Label className={FIELD_LABEL}>{t('tool.schedule.cronPreset')}</Label>
                        <LayoutGroup id="schedule-cron-preset">
                        <div className="flex min-h-9 flex-wrap items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                          {(
                            [
                              ['daily', t('tool.schedule.daily')],
                              ['weekly', t('tool.schedule.weekly')],
                              ['monthly', t('tool.schedule.monthly')],
                              ['custom', t('tool.schedule.cronCustom')],
                            ] as const
                          ).map(([value, label]) => (
                            <SegmentedOption
                              key={value}
                              selected={form.cronPreset === value}
                              onClick={() => setForm((f) => ({ ...f, cronPreset: value }))}
                            >
                              {label}
                            </SegmentedOption>
                          ))}
                        </div>
                        </LayoutGroup>
                      </div>

                      {form.cronPreset === 'custom' ? (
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
                          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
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
                                <LayoutGroup id="schedule-weekday">
                                <div className="flex h-9 items-center gap-1 rounded-lg border border-border/60 bg-zinc-100/50 p-1 dark:bg-zinc-900/30">
                                  {['0', '1', '2', '3', '4', '5', '6'].map((d) => (
                                    <SegmentedOption
                                      key={d}
                                      selected={form.weekday === d}
                                      onClick={() => setForm((f) => ({ ...f, weekday: d }))}
                                      className="px-0 text-[10px] sm:text-xs"
                                    >
                                      <span title={t(`tool.schedule.dow.${d}`)}>
                                        {t(`tool.schedule.dowShort.${d}`)}
                                      </span>
                                    </SegmentedOption>
                                  ))}
                                </div>
                                </LayoutGroup>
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
                          <div className="flex items-center gap-2 rounded-lg border border-border/40 bg-muted/30 px-3 py-2.5">
                            <CalendarClock className="size-3.5 shrink-0 text-muted-foreground/70" />
                            <p className="font-mono text-xs text-muted-foreground">
                              {t('tool.schedule.cron')}: {buildCronExpr(form)}
                            </p>
                          </div>
                        </>
                      )}
                    </div>
                  )}
                </div>
              </EditSection>

              <EditSection title={t('tool.schedule.sectionParams')}>
                <div className="space-y-4">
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
                    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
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

                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <Label className={FIELD_LABEL}>{t('tool.schedule.extraArgs')}</Label>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="h-7 rounded-md text-[11px] font-semibold gap-1"
                        onClick={() =>
                          setForm((f) => ({
                            ...f,
                            extraArgs: [...f.extraArgs, { name: '', value: '' }],
                          }))
                        }
                      >
                        <Plus className="size-3" />
                        {t('tool.schedule.addExtraArg')}
                      </Button>
                    </div>
                    {form.extraArgs.length === 0 ? (
                      <p className="text-[11px] text-muted-foreground">{t('tool.schedule.extraArgsHint')}</p>
                    ) : (
                      <div className="space-y-2">
                        {form.extraArgs.map((arg, index) => (
                          <div key={index} className="grid grid-cols-[1fr_1fr_auto] gap-2">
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
                  </div>
                </div>
              </EditSection>
            </div>
          </div>

          <div className="flex shrink-0 items-center justify-end gap-2.5 border-t border-border/40 px-6 py-4 bg-zinc-50/50 dark:bg-zinc-900/10">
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
      />
    </>
  );
}
