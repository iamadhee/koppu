<script lang="ts">
  import { api, type Shared } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { base, kindOf } from '../lib/format';
  import { can, until, url } from '../lib/links';
  import Icon from './Icon.svelte';

  let list = $state.raw<Shared[]>(), error = $state('');
  const load = () => api.links().then((l) => (list = l), (e) => (error = e.message));
  $effect(() => void load());
  function stop(l: Shared) {
    app.menu = {
      is: 'confirm', title: 'Stop this link?', yes: 'Stop the link', text: `The link to ${base(l.path)} does not work after this. Your files stay. A new link gets a different address.`,
      run: async () => { try { await api.unshare(l.id); app.say(`The link to ${base(l.path)} is stopped`); } catch (e) { app.fail(e); } void load(); },
    };
  }
  const icon = (l: Shared) => { const k = l.dir ? 'folder' : kindOf(l.path); return k === 'markdown' ? 'text' : k; };
  const about = (l: Shared) => [l.gone ? 'Does not work now, because the item is not there' : can(l), until(l), l.password && 'has a password', l.by !== app.me?.user && `by ${l.by}`].filter(Boolean).join(', ');
</script>

{#if error}<p class="note err">{error}</p>{/if}
{#if list?.length}
  <div class="list">
    {#each list as l, i (l.id)}
      <div class="row link" class:first={i === 0} class:last={i === list.length - 1}>
        <span class="thumb {icon(l)}"><Icon n={icon(l)} /></span>
        <span class="name"><b><span>{base(l.path)}</span></b><small class:err={l.gone}>{about(l)}</small></span>
        <button class="ib" aria-label="Copy the link to {base(l.path)}" onclick={() => app.copy(url(l), 'Link')}><Icon n="copy" /></button>
        <button class="ib" aria-label="Stop the link to {base(l.path)}" onclick={() => stop(l)}><Icon n="x" /></button>
      </div>
    {/each}
  </div>
{:else if list}
  <div class="empty"><Icon n="link" /><p>You have no shared links. Select a file or a folder, and then select Share.</p></div>
{/if}

<style>
  .link { grid-template-columns: 44px minmax(0, 1fr) auto auto; padding: 0 4px 0 12px; height: auto; min-height: 60px; }
  .link :global(.name) { height: auto; padding-top: 8px; padding-bottom: 8px; }
  .link :global(.name small) { display: block; white-space: normal; }
</style>
