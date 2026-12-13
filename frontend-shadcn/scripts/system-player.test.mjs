import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/lib/system-player.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
const { shouldCheckSystemPlayer, canUseSystemPlayer, systemPlayTarget } = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);
const origin = 'http://localhost:5173';
const item = { id: 1, trailer: 'clip.mp4' };
const matched = (values = {}) => ({ name: 'folder/sub/demo.mp4', url: `/api/matched-video?${new URLSearchParams({ itemId: '1', root: '0', folder: 'folder', filename: 'sub/demo.mp4', ...values })}` });

test('only actual associated videos enable the availability request', () => {
  for (const data of [{}, { trailer: 'clip.mp4' }, { isMatched: true, videoList: [] }]) {
    assert.equal(shouldCheckSystemPlayer(data, true), false);
    assert.equal(canUseSystemPlayer(data, true, true), false);
  }
  assert.equal(shouldCheckSystemPlayer({ videoList: [matched()] }, true), true);
  assert.equal(shouldCheckSystemPlayer({ videoList: [matched()] }, false), false);
  assert.equal(canUseSystemPlayer({ videoList: [matched()] }, true, false), false);
});

test('removing the last associated video hides icons despite cached availability', () => {
  assert.equal(canUseSystemPlayer({ videoList: [matched()] }, true, true), true);
  assert.equal(canUseSystemPlayer({ videoList: [], trailer: 'clip.mp4' }, true, true), false);
});

test('matched video targets preserve source index and decoded special characters', () => {
  const video = matched({ root: '2', folder: '关联 #+', filename: "sub/video '$name #+.MP4" });
  assert.deepEqual(systemPlayTarget(item, video, '', origin), { source: 'matched', root: 2, folder: '关联 #+', filename: "sub/video '$name #+.MP4" });
  assert.deepEqual(systemPlayTarget(item, matched(), 'http://server:8080', origin), { source: 'matched', root: 0, folder: 'folder', filename: 'sub/demo.mp4' });
  assert.deepEqual(systemPlayTarget(item, matched(), '/prefix', origin), { source: 'matched', root: 0, folder: 'folder', filename: 'sub/demo.mp4' });
});

test('invalid, unrelated and external matched URLs cannot produce launch targets', () => {
  for (const values of [{ root: '-1' }, { root: '' }, { root: '9007199254740992' }, { itemId: '2' }, { folder: '../outside' }, { filename: '../outside.mp4' }, { filename: 'notes.txt' }]) {
    assert.equal(systemPlayTarget(item, matched(values), '', origin), null);
  }
  assert.equal(systemPlayTarget(item, { name: 'external', url: 'https://example.com/api/matched-video?itemId=1&root=0&folder=a&filename=a.mp4' }, '', origin), null);
  assert.equal(systemPlayTarget(item, { name: 'external', url: 'https://example.com/video.mp4' }, '', origin), null);
});

test('local trailer targets refer only to the current database trailer', () => {
  const trailer = { name: 'Trailer', url: '/api/resource?filename=clip.mp4' };
  assert.deepEqual(systemPlayTarget(item, trailer, '', origin), { source: 'trailer' });
  assert.equal(systemPlayTarget(item, { ...trailer, url: '/api/resource?filename=other.mp4' }, '', origin), null);
  const external = 'https://example.com/clip.mp4';
  assert.equal(systemPlayTarget({ ...item, trailer: external }, { name: 'Trailer', url: `/api/resource?filename=${encodeURIComponent(external)}` }, '', origin), null);
  assert.equal(systemPlayTarget({ ...item, trailer: '../clip.mp4' }, { name: 'Trailer', url: '/api/resource?filename=..%2Fclip.mp4' }, '', origin), null);
});
