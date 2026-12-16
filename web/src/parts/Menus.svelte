<script lang="ts">
  import { api, link, type Item } from '../lib/api';
  import { app, LINKS, TRASH, type Menu } from '../lib/app.svelte';
  import { base, ext, join, left, many, parent, size } from '../lib/format';
  import { picked, transfers } from '../lib/transfers.svelte';
  import type { IconName } from '../lib/icons';
  import Icon from './Icon.svelte';
  import Share from './Share.svelte';

  let { menu }: { menu: Menu } = $props();
  let files = $state<HTMLInputElement>(), dir = $state<HTMLInputElement>(), busy = $state(false), error = $state(''), text = $state(''), old = $state('');
  // `menu` is empty after this call, so use its data before.
  const close = () => (app.menu = undefined);
  const title = $derived(
    { add: 'Add to ' + app.title, item: menu.is === 'item' ? menu.item[0] : '', ladder: 'Go to', rename: 'Rename', folder: 'New folder', move: '', share: menu.is === 'share' ? `Share ${menu.item[0]}` : '', transfers: 'Uploads', account: app.me?.user ?? '', sort: 'Sort by', confirm: menu.is === 'confirm' ? menu.title : '' }[menu.is],
  );

  $effect(() => { error = ''; old = ''; text = menu.is === 'rename' ? menu.item[0] : ''; at = app.path; });

  async function go(f: () => Promise<unknown>) {
    busy = true; error = '';
    try { await f(); close(); } catch (e) { error = (e as Error).message; } finally { busy = false; }
  }
  function add(l: FileList | null) {
    if (l?.length) transfers.add(picked(l), app.path);
    close();
  }
  function focus(el: HTMLInputElement) {
    el.focus();
    const n = menu.is === 'rename' && !menu.item[1] && ext(el.value) ? el.value.lastIndexOf('.') : el.value.length;
    el.setSelectionRange(0, n); // Select the name without its extension.
  }

  // ---------- move and copy: select a folder ----------

  let at = $state(app.path), dirs = $state.raw<Item[]>([]), write = $state(false);
  $effect(() => {
    if (menu.is !== 'move') return;
    const p = at, skip = p === app.path ? menu.names : [];
    if (p === '/') { dirs = app.folders.filter((f) => f.write).map((f): Item => [f.name, 1, 0, 0]); write = false; return; }
    api.list(p).then((l) => { if (p === at) { dirs = l.items.filter((i) => i[1] && !skip.includes(i[0])); write = l.write; } }, (e) => (error = e.message));
  });
  const steps = $derived(app.path === '/' || app.page ? [] : app.path.split('/').slice(1, -1).map((n, i, a): [string, string] => [n, '/' + a.slice(0, i + 1).join('/')]));
</script>

