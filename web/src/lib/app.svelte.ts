import { tick } from 'svelte';
import { api, ApiError, link, rawURL, ROOT, whenLoggedOut, zipURL, type Item, type Job, type Listing, type Me } from './api';
import { base, join, kindOf, many, order, parent, type Sort } from './format';
import { transfers } from './transfers.svelte';

export type Menu =
  | { is: 'add' } | { is: 'item'; item: Item } | { is: 'ladder' } | { is: 'rename'; item: Item } | { is: 'folder' } | { is: 'move'; copy: boolean; names: string[] }
  | { is: 'share'; item: Item } | { is: 'transfers' } | { is: 'account' } | { is: 'sort' } | { is: 'confirm'; title: string; text: string; yes: string; run: () => void };
type Toast = { text: string; undo?: () => void; bad?: boolean };

export const TRASH = '/~trash';
export const LINKS = '/~links';
const store = {
  get: <T>(k: string, d: T): T => { try { return JSON.parse(localStorage.getItem(k) ?? '') as T; } catch { return d; } },
  set: (k: string, v: unknown) => { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* private mode */ } },
};

class App {
  me = $state.raw<Me>();
  path = $state('/');
  open = $state('');
  listing = $state.raw<Listing>();
  error = $state('');
  loading = $state(false);
  sort = $state<Sort>(store.get('sort', { by: 'name', dir: 1 } as Sort));
  grids = $state<Record<string, boolean>>(store.get('grids', {}));
  sel = $state.raw(new Set<string>());
  cur = $state(-1);
  menu = $state.raw<Menu>();
  finding = $state(false);
  toast = $state.raw<Toast>();
  job = $state.raw<{ j: Job; move: boolean }>();
  dark = $state(document.documentElement.dataset.theme === 'dark');
  wide = $state(innerWidth >= 820);
  song = $state.raw<{ path: string; list: string[] }>();
  anchor = -1;
  #cache = new Map<string, Listing>();
  #load?: AbortController;
  #toast?: ReturnType<typeof setTimeout>;
  #scroll = new Map<string, number>();
  scrollTo?: (y: number) => void;
  scrollTop?: () => number;

  items = $derived(this.listing ? order(this.listing.items, this.sort) : []);
  folders = $derived(this.me?.folders ?? []);
  /** With one folder, that folder is the start page. */
  home = $derived(this.folders.length === 1 ? '/' + this.folders[0]!.name : '/');
  grid = $derived(this.grids[ROOT + this.path] ?? this.#photos());
  chosen = $derived(this.items.filter((i) => this.sel.has(i[0])));
  folder = $derived(this.folders.find((f) => f.name === this.path.split('/')[1]));
  /** This page shows the configured folders. A visitor with a link has no such page. */
  top = $derived(this.path === '/' && !link);
  /** This page is not a folder. */
  page = $derived(this.path === TRASH || this.path === LINKS);
  write = $derived(!link && !this.top && !this.page && !!this.listing?.write);
  /** The user can add files. A visitor can possibly add files, but not change them. */
  add = $derived(link ? !!this.listing?.write : this.write);
  /** The visitor can only add files, and does not see the files. */
  blind = $derived(this.me?.link?.access === 'add');
  title = $derived(this.top ? 'Koppu' : this.path === '/' ? this.me?.link?.name ?? '' : this.path === TRASH ? 'Trash' : this.path === LINKS ? 'Shared links' : base(this.path));

  #photos(): boolean {
    const f = this.items.filter((i) => !i[1]).slice(0, 60);
    return f.length > 3 && f.filter((i) => /\.(jpe?g|png|webp|gif|mp4|mov)$/i.test(i[0])).length > f.length * 0.8;
  }

