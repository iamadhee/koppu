<script lang="ts">
  import { thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { hasThumb, join, kind, type Kind } from '../lib/format';
  import type { IconName } from '../lib/icons';
  import Icon from './Icon.svelte';

  let { item, dir }: { item: Item; dir: string } = $props();
  let bad = $state(false), badCover = $state(false);
  const k = $derived(kind(item));
  const icon = (k: Kind): IconName => (k === 'markdown' ? 'text' : k);
</script>

{#if k === 'folder'}
  <span class="thumb folder">
    {#if item[5] && !badCover}<img src={thumbURL(join(join(dir, item[0]), item[5]), item[3])} alt="" decoding="async" onerror={() => (badCover = true)} />{/if}
    <Icon n="folder" />
  </span>
{:else if hasThumb(item[0], !!app.me?.videoThumbs) && !bad}
  <img class="thumb" src={thumbURL(join(dir, item[0]), item[3])} alt="" decoding="async" onerror={() => (bad = true)} />
{:else}
  <span class="thumb {k === 'markdown' ? 'text' : k}"><Icon n={icon(k)} /></span>
{/if}
