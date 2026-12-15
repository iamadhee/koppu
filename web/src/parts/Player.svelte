<script lang="ts">
  import { rawURL } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { base, join, parent, time } from '../lib/format';
  import Icon from './Icon.svelte';

  // The music continues while the user goes to other folders.
  let el = $state<HTMLAudioElement>(), paused = $state(true), now = $state(0), length = $state(0), bad = $state(false);
  const song = $derived(app.song!), name = $derived(base(song.path));
  function step(d: number) {
    const i = song.list.indexOf(name) + d;
    if (song.list[i]) app.song = { ...song, path: join(parent(song.path), song.list[i]) };
    else if (d > 0) paused = true;
  }
  $effect(() => {
    void song.path;
    bad = false;
    el?.play().catch(() => {});
    const m = navigator.mediaSession;
    if (!m) return;
    m.metadata = new MediaMetadata({ title: name, artist: base(parent(song.path)) });
    m.setActionHandler('nexttrack', () => step(1));
    m.setActionHandler('previoustrack', () => step(-1));
  });
</script>

<div class="player" role="region" aria-label="Music">
  <audio bind:this={el} src={rawURL(song.path)} bind:paused bind:currentTime={now} bind:duration={length} onended={() => step(1)} onerror={() => (bad = true)}></audio>
  <button class="ib" aria-label={paused ? 'Play' : 'Pause'} onclick={() => (paused = !paused)}><Icon n={paused ? 'play' : 'pause'} /></button>
  <div class="what"><b>{name}</b>
    {#if bad}<small>Your browser cannot play this format.</small>{:else}<input type="range" min="0" max={length || 1} step="0.1" bind:value={now} aria-label="Position" />{/if}</div>
  <small class="t">{time(now)} / {time(length)}</small>
  {#if song.list.length > 1}<button class="ib" aria-label="Next" onclick={() => step(1)}><Icon n="next" /></button>{/if}
  <button class="ib" aria-label="Close the player" onclick={() => (app.song = undefined)}><Icon n="x" /></button>
</div>

<style>
  .player { position: fixed; z-index: 20; left: 10px; right: 10px; bottom: calc(78px + env(safe-area-inset-bottom)); height: 60px; display: flex; align-items: center; gap: 4px; padding: 0 6px; background: var(--leaf); border-radius: 18px; box-shadow: var(--lift); }
  .what { flex: 1; min-width: 0; line-height: 1.2; }
  .what b { display: block; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .what input { width: 100%; height: 18px; display: block; accent-color: var(--cord); margin: 0; }
  small { color: var(--soft); font-size: 14px; }
  .ib:first-of-type :global(svg) { fill: currentColor; }
  @media (max-width: 480px) { .t { display: none; } }
  @media (min-width: 820px) { .player { left: auto; right: 24px; bottom: 14px; width: 440px; height: 56px; } }
</style>
