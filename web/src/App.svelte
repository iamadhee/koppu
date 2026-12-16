<script lang="ts">
  import { link } from './lib/api';
  import { app, LINKS, TRASH } from './lib/app.svelte';
  import { dropped, transfers } from './lib/transfers.svelte';
  import { kind, size } from './lib/format';
  import Dock from './parts/Dock.svelte';
  import Find from './parts/Find.svelte';
  import Gate from './parts/Gate.svelte';
  import Head from './parts/Head.svelte';
  import Icon from './parts/Icon.svelte';
  import Inbox from './parts/Inbox.svelte';
  import Links from './parts/Links.svelte';
  import List from './parts/List.svelte';
  import Menus from './parts/Menus.svelte';
  import Peek from './parts/Peek.svelte';
  import Player from './parts/Player.svelte';
  import Rail from './parts/Rail.svelte';
  import Trash from './parts/Trash.svelte';
  import Viewer from './viewers/Viewer.svelte';

  let main = $state<HTMLElement>(), drop = $state(false), depth = 0;
  void app.start();

  const peek = $derived(app.wide && !app.grid && !app.page && app.cur >= 0 && app.items[app.cur] && !app.items[app.cur]![1] ? app.items[app.cur] : undefined);
  const opened = $derived(app.open ? app.items.find((i) => i[0] === app.open) : undefined);
  $effect(() => {
    // A song plays in the small player, and the page stays open.
    if (opened && kind(opened) === 'audio') {
      const list = app.items.filter((i) => kind(i) === 'audio').map((i) => i[0]);
      app.song = { path: app.at(opened[0]), list };
      app.close();
    }
  });

  function key(e: KeyboardEvent) {
    const mod = e.metaKey || e.ctrlKey, typing = (e.target as Element).matches?.('input,textarea,.cm-content');
    if (!app.me?.user) {
      // The page is not ready yet, so open the search when it is.
      if (!app.me && !app.error && !link && (e.key === '/' || (mod && e.key.toLowerCase() === 'k'))) { e.preventDefault(); app.finding = true; }
      return;
    }
    if (mod && e.key.toLowerCase() === 'k' && !link) { e.preventDefault(); app.finding = !app.finding; return; }
    if (e.key === 'Escape') {
      if (app.menu) app.menu = undefined;
      else if (app.finding) app.finding = false;
      else if (app.open) app.close();
      else app.clear();
      return;
    }
    if (typing || app.menu || app.finding || app.open) return;
    if (mod && e.key === 'a') { e.preventDefault(); app.all(); return; }
    if (mod || e.altKey) return;
    const step = { ArrowDown: app.step, ArrowUp: -app.step, j: app.step, k: -app.step, ArrowRight: app.grid ? 1 : 0, ArrowLeft: app.grid ? -1 : 0, PageDown: 12 * app.step, PageUp: -12 * app.step, Home: -1e9, End: 1e9 }[e.key];
    const n = app.items.length;
    if (step && n) {
      e.preventDefault();
      const to = app.cur < 0 ? 0 : Math.max(0, Math.min(n - 1, app.cur + step));
      if (e.shiftKey) { if (app.anchor < 0) app.anchor = Math.max(0, app.cur); app.tie(to, true); }
      app.cur = to;
      app.reveal?.(to);
      main?.focus({ preventScroll: true });
      return;
    }
    if (e.key === '/' && !link) { e.preventDefault(); app.finding = true; }
    if ((e.key === 'Backspace' || e.key === 'ArrowLeft') && app.path !== app.home) { e.preventDefault(); app.go(app.path.slice(0, app.path.lastIndexOf('/')) || '/'); return; }
    if ((e.target as Element).matches?.('button,a')) return;
    const it = app.items[app.cur];
    if (!it) return;
    if (e.key === ' ') { e.preventDefault(); app.tie(app.cur); }
    if (e.key === 'Enter') app.openItem(it);
    if (app.write && e.key === 'F2') app.menu = { is: 'rename', item: it };
    if (app.write && e.key === 'Delete') void app.remove(app.sel.size ? [...app.sel] : [it[0]]);
  }

  const files = (e: DragEvent) => app.add && !!e.dataTransfer?.types.includes('Files');
  async function onDrop(e: DragEvent) {
    depth = 0; drop = false;
    if (!files(e)) return;
    e.preventDefault();
    const to = app.path;
    try { transfers.add(await dropped(e.dataTransfer!), to); } catch (x) { app.fail(x); }
  }
  function paste(e: ClipboardEvent) {
    if (app.add && !app.menu && e.clipboardData?.files.length) transfers.add([...e.clipboardData.files].map((file) => ({ file })), app.path);
  }
</script>

<svelte:window onkeydown={key} onpaste={paste}
  ondragenter={(e) => { if (files(e)) { e.preventDefault(); depth++; drop = true; } }} ondragleave={(e) => { if (files(e) && --depth <= 0) drop = false; }} ondragover={(e) => { if (files(e)) e.preventDefault(); }} ondrop={onDrop} />

{#if !app.me?.user}
  {#if app.me || app.error}<Gate />{/if}
{:else}
  <div class="app" class:peeking={!!peek} class:guest={!!link} class:song={!!app.song}>
    {#if app.wide && !link}<Rail />{/if}
    <main bind:this={main} tabindex="-1">
      <Head />
      {#if app.path === TRASH}<Trash />
      {:else if app.path === LINKS}<Links />
      {:else if app.blind}<Inbox />
      {:else if app.error && !app.listing}
        <div class="empty"><Icon n="folder" /><p>{app.error}</p><button class="btn primary" onclick={() => app.refresh()}>Try again</button></div>
      {:else}
        {#if app.error}<p class="note">{app.error} This list can be old.</p>{/if}
        {#if app.listing && !app.items.length && !transfers.all.some((t) => t.dir === app.path)}
          <div class="empty"><Icon n="folder" /><p>{app.add ? (app.wide ? 'Drop files here, or add them from this device.' : 'Add files from this device.') : 'This folder is empty.'}</p>
            {#if app.add}<button class="btn primary" onclick={() => (app.menu = { is: 'add' })}><Icon n="plus" />Add files</button>{/if}</div>
        {:else}<List scroller={main} />{/if}
      {/if}
    </main>
    {#if peek}<Peek item={peek} />{/if}
  </div>
  <Dock />
  {#if app.song}<Player />{/if}
  {#if opened && kind(opened) !== 'audio'}<Viewer item={opened} />{/if}
  {#if app.menu}<Menus menu={app.menu} />{/if}
  {#if app.finding}<Find />{/if}
  {#if app.job}
    <div class="toast" role="status"><span>{app.job.move ? 'Moving' : 'Copying'}, {size(app.job.j.done)} of {size(app.job.j.total)}</span><button onclick={() => fetch('/api/jobs/' + app.job!.j.id, { method: 'DELETE' })}>Stop</button></div>
  {:else if app.toast}
    <div class="toast" role="status"><span>{app.toast.text}</span>{#if app.toast.undo}<button onclick={() => { const u = app.toast?.undo; app.toast = undefined; u?.(); }}>Undo</button>{:else}<span style="height:40px"></span>{/if}</div>
  {/if}
  {#if drop}<div class="drop show"><p>Drop to upload to {app.title}</p></div>{/if}
{/if}
