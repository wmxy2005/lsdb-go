import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import ts from 'typescript';

async function sourceModule(name, replacements = []) {
  let source = await readFile(new URL(`../src/lib/${name}.ts`, import.meta.url), 'utf8');
  for (const [from, to] of replacements) source = source.replace(from, to);
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ESNext },
  }).outputText;
  return `data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`;
}

const pagesURL = await sourceModule('items-page-cache');
const pages = await import(pagesURL);
const cacheURL = await sourceModule('item-reference-cache', [['@/lib/items-page-cache', pagesURL]]);
const { invalidateItemReferenceData } = await import(cacheURL);

function createClient(t) {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, gcTime: Infinity, retry: false } },
  });
  t.after(() => client.clear());
  return client;
}

function activeQuery(t, client, key) {
  let calls = 0;
  client.setQueryData(key, 'before');
  const observer = new QueryObserver(client, {
    queryKey: key,
    queryFn: async () => { calls++; return 'after'; },
  });
  const unsubscribe = observer.subscribe(() => {});
  t.after(unsubscribe);
  return () => calls;
}

test('folder and reference mutations refresh active primary, child and match data', async (t) => {
  const client = createClient(t);
  const keys = [['item', 1], ['item', 3], ['item-edit', 2], ['items-match', 'existing'], ['item-detail-reference', 1]];
  const calls = keys.map((key) => activeQuery(t, client, key));
  client.setQueryData(['item', 4], 'inactive sibling');
  client.setQueryData(['config'], 'unchanged');
  const seed = { success: true, data: {} };
  pages.seedItemsPageData('?matched=true', seed);

  await invalidateItemReferenceData(client, true);

  for (let i = 0; i < keys.length; i++) {
    assert.equal(client.getQueryData(keys[i]), 'after');
    assert.equal(calls[i](), 1);
  }
  assert.equal(client.getQueryState(['item', 4]).isInvalidated, true);
  assert.equal(client.getQueryState(['config']).isInvalidated, false);
  assert.equal(pages.takeItemsPageSeed('?matched=true'), undefined);
});

test('detail save invalidates family data while leaving its tracked refresh to the caller', async (t) => {
  const client = createClient(t);
  const detailCalls = activeQuery(t, client, ['item', 2]);
  const editCalls = activeQuery(t, client, ['item-edit', 2]);
  const matchCalls = activeQuery(t, client, ['items-match', 'existing']);
  const primaryCalls = activeQuery(t, client, ['item-detail-reference', 1]);

  await invalidateItemReferenceData(client);

  assert.equal(detailCalls(), 0);
  assert.equal(editCalls(), 0);
  assert.equal(client.getQueryState(['item', 2]).isInvalidated, true);
  assert.equal(client.getQueryState(['item-edit', 2]).isInvalidated, true);
  assert.equal(matchCalls(), 1);
  assert.equal(primaryCalls(), 1);
});
