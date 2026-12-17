import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/api/cmd.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } });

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
