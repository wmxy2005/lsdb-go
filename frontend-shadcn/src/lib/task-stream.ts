export type TaskStreamPayload = { id?: string; time?: string; text?: string; message?: string };
export type TaskStreamEvent = 'log' | 'done' | 'error';

// EventSource retries transient disconnects with Last-Event-ID. Deduplication
// also protects clients against a server replaying an already delivered event.
export function listenToTaskStream(
  url: string,
  onEvent: (event: TaskStreamEvent, payload: TaskStreamPayload) => void,
  onUnavailable: () => void,
) {
  const source = new EventSource(url, { withCredentials: true });
  const seen = new Set<string>();
  let closed = false;
  const close = () => {
    if (closed) return;
    closed = true;
    source.close();
  };
  const receive = (type: TaskStreamEvent) => (event: MessageEvent) => {
    if (closed) return;
    let payload: TaskStreamPayload;
    try {
      payload = JSON.parse(event.data) as TaskStreamPayload;
    } catch {
      return;
    }
    if (!payload || typeof payload !== 'object') return;
    const id = payload.id || event.lastEventId;
    if (id && seen.has(id)) return;
    if (id) seen.add(id);
    if (type !== 'log') close();
    onEvent(type, payload);
  };
  source.addEventListener('log', receive('log'));
  source.addEventListener('done', receive('done'));
  source.addEventListener('error', receive('error'));
  source.onerror = () => {
    if (closed || source.readyState === EventSource.CONNECTING) return;
    close();
    onUnavailable();
  };
  return close;
}
