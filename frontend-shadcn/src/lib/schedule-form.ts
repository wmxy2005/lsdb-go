import type { CmdSchedule, CmdScheduleInput } from '@/api/cmd';

export const PRESET_NAMES = ['shutdown', 'restart', 'opendir', 'sync'] as const;

export type CronPreset = 'daily' | 'weekly' | 'monthly' | 'custom' | 'startup';

export type FormState = {
  name: string;
  customName: string;
  description: string;
  enabled: boolean;
  notifyEnabled: boolean;
  intervalHours: number;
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

export const emptyForm = (): FormState => ({
  name: 'sync',
  customName: '',
  description: '',
  enabled: true,
  notifyEnabled: false,
  intervalHours: 0,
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

export function formatDateTime(iso: string) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString();
}

export function buildCronExpr(form: FormState) {
  if (form.cronPreset === 'startup') return '';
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

export function formToInput(form: FormState): CmdScheduleInput {
  const name = form.name === 'custom' ? form.customName.trim() : form.name;
  const input: CmdScheduleInput = {
    name,
    description: form.description.trim(),
    enabled: form.enabled,
    notifyEnabled: form.notifyEnabled,
    intervalHours: form.intervalHours,
    kind: form.kind === 'cron' && form.cronPreset === 'startup' ? 'startup' : form.kind,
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
  } else if (input.kind === 'cron') {
    input.cronExpr = buildCronExpr(form);
  }
  return input;
}

export function scheduleToForm(row: CmdSchedule): FormState {
  const preset = PRESET_NAMES.includes(row.name as (typeof PRESET_NAMES)[number]);
  const form = emptyForm();
  form.name = preset ? row.name : 'custom';
  form.customName = preset ? '' : row.name;
  form.description = row.description ?? '';
  form.enabled = row.enabled;
  form.notifyEnabled = row.notifyEnabled ?? false;
  form.intervalHours = row.intervalHours ?? 0;
  form.kind = row.kind === 'startup' ? 'cron' : row.kind;
  form.runAtLocal = toLocalInputValue(row.runAt);
  form.path = row.path;
  form.base = row.base;
  form.category = row.category;
  form.item = row.item;
  form.extraArgs = Array.isArray(row.extraArgs)
    ? row.extraArgs.map((a) => ({ name: a.name ?? '', value: a.value ?? '' }))
    : [];
  if (row.kind === 'startup') {
    form.cronPreset = 'startup';
    form.cronExpr = '';
  } else if (row.kind === 'cron') {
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

export function scheduleTimingLabel(row: CmdSchedule, t: (key: string) => string) {
  if (row.kind === 'startup') return t('tool.schedule.startup');
  if (row.kind === 'once') {
    const done = row.onceDone ? ` (${t('tool.schedule.done')})` : '';
    return `${formatDateTime(row.runAt)}${done}`;
  }
  return row.cronExpr || '—';
}
