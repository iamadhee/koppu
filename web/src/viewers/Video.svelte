<script lang="ts">
  import { rawURL, thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { ext, time } from '../lib/format';
  import Icon from '../parts/Icon.svelte';

  let { item, extra = $bindable() }: { item: Item; extra?: import('svelte').Snippet } = $props();
  const p = $derived(app.at(item[0]));
  let v = $state<HTMLVideoElement>(), box = $state<HTMLElement>(), paused = $state(true), now = $state(0), length = $state(0), rate = $state(1), bad = $state(false), wait = $state(false), idle = $state(false);
  const RATES = [1, 1.25, 1.5, 2, 0.5];
  const jump = (d: number) => (now = Math.max(0, Math.min(length || 0, now + d)));
  async function full() {
    if (document.fullscreenElement) return document.exitFullscreen();
    if (document.fullscreenEnabled) {
      await box!.requestFullscreen().catch(() => {});
      if (v!.videoWidth > v!.videoHeight) await (screen.orientation as ScreenOrientation & { lock?: (o: string) => Promise<void> }).lock?.('landscape').catch(() => {});
    } else (v as HTMLVideoElement & { webkitEnterFullscreen?: () => void }).webkitEnterFullscreen?.(); // iPhone
  }
  function key(e: KeyboardEvent) {
    if (app.menu || app.finding || (e.target as Element).matches('input')) return;
    const f = { ' ': () => (paused = !paused), k: () => (paused = !paused), ArrowLeft: () => jump(-10), ArrowRight: () => jump(10), f: full, m: () => (v!.muted = !v!.muted) }[e.key];
    if (f) { e.preventDefault(); void f(); show(); }
  }
  let t: ReturnType<typeof setTimeout> | undefined;
  function show() { idle = false; clearTimeout(t); t = setTimeout(() => (idle = !paused), 2600); }
  // Some browsers give no error, but show only sound and an empty picture.
  function check() { if (v && !v.videoWidth) bad = true; }
  $effect(() => () => { clearTimeout(t); if (v) { v.removeAttribute('src'); v.load(); } }); // Stop the download.
</script>

<svelte:window onkeydown={key} />
<div class="screen" class:idle bind:this={box} onpointermove={show} role="presentation">
  <div class="stage vid">
    {#if bad}
      <div class="say"><p>Your browser cannot play this {ext(item[0]).toUpperCase()} file. Download it, and open it in a video app.</p><a class="btn" href={rawURL(p, true)} download>Download</a></div>
    {:else}
      <!-- svelte-ignore a11y_media_has_caption -->
      <video bind:this={v} src={rawURL(p)} poster={app.me?.videoThumbs ? thumbURL(p, item[3], 1600) : undefined} playsinline autoplay preload="auto" bind:paused bind:currentTime={now} bind:duration={length} bind:playbackRate={rate}
        onerror={() => (bad = true)} onloadeddata={check} onwaiting={() => (wait = true)} onplaying={() => { wait = false; show(); }} onclick={() => { if (idle || paused) { paused = false; show(); } else paused = true; }}></video>
      {#if wait}<span class="wait" aria-label="Loading"></span>{/if}
    {/if}
  </div>
  {#if !bad}
    <div class="foot">
      <input type="range" min="0" max={length || 1} step="0.1" bind:value={now} aria-label="Position" />
      <div class="times"><span>{time(now)}</span><span>{time(length)}</span></div>
      <div class="ctl">
        <button class="ib" style="font-weight:600" aria-label="Speed" onclick={() => (rate = RATES[(RATES.indexOf(rate) + 1) % RATES.length]!)}>{rate}×</button>
        <button class="ib" aria-label="Back 10 seconds" onclick={() => jump(-10)}><Icon n="b10" /></button>
        <button class="play" aria-label={paused ? 'Play' : 'Pause'} onclick={() => (paused = !paused)}><Icon n={paused ? 'play' : 'pause'} /></button>
        <button class="ib" aria-label="Forward 10 seconds" onclick={() => jump(10)}><Icon n="f10" /></button>
        <button class="ib" aria-label="Full screen" onclick={full}><Icon n="full" /></button>
      </div>
    </div>
  {/if}
</div>

<style>
  .screen { display: grid; grid-template-rows: minmax(0, 1fr) auto; min-height: 0; background: #07110d; grid-row: 2 / 4; }
  .screen:fullscreen .stage { grid-area: 1 / 1 / 3 / 2; }
  .screen:fullscreen .foot { grid-area: 2 / 1; z-index: 1; background: linear-gradient(transparent, rgb(0 0 0 / 0.75)); width: 100%; transition: opacity 0.2s; }
  .screen:fullscreen.idle { cursor: none; }
  .screen:fullscreen.idle .foot { opacity: 0; }
  .wait { position: absolute; width: 44px; height: 44px; border-radius: 50%; border: 4px solid rgb(255 255 255 / 0.25); border-top-color: var(--cord); animation: turn 0.9s linear infinite; pointer-events: none; }
  @keyframes turn { to { transform: rotate(1turn); } }
</style>
