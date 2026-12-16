/// <reference lib="webworker" />
// This worker sends the files. It does not use the main thread of the page, so the
// page stays smooth during a large upload.
import { createXXHash64, type IHasher } from 'hash-wasm';

export type Add = { id: number; file: File; dir: string; name: string };
export type ToWorker = { add: Add[]; api: string } | { cancel: number } | { online: true } | { login: true };
export type State = 'wait' | 'run' | 'offline' | 'done' | 'error';
export type FromWorker = { id: number; sent: number; state: State; error?: string; path?: string }[];

const SLOTS = 4;
const SMALL = 1 << 20;

type Task = Add & { sent: number; state: State; error?: string; path?: string; stop: AbortController; up?: string; part: number; todo: number[]; busy: number; opening: boolean };

const tasks = new Map<number, Task>();
const queue: Task[] = [];
let api = '/api', slots = 0, hash: Promise<IHasher> | undefined, dirty = new Set<Task>();
let wake: (() => void)[] = [];

const report = (t: Task) => dirty.add(t);
setInterval(() => {
  if (!dirty.size) return;
  postMessage([...dirty].map(({ id, sent, state, error, path }) => ({ id, sent, state, error, path })) satisfies FromWorker);
  dirty = new Set();
}, 200);

onmessage = (e: MessageEvent<ToWorker>) => {
  const m = e.data;
  if ('add' in m) {
    api = m.api;
    for (const a of m.add) {
      const t: Task = { ...a, sent: 0, state: 'wait', stop: new AbortController(), part: 0, todo: [], busy: 0, opening: false };
      tasks.set(a.id, t);
      queue.push(t);
    }
  } else if ('cancel' in m) {
    const t = tasks.get(m.cancel);
    if (t) {
      t.stop.abort();
      remove(t);
      if (t.up) void fetch(`${api}/uploads/${t.up}`, { method: 'DELETE' }).catch(() => {});
    }
  } else { // The connection or the login is available again.
    wake.forEach((f) => f());
    wake = [];
  }
  pump();
};

function remove(t: Task) {
  tasks.delete(t.id);
  const i = queue.indexOf(t);
  if (i >= 0) queue.splice(i, 1);
}

class Fatal extends Error {}

/** The first byte of a part, and the byte after its end. */
type Piece = [number, number];

const sleep = (ms: number, t: Task) => new Promise<void>((ok) => {
  const end = () => { clearTimeout(id); ok(); };
  const id = setTimeout(end, ms);
  wake.push(end);
  t.stop.signal.addEventListener('abort', end, { once: true });
});

/** Send one request. Try again until the server answers, but stop for an error that a new try cannot correct. */
async function send(t: Task, method: string, url: string, body?: string | Piece): Promise<Response> {
  for (let n = 0; ; n++) {
    t.stop.signal.throwIfAborted();
    let code = '', msg = '';
    try {
      // Read the piece again for each try, because the file can change.
      const sum = typeof body === 'object' ? await hashOf(await read(t, ...body)) : undefined;
      // Send a slice of the file, not the data from the memory. Chrome sends a buffer 20 times
      // slower, and it does not free the memory of many Blobs in time.
      const data = typeof body === 'object' ? t.file.slice(...body) : body;
      const r = await fetch(url, { method, body: data, signal: t.stop.signal, headers: sum ? { 'X-Koppu-Hash': sum } : undefined });
      if (r.ok) {
        if (t.state !== 'run') { t.state = 'run'; report(t); }
        return r;
      }
      const e = await r.json().catch(() => ({}));
      code = e.code ?? ''; msg = e.error ?? `The server answered ${r.status}.`;
      if (r.status < 500 && !['busy', 'hash', 'login'].includes(code)) throw Object.assign(new Fatal(msg), { code });
      if (code === 'space') throw new Fatal(msg);
    } catch (e) {
      if (e instanceof Fatal || t.stop.signal.aborted) throw e;
    }
    if (code !== 'busy' && n > 0 && t.state !== 'offline') { t.state = 'offline'; report(t); }
    await sleep(Math.min(10000, 400 * 2 ** n) * (0.75 + Math.random() / 2), t);
  }
}

async function hashOf(b: ArrayBuffer): Promise<string> {
  const h = await (hash ??= createXXHash64());
  h.init(); // Nothing can run between these three calls, so all parts can use one hasher.
  h.update(new Uint8Array(b));
  return h.digest('hex');
}

async function read(t: Task, from: number, to: number): Promise<ArrayBuffer> {
  try {
    return await t.file.slice(from, to).arrayBuffer();
  } catch {
    throw new Fatal('The browser cannot read this file. It changed, or it is not available.');
  }
}

function pump() {
  while (slots < SLOTS) {
    const t = queue.find((x) => !x.opening && (x.up === undefined || x.todo.length > 0));
    if (!t) return;
    slots++;
    void work(t).catch((e) => {
      if (tasks.has(t.id) && t.state !== 'error') {
        t.state = 'error'; t.error = (e as Error).message;
        report(t);
        t.stop.abort();
        remove(t);
      }
    }).finally(() => { slots--; pump(); });
  }
}

async function work(t: Task) {
  const q = new URLSearchParams({ dir: t.dir, name: t.name, mtime: String(t.file.lastModified) });
  if (t.file.size <= SMALL) {
    remove2(t);
    const r = await send(t, 'PUT', `${api}/file?${q}`, [0, t.file.size]);
    return finish(t, (await r.json()).path);
  }
  if (t.up === undefined) {
    t.opening = true;
    const r = await send(t, 'POST', api + '/uploads', JSON.stringify({ dir: t.dir, name: t.name, size: t.file.size, mtime: t.file.lastModified }));
    const u = (await r.json()) as { id: string; part: number; have: string };
    t.up = u.id; t.part = u.part; t.sent = 0; t.todo = [];
    for (let i = 0; i < u.have.length; i++) {
      if (u.have[i] === '1') t.sent += Math.min(u.part, t.file.size - i * u.part);
      else t.todo.push(i);
    }
    t.opening = false;
    report(t);
    if (!t.todo.length) await end(t);
    return;
  }
  const n = t.todo.shift()!;
  t.busy++;
  const from = n * t.part, to = Math.min(t.file.size, from + t.part);
  await send(t, 'PUT', `${api}/uploads/${t.up}/${n}`, [from, to]);
  t.busy--;
  t.sent += to - from;
  report(t);
  if (!t.busy && !t.todo.length) await end(t);
}

/** A small file is complete in one step, so it leaves the queue immediately. */
function remove2(t: Task) { queue.splice(queue.indexOf(t), 1); }

async function end(t: Task) {
  t.opening = true; // No other slot can take this file now.
  const r = await send(t, 'POST', `${api}/uploads/${t.up}`);
  finish(t, (await r.json()).path);
}

function finish(t: Task, path: string) {
  t.sent = t.file.size; t.state = 'done'; t.path = path;
  report(t);
  remove(t);
}
