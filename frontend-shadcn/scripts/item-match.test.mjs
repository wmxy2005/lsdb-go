import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import ts from 'typescript';

// Exercise the source without a browser or an additional test dependency.
const require = createRequire(import.meta.url);
async function loadSource(name) {
  let source = await readFile(new URL(`../src/lib/${name}.ts`, import.meta.url), 'utf8');
  source = source.replace("from 'nuqs'", `from ${JSON.stringify(pathToFileURL(require.resolve('nuqs')).href)}`);
  const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
  return import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);
}

const { filterMatchFolders, replaceScanCandidate, matchScanRowKey, matchMetadataForDisplay } = await loadSource('item-match-scan');
const { parseItemMatchSearch, buildItemMatchSearch, itemMatchActiveViewKey, saveItemMatchSession, loadItemMatchSession } = await loadSource('item-match-page-state');
const item = (id, name = `item-${id}`) => ({ id, name, title: `Title ${id}`, base: 'video', category: 'example', tags: ['tag'] });
const candidate = (id) => ({ ...item(id), matchedBy: 'name', categoryMatched: true });
const folder = (name, candidates = []) => ({ folder: name, sources: ['D:/Videos'], modifiedAt: '2025-01-02T03:04:05Z', filesInside: 2, candidates });
const scan = () => ({ folders: [folder('Alpha', [candidate(1), candidate(2), candidate(3)]), folder('中文文件夹')], warnings: [{ path: 'offline', message: 'unavailable' }], skipped: 5 });

test('folder search ignores case and outer whitespace and retains all candidates', () => {
  const original = scan();
  assert.deepEqual(filterMatchFolders(original.folders, '  ALp  '), [original.folders[0]]);
  assert.deepEqual(filterMatchFolders(original.folders, '文件'), [original.folders[1]]);
  assert.deepEqual(filterMatchFolders(original.folders, ' '), original.folders);
});

test('folder search excludes project metadata and source paths and can return no results', () => {
  const original = scan();
  for (const keyword of ['item-1', 'Title 1', 'tag', 'D:/Videos', 'missing']) {
    assert.deepEqual(filterMatchFolders(original.folders, keyword), []);
  }
});

test('scan status filters combine with folder search and retain every candidate', () => {
  const original = scan();
  const matched = original.folders[0];
  const unmatched = original.folders[1];
  assert.deepEqual(filterMatchFolders(original.folders, '', 'all'), original.folders);
  assert.deepEqual(filterMatchFolders(original.folders, '', 'matched'), [matched]);
  assert.deepEqual(filterMatchFolders(original.folders, '', 'unmatched'), [unmatched]);
  assert.deepEqual(filterMatchFolders(original.folders, '  ALP  ', 'matched'), [matched]);
  assert.deepEqual(filterMatchFolders(original.folders, 'alpha', 'unmatched'), []);
  assert.deepEqual(filterMatchFolders(original.folders, '文件', 'unmatched'), [unmatched]);
  assert.equal(filterMatchFolders(original.folders, '', 'matched')[0].candidates.length, 3);
  assert.deepEqual(filterMatchFolders([], '', 'unmatched'), []);
});

test('manual selection moves a folder from unmatched to matched without changing the scan snapshot', () => {
  const original = scan();
  const unmatched = original.folders[1].folder;
  const updated = replaceScanCandidate(original, unmatched, null, item(9));
  assert.deepEqual(filterMatchFolders(updated.folders, '', 'unmatched'), []);
  assert.equal(filterMatchFolders(updated.folders, '', 'matched').length, 2);
  assert.deepEqual(filterMatchFolders(original.folders, '', 'unmatched'), [original.folders[1]]);
});

test('manual replacement preserves other candidates, metadata and the original scan', () => {
  const original = scan();
  const snapshot = JSON.parse(JSON.stringify(original));
  const updated = replaceScanCandidate(original, 'Alpha', 2, item(8));
  assert.deepEqual(updated.folders[0].candidates.map((value) => value.id), [1, 8, 3]);
  assert.equal(updated.folders[0].candidates[1].matchedBy, 'manual');
  assert.equal(updated.folders[0].candidates[1].categoryMatched, false);
  assert.deepEqual(updated.folders[0].candidates[1].tags, ['tag']);
  assert.equal(updated.folders[0].modifiedAt, original.folders[0].modifiedAt);
  assert.deepEqual(updated.folders[0].sources, original.folders[0].sources);
  assert.deepEqual(updated.warnings, original.warnings);
  assert.equal(updated.skipped, 5);
  assert.deepEqual(updated.folders[1], original.folders[1]);
  assert.deepEqual(original, snapshot);
});

test('saving a manual candidate updates the folder metadata without changing other folders', () => {
  const original = scan();
  const metadata = { filesInside: 0, modifiedAt: '2025-02-03T04:05:06Z' };
  const updated = replaceScanCandidate(original, 'Alpha', 2, item(8), metadata);
  assert.equal(updated.folders[0].filesInside, 0);
  assert.equal(updated.folders[0].modifiedAt, metadata.modifiedAt);
  assert.deepEqual(updated.folders[1], original.folders[1]);
  const unmatched = replaceScanCandidate(original, '中文文件夹', null, item(9), metadata);
  assert.equal(unmatched.folders[1].filesInside, 0);
});

