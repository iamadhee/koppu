<script lang="ts">
  import { api, type Access, type Item, type Shared } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { can, until, url } from '../lib/links';

  let { item }: { item: Item } = $props();
  let access = $state<Access>('read'), days = $state(7), password = $state(''), error = $state(''), busy = $state(false), made = $state.raw<Shared>();
  async function make(e: SubmitEvent) {
    e.preventDefault();
    busy = true; error = '';
    try { made = await api.share(app.at(item[0]), access, days, password); } catch (x) { error = (x as Error).message; } finally { busy = false; }
  }
  const all = (el: HTMLInputElement) => { el.focus(); el.select(); };
  const send = () => void navigator.share({ title: item[0], url: url(made!) }).catch(() => {}); // The user can close this without a choice.
</script>

{#if made}
  <form onsubmit={(e) => { e.preventDefault(); void app.copy(url(made!), 'Link'); app.menu = undefined; }}>
    <input class="field" readonly aria-label="Link" value={url(made)} {@attach all} />
    <p style="padding:0">Each person who has this link and can reach {location.host} can {can(made).toLowerCase()}. It {until(made)}.{made.password ? ' Send the password in a different message.' : ''}</p>
    <div class="acts2">{#if 'share' in navigator}<button type="button" class="btn" onclick={send}>Send</button>{/if}<button class="btn primary">Copy link</button></div>
  </form>
{:else}
  <form onsubmit={make}>
    {#if item[1] && app.write}
      <label>Visitors can<select class="field" bind:value={access}><option value="read">See and download</option><option value="both">See, download and add files</option><option value="add">Only add files</option></select></label>
    {/if}
    <label>The link ends<select class="field" bind:value={days}><option value={1}>After 1 day</option><option value={7}>After 7 days</option><option value={30}>After 30 days</option><option value={0}>Never</option></select></label>
    <label>Password, if you want one<input class="field" type="text" placeholder="8 characters or more" minlength="8" bind:value={password} autocomplete="off" autocapitalize="off" spellcheck="false" /></label>
    {#if error}<p class="err" style="padding:0">{error}</p>{/if}
    <div class="acts2"><button type="button" class="btn" onclick={() => (app.menu = undefined)}>Cancel</button><button class="btn primary" disabled={busy}>Make link</button></div>
  </form>
{/if}
