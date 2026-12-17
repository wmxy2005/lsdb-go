import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/lib/schedule-form.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
const { emptyForm, buildCronExpr, formToInput, scheduleToForm, scheduleTimingLabel } = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);

test('startup selection submits no fixed time and preserves command parameters', () => {
  const form = { ...emptyForm(), kind: 'cron', cronPreset: 'startup', runAtLocal: '2026-12-20T03:00', cronExpr: 'invalid', base: ' b ', item: ' i ', extraArgs: [{ name: ' DryRun ', value: ' true ' }] };
  const input = formToInput(form);
  assert.equal(input.kind, 'startup');
  assert.equal(input.runAt, undefined);
  assert.equal(input.cronExpr, undefined);
  assert.equal(buildCronExpr(form), '');
  assert.equal(input.base, 'b');
  assert.equal(input.item, 'i');
  assert.deepEqual(input.extraArgs, [{ name: 'DryRun', value: 'true' }]);
});

test('editing a startup task restores the periodic startup selection', () => {
  const row = { id: 1, name: 'custom-script', description: 'Startup task', enabled: false, kind: 'startup', runAt: '', cronExpr: '', path: '', base: 'b', category: 'c', item: 'i', extraArgs: [] };
  const form = scheduleToForm(row);
  assert.equal(form.kind, 'cron');
  assert.equal(form.cronPreset, 'startup');
  assert.equal(form.name, 'custom');
  assert.equal(form.customName, 'custom-script');
  assert.equal(form.enabled, false);
  const input = formToInput(form);
  assert.equal(input.kind, 'startup');
  assert.equal(input.name, row.name);
  assert.equal(input.category, row.category);
  assert.equal(input.runAt, undefined);
  assert.equal(input.cronExpr, undefined);
});

test('switching away from startup restores normal cron and once payloads', () => {
  const form = { ...emptyForm(), kind: 'cron', cronPreset: 'startup' };
  for (const [preset, expression] of [['daily', '0 3 * * *'], ['weekly', '0 3 * * 1'], ['monthly', '0 3 1 * *'], ['custom', '0 3 * * *']]) {
    const input = formToInput({ ...form, cronPreset: preset });
    assert.equal(input.kind, 'cron');
    assert.equal(input.cronExpr, expression);
  }
  const once = formToInput({ ...form, kind: 'once', runAtLocal: '2026-12-20T03:00' });
  assert.equal(once.kind, 'once');
  assert.equal(once.runAt, new Date('2026-12-20T03:00').toISOString());
  assert.equal(once.cronExpr, undefined);
});

test('startup timing uses its translated label while cron timings keep expressions', () => {
  const t = (key) => key === 'tool.schedule.startup' ? 'On startup' : key;
  assert.equal(scheduleTimingLabel({ kind: 'startup', cronExpr: 'unused' }, t), 'On startup');
  assert.equal(scheduleTimingLabel({ kind: 'cron', cronExpr: '0 3 * * *' }, t), '0 3 * * *');
});

test('execution intervals default to unrestricted and round-trip for all schedule types', () => {
  assert.equal(emptyForm().intervalHours, 0);
  for (const kind of ['once', 'cron', 'startup']) {
    for (const hours of [0, 1, 24]) {
      const row = { name: 'sync', enabled: true, kind, intervalHours: hours, runAt: '2026-12-20T03:00:00Z', cronExpr: '0 3 * * *', path: '', base: 'b', category: '', item: 'i', extraArgs: [] };
      const form = scheduleToForm(row);
      assert.equal(form.intervalHours, hours);
      const input = formToInput(form);
      assert.equal(input.intervalHours, hours);
      assert.equal(input.kind, kind);
    }
  }
});

test('older schedule responses default to unrestricted and changing timing retains the interval', () => {
  const oldRow = { name: 'sync', kind: 'startup', enabled: true, runAt: '', cronExpr: '', base: 'b', category: '', item: 'i', extraArgs: [] };
  assert.equal(scheduleToForm(oldRow).intervalHours, 0);
  const form = { ...emptyForm(), intervalHours: 12, kind: 'cron', cronPreset: 'startup' };
  assert.equal(formToInput(form).intervalHours, 12);
  assert.equal(formToInput({ ...form, cronPreset: 'daily' }).intervalHours, 12);
  assert.equal(formToInput({ ...form, kind: 'once', runAtLocal: '2026-12-20T03:00' }).intervalHours, 12);
});

test('system reminders default off and round-trip independently of timing and enabled state', () => {
  assert.equal(emptyForm().notifyEnabled, false);
  for (const kind of ['once', 'cron', 'startup']) {
    for (const notifyEnabled of [false, true]) {
      const row = { name: 'sync', enabled: false, kind, notifyEnabled, runAt: '2026-12-20T03:00:00Z', cronExpr: '0 3 * * *', path: '', base: 'b', category: '', item: 'i', extraArgs: [] };
      const form = scheduleToForm(row);
      assert.equal(form.notifyEnabled, notifyEnabled);
      const input = formToInput(form);
      assert.equal(input.notifyEnabled, notifyEnabled);
      assert.equal(input.enabled, false);
      assert.equal(input.kind, kind);
      assert.equal(formToInput({ ...form, enabled: true }).notifyEnabled, notifyEnabled);
    }
  }
  const oldRow = { name: 'sync', kind: 'startup', enabled: true, runAt: '', cronExpr: '', path: '', base: '', category: '', item: '', extraArgs: [] };
  assert.equal(scheduleToForm(oldRow).notifyEnabled, false);
});
