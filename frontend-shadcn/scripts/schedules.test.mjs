import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const source = await readFile(new URL('../src/lib/task-stream.ts', import.meta.url), 'utf8');
const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
const { listenToTaskStream } = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);

class MockEventSource {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSED = 2;
  static latest;
  readyState = MockEventSource.OPEN;
  handlers = new Map();
  closed = false;
  constructor(url, options) { this.url = url; this.options = options; MockEventSource.latest = this; }
  addEventListener(name, handler) { this.handlers.set(name, handler); }
  close() { this.closed = true; this.readyState = MockEventSource.CLOSED; }
  emit(type, payload, id = payload?.id) { this.handlers.get(type)?.({ data: JSON.stringify(payload), lastEventId: id }); }
}

function fixture(t) {
  const previous = globalThis.EventSource;
  globalThis.EventSource = MockEventSource;
  t.after(() => { globalThis.EventSource = previous; });
  const events = [];
  let unavailable = 0;
  const cleanup = listenToTaskStream('/stream?processId=existing', (type, payload) => events.push({ type, payload }), () => unavailable++);
  return { events, cleanup, source: MockEventSource.latest, unavailable: () => unavailable };
}

test('long output and reconnect replay preserve every line exactly once', (t) => {
  const f = fixture(t);
  for (let i = 1; i <= 650; i++) f.source.emit('log', { id: `run-${i}`, text: `line ${i}` });
  f.source.readyState = MockEventSource.CONNECTING;
  f.source.onerror();
  assert.equal(f.source.closed, false);
  f.source.readyState = MockEventSource.OPEN;
  for (let i = 600; i <= 650; i++) f.source.emit('log', { id: `run-${i}`, text: `line ${i}` });
  f.source.emit('done', { id: 'run-651', message: 'Complete' });
  f.source.emit('done', { id: 'run-651', message: 'Complete' });
  f.source.onerror();
  assert.equal(f.events.length, 651);
  assert.equal(f.events[0].payload.text, 'line 1');
  assert.equal(f.events[649].payload.text, 'line 650');
  assert.equal(f.events[650].type, 'done');
  assert.equal(f.unavailable(), 0);
  assert.equal(f.source.closed, true);
  assert.equal(f.source.options.withCredentials, true);
});

test('closing the window stops delivery without cancelling the task', (t) => {
  const f = fixture(t);
  f.source.emit('log', { text: 'first' }, 'run-1');
  f.source.emit('log', { text: 'first' }, 'run-1');
  f.cleanup();
  f.cleanup();
  f.source.emit('done', { id: 'run-2', message: 'Complete' });
  assert.equal(f.events.length, 1);
  assert.equal(f.unavailable(), 0);
  assert.equal(f.source.closed, true);
});

test('a terminal task error is distinct from a transient connection failure', (t) => {
  const f = fixture(t);
  f.source.handlers.get('error')({ data: undefined });
  f.source.readyState = MockEventSource.CONNECTING;
  f.source.onerror();
  f.source.readyState = MockEventSource.OPEN;
  f.source.emit('error', { id: 'run-2', message: 'cancelled' });
  f.source.onerror();
  assert.deepEqual(f.events, [{ type: 'error', payload: { id: 'run-2', message: 'cancelled' } }]);
  assert.equal(f.unavailable(), 0);
});

test('an unrecoverable stream failure requests the persisted result only once', (t) => {
  const f = fixture(t);
  f.source.handlers.get('log')({ data: '{broken', lastEventId: 'bad' });
  f.source.readyState = MockEventSource.CLOSED;
  f.source.onerror();
  f.source.onerror();
  assert.equal(f.unavailable(), 1);
  assert.equal(f.events.length, 0);
});
