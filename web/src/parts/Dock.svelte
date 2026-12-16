<script lang="ts">
  import { link } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { left, many, parent, size } from '../lib/format';
  import { transfers } from '../lib/transfers.svelte';
  import Icon from './Icon.svelte';

  const n = $derived(app.sel.size), sum = $derived(app.chosen.reduce((a, i) => a + i[2], 0));
  const up = $derived(app.path === app.home ? '' : app.page ? app.home : parent(app.path));
  const names = () => app.chosen.map((i) => i[0]);
  const t = $derived(transfers.total), busy = $derived((void transfers.version, transfers.active));
  const eye = $derived(app.wide ? 26 : 16), h = $derived(app.wide ? 56 : 60), side = $derived(app.wide ? 9 : 0);
  const end = $derived(`M${side} 0C${side} ${h * 0.25} ${eye} ${h * 0.2} ${eye} ${h / 2}`);
</script>

{#if n}
  <div class="dock sel" role="toolbar" aria-label="Actions for the selection">
    {#if !app.grid}<svg class="end" aria-hidden="true"><path class="edge" d={end} /><path class="line" d={end} /></svg>{/if}
    <span class="eye"><i></i></span>
    <div class="knot" class:one={n === 1}>{many(n, 'item')}<small>{size(sum)}</small></div>
    <button aria-label="Download" onclick={() => app.download(names())}><Icon n="down" /><span>Download</span></button>
    {#if app.write}
      <button aria-label="Move" onclick={() => (app.menu = { is: 'move', copy: false, names: names() })}><Icon n="move" /><span>Move</span></button>
      {#if app.wide}<button aria-label="Copy" onclick={() => (app.menu = { is: 'move', copy: true, names: names() })}><Icon n="copy" /><span>Copy</span></button>{/if}
      {#if n === 1 && app.wide && app.me?.links}<button aria-label="Share" onclick={() => (app.menu = { is: 'share', item: app.chosen[0]! })}><Icon n="link" /><span>Share</span></button>{/if}
      {#if n === 1 && app.wide}<button aria-label="Rename" onclick={() => (app.menu = { is: 'rename', item: app.chosen[0]! })}><Icon n="pen" /><span>Rename</span></button>{/if}
      <button aria-label="Delete" onclick={() => app.remove(names())}><Icon n="trash" /><span>Delete</span></button>
    {:else if !link}
      {#if n === 1 && app.wide && app.me?.links}<button aria-label="Share" onclick={() => (app.menu = { is: 'share', item: app.chosen[0]! })}><Icon n="link" /><span>Share</span></button>{/if}
      <button aria-label="Copy" onclick={() => (app.menu = { is: 'move', copy: true, names: names() })}><Icon n="copy" /><span>Copy</span></button>
    {/if}
    <button aria-label="Clear the selection" onclick={() => app.clear()}><Icon n="x" /><span>Clear</span></button>
  </div>
{:else if !app.wide}
  <div class="dock" role="toolbar" aria-label="Navigation">
    {#if busy}<div class="work"><i style:transform="scaleX({t.size ? t.sent / t.size : 0})"></i></div>{/if}
    {#if up}<button class="ib" aria-label="Back to the folder above" onclick={() => app.go(up)}><Icon n="back" /></button>
    {:else}<span class="ib"><Icon n="home" /></span>{/if}
    {#if busy}
      <button class="path" onclick={() => (app.menu = { is: 'transfers' })}><span>{t.files - t.done === 1 ? 'Uploading 1 file' : `Uploading ${t.files - t.done} files`}<small>{t.offline ? 'Waits for the connection' : left(t.seconds) || 'Starting'}</small></span></button>
    {:else}
      <button class="path" onclick={() => (app.menu = { is: 'ladder' })}><span>{app.title}</span></button>
    {/if}
    {#if !link}<button class="ib" aria-label="Search" onclick={() => (app.finding = true)}><Icon n="search" /></button>{/if}
    {#if app.add}<button class="add" aria-label="Add" onclick={() => (app.menu = { is: 'add' })}><Icon n="plus" /></button>{/if}
  </div>
{/if}
