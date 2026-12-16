<script lang="ts">
  import { link, rawURL, thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { dateTime, hasThumb, kind, size } from '../lib/format';
  import Icon from './Icon.svelte';

  let { item }: { item: Item } = $props();
  const k = $derived(kind(item)), p = $derived(app.at(item[0]));
  let text = $state(''), bad = $state(false);
  $effect(() => {
    text = ''; bad = false;
    if (!['text', 'code', 'markdown'].includes(k) || !item[2]) return;
    const c = new AbortController();
    // Wait, because the arrow keys can pass many files in a short time.
    const t = setTimeout(() => fetch(rawURL(p), { headers: { Range: 'bytes=0-3000' }, signal: c.signal }).then((r) => r.text()).then((s) => (text = s), () => {}), 120);
    return () => { clearTimeout(t); c.abort(); };
  });
</script>

<aside class="peek" aria-label="Preview">
  <div class="pic">
    {#if hasThumb(item[0], !!app.me?.videoThumbs) && !bad}<img src={thumbURL(p, item[3], 1600)} style:background="center/cover url('{thumbURL(p, item[3])}')" alt="" onerror={() => (bad = true)} />
    {:else if text}<pre>{text}</pre>
    {:else}<Icon n={k === 'markdown' ? 'text' : k} />{/if}
  </div>
  <h2>{item[0]}</h2>
  <dl><dt>Size</dt><dd>{size(item[2])}</dd><dt>Changed</dt><dd>{dateTime(item[3])}</dd><dt>Folder</dt><dd>{(app.path === '/' ? app.title : app.path.slice(1)).replaceAll('/', ' / ')}</dd></dl>
  <div class="acts">
    <button class="btn primary" onclick={() => app.view(item[0])}>{k === 'video' || k === 'audio' ? 'Play' : 'Open'}</button>
    <button class="btn" onclick={() => app.download([item[0]])}>Download</button>
    {#if app.me?.links && !link}<button class="btn" onclick={() => (app.menu = { is: 'share', item })}>Share</button>{/if}
  </div>
</aside>
