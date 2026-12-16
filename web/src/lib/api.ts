/** One item: [name, 1 for a directory, size, time, number of items, cover photo] */
export type Item = [name: string, dir: 0 | 1, size: number, mtime: number, count?: number, cover?: string];
export type Listing = { write: boolean; ready: boolean; items: Item[] };
export type Folder = { name: string; write: boolean; total: number; free: number };
export type Me = { mode: string; setup: boolean; user?: string; owner?: boolean; folders?: Folder[]; trashDays?: number; video?: boolean; videoThumbs?: boolean; links?: boolean; webdav?: boolean; link?: { name: string; dir: boolean; access: Access; ends: number } };
export type Access = 'read' | 'add' | 'both';
export type Shared = { id: string; path: string; dir: boolean; by: string; access: Access; password: boolean; gone: boolean; made: number; ends: number };
export type Job = { id: string; done: number; total: number; state: 'run' | 'ok' | 'error'; error: string; paths: string[] };
export type Trashed = { id: string; name: string; from: string; by: string; at: number; dir: boolean; size: number };
export type Hit = [path: string, dir: 0 | 1, size: number, mtime: number];

/** The ID of the share link, if this page is for a visitor. A visitor has an own part of the API. */
export const link = /^\/s\/(\w+)(\/|$)/.exec(location.pathname)?.[1] ?? '';
export const API = link ? '/api/s/' + link : '/api';
/** The start of the address of each page. */
export const ROOT = link ? '/s/' + link : '';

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
export const rawURL = (p: string, download = false) => (link ? API : '') + '/raw' + enc(p) + (download ? '?dl' : '');
export const thumbURL = (p: string, v: number, size: 480 | 1600 = 480) => `${API}/thumb?p=${encodeURIComponent(p)}&s=${size}&v=${v}`;
export const zipURL = (ps: string[]) => API + '/zip?' + ps.map((p) => 'p=' + encodeURIComponent(p)).join('&');

export const api = {
  me: () => call<Me>('GET', API + '/me'),
  setup: (code: string, name: string, password: string) => call<Me>('POST', '/api/setup', { code, name, password }),
  login: (name: string, password: string) => call<Me>('POST', '/api/login', { name, password }),
  unlock: (password: string) => call('POST', API + '/login', { password }),
  links: () => call<Shared[]>('GET', '/api/links'),
  share: (path: string, access: Access, days: number, password: string) => call<Shared>('POST', '/api/links', { path, access, days, password }),
  unshare: (id: string) => call('DELETE', '/api/links/' + id),
  logout: () => call('POST', '/api/logout'),
  password: (old: string, password: string) => call<Me>('POST', '/api/password', { old, password }),
  list: (p: string, signal?: AbortSignal) => call<Listing>('GET', API + '/list?p=' + encodeURIComponent(p), undefined, signal),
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
