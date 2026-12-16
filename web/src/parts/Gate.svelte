<script lang="ts">
  import { api, link } from '../lib/api';
  import { app } from '../lib/app.svelte';

  const first = $derived(!!app.me?.setup);
  let code = $state(''), name = $state(''), password = $state(''), error = $state(''), busy = $state(false);
  async function send(e: SubmitEvent) {
    e.preventDefault();
    busy = true; error = '';
    try { if (link) { await api.unlock(password); app.enter(await api.me()); } else app.enter(await (first ? api.setup(code, name.trim(), password) : api.login(name.trim(), password))); } catch (x) { error = (x as Error).message; } finally { busy = false; }
  }
</script>

<main class="gate">
  <form onsubmit={send}>
    <h1 lang="ta">கோப்பு</h1>
    {#if !app.me}
      <p>{app.error}</p>
      <button type="button" class="btn primary" onclick={() => location.reload()}>Try again</button>
    {:else}
      {#if link}<p>This link has a password.</p>
      {:else if first}
        <p>Make the first account. The setup code is in the log of the server.</p>
        <input class="field" placeholder="Setup code" aria-label="Setup code" bind:value={code} autocomplete="off" autocapitalize="off" spellcheck="false" required />
      {/if}
      {#if !link}<input class="field" placeholder="Name" aria-label="Name" bind:value={name} autocomplete="username" autocapitalize="off" spellcheck="false" required />{/if}
      <input class="field" type="password" placeholder={first ? 'Password, 8 characters or more' : 'Password'} aria-label="Password" bind:value={password} autocomplete={link ? 'off' : first ? 'new-password' : 'current-password'} minlength={first ? 8 : undefined} required />
      {#if error}<p class="err">{error}</p>{/if}
      <button class="btn primary" disabled={busy}>{link ? 'Open' : first ? 'Make account' : 'Log in'}</button>
    {/if}
  </form>
</main>
