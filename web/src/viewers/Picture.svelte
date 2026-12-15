<script lang="ts">
  import { rawURL, thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { canShow, hasThumb, kind } from '../lib/format';

  let { item, step }: { item: Item; step: (d: number) => void } = $props();
  const p = $derived(app.at(item[0]));
  const around = $derived.by(() => {
    const l = app.items.filter((i) => kind(i) === 'image' && canShow(i[0])), n = l.findIndex((i) => i[0] === item[0]);
    return { near: l.slice(Math.max(0, n - 12), n + 13), next: [l[n + 1], l[n - 1]] };
  });
  let ready = $state(false), bad = $state(false), strip = $state<HTMLElement>(), box = $state<HTMLElement>();
  // Get the pictures on both sides, so that a swipe shows them immediately.
  $effect(() => { if (ready) for (const i of around.next) if (i) new Image().src = rawURL(app.at(i[0])); });
  $effect(() => strip?.querySelector('.now')?.scrollIntoView({ inline: 'center', block: 'nearest' }));

  // ---------- zoom with two fingers, the wheel or a double tap; swipe for the next picture ----------

  let z = $state(1), x = $state(0), y = $state(0), moving = $state(false);
  const pts = new Map<number, { x: number; y: number }>();
  let from = { x: 0, y: 0, d: 1, z: 1, px: 0, py: 0 }, tap = 0, moved = false;
  const mid = () => { const a = [...pts.values()]; return { x: a.reduce((s, q) => s + q.x, 0) / a.length, y: a.reduce((s, q) => s + q.y, 0) / a.length, d: a.length > 1 ? Math.hypot(a[0]!.x - a[1]!.x, a[0]!.y - a[1]!.y) : 1 }; };
  const begin = () => { const m = mid(); from = { ...m, z, px: x, py: y }; };
  function fit() {
    const w = box!.clientWidth, h = box!.clientHeight, mx = (w * (z - 1)) / 2, my = (h * (z - 1)) / 2;
    x = Math.max(-mx, Math.min(mx, x)); y = Math.max(-my, Math.min(my, y));
  }
  function zoom(to: number, cx: number, cy: number, z0 = z, x0 = x, y0 = y) {
    const r = box!.getBoundingClientRect(), ox = cx - r.left - r.width / 2, oy = cy - r.top - r.height / 2;
    z = Math.max(1, Math.min(8, to));
    x = ox - ((ox - x0) * z) / z0; y = oy - ((oy - y0) * z) / z0;
  }
  function down(e: PointerEvent) {
    box!.setPointerCapture(e.pointerId);
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    moving = true;
    if (pts.size === 1) moved = false;
    begin();
  }
  function move(e: PointerEvent) {
    if (!pts.has(e.pointerId)) return;
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const m = mid(), dx = m.x - from.x, dy = m.y - from.y;
    if (Math.hypot(dx, dy) > 6 || pts.size > 1) moved = true;
    if (pts.size > 1) { zoom((from.z * m.d) / from.d, from.x, from.y, from.z, from.px, from.py); x += dx; y += dy; fit(); }
    else if (z > 1) { x = from.px + dx; y = from.py + dy; fit(); }
    else { x = dx; y = Math.max(0, dy); }
  }
  function up(e: PointerEvent) {
    if (!pts.delete(e.pointerId)) return;
    if (pts.size) return begin();
    moving = false;
    if (z === 1) {
      const dx = x, dy = y;
      x = y = 0;
      if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy)) return step(dx < 0 ? 1 : -1);
      if (dy > 90) return app.close(); // Swipe down to close.
    }
    if (!moved) {
      if (e.timeStamp - tap < 300) { if (z > 1) { z = 1; x = y = 0; } else { zoom(3, e.clientX, e.clientY); fit(); } tap = 0; } else tap = e.timeStamp;
    }
  }
  function wheel(e: WheelEvent) { e.preventDefault(); zoom(z * Math.exp(-e.deltaY / (e.ctrlKey ? 90 : 300)), e.clientX, e.clientY); fit(); }
  $effect(() => { box?.addEventListener('wheel', wheel, { passive: false }); return () => box?.removeEventListener('wheel', wheel); });
</script>

<div class="stage pan" bind:this={box} onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} role="presentation">
  {#if bad}<div class="say"><p>Your browser cannot show this picture.</p></div>
  {:else}
    <!-- The small picture is visible until the original arrives. -->
    <img src={rawURL(p)} alt={item[0]} draggable="false" style:transform="translate({x}px,{y}px) scale({z})" style:transition={moving ? 'none' : 'transform .18s'}
      style:background={!ready && hasThumb(item[0], false) ? `center/contain no-repeat url("${thumbURL(p, item[3])}")` : 'none'} onload={() => (ready = true)} onerror={() => (bad = true)} />
  {/if}
</div>
{#if around.near.length > 1}
  <div class="strip" bind:this={strip}>
    {#each around.near as i (i[0])}
      <button class:now={i[0] === item[0]} aria-label={i[0]} onclick={() => app.view(i[0], true)}>{#if hasThumb(i[0], false)}<img src={thumbURL(app.at(i[0]), i[3])} alt="" />{:else}<img src={rawURL(app.at(i[0]))} alt="" />{/if}</button>
    {/each}
  </div>
{:else}<span></span>{/if}
