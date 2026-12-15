<script lang="ts">
  import { defaultHighlightStyle, HighlightStyle, LanguageDescription, syntaxHighlighting } from '@codemirror/language';
  import { languages } from '@codemirror/language-data';
  import { openSearchPanel, search, searchKeymap } from '@codemirror/search';
  import { Compartment, EditorState } from '@codemirror/state';
  import { drawSelection, EditorView, keymap, lineNumbers } from '@codemirror/view';
  import { tags as t } from '@lezer/highlight';
  import { rawURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { kind, size } from '../lib/format';
  import Icon from '../parts/Icon.svelte';

  let { item, note = $bindable(), extra = $bindable() }: { item: Item; note?: string; extra?: import('svelte').Snippet } = $props();
  const FIRST = 1 << 20;
  let box = $state<HTMLElement>(), error = $state(''), whole = $state(false), view: EditorView | undefined;
  const dark = HighlightStyle.define([
    { tag: [t.keyword, t.operatorKeyword, t.modifier], color: '#f29ab6' }, { tag: [t.string, t.special(t.string), t.regexp], color: '#86d3a2' }, { tag: [t.number, t.bool, t.null, t.atom], color: '#e2b768' },
    { tag: [t.comment, t.meta], color: '#8aa699', fontStyle: 'italic' }, { tag: [t.propertyName, t.attributeName, t.definition(t.variableName)], color: '#8fc3f0' }, { tag: [t.typeName, t.className, t.tagName, t.function(t.variableName)], color: '#82d0da' }, { tag: t.heading, fontWeight: '700' },
  ]);

  async function load(all: boolean) {
    const r = await fetch(rawURL(app.at(item[0])), all || item[2] <= FIRST ? {} : { headers: { Range: `bytes=0-${FIRST - 1}` } });
    if (!r.ok) throw new Error('Koppu cannot read this file.');
    const b = new Uint8Array(await r.arrayBuffer());
    if (b.subarray(0, 8000).includes(0) && b[0] !== 0xff && b[0] !== 0xfe) throw new Error('This file has no readable text.');
    return new TextDecoder(b[0] === 0xff && b[1] === 0xfe ? 'utf-16le' : b[0] === 0xfe && b[1] === 0xff ? 'utf-16be' : 'utf-8').decode(b);
  }
  async function show(all = false) {
    try {
      const doc = await load(all);
      if (all) whole = true;
      const lang = new Compartment(), code = kind(item) === 'code';
      view?.destroy();
      view = new EditorView({
        parent: box!,
        state: EditorState.create({
          doc,
          extensions: [
            EditorState.readOnly.of(true), EditorView.editable.of(false), EditorView.contentAttributes.of({ tabindex: '0', 'aria-label': item[0] }), drawSelection(), search({ top: true }), keymap.of(searchKeymap), lang.of([]),
            syntaxHighlighting(app.dark ? dark : defaultHighlightStyle), EditorView.darkTheme.of(app.dark), code ? lineNumbers() : [], code ? [] : EditorView.lineWrapping,
          ],
        }),
      });
      note = `${view.state.doc.lines.toLocaleString('en')} lines`;
      extra = tools;
      if (doc.length < 3e6) {
        const d = LanguageDescription.matchFilename(languages, item[0]);
        const l = await d?.load();
        if (l) view.dispatch({ effects: lang.reconfigure(l) });
      }
    } catch (e) { error = (e as Error).message; }
  }
  $effect(() => { void show(); return () => view?.destroy(); });
</script>

{#snippet tools()}<button class="ib" aria-label="Search in this file" onclick={() => view && openSearchPanel(view)}><Icon n="search" /></button>{/snippet}

<div class="stage">
  {#if error}<div class="say" style="margin:auto"><p>{error}</p><a class="btn" href={rawURL(app.at(item[0]), true)} download>Download</a></div>{/if}
  <div class="doc" bind:this={box}></div>
</div>
{#if item[2] > FIRST && !whole && !error}<div class="foot" style="text-align:center">This is the first part. <button class="btn" onclick={() => show(true)}>Load all {size(item[2])}</button></div>{:else}<span></span>{/if}

<style>
  .doc { height: 100%; }
  .doc :global(.cm-editor) { height: 100%; outline: none; background: var(--leaf); }
  .doc :global(.cm-scroller) { font: 14.5px/1.55 ui-monospace, 'SF Mono', Menlo, 'Roboto Mono', monospace; padding: 10px 0 40px; }
  .doc :global(.cm-gutters) { background: var(--leaf); color: var(--soft); border: 0; }
  .doc :global(.cm-panels) { background: var(--leaf-hi); color: var(--ink); border-color: var(--line); padding: 4px; }
  .doc :global(.cm-panels input) { height: 34px; border-radius: 8px; border: 1px solid var(--line); background: var(--leaf); padding: 0 10px; }
  .doc :global(.cm-panels button) { height: 34px; border-radius: 8px; background: var(--leaf); border: 1px solid var(--line); color: inherit; }
  .doc :global(.cm-searchMatch) { background: color-mix(in srgb, var(--cord) 45%, transparent); }
</style>
