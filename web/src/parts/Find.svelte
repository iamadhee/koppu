<script lang="ts">
  import { untrack } from 'svelte';
  import { api, type Hit, type Item } from '../lib/api';
  import { app, LINKS, TRASH } from '../lib/app.svelte';
  import { base, parent } from '../lib/format';
  import type { IconName } from '../lib/icons';
  import Icon from './Icon.svelte';
  import Thumb from './Thumb.svelte';

  type Row = { key: string; hit?: Hit; icon?: IconName; text: string; run: () => void };
  let q = $state(''), hits = $state.raw<Hit[]>([]), found = $state(''), ready = $state(true), hot = $state(0), input = $state<HTMLInputElement>(), box = $state<HTMLElement>();
  const close = () => (app.finding = false);

  const commands = $derived<[IconName, string, () => void][]>([
    ...(app.write ? ([['up', 'Upload files or make a folder', () => (app.menu = { is: 'add' })]] as [IconName, string, () => void][]) : []),
    ['grid', 'Change between list and grid', () => app.setGrid(!app.grid)],
    ['moon', 'Change between light and dark', () => app.theme()],
    ...(app.me?.links ? ([['link', 'Open the shared links', () => app.go(LINKS)]] as [IconName, string, () => void][]) : []),
    ...(app.me?.webdav ? ([['copy', 'Copy the WebDAV address', () => app.copy(location.origin + '/dav/', 'WebDAV address')]] as [IconName, string, () => void][]) : []),
    ['trash', 'Open the trash', () => app.go(TRASH)],
    ['user', 'Open the account', () => (app.menu = { is: 'account' })],
  ]);
  const rows = $derived.by(() => {
    const s = q.trim().toLowerCase();
    const r: Row[] = s ? hits.map((h) => ({ key: h[0], hit: h, text: base(h[0]), run: () => (h[1] ? app.go(h[0]) : app.go(parent(h[0]), base(h[0]))) })) : [];
    for (const [icon, text, run] of commands) if (!s || text.toLowerCase().includes(s)) r.push({ key: text, icon, text, run: () => { close(); run(); } });
    return app.wide ? r : r.reverse(); // On a phone, the best result is next to the thumb.
  });
  $effect(() => {
    const s = q.trim();
    if (!s) { hits = []; found = ''; return; }
    const c = new AbortController();
    const t = setTimeout(() => api.search(s, c.signal).then((r) => { hits = r.items; ready = r.ready; found = s; }, () => {}), 40);
    return () => { clearTimeout(t); c.abort(); };
  });
  $effect(() => { void [hits, q]; untrack(() => { hot = app.wide ? 0 : rows.length - 1; if (!app.wide) requestAnimationFrame(() => box?.scrollTo(0, 1e6)); }); });
  $effect(() => input?.focus());

  function key(e: KeyboardEvent) {
    const d = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (d && rows.length) { e.preventDefault(); hot = (hot + d + rows.length) % rows.length; box?.children[hot]?.scrollIntoView({ block: 'nearest' }); }
    if (e.key === 'Enter') { e.preventDefault(); rows[hot]?.run(); }
    if (e.key === 'Escape') { e.stopPropagation(); close(); }
  }
  /** Mark the parts of the name that match. */
  function marks(t: string): [string, boolean][] {
    const w = q.trim().split(/\s+/).filter(Boolean).map((x) => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
    if (!w.length) return [[t, false]];
    return t.split(new RegExp(`(${w.join('|')})`, 'i')).map((s, i): [string, boolean] => [s, i % 2 === 1]);
  }
  const item = (h: Hit): Item => [base(h[0]), h[1], h[2], h[3], 0, ''];
</script>

<button class="scrim" aria-label="Close the search" onclick={close}></button>
<div class="find" role="dialog" aria-modal="true" aria-label="Search">
  <div class="in"><Icon n="search" /><input bind:this={input} bind:value={q} onkeydown={key} placeholder="Search files, or type a command" aria-label="Search" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="go" /><button class="ib" aria-label="Close" onclick={close}><Icon n="x" /></button></div>
  <div class="res" bind:this={box}>
    {#each rows as r, i (r.key)}
      <button class="item" class:hot={i === hot} onclick={r.run}>
        {#if r.hit}<Thumb item={item(r.hit)} dir={parent(r.hit[0])} />{:else}<Icon n={r.icon!} />{/if}
        <span class="grow"><span>{#each marks(r.text) as [s, m], k (k)}{#if m}<mark>{s}</mark>{:else}{s}{/if}{/each}</span>
          {#if r.hit}<small>{parent(r.hit[0]).slice(1).replaceAll('/', ' / ')}</small>{/if}</span>
      </button>
    {/each}
    {#if q.trim() && found === q.trim() && !hits.length}<p>No file has “{q.trim()}” in its name.</p>{/if}
    {#if !ready}<p>Koppu reads your folders. Some files are not in the search yet.</p>{/if}
  </div>
</div>

<style>
  .find, .scrim { cursor: default; }
  .res > * { flex: none; }
  @media (max-width: 819px) { .res { justify-content: flex-start; } .res > :first-child { margin-top: auto; } }
</style>
