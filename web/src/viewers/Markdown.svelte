<script lang="ts">
  import DOMPurify from 'dompurify';
  import { marked } from 'marked';
  import { rawURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import Icon from '../parts/Icon.svelte';
  import Text from './Text.svelte';

  let { item, note = $bindable(), extra = $bindable() }: { item: Item; note?: string; extra?: import('svelte').Snippet } = $props();
  let html = $state(''), error = $state(''), source = $state(false);
  /** A path in the document is relative to the directory of the document. */
  const full = (p: string) => decodeURIComponent(new URL(p, 'http://x' + app.path.split('/').map(encodeURIComponent).join('/') + '/').pathname);

  async function load() {
    const r = await fetch(rawURL(app.at(item[0])));
    if (!r.ok) throw new Error('Koppu cannot read this file.');
    const text = (await r.text()).replace(/^---\n[\s\S]*?\n---\n/, '');
    // The document can have harmful HTML, so clean it and remove its styles.
    const d = DOMPurify.sanitize(await marked.parse(text), { RETURN_DOM_FRAGMENT: true, FORBID_TAGS: ['style', 'form'], FORBID_ATTR: ['style', 'id', 'class'] })!;
    for (const i of d.querySelectorAll('img')) { const s = i.getAttribute('src') ?? ''; if (!/^(data|https?):/i.test(s)) i.src = rawURL(full(s)); i.loading = 'lazy'; }
    for (const a of d.querySelectorAll('a')) if (/^https?:|^mailto:/i.test(a.getAttribute('href') ?? '')) { a.target = '_blank'; a.rel = 'noopener noreferrer'; }
    const b = document.createElement('div');
    b.append(d);
    html = b.innerHTML;
  }
  $effect(() => { if (!source) { note = ''; extra = tools; } load().catch((e) => (error = e.message)); });
  function click(e: MouseEvent) {
    const h = (e.target as Element).closest('a')?.getAttribute('href');
    if (!h || /^[a-z]+:/i.test(h)) return;
    e.preventDefault();
    if (h.startsWith('#')) return;
    const p = full(h.split('#')[0]!), dir = p.slice(0, p.lastIndexOf('/'));
    if (dir === app.path && app.items.some((i) => i[0] === p.slice(dir.length + 1))) app.view(p.slice(dir.length + 1));
    else app.go(dir || '/', p.slice(dir.length + 1));
  }
</script>

{#snippet tools()}<button class="ib" aria-label="Show the source" onclick={() => (source = true)}><Icon n="code" /></button>{/snippet}

{#if source}<Text {item} bind:note bind:extra />
{:else}
  <div class="stage">
    {#if error}<div class="say" style="margin:auto"><p>{error}</p></div>{/if}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
    <article onclick={click}>{@html html}</article>
  </div>
  <span></span>
{/if}

<style>
  article { max-width: 68ch; margin: 0 auto; padding: 18px 20px 80px; font-size: 18px; line-height: 1.6; overflow-wrap: anywhere; }
  article :global(:is(h1, h2, h3, h4)) { line-height: 1.2; font-weight: 600; margin: 1.5em 0 0.5em; font-stretch: 92%; font-size: 21px; }
  article :global(h1) { font-size: 34px; margin-top: 0.2em; }
  article :global(h2) { font-size: 26px; }
  article :global(:is(p, ul, ol, pre, table, blockquote)) { margin: 0 0 1em; }
  article :global(:is(ul, ol)) { padding-left: 1.4em; }
  article :global(li) { margin: 0.2em 0; }
  article :global(a) { color: var(--palm); text-decoration: underline; text-underline-offset: 3px; }
  article :global(img) { max-width: 100%; border-radius: 8px; }
  article :global(:is(code, pre)) { font: 0.86em/1.5 ui-monospace, Menlo, 'Roboto Mono', monospace; background: var(--leaf); border-radius: 6px; }
  article :global(code) { padding: 0.1em 0.35em; }
  article :global(pre) { padding: 14px; overflow: auto; overflow-wrap: normal; }
  article :global(pre code) { padding: 0; font-size: 1em; }
  article :global(blockquote) { padding-left: 16px; box-shadow: inset 3px 0 0 var(--cord); color: var(--soft); }
  article :global(table) { border-collapse: collapse; display: block; overflow: auto; overflow-wrap: normal; }
  article :global(:is(th, td)) { padding: 6px 12px; border: 1px solid var(--line); text-align: left; }
  article :global(hr) { border: 0; height: 1px; background: var(--line); margin: 2em 0; }
</style>
