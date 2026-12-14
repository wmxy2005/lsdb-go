import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/lib/items-page-cache.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
const cache = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);

function setup() {
  const values = new Map();
  globalThis.sessionStorage = {
    get length() { return values.size; },
    key: (index) => [...values.keys()][index] ?? null,
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, String(value)),
    removeItem: (key) => values.delete(key),
  };
  cache.invalidateItemsPageData();
  return values;
}
const page = (favi = false) => ({ success: true, data: {
  favi, current: 2, total: 42, pages: 3,
  list: [{ id: 1, title: 'First', isFavi: false }, { id: 2, title: 'Other', isFavi: false }],
} });

test('favorite changes update every history snapshot and pending search seed', () => {
  setup();
  cache.saveItemsPageCache('first', page(), '?page=2');
  cache.saveItemsPageCache('second', page(), '?tag=example');
  cache.seedItemsPageData('?keyword=example', page());
  cache.updateItemsPageFavorite(1, true);
  for (const snapshot of [cache.loadItemsPageCache('first', '?page=2'), cache.loadItemsPageCache('second', '?tag=example'), cache.takeItemsPageSeed('?keyword=example')]) {
    assert.equal(snapshot.data.list[0].isFavi, true);
    assert.equal(snapshot.data.list[1].isFavi, false);
    assert.equal(snapshot.data.list[0].title, 'First');
    assert.equal(snapshot.data.total, 42);
    assert.equal(snapshot.data.current, 2);
  }
});

test('favorites-only snapshots and seeds refresh their membership and totals', () => {
  setup();
  cache.saveItemsPageCache('favorite-flag', page(true));
  cache.saveItemsPageCache('favorite-query', page(), '?favi=true');
  cache.saveItemsPageCache('ordinary', page());
  cache.seedItemsPageData('?favi=true', page());
  cache.updateItemsPageFavorite(1, true);
  assert.equal(cache.loadItemsPageCache('favorite-flag'), undefined);
  assert.equal(cache.loadItemsPageCache('favorite-query', '?favi=true'), undefined);
  assert.equal(cache.takeItemsPageSeed('?favi=true'), undefined);
  assert.equal(cache.loadItemsPageCache('ordinary').data.list[0].isFavi, true);
});

test('a malformed snapshot does not prevent other favorites from updating', () => {
  const values = setup();
  cache.saveItemsPageCache('broken', page());
  cache.saveItemsPageCache('valid', page());
  const brokenKey = [...values.keys()].find((key) => key.includes('-page:') && key.endsWith('broken'));
  values.set(brokenKey, '{broken');
  cache.updateItemsPageFavorite(2, true);
  assert.equal(cache.loadItemsPageCache('broken'), undefined);
  assert.equal(cache.loadItemsPageCache('valid').data.list[1].isFavi, true);
});

test('storage failure still updates an in-memory search seed', () => {
  setup();
  cache.seedItemsPageData('?keyword=offline', page());
  globalThis.sessionStorage = { get length() { throw new Error('storage unavailable'); } };
  assert.doesNotThrow(() => cache.updateItemsPageFavorite(1, true));
  assert.equal(cache.takeItemsPageSeed('?keyword=offline').data.list[0].isFavi, true);
});

test('a pending response retains newer favorite saves while later queries remain authoritative', () => {
  setup();
  const startedAt = cache.getItemFavoriteVersion();
  cache.updateItemsPageFavorite(1, true);
  const response = page();
  const reconciled = cache.reconcileItemListFavorites(response, startedAt);
  assert.equal(reconciled.data.list[0].isFavi, true);
  assert.equal(reconciled.data.list[1].isFavi, false);
  assert.equal(response.data.list[0].isFavi, false);
  assert.strictEqual(cache.reconcileItemListFavorites(response, cache.getItemFavoriteVersion()), response);
});
