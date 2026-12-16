// Connects a film to the video element.
import type { Can } from './film';

/** Safari plays a list of parts itself. On an iPhone, this is the only good way. */
const apple = navigator.vendor.startsWith('Apple') && document.createElement('video').canPlayType('application/vnd.apple.mpegurl') !== '';

export function can(v: HTMLVideoElement): Can {
  // Firefox accepts MKV and HEVC films, but after a jump it can wait without an end. It
  // cannot start at the key frames (CRA) that most HEVC films have.
  const not = /firefox/i.test(navigator.userAgent) ? /matroska|hvc1/ : /^$/;
  const file = (t: string) => v.canPlayType(t) !== '' && !not.test(t);
  const M = (globalThis as { MediaSource?: typeof MediaSource }).MediaSource;
  return { file, part: (t) => (!apple && M ? M.isTypeSupported(t) && !not.test(t) : apple && file(t)), apple };
}

/** Why a film does not play. With "way", a different way can help. With "gone", the file has no picture at this time. */
export type Trouble = 'way' | 'busy' | 'offline' | 'gone';
const reason = (e: unknown): Trouble => (['offline', 'busy', 'gone'] as const).find((x) => x === (e as Error).message) ?? 'way';

export interface List { head: string; starts: number[]; urls: string[]; length: number }
/** Reads the list of parts that the server makes. */
export function readList(s: string, base: string): List {
  const l: List = { head: '', starts: [], urls: [], length: 0 };
  let d = 0;
  for (const x of s.split('\n')) {
    if (x.startsWith('#EXT-X-MAP:')) l.head = new URL(/URI="([^"]*)"/.exec(x)![1]!, base).href;
    else if (x.startsWith('#EXTINF:')) d = parseFloat(x.slice(8));
    else if (x && !x.startsWith('#')) { l.starts.push(l.length); l.urls.push(new URL(x, base).href); l.length += d; }
  }
  return l;
}
/** The part that has a time of the film. */
export function partAt(starts: number[], t: number): number {
  let a = 0, b = starts.length - 1;
  while (a < b) { const m = (a + b + 1) >> 1; if (starts[m]! <= t) a = m; else b = m - 1; }
  return a;
}
const has = (r: TimeRanges, t: number) => { for (let i = 0; i < r.length; i++) if (r.start(i) <= t && r.end(i) >= t) return true; return false; };
/** The film at this time is on the device, so a wait has a different cause than the connection. */
export const covered = (v: HTMLVideoElement) => has(v.buffered, v.currentTime + 0.5) && has(v.buffered, Math.min(v.duration - 0.5, v.currentTime + 2));

const BEHIND = 30; // seconds of film that stay after the user saw them
const CHUNK = 256 * 1024;

