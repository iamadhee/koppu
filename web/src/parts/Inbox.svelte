<script lang="ts">
  import { app } from '../lib/app.svelte';
  import { kindOf, size } from '../lib/format';
  import { transfers } from '../lib/transfers.svelte';
  import Icon from './Icon.svelte';
  import List from './List.svelte';

  // This visitor does not see the files in the folder, so show what this page added.
  const done = $derived(transfers.all.filter((t) => (void transfers.version, t.state === 'done')));
  const icon = (n: string) => { const k = kindOf(n); return k === 'markdown' ? 'text' : k; };
</script>

<div class="empty"><p>You can add files to this folder. You do not see the files of other people.</p>
  <button class="btn primary" onclick={() => (app.menu = { is: 'add' })}><Icon n="plus" />Add files</button></div>
{#if done.length}
  <div class="list" style="flex:none;padding-bottom:2px">
    {#each done.slice(-200) as t (t.id)}
      <div class="row in"><span class="thumb {icon(t.name)}"><Icon n={icon(t.name)} /></span><span class="name"><b><span>{t.name}</span></b><small>Added, {size(t.size)}</small></span></div>
    {/each}
  </div>
{/if}
<List />

<style>
  .in { grid-template-columns: 44px minmax(0, 1fr); padding-left: 12px; }
  .in :global(.name small) { display: block; }
</style>
