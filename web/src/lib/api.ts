/** One item: [name, 1 for a directory, size, time, number of items, cover photo] */
export type Item = [name: string, dir: 0 | 1, size: number, mtime: number, count?: number, cover?: string];
export type Listing = { write: boolean; ready: boolean; items: Item[] };
export type Folder = { name: string; write: boolean; total: number; free: number };
export type Me = { mode: string; setup: boolean; user?: string; owner?: boolean; folders?: Folder[]; trashDays?: number; videoThumbs?: boolean };
export type Job = { id: string; done: number; total: number; state: 'run' | 'ok' | 'error'; error: string; paths: string[] };
export type Trashed = { id: string; name: string; from: string; by: string; at: number; dir: boolean; size: number };
export type Hit = [path: string, dir: 0 | 1, size: number, mtime: number];

export class ApiError extends Error {
  constructor(message: string, public code: string, public status: number) { super(message); }
}

let onLogin = () => {};
export const whenLoggedOut = (f: () => void) => { onLogin = f; };

export async function call<T>(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  let r: Response;
  try {
    r = await fetch(url, { method, signal, ...(body === undefined ? {} : { body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } }) });
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e;
    throw new ApiError('Koppu cannot reach the server. Check your connection.', 'offline', 0);
  }
  if (r.ok) return (r.status === 204 ? undefined : await r.json()) as T;
  const e = await r.json().catch(() => ({ error: `The server answered ${r.status}.`, code: 'server' }));
  if (e.code === 'login') onLogin();
  throw new ApiError(sentence(e.error), e.code, r.status);
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1) + (/[.?!]$/.test(s) ? '' : '.');

export const enc = (p: string) => p.split('/').map(encodeURIComponent).join('/');
export const rawURL = (p: string, download = false) => '/raw' + enc(p) + (download ? '?dl' : '');
export const thumbURL = (p: string, v: number, size: 480 | 1600 = 480) => `/api/thumb?p=${encodeURIComponent(p)}&s=${size}&v=${v}`;
export const zipURL = (ps: string[]) => '/api/zip?' + ps.map((p) => 'p=' + encodeURIComponent(p)).join('&');

export const api = {
  me: () => call<Me>('GET', '/api/me'),
  setup: (code: string, name: string, password: string) => call<Me>('POST', '/api/setup', { code, name, password }),
  login: (name: string, password: string) => call<Me>('POST', '/api/login', { name, password }),
  logout: () => call('POST', '/api/logout'),
  password: (old: string, password: string) => call<Me>('POST', '/api/password', { old, password }),
  list: (p: string, signal?: AbortSignal) => call<Listing>('GET', '/api/list?p=' + encodeURIComponent(p), undefined, signal),
  search: (q: string, signal?: AbortSignal) => call<{ ready: boolean; items: Hit[] }>('GET', '/api/search?q=' + encodeURIComponent(q), undefined, signal),
  mkdir: (path: string) => call<{ path: string }>('POST', '/api/mkdir', { path }),
  rename: (path: string, name: string) => call<{ path: string }>('POST', '/api/rename', { path, name }),
  move: (paths: string[], to: string) => call<Job>('POST', '/api/move', { paths, to }),
  copy: (paths: string[], to: string) => call<Job>('POST', '/api/copy', { paths, to }),
  job: (id: string) => call<Job>('GET', '/api/jobs/' + id),
  stopJob: (id: string) => call('DELETE', '/api/jobs/' + id),
  trashList: () => call<Trashed[]>('GET', '/api/trash'),
  trash: (paths: string[], permanent = false) => call<{ ids: string[] }>('POST', '/api/trash', { paths, permanent }),
  restore: (ids: string[]) => call<{ paths: string[] }>('POST', '/api/trash/restore', { ids }),
  purge: (ids: string[]) => call('POST', '/api/trash/purge', { ids }),
};