test('metadata preview uses fresh values and keeps saved values only for the same offline folder', () => {
  const original = { folder: 'nested/folder', filesInside: 7, modifiedAt: '2025-01-02T03:04:05Z' };
  const unavailable = { folder: 'nested/folder', filesInside: null, modifiedAt: null, warnings: [] };
  assert.deepEqual(matchMetadataForDisplay(' nested\\folder/ ', original, unavailable), { filesInside: 7, modifiedAt: original.modifiedAt });
  assert.deepEqual(matchMetadataForDisplay('new-folder', original, { ...unavailable, folder: 'new-folder' }), { filesInside: null, modifiedAt: null });
  const fresh = { folder: 'nested/folder', filesInside: 0, modifiedAt: '2025-02-03T04:05:06Z', warnings: [] };
  assert.deepEqual(matchMetadataForDisplay('nested/folder', original, fresh), { filesInside: 0, modifiedAt: fresh.modifiedAt });
  assert.deepEqual(matchMetadataForDisplay('new-folder', original, fresh), { filesInside: null, modifiedAt: null });
});

test('manual replacement merges duplicates before or after the edited row', () => {
  for (const [originalId, replacementId, expected] of [[1, 3, [3, 2]], [3, 1, [2, 1]], [2, 2, [1, 2, 3]]]) {
    const updated = replaceScanCandidate(scan(), 'Alpha', originalId, item(replacementId));
    assert.deepEqual(updated.folders[0].candidates.map((value) => value.id), expected);
    assert.equal(updated.folders[0].candidates.find((value) => value.id === replacementId).matchedBy, 'manual');
  }
});

test('unmatched folders can receive a candidate and stale rows do not replace current candidates', () => {
  const original = scan();
  const updated = replaceScanCandidate(original, '中文文件夹', null, item(9));
  assert.deepEqual(updated.folders[1].candidates.map((value) => value.id), [9]);
  assert.deepEqual(replaceScanCandidate(original, 'Alpha', null, item(9)), original);
  assert.deepEqual(replaceScanCandidate(original, 'Alpha', 999, item(9)), original);
  assert.deepEqual(replaceScanCandidate(original, 'missing', null, item(9)), original);
});

test('scan and existing search state round trip independently with pagination', () => {
  const view = parseItemMatchSearch('?tab=scan&keyword=%20item%20&scanKeyword=%20中文%20&scanPage=2&scanPageSize=50&page=3');
  assert.equal(view.keyword, 'item');
  assert.equal(view.scanKeyword, '中文');
  assert.equal(view.scanPage, 2);
  assert.equal(view.scanPageSize, 50);
  assert.deepEqual(parseItemMatchSearch(buildItemMatchSearch(view)), view);
  assert.equal(buildItemMatchSearch(parseItemMatchSearch('')), '');
  const invalid = parseItemMatchSearch('?scanPage=0&scanPageSize=100&scanKeyword=%20%20');
  assert.equal(invalid.scanPage, 1);
  assert.equal(invalid.scanPageSize, 20);
  assert.equal(invalid.scanKeyword, '');
});

test('scroll restoration distinguishes scan searches without changing the existing tab key', () => {
  const view = parseItemMatchSearch('?tab=scan&scanKeyword=alpha');
  assert.notEqual(itemMatchActiveViewKey(view), itemMatchActiveViewKey({ ...view, scanKeyword: 'beta' }));
  const existing = { ...view, tab: 'existing' };
  assert.equal(itemMatchActiveViewKey(existing), itemMatchActiveViewKey({ ...existing, scanKeyword: 'beta' }));
});

test('scan status round trips through history, defaults invalid values and has its own scroll key', () => {
  for (const status of ['matched', 'unmatched']) {
    const view = parseItemMatchSearch(`?tab=scan&scanStatus=${status}&scanKeyword=alpha&scanPage=2&keyword=item`);
    assert.equal(view.scanStatus, status);
    assert.deepEqual(parseItemMatchSearch(buildItemMatchSearch(view)), view);
    const all = { ...view, scanStatus: 'all' };
    assert.notEqual(itemMatchActiveViewKey(view), itemMatchActiveViewKey(all));
    assert.equal(itemMatchActiveViewKey({ ...view, tab: 'existing' }), itemMatchActiveViewKey({ ...all, tab: 'existing' }));
  }
  for (const search of ['', '?scanStatus=invalid', '?scanStatus=all']) {
    const view = parseItemMatchSearch(search);
    assert.equal(view.scanStatus, 'all');
    assert.equal(buildItemMatchSearch(view), '');
  }
});

test('session retains manual candidates and the search associated with selections', () => {
  const updated = replaceScanCandidate(scan(), '中文文件夹', null, item(9));
  const selected = [matchScanRowKey('中文文件夹', 9)];
  saveItemMatchSession({ pathsBase: ['D:/Videos'], pathDraft: ['D:/Videos'], scan: updated, scanKeyword: '中文', scanStatus: 'matched', selected });
  selected.push('another row');
  const restored = loadItemMatchSession();
  assert.equal(restored.scanKeyword, '中文');
  assert.equal(restored.scanStatus, 'matched');
  assert.deepEqual(restored.selected, [matchScanRowKey('中文文件夹', 9)]);
  assert.equal(restored.scan.folders[1].candidates[0].matchedBy, 'manual');
});
