import { API } from './api';
import { join } from './format';
import type { Add, FromWorker, State, ToWorker } from './upload.worker';

export type Transfer = { id: number; name: string; dir: string; top: string; size: number; sent: number; state: State; error?: string; path?: string };

type Wake = { release(): Promise<void> };

/** The uploads of this page. The worker does the work, and this class shows the result. */
class Transfers {
  all = $state.raw<Transfer[]>([]);
  version = $state(0);
  speed = $state(0);
  #w?: Worker;
  #next = 1;
  #map = new Map<number, Transfer>();
  #samples: [number, number][] = [];
  #sent = 0;
  #lock?: Wake;
  onDone?: (t: Transfer[]) => void;

  #worker(): Worker {
    if (this.#w) return this.#w;
    const w = new Worker(new URL('./upload.worker.ts', import.meta.url), { type: 'module' });
    w.onmessage = (e: MessageEvent<FromWorker>) => this.#update(e.data);
    addEventListener('online', () => this.#post({ online: true }));
    document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') { this.#post({ online: true }); void this.#awake(); } });
    addEventListener('beforeunload', (e) => { if (this.active) e.preventDefault(); });
    return (this.#w = w);
  }
  #post(m: ToWorker) { this.#worker().postMessage(m); }

  /** Add files. `dir` in each file is relative to `to`, for a folder upload. */
  add(files: { file: File; dir?: string }[], to: string) {
    const a: Add[] = files.map(({ file, dir }) => ({ id: this.#next++, file, name: file.name, dir: dir ? join(to, dir) : to }));
    for (const x of a) this.#map.set(x.id, { id: x.id, name: x.name, dir: x.dir, top: to, size: x.file.size, sent: 0, state: 'wait' });
    this.all = [...this.#map.values()];
    this.#post({ add: a, api: API });
    void this.#awake();
  }

  #update(list: FromWorker) {
    const done: Transfer[] = [];
    for (const m of list) {
      const t = this.#map.get(m.id);
      if (!t) continue;
      if (t.sent || m.state !== 'run') this.#sent += Math.max(0, m.sent - t.sent);
      t.sent = m.sent; t.state = m.state; t.error = m.error; t.path = m.path;
      if (m.state === 'done') done.push(t);
    }
    const now = performance.now();
    this.#samples.push([now, this.#sent]);
    while (this.#samples.length > 2 && now - this.#samples[0]![0] > 4000) this.#samples.shift();
    const [t0, s0] = this.#samples[0]!;
    this.speed = now - t0 > 500 ? ((this.#sent - s0) / (now - t0)) * 1000 : this.speed;
    this.version++;
    if (done.length) this.onDone?.(done);
    if (!this.active) { this.speed = 0; this.#samples = []; void this.#lock?.release(); this.#lock = undefined; }
  }

  /** A phone stops the upload when its screen goes off, so ask it to keep the screen on. */
  async #awake() {
    const n = navigator as Navigator & { wakeLock?: { request(t: 'screen'): Promise<Wake & EventTarget> } };
    if (!this.active || this.#lock || !n.wakeLock) return;
    try {
      const l = await n.wakeLock.request('screen');
      l.addEventListener('release', () => { if (this.#lock === l) this.#lock = undefined; });
      this.#lock = l;
    } catch { /* The battery is low, or the page is not visible. */ }
  }

  cancel(id: number) {
    this.#post({ cancel: id });
    this.#map.delete(id);
    this.all = [...this.#map.values()];
  }
  clear() {
    for (const t of this.#map.values()) if (t.state === 'done' || t.state === 'error') this.#map.delete(t.id);
    this.all = [...this.#map.values()];
  }
  loggedIn() { if (this.#w) this.#post({ login: true }); }

  get active(): boolean { return this.all.some((t) => t.state !== 'done' && t.state !== 'error'); }
  get total() {
    void this.version;
    let size = 0, sent = 0, files = 0, done = 0, errors = 0, offline = 0;
    for (const t of this.all) {
      if (t.state === 'error') { errors++; continue; }
      files++; size += t.size; sent += t.sent;
      if (t.state === 'done') done++;
      if (t.state === 'offline') offline++;
    }
    return { size, sent, files, done, errors, offline, seconds: this.speed > 0 ? (size - sent) / this.speed : NaN };
  }
}
export const transfers = new Transfers();

/** Read the files from a drop. A folder gives all files inside it. */
export async function dropped(dt: DataTransfer): Promise<{ file: File; dir?: string }[]> {
  // The browser empties the list after the first wait, so get all entries first.
  const entries = [...dt.items].filter((i) => i.kind === 'file').map((i) => { const e = i.webkitGetAsEntry?.(); return e?.isDirectory ? e : i.getAsFile(); });
  const out: { file: File; dir?: string }[] = [];
  const walk = async (e: FileSystemEntry, dir: string) => {
    if (e.isFile) {
      out.push({ file: await new Promise<File>((ok, no) => (e as FileSystemFileEntry).file(ok, no)), dir: dir || undefined });
      return;
    }
    const r = (e as FileSystemDirectoryEntry).createReader(), d = dir ? `${dir}/${e.name}` : e.name;
    for (;;) { // One call returns 100 entries at most.
      const some = await new Promise<FileSystemEntry[]>((ok, no) => r.readEntries(ok, no));
      if (!some.length) return;
      for (const x of some) await walk(x, d);
    }
  };
  for (const e of entries) {
    if (!e) continue;
    if (e instanceof File) out.push({ file: e });
    else await walk(e, '');
  }
  return out;
}
export const picked = (l: FileList) => [...l].map((file) => ({ file, dir: file.webkitRelativePath ? file.webkitRelativePath.split('/').slice(0, -1).join('/') : undefined }));
