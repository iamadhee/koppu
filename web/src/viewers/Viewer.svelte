<script lang="ts">
  import { rawURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { canShow, kind, size } from '../lib/format';
  import Icon from '../parts/Icon.svelte';
  import Picture from './Picture.svelte';

  let { item }: { item: Item } = $props();
  const k = $derived(kind(item)), path = $derived(app.at(item[0]));
  const paper = $derived(['pdf', 'markdown', 'text', 'code'].includes(k));
  let note = $state(''), extra = $state.raw<import('svelte').Snippet>(), el = $state<HTMLElement>(), quiet = $state(false);
  $effect(() => { void path; note = ''; extra = undefined; quiet = false; el?.focus(); });
  // The browser gets the code of these viewers only when it needs them.
  const load = { video: () => import('./Video.svelte'), pdf: () => import('./Pdf.svelte'), markdown: () => import('./Markdown.svelte'), text: () => import('./Text.svelte'), code: () => import('./Text.svelte') };

  function key(e: KeyboardEvent) {
    if (app.menu || app.finding || (e.target as Element).matches('input,.cm-content')) return;
    const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (d && k !== 'video') step(d);
  }
  function step(d: number) {
    const l = app.items.filter((i) => !i[1] && (k === 'image' ? kind(i) === 'image' : true));
    const n = l[l.findIndex((i) => i[0] === item[0]) + d];
    if (n && kind(n) !== 'audio') app.view(n[0], true);
  }
</script>

<svelte:window onkeydown={key} />
{#snippet lost()}<div class="stage"><div class="say"><p>Koppu cannot load this viewer. Check your connection, and try again.</p></div></div>{/snippet}
<div class="view" class:paper class:film={k === 'video'} class:quiet role="dialog" aria-modal="true" aria-label={item[0]} tabindex="-1" bind:this={el}>
  <div class="bar">
    <button class="ib" aria-label="Close" onclick={() => app.close()}><Icon n="back" /></button>
    <b>{item[0]}</b>
    {#if note}<small>{note}</small>{/if}
    {@render extra?.()}
    <a class="ib" aria-label="Download" href={rawURL(path, true)} download><Icon n="down" /></a>
  </div>
  {#key path}
    {#if k === 'image' && canShow(item[0])}<Picture {item} {step} />
    {:else if k === 'video'}
      {#await load.video()}<div class="stage"></div>
      {:then m}<m.default {item} bind:quiet />
      {:catch}{@render lost()}{/await}
    {:else if k === 'pdf' || k === 'markdown' || k === 'text' || k === 'code'}
      {#await load[k]()}<div class="stage"></div>
      {:then m}<m.default {item} bind:note bind:extra />
      {:catch}{@render lost()}{/await}
    {:else}
      <div class="stage"><div class="say"><Icon n={k} /><p>Koppu cannot show this type of file yet. It has {size(item[2])}.</p><a class="btn" href={rawURL(path, true)} download>Download</a></div></div>
    {/if}
  {/key}
</div>
