<script lang="ts">
  import { api } from '../lib/api';
  import { app, LINKS, TRASH } from '../lib/app.svelte';
  import { base, left, size } from '../lib/format';
  import { transfers } from '../lib/transfers.svelte';
  import type { IconName } from '../lib/icons';
  import Icon from './Icon.svelte';

  const one = $derived(app.folders.length === 1 ? app.folders[0]! : undefined);
  let subs = $state.raw<string[]>([]);
  // With one folder, the rail shows the directories in it.
  $effect(() => {
    const p = one && '/' + one.name;
    if (p && (app.path === p || !subs.length)) (app.path === p && app.listing ? Promise.resolve(app.listing) : api.list(p)).then((l) => (subs = l.items.filter((i) => i[1]).slice(0, 14).map((i) => i[0])), () => {});
  });
  const places = $derived<[string, string, IconName][]>([
    [one ? one.name : 'All folders', app.home, 'home'],
    ...(one ? subs.map((n): [string, string, IconName] => [n, `/${one.name}/${n}`, pick(n)]) : app.folders.map((f): [string, string, IconName] => [f.name, '/' + f.name, 'folder'])),
    ...(app.me?.links ? [['Shared links', LINKS, 'link'] as [string, string, IconName]] : []),
    ['Trash', TRASH, 'trash'],
  ]);
  const pick = (n: string): IconName => (/photo|picture|image|camera/i.test(n) ? 'image' : /movie|video|film/i.test(n) ? 'video' : /music|audio|song/i.test(n) ? 'audio' : /doc/i.test(n) ? 'doc' : 'folder');
  const here = $derived([...places].reverse().find(([, p]) => app.path === p || app.path.startsWith(p + '/'))?.[1] ?? '/');
  const disk = $derived(app.folder ?? app.folders[0]);
  const t = $derived(transfers.total), busy = $derived((void transfers.version, transfers.active));
</script>

<aside class="rail" aria-label="Places">
  <a class="brand" href="/" aria-label="Koppu, home" onclick={(e) => { e.preventDefault(); app.go(app.home); }}><span lang="ta">கோப்பு</span></a>
  <nav>
    {#each places as [n, p, i] (p)}
      <a href={app.href(p)} class:now={p === here} aria-current={p === here ? 'page' : undefined} onclick={(e) => { e.preventDefault(); app.go(p); }}><Icon n={i} />{base(n)}</a>
    {/each}
  </nav>
  <div class="push">
    {#if busy || t.errors}
      <button class="disk" style="text-align:left" onclick={() => (app.menu = { is: 'transfers' })}>
        <div><i style:width="{t.size ? (t.sent / t.size) * 100 : 0}%"></i></div>
        {#if !busy}{t.errors} not uploaded{:else if t.offline}Waits for the connection{:else}Uploading {t.files - t.done}, {size(transfers.speed)}/s<br />{left(t.seconds)}{/if}
      </button>
    {/if}
    {#if disk?.total}
      <div class="disk" class:low={disk.free / disk.total < 0.1}><div><i style:width="{100 - (disk.free / disk.total) * 100}%"></i></div>{size(disk.free)} free of {size(disk.total)}</div>
    {/if}
    {#if app.me?.mode !== 'none'}<button class="me" onclick={() => (app.menu = { is: 'account' })}><Icon n="user" />{app.me?.user}</button>{/if}
    <a class="about" href="/licenses.txt" target="_blank">Source code and licenses</a>
  </div>
</aside>