  async start() {
    whenLoggedOut(() => { if (this.me?.user) this.me = { ...this.me, user: undefined }; });
    addEventListener('popstate', () => this.#route());
    matchMedia('(min-width:820px)').addEventListener('change', (e) => (this.wide = e.matches));
    transfers.onDone = () => this.refresh();
    try { this.enter(await api.me()); } catch (e) { this.error = (e as Error).message; }
  }
  enter(me: Me) {
    const finding = this.finding && !this.me; // The user opened the search before the page was ready.
    this.me = me; this.error = '';
    if (!me.user) return;
    this.#route();
    this.finding = finding;
    if (!link) this.#events();
    else if (!me.link!.dir && !this.open && kindOf(me.link!.name) !== 'audio') this.view(me.link!.name, true); // A link to one file shows this file.
    transfers.loggedIn();
  }

  // ---------- navigation ----------

  #route() {
    let p = '/';
    try { p = decodeURIComponent(location.pathname.slice(ROOT.length)).replace(/(.)\/+$/, '$1'); } catch { /* a broken address */ }
    if (!p || p === '/') p = this.home;
    const open = new URLSearchParams(location.search).get('open') ?? '';
    this.menu = undefined; this.finding = false;
    this.open = open;
    if (p !== this.path || !this.listing) this.#show(p);
  }
  href(p: string, open = '') {
    return (p === this.home ? ROOT || '/' : ROOT + p.split('/').map(encodeURIComponent).join('/')) + (open ? '?open=' + encodeURIComponent(open) : '');
  }
  go(p: string, at = '') {
    if (p === this.path && !at) { this.scrollTo?.(0); return; }
    history.pushState(null, '', this.href(p));
    this.open = ''; this.menu = undefined; this.finding = false;
    this.#show(p, at);
  }
  view(n: string, replace = false) {
    // A replaced entry keeps its state. Only an entry that this page added has a list behind it.
    if (replace) history.replaceState(history.state, '', this.href(this.path, n));
    else history.pushState({ view: true }, '', this.href(this.path, n));
    this.open = n;
  }
  close() {
    // The Back button of the phone closes a viewer, so a viewer has its own history entry.
    if (history.state?.view) history.back();
    else { history.replaceState(null, '', this.href(this.path)); this.open = ''; }
  }
  async #show(p: string, at = '') {
    if (this.scrollTop) this.#scroll.set(this.path, this.scrollTop());
    this.path = p; this.sel = new Set(); this.cur = -1; this.anchor = -1; this.error = '';
    document.title = this.title === 'Koppu' ? 'Koppu' : `${this.title} · Koppu`;
    this.listing = this.#cache.get(p);
    const had = !!this.listing;
    const y = at ? 0 : this.#scroll.get(p) ?? 0;
    // Set the position before the browser shows the list. Later, it could undo a scroll of the user.
    if (this.listing) { await tick(); this.scrollTo?.(y); }
    await this.refresh();
    if (this.path !== p) return;
    if (at) { this.cur = this.items.findIndex((i) => i[0] === at); await tick(); this.reveal?.(this.cur); }
    else if (!had) { await tick(); this.scrollTo?.(y); }
  }
  reveal?: (i: number) => void;
  /** The number of items in one line of the grid. */
  step = 1;

  async #get(p: string, signal?: AbortSignal): Promise<Listing> {
    const l = p === '/' && !link ? { write: false, ready: true, items: this.folders.map((f): Item => [f.name, 1, f.total - f.free, 0, -1, '']) } : await api.list(p, signal);
    this.#cache.delete(p);
    this.#cache.set(p, l);
    if (this.#cache.size > 40) this.#cache.delete(this.#cache.keys().next().value!);
    return l;
  }
  /** Read the directory again. The page shows the old list until the new one arrives. */
  async refresh() {
    const p = this.path;
    if (this.page) return;
    this.#load?.abort();
    const c = (this.#load = new AbortController());
    this.loading = !this.listing;
    try {
      const l = await this.#get(p, c.signal);
      if (this.path !== p) return;
      const at = this.items[this.cur]?.[0];
      this.listing = l; this.error = '';
      if (this.sel.size) {
        const names = new Set(l.items.map((i) => i[0]));
        this.sel = new Set([...this.sel].filter((n) => names.has(n)));
      }
      if (at !== undefined) this.cur = this.items.findIndex((i) => i[0] === at);
      if (!l.ready) setTimeout(() => this.path === p && this.refresh(), 1500); // The sizes of the folders are not known yet.
    } catch (e) {
      if ((e as Error).name === 'AbortError') return;
      this.#cache.delete(p);
      if (this.path === p) { this.error = (e as ApiError).code === 'not_found' ? 'This folder does not exist.' : (e as Error).message; if (!(e as ApiError).status) return; this.listing = undefined; }
    } finally { if (this.#load === c) this.loading = false; }
  }
  /** Load a folder when the finger or the pointer touches it, before the click. */
  ahead(p: string) { if (!this.#cache.has(p)) void this.#get(p).catch(() => {}); }

  #es?: EventSource;
  #events() {
    this.#es?.close();
    const es = (this.#es = new EventSource('/api/events'));
    let t: ReturnType<typeof setTimeout> | undefined, first = true;
    es.onmessage = (e) => {
      const p = JSON.parse(e.data) as string;
      if (p === this.path) { clearTimeout(t); t = setTimeout(() => this.refresh(), 60); }
      else { this.#cache.delete(p); if (parent(p) === this.path) { clearTimeout(t); t = setTimeout(() => this.refresh(), 400); } }
    };
    // After a connection drop, the page does not know which folders changed.
    es.onopen = () => { if (!first) { this.#cache.clear(); void this.refresh(); } first = false; };
  }

  // ---------- selection ----------

  tie(i: number, range = false) {
    const s = new Set(this.sel), n = this.items[i]?.[0];
    if (n === undefined) return;
    if (range && this.anchor >= 0) for (let k = Math.min(i, this.anchor); k <= Math.max(i, this.anchor); k++) s.add(this.items[k]![0]);
    else { if (!s.delete(n)) s.add(n); this.anchor = i; }
    this.sel = s; this.cur = i;
    navigator.vibrate?.(8);
  }
  /** Select the rows from the anchor to i, on top of the selection at the start of the drag. */
  drag(was: Set<string>, from: number, i: number) {
    const s = new Set(was);
    for (let k = Math.min(i, from); k <= Math.max(i, from); k++) s.add(this.items[k]![0]);
    if (s.size !== this.sel.size) { this.sel = s; navigator.vibrate?.(4); }
  }
  all() { this.sel = new Set(this.items.map((i) => i[0])); }
  clear() { this.sel = new Set(); this.anchor = -1; }

  // ---------- settings ----------

  setSort(by: Sort['by']) {
    this.sort = { by, dir: this.sort.by === by ? (-this.sort.dir as 1 | -1) : by === 'name' ? 1 : -1 };
    store.set('sort', this.sort);
  }
  setGrid(g: boolean) { this.grids = { ...this.grids, [ROOT + this.path]: g }; store.set('grids', this.grids); }
  theme() {
    this.dark = !this.dark;
    document.documentElement.dataset.theme = this.dark ? 'dark' : 'light';
    document.querySelector<HTMLMetaElement>('meta[name=theme-color]')!.content = this.dark ? '#12271f' : '#e6eee8';
    try { localStorage.setItem('theme', this.dark ? 'dark' : 'light'); } catch { /* private mode */ }
  }

  // ---------- actions ----------

  say(text: string, undo?: () => void, bad = false) {
    this.toast = { text, undo, bad };
    clearTimeout(this.#toast);
    this.#toast = setTimeout(() => (this.toast = undefined), undo ? 9000 : 5000);
  }
  async copy(text: string, what: string) {
    try { await navigator.clipboard.writeText(text); } catch {
      // Without HTTPS, the browser has only this old way.
      const t = document.createElement('textarea');
      t.value = text; t.style.position = 'fixed';
      document.body.append(t); t.select();
      const ok = document.execCommand('copy');
      t.remove();
      if (!ok) return this.say(text);
    }
    this.say(`${what} copied`);
  }
  fail(e: unknown) { if ((e as ApiError).code !== 'login') this.say((e as Error).message, undefined, true); }
  at(n: string) { return join(this.path, n); }

  openItem(it: Item) {
    if (it[1]) this.go(this.at(it[0]));
    else this.view(it[0]);
  }
  download(names: string[]) {
    const its = this.items.filter((i) => names.includes(i[0]));
    const ps = names.map((n) => this.at(n));
    const one = its.length === 1 && !its[0]![1];
    const a = document.createElement('a');
    a.href = one ? rawURL(ps[0]!, true) : zipURL(ps);
    a.download = '';
    a.click();
    this.clear();
  }
  async remove(names: string[], permanent = false) {
    const ps = names.map((n) => this.at(n)), what = names.length === 1 ? names[0]! : many(names.length, 'item');
    const was = this.listing;
    if (was) this.listing = { ...was, items: was.items.filter((i) => !names.includes(i[0])) }; // Show the result immediately.
    this.clear(); this.cur = -1;
    try {
      const { ids } = await api.trash(ps, permanent);
      this.say(permanent ? `${what} is deleted` : `${what} moved to trash`, permanent ? undefined : async () => {
        try { await api.restore(ids); await this.refresh(); } catch (e) { this.fail(e); }
      });
    } catch (e) {
      this.listing = was;
      if ((e as ApiError).code === 'device') {
        this.menu = { is: 'confirm', title: 'Delete permanently?', text: `${what} is on a different disk than the trash, so it cannot go to the trash. You cannot undo this.`, yes: 'Delete permanently', run: () => this.remove(names, true) };
      } else this.fail(e);
    }
    void this.refresh();
  }
  async rename(old: string, name: string) {
    await api.rename(this.at(old), name);
    this.clear();
    await this.refresh();
    this.cur = this.items.findIndex((i) => i[0] === name);
    this.say(`${old} is now ${name}`, async () => { try { await api.rename(this.at(name), old); await this.refresh(); } catch (e) { this.fail(e); } });
  }
  async mkdir(name: string) {
    const p = this.at(name);
    await api.mkdir(p);
    this.go(p);
  }
  async transfer(names: string[], to: string, copy: boolean) {
    const from = this.path, what = names.length === 1 ? names[0]! : many(names.length, 'item');
    this.clear();
    try {
      let j = await (copy ? api.copy : api.move)(names.map((n) => join(from, n)), to);
      while (j.state === 'run') {
        this.job = { j, move: !copy };
        await new Promise((r) => setTimeout(r, 500));
        j = await api.job(j.id);
      }
      if (j.state === 'error') throw new Error(j.error);
      const back = async () => { try { if (copy) await api.trash(j.paths); else await api.move(j.paths, from); await this.refresh(); } catch (e) { this.fail(e); } };
      this.say(`${what} ${copy ? 'copied' : 'moved'} to ${base(to)}`, back);
    } catch (e) { this.fail(e); } finally { this.job = undefined; void this.refresh(); }
  }
  async logout() {
    await api.logout().catch(() => {});
    this.#es?.close(); this.#cache.clear(); this.menu = undefined; this.listing = undefined;
    this.me = await api.me();
  }
}
export const app = new App();
