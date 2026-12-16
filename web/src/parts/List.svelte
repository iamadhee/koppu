<script lang="ts">
  import { rawURL, thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { cordPath } from '../lib/cord';
  import { date, hasThumb, kind, many, size, split } from '../lib/format';
  import { transfers } from '../lib/transfers.svelte';
  import Icon from './Icon.svelte';
  import Thumb from './Thumb.svelte';

  let { scroller }: { scroller?: HTMLElement } = $props();

  const OVER = 8;
  const MOVE = 'application/x-koppu';
  let el = $state<HTMLElement>(), broken = $state(new Set<string>()), width = $state(innerWidth), from = $state(0), to = $state(30);

  const grid = $derived(app.grid && !app.top);
  const gap = $derived(app.wide ? 5 : 3);
  const cols = $derived(!grid ? 1 : app.wide ? Math.max(2, Math.floor((width + gap) / (158 + gap))) : Math.max(3, Math.floor(width / 130)));
  const pitch = $derived(grid ? Math.floor((width - gap * (cols - 1)) / cols) + gap : app.wide ? 42 : 62);
  const lines = $derived(Math.ceil(app.items.length / cols));
  const last = $derived(Math.min(lines, to) - 1);
  const shown = $derived(app.items.slice(from * cols, (last + 1) * cols));
  const ups = $derived(transfers.all.filter((t) => (void transfers.version, t.dir === app.path && t.state !== 'done')).slice(0, 20).map((t) => ({ ...t }))); // A copy, because Svelte ignores a change inside the same object.

  // ---------- which rows are visible ----------

  function measure() {
    if (!el) return;
    const top = -el.getBoundingClientRect().top, p = pitch;
    const a = Math.max(0, Math.min(lines - 1, Math.floor(top / p) - OVER)), b = Math.ceil((top + innerHeight) / p) + OVER;
    if (a !== from) from = a;
    if (b !== to) to = Math.max(b, a + 1);
  }
  $effect(() => { void [pitch, lines, ups.length, app.error]; measure(); });
  $effect(() => {
    const target: HTMLElement | Window = app.wide && scroller ? scroller : window;
    let f = 0;
    const on = () => { f ||= requestAnimationFrame(() => { f = 0; measure(); }); };
    target.addEventListener('scroll', on, { passive: true });
    addEventListener('resize', on);
    return () => { target.removeEventListener('scroll', on); removeEventListener('resize', on); cancelAnimationFrame(f); };
  });
  $effect(() => {
    const box = app.wide && scroller ? scroller : document.scrollingElement!;
    app.scrollTop = () => box.scrollTop;
    app.scrollTo = (y) => { box.scrollTop = y; measure(); };
    app.reveal = (i) => {
      if (!el || i < 0) return;
      const y = el.getBoundingClientRect().top + Math.floor(i / cols) * pitch, low = app.wide ? 80 : 60, high = innerHeight - (app.wide ? 90 : 160);
      if (y < low) box.scrollTop += y - low;
      else if (y + pitch > high) box.scrollTop += y + pitch - high;
      measure();
    };
    app.step = cols;
  });

  // ---------- cord ----------

  const ends = $derived.by(() => {
    if (!app.sel.size || grid) return [-1, -1] as const;
    let a = -1, b = -1;
    app.items.forEach((it, i) => { if (app.sel.has(it[0])) { if (a < 0) a = i; b = i; } });
    return [a, b] as const;
  });
  const x = 26, side = $derived(app.wide ? 9 : 10);
  const path = $derived(
    ends[0] < 0 ? '' : cordPath({ x, side, pitch, mid: (pitch - 2) / 2 }, from, last, (i) => app.sel.has(app.items[i]?.[0] ?? ''), ends[0] < from, ends[1] > last),
  );
  const tail = $derived(ends[0] < 0 ? -1 : ends[1] * pitch + (pitch - 2) / 2 + Math.min(34, pitch));

  // ---------- touch: hold to select, then drag to select more ----------

  let hold: ReturnType<typeof setTimeout> | undefined, held = false, dragging = false, start = 0, was = new Set<string>(), sx = 0, sy = 0, point = { x: 0, y: 0 }, roll = 0;
  const at = (cx: number, cy: number) => {
    const r = el!.getBoundingClientRect();
    const i = Math.floor((cy - r.top) / pitch) * cols + (grid ? Math.min(cols - 1, Math.max(0, Math.floor((cx - r.left) / pitch))) : 0);
    return Math.max(0, Math.min(app.items.length - 1, i));
  };
  function touchstart(e: TouchEvent) {
    held = false;
    const t = e.touches[0]!, row = (e.target as Element).closest<HTMLElement>('[data-i]');
    if (!row || e.touches.length > 1) { clearTimeout(hold); return; }
    sx = t.clientX; sy = t.clientY;
    const i = Number(row.dataset.i);
    clearTimeout(hold);
    hold = setTimeout(() => {
      held = dragging = true; start = i; was = new Set(app.sel); point = { x: sx, y: sy };
      if (!app.sel.has(app.items[i]![0])) app.tie(i);
      edge();
    }, 380);
  }
  function touchmove(e: TouchEvent) {
    const t = e.touches[0]!;
    if (dragging) {
      e.preventDefault(); // Select, and do not scroll.
      point = { x: t.clientX, y: t.clientY };
      app.drag(was, start, at(point.x, point.y));
    } else if (Math.hypot(t.clientX - sx, t.clientY - sy) > 9) clearTimeout(hold);
  }
  function touchend() { clearTimeout(hold); dragging = false; cancelAnimationFrame(roll); }
  /** Scroll while the finger is near the top or the bottom. */
  function edge() {
    if (!dragging) return;
    const low = 110, high = innerHeight - 150;
    const d = point.y < low ? point.y - low : point.y > high ? point.y - high : 0;
    if (d) { (document.scrollingElement as HTMLElement).scrollTop += d / 5; app.drag(was, start, at(point.x, point.y)); }
    roll = requestAnimationFrame(edge);
  }
  $effect(() => {
    el?.addEventListener('touchmove', touchmove, { passive: false }); // Svelte makes this listener passive.
    return () => el?.removeEventListener('touchmove', touchmove);
  });

  // ---------- click ----------

  function click(e: MouseEvent, i: number) {
    const it = app.items[i]!;
    if (held) { held = false; e.preventDefault(); return; }
    if (e.button || (app.wide && (e.metaKey || e.ctrlKey) && it[1])) return; // The browser opens a new tab.
    e.preventDefault();
    if (app.top) return app.openItem(it);
    if (e.metaKey || e.ctrlKey || e.shiftKey) return app.tie(i, e.shiftKey);
    if (app.sel.size && !app.wide) return app.tie(i);
    if (app.wide && !grid && !it[1] && app.cur !== i) { app.cur = i; return; } // In the list, the first click shows the preview.
    app.openItem(it);
  }
  let wait: ReturnType<typeof setTimeout> | undefined;
  const near = (it: Item) => { if (it[1]) { clearTimeout(wait); wait = setTimeout(() => app.ahead(app.at(it[0])), 60); } };

  // ---------- move with the mouse ----------

  let over = $state(-1);
  function dragstart(e: DragEvent, it: Item) {
    if (app.top) { e.preventDefault(); return; }
    const names = app.sel.has(it[0]) ? [...app.sel] : [it[0]];
    e.dataTransfer!.setData(MOVE, JSON.stringify(names));
    e.dataTransfer!.effectAllowed = 'copyMove';
    if (names.length === 1 && !it[1]) e.dataTransfer!.setData('DownloadURL', `application/octet-stream:${it[0]}:${location.origin}${rawURL(app.at(it[0]), true)}`);
  }
  function dragover(e: DragEvent, i: number) {
    const it = app.items[i]!;
    if (!it[1] || !app.write || !e.dataTransfer!.types.includes(MOVE) || app.sel.has(it[0])) return;
    e.preventDefault();
    e.dataTransfer!.dropEffect = e.altKey ? 'copy' : 'move';
    over = i;
  }
  function dragleave(e: DragEvent) {
    // The browser sends this event also when the pointer goes to a part of the same row.
    if (!(e.currentTarget as Element).contains(e.relatedTarget as Node | null)) over = -1;
  }
  function drop(e: DragEvent, i: number) {
    const d = e.dataTransfer!.getData(MOVE);
    over = -1;
    if (!d) return;
    e.preventDefault(); e.stopPropagation();
    const names = (JSON.parse(d) as string[]).filter((n) => n !== app.items[i]![0]);
    if (names.length) void app.transfer(names, app.at(app.items[i]![0]), e.altKey);
  }
  const sub = (it: Item) =>
    app.top ? '' : it[1] ? (it[4] ? `${many(it[4], 'item')}, ${size(it[2])}` : 'Empty') : `${size(it[2])}, ${date(it[3])}`;
</script>

<div class="list" role="grid" aria-label={app.title} aria-rowcount={app.items.length} aria-multiselectable="true">
  {#each ups as t (t.id)}
    {@const [a, b] = split(t.name)}
    <div class="row up" class:bad={t.state === 'error'} role="row" style:--p={t.size ? t.sent / t.size : 0}>
      <span class="hole"><i></i></span>
      <Thumb item={[t.name + '.', 0, 0, 0]} dir="" />
      <span class="name"><b><span>{a}</span><em>{b}</em></b>
        <small>
          {#if t.state === 'error'}{t.error}{:else if t.state === 'offline'}Waits for the connection, {Math.floor((t.sent / t.size) * 100)}%{:else if !t.sent}Waits{:else}{size(t.sent)} of {size(t.size)}{/if}
        </small></span>
      {#if app.wide}<span></span>{/if}
      <button class="more" aria-label="Cancel the upload of {t.name}" onclick={() => transfers.cancel(t.id)}><Icon n="x" /></button>
    </div>
  {/each}
  <div class="full" bind:this={el} bind:clientWidth={width} style:height="{lines * pitch}px" ontouchstart={touchstart} ontouchend={touchend} ontouchcancel={touchend} oncontextmenu={(e) => { if (held || dragging) e.preventDefault(); }} role="rowgroup">
    <div class="block" class:tiles={grid} style:transform="translateY({from * pitch}px)" style:grid-template-columns={grid ? `repeat(${cols},minmax(0,1fr))` : undefined} style:gap={grid ? gap + 'px' : undefined}>
      {#each shown as it, n (it[0])}
        {@const i = from * cols + n}
        {@const on = app.sel.has(it[0])}
        {#if grid}
          <div class="tile" class:on class:cursor={app.wide && i === app.cur} class:into={over === i} role="row" aria-rowindex={i + 1} aria-selected={on} tabindex="-1" data-i={i} style:height="{pitch - gap}px"
            draggable={app.wide} ondragstart={(e) => dragstart(e, it)} ondragover={(e) => dragover(e, i)} ondragleave={dragleave} ondrop={(e) => drop(e, i)}>
            {#if !it[1] && hasThumb(it[0], !!app.me?.videoThumbs) && !broken.has(it[0])}
              <img src={thumbURL(app.at(it[0]), it[3])} alt="" decoding="async" onerror={() => (broken = new Set(broken).add(it[0]))} />
              {#if kind(it) === 'video'}<span class="dur"><Icon n="play" /></span>{/if}
            {:else}
              <span class="cap"><Thumb item={it} dir={app.path} /><span class="nm">{it[0]}</span></span>
            {/if}
            <a class="open" href={it[1] ? app.href(app.at(it[0])) : app.href(app.path, it[0])} aria-label="Open {it[0]}" onclick={(e) => click(e, i)} onpointerenter={() => near(it)} draggable="false"></a>
            <button class="hole" role="checkbox" aria-checked={on} aria-label="Select {it[0]}" onclick={(e) => app.tie(i, e.shiftKey)}><i></i></button>
          </div>
        {:else}
          {@const [a, b] = split(it[0])}
          <div class="row" class:on class:first={i === 0} class:last={i === app.items.length - 1} class:cursor={app.wide && i === app.cur} class:into={over === i} role="row" aria-rowindex={i + 1} aria-selected={on} tabindex="-1" data-i={i}
            draggable={app.wide} ondragstart={(e) => dragstart(e, it)} ondragover={(e) => dragover(e, i)} ondragleave={dragleave} ondrop={(e) => drop(e, i)}>
            {#if app.top}<span class="hole"></span>{:else}
              <button class="hole" role="checkbox" aria-checked={on} aria-label="Select {it[0]}" onclick={(e) => app.tie(i, e.shiftKey)}><i></i></button>{/if}
            <Thumb item={it} dir={app.path} />
            <a class="name" aria-label={it[0]} href={it[1] ? app.href(app.at(it[0])) : app.href(app.path, it[0])} onclick={(e) => click(e, i)} onpointerenter={() => near(it)} onpointerdown={() => it[1] && app.ahead(app.at(it[0]))} draggable="false">
              <b><span>{a}</span><em>{b}</em></b><small>{sub(it)}</small>
            </a>
            {#if app.wide}
              <span class="c">{size(it[2])}</span><span class="c d">{it[3] ? date(it[3]) : ''}</span>
            {:else if !app.top}
              <button class="more" aria-label="Actions for {it[0]}" onclick={() => { app.cur = i; app.menu = { is: 'item', item: it }; }}><Icon n="more" /></button>
            {/if}
          </div>
        {/if}
      {/each}
      {#if path}
        <svg class="cord" aria-hidden="true"><path class="edge" d={path} /><path class="line" d={path} /></svg>
      {/if}
    </div>
  </div>
  {#if tail >= 0}<i class="tail" style:left="{side - 2.5}px" style:top="{ups.length * pitch + tail - 1}px"><b></b></i>{/if}
</div>

<style>
  .dur :global(svg) { width: 16px; height: 16px; fill: currentColor; stroke: none; filter: drop-shadow(0 0 3px #000); display: block; }
  .tile .cap :global(.thumb) { width: 52px; height: 52px; }
  .tile .cap :global(.thumb.folder svg) { width: 50px; height: 50px; }
  .tile .cap :global(.thumb.folder img) { width: 30px; height: 26px; left: 12px; }
  a.open, a.name { -webkit-user-drag: none; }
</style>
