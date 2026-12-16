<script lang="ts">
  import { api, type Trashed } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { date, kindOf, many, size } from '../lib/format';
  import Icon from './Icon.svelte';

  let list = $state.raw<Trashed[]>(), error = $state('');
  const load = () => api.trashList().then((l) => (list = l), (e) => (error = e.message));
  $effect(() => void load());
  async function restore(t: Trashed) {
    list = list?.filter((x) => x !== t);
    try { const { paths } = await api.restore([t.id]); app.say(`${t.name} is back in ${paths[0]!.split('/').slice(1, -1).join(' / ')}`); } catch (e) { app.fail(e); void load(); }
  }
  function empty() {
    const l = list ?? [];
    app.menu = {
      is: 'confirm', title: 'Empty the trash?', yes: 'Delete permanently', text: `${many(l.length, 'item')}, ${size(l.reduce((a, t) => a + t.size, 0))}. You cannot undo this.`,
      run: async () => { try { await api.purge(l.map((t) => t.id)); app.say('The trash is empty'); } catch (e) { app.fail(e); } void load(); },
    };
  }
  const icon = (t: Trashed) => { const k = t.dir ? 'folder' : kindOf(t.name); return k === 'markdown' ? 'text' : k; };
</script>

{#if error}<p class="note err">{error}</p>{/if}
{#if list?.length}
  <div style="padding:0 16px 12px"><button class="btn danger" onclick={empty}><Icon n="trash" />Empty the trash</button></div>
  <div class="list">
    {#each list.slice(0, 500) as t, i (t.id)}
      <div class="row gone" class:first={i === 0} class:last={i === list.length - 1}>
        <span class="thumb {icon(t)}"><Icon n={icon(t)} /></span>
        <span class="name"><b><span>{t.name}</span></b><small>{size(t.size)}, from {t.from.slice(1).replaceAll('/', ' / ')}, {date(t.at)}</small></span>
        <button class="btn" onclick={() => restore(t)}><Icon n="undo" />Restore</button>
      </div>
    {/each}
  </div>
{:else if list}
  <div class="empty"><Icon n="trash" /><p>The trash is empty.</p></div>
{/if}

<style>
  .gone { grid-template-columns: 44px minmax(0, 1fr) auto; padding-left: 12px; height: 60px; }
  .gone :global(.name small) { display: block; }
</style>
