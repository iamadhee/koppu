<script lang="ts">
  import * as pdfjs from 'pdfjs-dist';
  import workerURL from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
  import { EventBus, PDFFindController, PDFLinkService, PDFViewer } from 'pdfjs-dist/web/pdf_viewer.mjs';
  import 'pdfjs-dist/web/pdf_viewer.css';
  import { rawURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import Icon from '../parts/Icon.svelte';

  let { item, note = $bindable(), extra = $bindable() }: { item: Item; note?: string; extra?: import('svelte').Snippet } = $props();
  pdfjs.GlobalWorkerOptions.workerSrc = workerURL;
  let box = $state<HTMLDivElement>(), inner = $state<HTMLDivElement>(), error = $state(''), ask = $state(false), password = $state(''), again = $state(false), finding = $state(false), q = $state(''), found = $state('');
  let viewer: PDFViewer | undefined, bus: EventBus | undefined, give: ((p: string) => void) | undefined;

  $effect(() => {
    bus = new EventBus();
    const links = new PDFLinkService({ eventBus: bus, externalLinkTarget: 2 }), find = new PDFFindController({ eventBus: bus, linkService: links });
    viewer = new PDFViewer({ container: box!, viewer: inner!, eventBus: bus, linkService: links, findController: find, annotationEditorMode: pdfjs.AnnotationEditorType.DISABLE });
    links.setViewer(viewer);
    const task = pdfjs.getDocument({ url: rawURL(app.at(item[0])), cMapUrl: '/pdf/cmaps/', standardFontDataUrl: '/pdf/fonts/', wasmUrl: '/pdf/wasm/', enableXfa: false });
    task.onPassword = (f: (p: string) => void, why: number) => { give = f; again = why === 2; ask = true; };
    task.promise.then((d) => { viewer!.setDocument(d); links.setDocument(d); note = `1 of ${d.numPages}`; extra = tools; }, (e) => { if (e.name !== 'AbortException') error = 'Koppu cannot open this PDF. It can be damaged.'; });
    bus.on('pagesinit', () => (viewer!.currentScaleValue = 'page-width'));
    bus.on('pagechanging', (e: { pageNumber: number }) => (note = `${e.pageNumber} of ${viewer!.pagesCount}`));
    bus.on('updatefindmatchescount', (e: { matchesCount: { current: number; total: number } }) => (found = e.matchesCount.total ? `${e.matchesCount.current} of ${e.matchesCount.total}` : ''));
    bus.on('updatefindcontrolstate', (e: { state: number }) => { if (e.state === 1) found = 'Not found'; });
    const size = new ResizeObserver(() => { if (viewer?.currentScaleValue === 'page-width') viewer.currentScaleValue = 'page-width'; });
    size.observe(box!);
    return () => { size.disconnect(); void task.destroy(); viewer?.cleanup(); };
  });
  const look = (type: '' | 'again', back = false) => bus?.dispatch('find', { source: null, type, query: q, caseSensitive: false, entireWord: false, highlightAll: true, findPrevious: back, matchDiacritics: false });
  const zoom = (f: number, origin?: [number, number]) => viewer?.updateScale({ scaleFactor: f, drawingDelay: 300, origin });

  // Two fingers change the size of the page. The browser must not do this itself.
  let d0 = 0;
  const gap = (e: TouchEvent) => Math.hypot(e.touches[0]!.clientX - e.touches[1]!.clientX, e.touches[0]!.clientY - e.touches[1]!.clientY);
  function touch(e: TouchEvent) {
    if (e.touches.length !== 2) { d0 = 0; return; }
    e.preventDefault();
    const d = gap(e);
    if (d0 && Math.abs(d - d0) > 2) zoom(d / d0, [(e.touches[0]!.clientX + e.touches[1]!.clientX) / 2, (e.touches[0]!.clientY + e.touches[1]!.clientY) / 2]);
    d0 = d;
  }
  function wheel(e: WheelEvent) { if (e.ctrlKey) { e.preventDefault(); zoom(Math.exp(-e.deltaY / 100), [e.clientX, e.clientY]); } }
  $effect(() => {
    box?.addEventListener('touchmove', touch, { passive: false }); box?.addEventListener('wheel', wheel, { passive: false });
    return () => { box?.removeEventListener('touchmove', touch); box?.removeEventListener('wheel', wheel); };
  });
</script>

{#snippet tools()}
  <button class="ib" aria-label="Search in this file" onclick={() => (finding = !finding)}><Icon n="search" /></button>
{/snippet}

<div class="stage" style="position:relative">
  {#if finding}
    <form class="seek" onsubmit={(e) => { e.preventDefault(); look('again'); }}>
      <!-- svelte-ignore a11y_autofocus -->
      <input class="field" placeholder="Search in this file" aria-label="Search in this file" bind:value={q} oninput={() => look('')} autofocus />
      <small>{found}</small>
      <button type="button" class="ib" aria-label="Previous" onclick={() => look('again', true)}><Icon n="up" /></button><button class="ib" aria-label="Next"><Icon n="down" /></button>
    </form>
  {/if}
  {#if error}<div class="say" style="margin:auto"><p>{error}</p><a class="btn" href={rawURL(app.at(item[0]), true)} download>Download</a></div>{/if}
  {#if ask}
    <form class="say" style="margin:auto" onsubmit={(e) => { e.preventDefault(); ask = false; give?.(password); }}>
      <p>{again ? 'This password is not correct.' : 'This PDF has a password.'}</p>
      <input class="field" type="password" aria-label="Password of the PDF" bind:value={password} /><button class="btn">Open</button>
    </form>
  {/if}
  <div class="pages" bind:this={box}><div class="pdfViewer" bind:this={inner}></div></div>
  <div class="size"><button class="ib" aria-label="Smaller" onclick={() => zoom(0.8)}>−</button><button class="ib" aria-label="Larger" onclick={() => zoom(1.25)}>+</button></div>
</div>
<span></span>

<style>
  .pages { position: absolute; inset: 0; overflow: auto; }
  .pages :global(.pdfViewer .page) { margin: 0 auto 10px; border: 0; box-shadow: 0 1px 6px rgb(16 50 38 / 0.2); }
  .seek { position: absolute; z-index: 2; top: 0; right: 0; left: 0; display: flex; align-items: center; gap: 6px; padding: 8px; background: var(--leaf); box-shadow: var(--lift); }
  .seek small { white-space: nowrap; color: var(--soft); }
  .size { position: absolute; right: 12px; bottom: calc(14px + env(safe-area-inset-bottom)); display: flex; background: var(--leaf); border-radius: 14px; box-shadow: var(--lift); font-size: 22px; }
  @media (min-width: 820px) { .seek { left: auto; right: 16px; width: 420px; border-radius: 0 0 14px 14px; } }
</style>
