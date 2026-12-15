<script lang="ts">
  import { app, TRASH } from '../lib/app.svelte';
  import { many, size } from '../lib/format';
  import Icon from './Icon.svelte';

  const shortcut = navigator.userAgent.includes('Mac') ? '⌘K' : 'Ctrl K';
  const sum = $derived.by(() => {
    const l = app.listing?.items;
    if (app.path === TRASH) return `Koppu deletes these files after ${many(app.me?.trashDays ?? 30, 'day')}`;
    if (!l) return app.loading ? 'Loading' : '';
    if (!l.length) return 'Nothing here yet';
    if (app.path === '/') return many(l.length, 'folder');
    const d = l.findIndex((i) => !i[1]), n = d < 0 ? l.length : d, m = l.length - n;
    let total = 0;
    for (const i of l) total += i[2];
    return [n && many(n, 'folder'), m && many(m, 'file')].filter(Boolean).join(', ') + ', ' + size(total) + (app.write ? '' : ', read-only');
  });
  const up = $derived.by(() => {
    const s = app.path === TRASH ? [] : app.path.split('/').slice(1, -1), out: [string, string][] = [];
    if (app.home === '/' && app.path !== '/') out.push(['All folders', '/']);
    s.forEach((n, i) => out.push([n, '/' + s.slice(0, i + 1).join('/')]));
    return out;
  });
</script>

<header class="head">
  <div class="crumbs">
    {#each up as [n, p] (p)}<a href={app.href(p)} onclick={(e) => { e.preventDefault(); app.go(p); }}>{n}</a>{/each}
    <button class="go" onclick={() => (app.finding = true)}>Search <kbd>{shortcut}</kbd></button>
  </div>
  <div class="titleline">
    <h1>{app.title}</h1>
    <div class="tools">
      {#if app.path !== TRASH && app.path !== '/'}
        {#if !app.wide || app.grid}<button class="ib" aria-label="Sort" onclick={() => (app.menu = { is: 'sort' })}><Icon n="sort" /></button>{/if}
        <button class="ib" aria-label={app.grid ? 'Show as list' : 'Show as grid'} onclick={() => app.setGrid(!app.grid)}><Icon n={app.grid ? 'list' : 'grid'} /></button>
      {/if}
      <button class="ib" aria-label={app.dark ? 'Use light colors' : 'Use dark colors'} onclick={() => app.theme()}><Icon n={app.dark ? 'sun' : 'moon'} /></button>
      {#if app.write}<button class="btn primary desk" onclick={() => (app.menu = { is: 'add' })}><Icon n="plus" />Add</button>{/if}
    </div>
  </div>
  <p class="sum">{sum}</p>
</header>
{#if app.wide && !app.grid && app.items.length && app.path !== TRASH && app.path !== '/'}
  <div class="colhead desk">
    {#each [['name', 'Name', ''], ['size', 'Size', 'r'], ['date', 'Changed', '']] as const as [k, t, c] (k)}
      <button class={c} onclick={() => app.setSort(k)}>{t}{app.sort.by === k ? (app.sort.dir > 0 ? ' ↑' : ' ↓') : ''}</button>
    {/each}
  </div>
{/if}