{#snippet item(icon: IconName, label: string, run: () => void, side = '', on?: boolean)}
  <button class="item" aria-pressed={on} onclick={run}><Icon n={icon} /><span class="grow"><span>{label}</span></span>{#if side}<span class="side">{side}</span>{/if}</button>
{/snippet}

<button class="scrim" aria-label="Close" onclick={close}></button>
<div class="tray" role="dialog" aria-modal="true" aria-label={title || 'Select a folder'}>
  {#if menu.is === 'move'}
    <div class="trayhead">
      {#if at !== app.home}<button class="ib" aria-label="Folder above" onclick={() => (at = parent(at))}><Icon n="back" /></button>{/if}
      <h2>{at === '/' ? 'All folders' : base(at)}</h2>
    </div>
    <div class="pick">
      {#each dirs as d (d[0])}{@render item('folder', d[0], () => (at = join(at, d[0])))}{:else}<p>No folders here.</p>{/each}
    </div>
    <form onsubmit={(e) => { e.preventDefault(); const m = menu; close(); void app.transfer(m.names, at, m.copy); }}>
      {#if error}<p class="err">{error}</p>{/if}
      <div class="acts2">
        <button type="button" class="btn" onclick={close}>Cancel</button>
        <button class="btn primary" disabled={!write || (at === app.path && !menu.copy)}>{menu.copy ? 'Copy' : 'Move'} {many(menu.names.length, 'item')} here</button>
      </div>
    </form>
  {:else}
    <h2>{title}</h2>
  {/if}

  {#if menu.is === 'add'}
    <input type="file" multiple hidden bind:this={files} onchange={(e) => add(e.currentTarget.files)} />
    <input type="file" webkitdirectory hidden bind:this={dir} onchange={(e) => add(e.currentTarget.files)} />
    {@render item('up', 'Upload files', () => files!.click())}
    {@render item('folder', 'Upload a folder', () => dir!.click())}
    {#if app.write}{@render item('plus', 'New folder', () => (app.menu = { is: 'folder' }))}{/if}
  {:else if menu.is === 'item'}
    {@const n = menu.item[0]}
    {@render item('down', menu.item[1] ? 'Download as ZIP' : 'Download', () => { app.download([n]); close(); })}
    {#if app.me?.links && !link}{@render item('link', 'Share', () => (app.menu = { is: 'share', item: menu.item }))}{/if}
    {#if app.write}
      {@render item('pen', 'Rename', () => (app.menu = { is: 'rename', item: menu.item }))}
      {@render item('move', 'Move', () => (app.menu = { is: 'move', copy: false, names: [n] }))}
    {/if}
    {#if !link}{@render item('copy', 'Copy', () => (app.menu = { is: 'move', copy: true, names: [n] }))}{/if}
    {#if app.write}{@render item('trash', 'Delete', () => { void app.remove([n]); close(); })}{/if}
  {:else if menu.is === 'share'}<Share item={menu.item} />
  {:else if menu.is === 'ladder'}
    {#if link && app.path !== '/'}{@render item('home', app.me?.link?.name ?? '', () => app.go('/'))}{/if}
    {#each steps as [n, p] (p)}{@render item('folder', n, () => app.go(p))}{/each}
    {#if app.home === '/'}{#each app.folders.filter((f) => !app.path.startsWith('/' + f.name)) as f (f.name)}{@render item('folder', f.name, () => app.go('/' + f.name))}{/each}
    {:else if app.page}{@render item('home', base(app.home), () => app.go(app.home))}{/if}
    {#if app.me?.links && app.path !== LINKS}{@render item('link', 'Shared links', () => app.go(LINKS))}{/if}
    {#if app.path !== TRASH && !link}{@render item('trash', 'Trash', () => app.go(TRASH))}{/if}
    {#if app.me?.mode === 'password'}{@render item('user', 'Account', () => (app.menu = { is: 'account' }), app.me?.user)}{/if}
    {#if app.folder?.total}<p style="padding-top:8px">{size(app.folder.free)} free of {size(app.folder.total)}</p>{/if}
    <p style="padding-top:8px"><a href="/licenses.txt" target="_blank">Source code and licenses</a></p>
  {:else if menu.is === 'sort'}
    {#each [['name', 'Name'], ['size', 'Size'], ['date', 'Time of the last change']] as const as [k, t] (k)}
      {@render item(k === app.sort.by ? (app.sort.dir > 0 ? 'up' : 'down') : 'sort', t, () => app.setSort(k), k === app.sort.by ? (app.sort.dir > 0 ? { name: 'A to Z', size: 'Smallest first', date: 'Oldest first' }[k] : { name: 'Z to A', size: 'Largest first', date: 'Newest first' }[k]) : '', k === app.sort.by)}
    {/each}
  {:else if menu.is === 'rename' || menu.is === 'folder'}
    <form onsubmit={(e) => { e.preventDefault(); const n = text.trim(), m = menu; if (m.is === 'rename' && n === m.item[0]) return close(); if (n) void go(() => (m.is === 'rename' ? app.rename(m.item[0], n) : app.mkdir(n))); }}>
      <input class="field" aria-label="Name" bind:value={text} {@attach focus} autocomplete="off" spellcheck="false" enterkeyhint="done" />
      {#if error}<p class="err" style="padding:0">{error}</p>{/if}
      <div class="acts2"><button type="button" class="btn" onclick={close}>Cancel</button><button class="btn primary" disabled={busy || !text.trim()}>{menu.is === 'rename' ? 'Rename' : 'Make folder'}</button></div>
    </form>
  {:else if menu.is === 'confirm'}
    <p>{menu.text}</p>
    <form onsubmit={(e) => { e.preventDefault(); const m = menu; close(); m.run(); }}><div class="acts2"><button type="button" class="btn" onclick={close}>Cancel</button><button class="btn danger">{menu.yes}</button></div></form>
  {:else if menu.is === 'transfers'}
    {@const t = transfers.total}
    <p>{#if transfers.active}{t.done} of {t.files} complete, {size(transfers.speed)}/s{t.seconds ? ', ' + left(t.seconds) : ''}{:else}{t.done} complete{t.errors ? `, ${t.errors} not uploaded` : ''}{/if}</p>
    <div class="pick">
      {#each transfers.all.filter((x) => (void transfers.version, x.state !== 'done')).slice(0, 100).map((x) => ({ ...x })) as x (x.id)}
        <div class="item"><span class="grow"><span>{x.name}</span><small class:err={x.state === 'error'}>{x.state === 'error' ? x.error : x.state === 'offline' ? 'Waits for the connection' : x.sent ? `${size(x.sent)} of ${size(x.size)}` : `Waits, ${size(x.size)}`}</small>
          {#if x.sent && x.state !== 'error'}<span class="bar2"><i style:transform="scaleX({x.sent / x.size})"></i></span>{/if}</span>
          <button class="ib" aria-label="Cancel {x.name}" onclick={() => transfers.cancel(x.id)}><Icon n="x" /></button></div>
      {/each}
    </div>
    {#if transfers.active}<p style="padding-top:8px">Keep this page open until the uploads are complete. If it closes, add the same files again, and Koppu continues from the same point.</p>
    {:else}<form onsubmit={(e) => { e.preventDefault(); transfers.clear(); close(); }}><div class="acts2"><button class="btn primary">Close</button></div></form>{/if}
  {:else if menu.is === 'account'}
    {#if app.me?.mode === 'none'}<p>The login is off on this server.</p>{:else}
      <form onsubmit={(e) => { e.preventDefault(); void go(async () => { app.me = await api.password(old, text); app.say('Your password is changed. Other devices must log in again.'); }); }}>
        <input type="text" hidden autocomplete="username" value={app.me?.user} />
        <label>Current password<input class="field" type="password" autocomplete="current-password" bind:value={old} /></label>
        <label>New password<input class="field" type="password" placeholder="8 characters or more" autocomplete="new-password" minlength="8" bind:value={text} /></label>
        {#if error}<p class="err" style="padding:0">{error}</p>{/if}
        <div class="acts2"><button class="btn primary" disabled={busy || !old || text.length < 8}>Change password</button></div>
      </form>
      {#if app.me?.webdav}{@render item('copy', 'Copy the WebDAV address', () => { close(); void app.copy(location.origin + '/dav/', 'WebDAV address'); })}{/if}
      {@render item('out', 'Log out', () => app.logout())}
    {/if}
  {/if}
</div>

<style>
  .scrim { cursor: default; width: 100%; }
</style>