/** Plays the list of parts from a time. The result ends the connection. */
export function parts(v: HTMLVideoElement, url: string, type: string, at: number, trouble: (t: Trouble) => void): () => void {
  if (apple) {
    v.src = url;
    return () => {};
  }
  const M = new MediaSource(), all = new AbortController(), src = URL.createObjectURL(M), o = { signal: all.signal };
  let list: List, b: SourceBuffer, ahead = 40, get: AbortController | undefined, loading = -1, free = true, full = false, rest = 0;
  const tries = new Map<number, number>();
  const fail = (t: Trouble) => { if (!all.signal.aborted) { end(); trouble(t); } };
  const end = () => { all.abort(); get?.abort(); URL.revokeObjectURL(src); };
  const place = () => (v.readyState ? v.currentTime : at);

  async function load(u: string, signal: AbortSignal): Promise<Response> {
    for (let n = 0; ; n++) {
      let r: Response | undefined;
      try { r = await fetch(u, { signal }); } catch (e) { if (signal.aborted) throw e; }
      if (r?.ok) return r;
      if (n > 1 || (r && r.status < 500)) throw new Error(!r ? 'offline' : r.status === 503 ? 'busy' : r.status === 404 ? 'gone' : 'way');
      await new Promise((ok) => setTimeout(ok, 500 * (n + 1)));
    }
  }
  /** The buffer does one thing at a time. */
  const work = (f: () => void) => new Promise<void>((ok, no) => {
    const done = () => { b.removeEventListener('updateend', done); b.removeEventListener('error', bad); ok(); };
    const bad = () => { b.removeEventListener('updateend', done); b.removeEventListener('error', bad); no(new Error('way')); };
    b.addEventListener('updateend', done); b.addEventListener('error', bad);
    try { f(); } catch (e) { b.removeEventListener('updateend', done); b.removeEventListener('error', bad); no(e as Error); }
  });
  async function put(d: Uint8Array<ArrayBuffer>) {
    for (let n = 0; ; n++) {
      try { return await work(() => b.appendBuffer(d)); } catch (e) {
        if ((e as Error).name !== 'QuotaExceededError') throw e;
        // The memory for the film is full. Keep less of it.
        if (n > 20) throw new Error('way');
        full = true; ahead = Math.max(8, ahead / 2);
        if (place() > 5) await work(() => b.remove(0, place() - 4));
        await new Promise((ok) => setTimeout(ok, 500));
        get!.signal.throwIfAborted();
      }
    }
  }
  /** The first part that the player needs and does not have. */
  function need(): number {
    const t = place(), keep = full ? ahead : 40;
    for (let k = partAt(list.starts, t + 0.05); k < list.starts.length && list.starts[k]! < t + keep; k++) {
      const a = list.starts[k]!, z = list.starts[k + 1] ?? list.length;
      // The last part can be shorter than the list tells.
      if (!has(b.buffered, k + 1 === list.starts.length ? a + Math.min(0.2, (z - a) / 2) : (a + z) / 2) || (k === loading && !free)) return k;
    }
    return -1;
  }
  /** Loads the next part. After a jump, it stops a part that has no use now. */
  async function pump() {
    if (all.signal.aborted || !b) return;
    const k = need(), z = list.starts.length - 1;
    if (!free) { if (k !== loading && k >= 0) get!.abort(); return; }
    if (k < 0) {
      // Tell the browser that the film ends after this. After a jump back, it needs this again.
      if (M.readyState === 'open' && list.starts[z]! < place() + (full ? ahead : 40)) M.endOfStream();
      return;
    }
    if (Date.now() < rest) return;
    const n = (tries.get(k) ?? 0) + 1;
    if (n > 4) return fail('way'); // The browser does not keep this part.
    tries.set(k, n);
    free = false; loading = k;
    const c = (get = new AbortController());
    try {
      const r = (await load(list.urls[k]!, c.signal)).body!.getReader();
      // Give the film to the browser while it arrives.
      let q: Uint8Array[] = [], size = 0;
      const flush = async () => { if (!size) return; const d = new Uint8Array(size); let i = 0; for (const x of q) { d.set(x, i); i += x.length; } q = []; size = 0; await put(d); };
      for (;;) {
        const { done, value } = await r.read().catch((e) => { throw c.signal.aborted ? e : new Error('offline'); });
        if (value) { q.push(value); size += value.length; }
        if (size >= CHUNK || done) { c.signal.throwIfAborted(); await flush(); }
        if (done) break;
      }
      if (place() - BEHIND > 5) await work(() => b.remove(0, place() - BEHIND));
      for (const x of tries.keys()) if (Math.abs(x - k) > 5) tries.delete(x);
    } catch (e) {
      if (all.signal.aborted) return;
      const why = c.signal.aborted ? undefined : reason(e);
      if (why === 'gone' && k > 0 && place() < list.starts[k]! - 0.5) {
        list.starts.length = list.urls.length = k; // The file ends before its given length.
      } else if ((why === 'offline' || why === 'busy') && has(b.buffered, place() + 1)) {
        rest = Date.now() + 2000; // The film continues from the memory. Try again soon.
      } else if (why) return fail(why);
      if (M.readyState === 'open') b.abort(); // Forget the half part.
      tries.set(k, n - 1);
    } finally { free = true; loading = -1; }
    void pump();
  }
  function nudge() {
    void pump();
    // The sound and the picture do not start at exactly the same time. Go over a small hole.
    if (v.readyState > 2 || v.paused && v.readyState > 1) return;
    const t = v.currentTime, r = v.buffered;
    for (let i = 0; i < r.length; i++) if (r.start(i) > t && r.start(i) < t + 0.5 && !has(r, t)) v.currentTime = r.start(i) + 0.01;
  }

  M.addEventListener('sourceopen', async () => {
    try {
      const r = await load(url, all.signal);
      list = readList(await r.text(), r.url);
      M.duration = list.length;
      const s = M.addSourceBuffer(type);
      const head = new Uint8Array(await (await load(list.head, all.signal)).arrayBuffer());
      b = s; free = false;
      await put(head);
      free = true;
      v.addEventListener('seeking', () => { tries.clear(); void pump(); }, o);
      const w = setInterval(nudge, 250);
      all.signal.addEventListener('abort', () => clearInterval(w));
      void pump();
    } catch (e) { fail(reason(e)); }
  }, { once: true });
  v.src = src;
  return end;
}
