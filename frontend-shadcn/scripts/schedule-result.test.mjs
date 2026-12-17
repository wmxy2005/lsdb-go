import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/api/cmd.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } });
const historySource = await readFile(new URL('../src/lib/console-history.ts', import.meta.url), 'utf8');
const { outputText: historyCode } = ts.transpileModule(historySource, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
const { getHistoryMessageToAppend, getHistoryOutput } = await import(`data:text/javascript;base64,${Buffer.from(historyCode).toString('base64')}`);

function fixture() {
  const calls = [];
  const module = { exports: {} };
  const require = (name) => {
    if (name === '@/api/client') return { apiRequest: async (url, options) => { calls.push({ url, ...options }); return { success: true, data: null }; }, getToken: () => null };
    if (name === '@/constants') return { CONFIG: { apiUrl: '/api', cmdUrl: '/cmd/' } };
    throw new Error(`Unexpected module: ${name}`);
  };
  new Function('require', 'module', 'exports', outputText)(require, module, module.exports);
  return { calls, getCmdScheduleResult: module.exports.getCmdScheduleResult };
}

test('execution console requests current output by default', async () => {
  const f = fixture();
  await f.getCmdScheduleResult(7);
  await f.getCmdScheduleResult(7, false);
  assert.equal(f.calls.length, 2);
  for (const call of f.calls) {
    assert.equal(call.url, '/api/cmd/schedules/7/result');
    assert.equal(call.method, 'GET');
    assert.equal(call.params, undefined);
  }
});

test('last execution timestamp explicitly requests the saved completed result', async () => {
  const f = fixture();
  await f.getCmdScheduleResult(7, true);
  assert.deepEqual(f.calls, [{ url: '/api/cmd/schedules/7/result', method: 'GET', params: { completed: true } }]);
});

test('long completed output does not replay its truncated beginning at the end', () => {
  const lines = Array.from({ length: 40 }, (_, i) => `12:00:${String(i).padStart(2, '0')} 日志 😀 ${i}`);
  const output = lines.join('\n');
  const summary = [...output].slice(0, 200).join('') + '…';
  for (const status of ['ok', 'error']) {
    assert.equal(getHistoryMessageToAppend(output, summary, status), undefined);
    assert.equal(getHistoryMessageToAppend(output.replaceAll('\n', '\r\n'), summary, status), undefined);
    assert.equal(getHistoryMessageToAppend(output, summary.replaceAll('\n', '\r'), status), undefined);
  }
});

test('complete output summaries are recognized across line endings', () => {
  assert.equal(getHistoryMessageToAppend('first\nlast', 'first\r\nlast', 'ok'), undefined);
  assert.equal(getHistoryMessageToAppend('first\r\nlast', 'first\nlast', 'error'), undefined);
  assert.equal(getHistoryMessageToAppend('first\nlast', 'last', 'error'), undefined);
});

test('completion is shown once while distinct errors and cancellation remain visible', () => {
  assert.equal(getHistoryMessageToAppend('first\nlast', 'Command complete', 'ok'), undefined);
  assert.equal(getHistoryMessageToAppend('first\nlast', 'exit status 1', 'error'), 'exit status 1');
  assert.equal(getHistoryMessageToAppend('first\nlast', 'cancelled', 'error'), 'cancelled');
  assert.equal(getHistoryMessageToAppend('first\nlast', 'different failure…', 'error'), 'different failure…');
  assert.equal(getHistoryMessageToAppend('first\nlast', '…', 'error'), '…');
});

test('missing and empty output keep their distinct fallback behavior', () => {
  assert.equal(getHistoryOutput(undefined, 'legacy output', 'ok'), 'legacy output');
  assert.equal(getHistoryOutput(undefined, 'Command complete', 'ok'), '');
  assert.equal(getHistoryOutput(undefined, 'failed to start', 'error'), 'failed to start');
  assert.equal(getHistoryOutput('', 'failed to start', 'error'), '');
  assert.equal(getHistoryOutput('repeat\nrepeat', 'repeat…', 'ok'), 'repeat\nrepeat');
  assert.equal(getHistoryMessageToAppend(undefined, 'legacy output', 'ok'), undefined);
  assert.equal(getHistoryMessageToAppend('', 'failed to start', 'error'), 'failed to start');
  assert.equal(getHistoryMessageToAppend('', 'Command complete', 'ok'), undefined);
  assert.equal(getHistoryMessageToAppend('logs', ' \n ', 'error'), undefined);
});
