<script module lang="ts">
  let speed = 1; // The speed stays for the next film.
</script>

<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { rawURL, thumbURL, type Item } from '../lib/api';
  import { app } from '../lib/app.svelte';
  import { beside, cues, decode, frameURL, getFilm, heights, keep, label, listURL, partType, placeOf, plans, remember, side, stop, subsURL, usual, wish, type Film, type Plan, type Track } from '../lib/film';
  import { base, ext, kind, parent, time } from '../lib/format';
  import { can, covered, parts, type Trouble } from '../lib/play';
  import Icon from '../parts/Icon.svelte';

  let { item, quiet = $bindable(false) }: { item: Item; quiet?: boolean } = $props();
  // This component starts again for each film, so these values do not change.
  const name = untrack(() => item[0]), changed = untrack(() => item[3]), p = app.at(name);
  const tools = !!app.me?.video, touch = matchMedia('(pointer: coarse)').matches;
  type Phone = HTMLVideoElement & { webkitEnterFullscreen?: () => void };

  let box = $state<HTMLElement>(), v = $state<HTMLVideoElement>(), line = $state<HTMLElement>(), canvas = $state<HTMLCanvasElement>(), sheet = $state<HTMLElement>();
  let film = $state.raw<Film>(), list: Plan[] = [], plan = $state.raw<Plan>(), audio = $state.raw<Track>(), height = $state(0);
  let paused = $state(true), now = $state(0), length = $state(0), ahead = $state(0), wait = $state(true), began = $state(false), shown = $state(false), fail = $state<Trouble>();
  let rate = $state(speed), volume = $state(wish.volume), muted = $state(wish.muted), fill = $state(false), big = $state(false), done = $state(false);

  // ---------- the film ----------

  let n = 0, at = 0, id = '', want = true /* The user wants to see the film now. */, good = 0 /* The last time with a picture. */, ready = $state(false), last = 0, end: (() => void) | undefined;
  const view = () => box!.closest<HTMLElement>('.view')!;

  async function open(c: AbortController) {
    if (tools) {
      try { film = await getFilm(p, c.signal); } catch (e) {
        if (c.signal.aborted) return;
        if (e instanceof TypeError) { fail = 'offline'; return; }
      }
    }
    if (film) {
      length = film.length;
      audio = (wish.sound && film.audio.find((a) => a.lang === wish.sound)) || usual(film);
      height = heights(film).includes(wish.height) ? wish.height : 0;
      const t = wish.subs && choices.find((s) => s.lang === wish.subs);
      if (t) void pick(t.key);
      const from = placeOf(p, film);
      if (from > 0) { at = now = from; say(`Continues at ${time(from)}`, 6000, true); }
    }
    begin(at);
  }
  /** Finds the ways to play the film, and starts the best one. */
  function begin(from: number) {
    list = plans(film, name, can(v!), audio, height);
    start(0, from);
  }
  function start(k: number, from: number) {
    still();
    ready = false;
    drop();
    n = k; at = from; shown = false; stuck = 0; fail = undefined; wait = true; done = false;
    plan = list[k]!;
    v!.autoplay = want;
    v!.defaultPlaybackRate = v!.playbackRate = rate;
    if (plan.how === 'direct') v!.src = rawURL(p);
    else {
      id = Array.from(crypto.getRandomValues(new Uint8Array(10)), (b) => b.toString(36)).join('');
      end = parts(v!, listURL(p, plan, id, from), partType(film!, plan), from, trouble);
    }
  }
  /** Keeps the last picture on the screen until the new one is there. */
  function still() {
    if (!canvas || !v!.videoWidth) return;
    canvas.width = v!.videoWidth; canvas.height = v!.videoHeight;
    try { canvas.getContext('2d')!.drawImage(v!, 0, 0); } catch { /* the browser has no picture now */ }
  }
  function drop() {
    end?.(); end = undefined;
    if (v?.hasAttribute('src')) { v.removeAttribute('src'); v.load(); } // Stop the download.
    if (id) stop(id);
    id = '';
  }
  /** One way did not work. Continue with the next way at the same place. */
  function trouble(t: Trouble) {
    const was = ready ? now : at;
    if (t === 'gone' && Math.abs(was - good) > 1) { start(n, good); now = good; say('The film has no picture at this time. The file is possibly not complete.', 5000); return; }
    if (t === 'gone') t = 'way';
    if (t === 'way' && n + 1 < list.length) start(n + 1, was);
    else { ready = false; drop(); fail = t; at = now = was; quiet = false; }
  }
  let failed: Plan | undefined;
  function broken() {
    const e = v!.error;
    if (!e || !v!.hasAttribute('src')) return;
    // A decoder can stop one time, for example after the computer slept. Try the same way again.
    if (e.code === 3 && ready && failed !== plan) { failed = plan; start(n, now); } else trouble(e.code === 2 ? 'offline' : 'way');
  }

  function metadata() {
    if (at > 0 && Math.abs(v!.currentTime - at) > 1) v!.currentTime = at;
    v!.playbackRate = rate;
    ready = true; paused = v!.paused;
    ticks();
  }
  function ticks() {
    if (!ready || !v) return;
    // A file that is not complete is shorter than it tells.
    if (Number.isFinite(v.duration) && (!film || v.duration < length - 2)) length = v.duration;
    if (aim === undefined) now = v.currentTime;
    if (v.readyState > 2 && !v.seeking) good = v.currentTime;
    // Some browsers give no error, but play only the sound. Safari knows the size of the picture some time after the start.
    if (now > at + 3 && !v.videoWidth) return trouble('way');
    let e = 0;
    for (let i = 0; i < v.buffered.length; i++) if (v.buffered.start(i) <= now + 0.5) e = Math.max(e, v.buffered.end(i));
    ahead = e;
    if (!paused && Math.abs(now - last) > 10) save();
    try { navigator.mediaSession?.setPositionState({ duration: length, position: Math.min(now, length), playbackRate: rate }); } catch { /* the length is not known */ }
  }
  // Some browsers say that they can play a file, and then wait without an end. If nothing
  // arrives and no picture comes, use the next way.
  let stuck = 0, had = '';
  function watch() {
    if (!v || fail || v.readyState > 2 || n + 1 >= list.length || document.hidden || (plan?.how !== 'direct' && !covered(v))) { stuck = 0; return; }
    const is = [...Array(v.buffered.length).keys()].map((i) => v!.buffered.end(i)).join() + v.currentTime;
    stuck = is === had ? stuck + 1 : 0; had = is;
    if (stuck >= 8) trouble('way');
  }
  function save() {
    if (began && length) { last = now; keep(p, now, length); }
  }
  function ended() { done = true; quiet = false; now = length; save(); if (next) count = 8; }

  const toggle = () => { if (!v) return; if (!ready) want = v.autoplay = !want; else if (v.paused) { if (done) seek(0); void v.play().catch(() => {}); } else v.pause(); };
  function seek(t: number) {
    const to = Math.max(0, Math.min(length ? length - 0.1 : 0, t));
    done = false; count = 0; now = to;
    if (ready) v!.currentTime = to; else at = to;
  }
  function faster(d: number) {
    const i = RATES.findIndex((r) => r === rate);
    speedTo(RATES[Math.max(0, Math.min(RATES.length - 1, (i < 0 ? 3 : i) + d))]!);
    say(`Speed ${rate}×`);
  }
  function speedTo(r: number) { speed = rate = r; if (v) v.playbackRate = r; }
  const RATES = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];
  function loud(to: number) {
    volume = Math.max(0, Math.min(1, Math.round(to * 20) / 20)); muted = volume === 0;
    remember({ volume: volume || wish.volume, muted });
  }
  const mute = () => { muted = !muted; remember({ muted }); };
  $effect(() => { if (v) { v.volume = volume; v.muted = muted; } });

  // ---------- the other films of the folder ----------

  const films = $derived(app.items.filter((i) => !i[1] && kind(i) === 'video')), place = $derived(films.findIndex((i) => i[0] === name));
  const next = $derived(place >= 0 ? films[place + 1] : undefined), before = $derived(place > 0 ? films[place - 1] : undefined);
  let count = $state(0); // The seconds until the next film starts.
  $effect(() => {
    if (!count) return;
    const t = setTimeout(() => { if (count > 1) count--; else if (next) app.view(next[0], true); }, 1000);
    return () => clearTimeout(t);
  });

  // ---------- full screen ----------

  async function full() {
    if (document.fullscreenElement) return document.exitFullscreen();
    if (document.fullscreenEnabled) {
      await view().requestFullscreen({ navigationUI: 'hide' }).catch(() => {});
      if (touch && v!.videoWidth > v!.videoHeight) await (screen.orientation as ScreenOrientation & { lock?: (o: string) => Promise<void> }).lock?.('landscape').catch(() => {});
    } else (v as Phone).webkitEnterFullscreen?.(); // iPhone
  }
  const pip = () => (document.pictureInPictureElement ? document.exitPictureInPicture() : v!.requestPictureInPicture()).catch(() => {});
  const hasPip = 'pictureInPictureEnabled' in document && document.pictureInPictureEnabled;

  // ---------- subtitles ----------

  interface Choice { key: string; label: string; lang: string; url: string }
  const choices = $derived<Choice[]>([
    ...(film?.subs ?? []).map((t, i) => ({ key: 't' + t.i, label: label(t, i), lang: t.lang ?? '', url: subsURL(p, changed, t.i) })),
    ...beside(app.items, name).map((f) => ({ key: 'f' + f.name, label: `${f.label}, separate file`, lang: f.lang, url: rawURL(app.at(f.name)) })),
  ]);
  let sub = $state(''), busy = $state(''), words = $state.raw<{ text: string; slant: boolean }[]>([]), text: TextTrack | undefined, get: AbortController | undefined;
  async function pick(key: string) {
    const c = choices.find((x) => x.key === key);
    get?.abort();
    const a = (get = new AbortController());
    sub = key; busy = ''; words = [];
    for (const q of [...(text?.cues ?? [])]) text!.removeCue(q);
    if (!c) return;
    busy = key;
    try {
      const r = await fetch(c.url, { signal: a.signal });
      if (!r.ok) throw new Error();
      const l = cues(decode(await r.arrayBuffer()));
      if (a.signal.aborted) return;
      // The browser tells when a line starts and ends. On an iPhone, it also shows the line in full screen.
      if (!text) { text = v!.addTextTrack('subtitles', 'Koppu'); text.oncuechange = () => (words = [...(text!.activeCues ?? [])].map((q) => ({ text: (q as VTTCue).text, slant: q.id === 'i' }))); }
      text.mode = 'hidden';
      for (const q of l) { const w = new VTTCue(q.from, q.to, q.text); if (q.slant) w.id = 'i'; text.addCue(w); }
      if (!l.length) say('This file has no subtitles.');
    } catch { if (!a.signal.aborted) { sub = ''; say('Koppu cannot read these subtitles.'); } } finally { if (!a.signal.aborted) busy = ''; }
  }
  function subs(key: string) { void pick(key); remember({ subs: choices.find((c) => c.key === key)?.lang ?? '' }); }
  let old = '';
  function flip() {
    if (!choices.length) return say('This film has no subtitles.');
    if (sub) old = sub;
    const to = sub ? '' : old || choices[0]!.key;
    subs(to);
    say(to ? `Subtitles: ${choices.find((c) => c.key === to)!.label}` : 'Subtitles are off');
  }

  // ---------- the menu ----------

  type Panel = '' | 'main' | 'speed' | 'size' | 'sound' | 'subs' | 'keys';
  let panel = $state<Panel>('');
  async function menu(to: Panel) {
    panel = to; show();
    if (!to) return view().focus({ preventScroll: true });
    await tick();
    (sheet?.querySelector<HTMLElement>('[aria-pressed=true]') ?? sheet?.querySelector<HTMLElement>('button'))?.focus({ preventScroll: true });
  }
  const original = $derived(film ? plans(film, name, can(v!), audio)[0]!.how !== 'convert' : true);
  const sizes = $derived.by(() => {
    if (!film) return [];
    const top = Math.min(1080, side(film));
    return original ? [0, ...heights(film)] : [0, ...heights(film).filter((h) => h < top)];
  });
  const sizeName = (h: number) => (h ? `${h}p` : original ? `Original, ${film!.video.w} × ${film!.video.h}` : `${Math.min(1080, side(film!))}p`);
  const hows = $derived(plan?.how === 'convert' ? `The server converts the picture to ${plan.height}p for this browser.` : plan?.how === 'copy' ? 'The server changes the container of the film. The picture keeps its quality.' : 'The browser plays the file without a change.');
  function size(h: number) { height = h; remember({ height: h }); begin(now); void menu(''); }
  function sound(t: Track) { audio = t; remember({ sound: t.lang ?? '' }); begin(now); void menu(''); }

  // ---------- the controls hide while the film plays ----------

  let t: ReturnType<typeof setTimeout> | undefined;
  $effect(() => { if (paused) quiet = false; });
  function show() {
    quiet = false;
    clearTimeout(t);
    t = setTimeout(() => { if (!paused && !panel && !fail && aim === undefined) quiet = true; }, 2800);
  }
  let note = $state(''), again = $state(false), nt: ReturnType<typeof setTimeout> | undefined;
  function say(s: string, ms = 1100, withStart = false) { note = s; again = withStart; clearTimeout(nt); nt = setTimeout(() => (note = ''), ms); }

  // ---------- the line with the position ----------

  let aim = $state<number>(), tip = $state<number>(), shot = $state('');
  const spot = $derived(aim ?? tip), chapter = $derived((x: number) => film?.chapters.findLast((c) => c.at <= x)?.title ?? '');
  const part = (x: number) => (length ? Math.max(0, Math.min(1, x / length)) : 0);
  const timeAt = (e: PointerEvent) => { const r = line!.getBoundingClientRect(); return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * length; };
  const seen = new Set<string>();
  $effect(() => {
    if (spot === undefined || !film) return;
    const u = frameURL(p, changed, Math.min(spot, film.length - 1), film.length);
    if (seen.has(u)) { shot = u; return; }
    const i = new Image(), w = setTimeout(() => (i.src = u), 90);
    i.onload = () => { seen.add(u); shot = u; };
    return () => { clearTimeout(w); i.onload = null; i.src = ''; };
  });
  function grab(e: PointerEvent) { if (e.button || !length) return; line!.setPointerCapture(e.pointerId); aim = timeAt(e); show(); }
  function slide(e: PointerEvent) { if (aim !== undefined) { aim = timeAt(e); show(); } else if (e.pointerType === 'mouse') tip = timeAt(e); }
  function let_go() { if (aim === undefined) return; const to = aim; aim = undefined; tip = undefined; seek(to); show(); }

  // ---------- fingers ----------

  const pts = new Map<number, { x: number; y: number }>();
  let mode = $state<'' | 'fast' | 'seek' | 'pull' | 'pinch'>(''), from = $state({ x: 0, y: 0, d: 1, now: 0 }), hold: ReturnType<typeof setTimeout> | undefined, mouse = false, pull = $state(0);
  let tap = { t: 0, side: 0 }, later: ReturnType<typeof setTimeout> | undefined, skip = $state<{ side: number; s: number }>(), st: ReturnType<typeof setTimeout> | undefined;
  const gap = () => { const [a, b] = [...pts.values()]; return Math.hypot(a!.x - b!.x, a!.y - b!.y) || 1; };

  function down(e: PointerEvent) {
    mouse = e.pointerType === 'mouse';
    if (mouse || fail) return;
    box!.querySelector('.pane')!.setPointerCapture(e.pointerId);
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    clearTimeout(hold);
    if (pts.size === 2) { if (mode === 'fast') normal(); mode = 'pinch'; from.d = gap(); aim = undefined; pull = 0; return; }
    from = { x: e.clientX, y: e.clientY, d: 1, now };
    mode = '';
    hold = setTimeout(() => { if (!mode && !paused) { mode = 'fast'; v!.playbackRate = 2; navigator.vibrate?.(8); note = 'Speed 2×'; again = false; clearTimeout(nt); quiet = true; } }, 450);
  }
  function move(e: PointerEvent) {
    if (!pts.has(e.pointerId)) { if (e.pointerType === 'mouse') show(); return; }
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const dx = e.clientX - from.x, dy = e.clientY - from.y;
    if (mode === 'pinch') { if (pts.size === 2) { const r = gap() / from.d; if (r > 1.15 && !fill) zoom(true); if (r < 0.87 && fill) zoom(false); } return; }
    if (!mode && Math.hypot(dx, dy) > 12) {
      clearTimeout(hold);
      if (Math.abs(dx) > Math.abs(dy)) { if (length) mode = 'seek'; } else if (dy > 0) mode = 'pull';
    }
    // The width of the screen is two minutes of film. The line at the bottom is for longer jumps.
    if (mode === 'seek') aim = Math.max(0, Math.min(length, from.now + (dx / box!.clientWidth) * Math.min(length, 120)));
    if (mode === 'pull') pull = Math.max(0, dy);
  }
  function normal() { v!.playbackRate = rate; note = ''; }
  function zoom(b: boolean) { fill = b; say(b ? 'The picture fills the screen' : 'Complete picture'); }
  function up(e: PointerEvent) {
    if (!pts.delete(e.pointerId)) return;
    clearTimeout(hold);
    const m = mode, off = e.type === 'pointercancel';
    if (pts.size) return;
    mode = '';
    if (m === 'fast') return normal();
    if (m === 'seek') { const to = aim; aim = undefined; if (!off && to !== undefined) seek(to); return; }
    if (m === 'pull') { const far = pull > 110; pull = 0; if (far && !off) { if (document.fullscreenElement) void document.exitFullscreen(); else app.close(); } return; }
    if (m || off) return;
    const x = (e.clientX - box!.getBoundingClientRect().left) / box!.clientWidth, s = x < 0.36 ? -1 : x > 0.64 ? 1 : 0;
    const twice = s && tap.side === s && e.timeStamp - tap.t < (skip ? 700 : 300);
    tap = { t: e.timeStamp, side: s };
    clearTimeout(later);
    if (twice) { jump(s * 10); quiet = !paused; } else if (s && !panel) later = setTimeout(flap, 280); else flap();
  }
  function flap() { if (panel) void menu(''); else if (quiet) show(); else { clearTimeout(t); quiet = true; } }
  function jump(d: number) {
    if (!length) return;
    const s = Math.sign(d);
    skip = { side: s, s: (skip?.side === s ? skip.s : 0) + Math.abs(d) };
    clearTimeout(st); st = setTimeout(() => (skip = undefined), 700);
    seek(now + d);
  }
  function click() { if (!mouse || fail) return; if (panel) void menu(''); else { toggle(); show(); } }

  // ---------- keys ----------

  const KEYS: [string, string][] = [['Space or K', 'Play or pause'], ['← →', '5 seconds back or forward'], ['J L', '10 seconds back or forward'], ['↑ ↓', 'Volume'], ['M', 'Sound on or off'], ['F', 'Full screen'], ['C', 'Subtitles on or off'], ['< >', 'Speed'], [', .', 'One picture back or forward, in a pause'], ['0 to 9', 'Go to a part of the film'], ['Shift N, Shift P', 'Next or previous film']];
  const frame = (d: number) => { if (v!.paused) seek(v!.currentTime + d / 25); };
  function key(e: KeyboardEvent) {
    if (app.menu || app.finding || fail || e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === 'Escape' && panel) { e.preventDefault(); e.stopImmediatePropagation(); void menu(''); return; }
    const el = e.target as Element;
    if (el.matches('input') || (panel && /^(Arrow|Tab)/.test(e.key))) return walk(e);
    if ((e.key === ' ' || e.key === 'Enter') && el.matches('button:focus-visible,a:focus-visible')) return;
    const num = /^\d$/.test(e.key) ? Number(e.key) : -1;
    const f = num >= 0 ? () => seek((length * num) / 10) : ({
      ' ': toggle, k: toggle, ArrowLeft: () => jump(-5), ArrowRight: () => jump(5), j: () => jump(-10), l: () => jump(10), f: full, m: () => { mute(); say(muted ? 'Sound is off' : `Volume ${Math.round(volume * 100)}%`); },
      ArrowUp: () => { loud(volume + 0.1); say(`Volume ${Math.round(volume * 100)}%`); }, ArrowDown: () => { loud(volume - 0.1); say(`Volume ${Math.round(volume * 100)}%`); },
      c: flip, '<': () => faster(-1), '>': () => faster(1), ',': () => frame(-1), '.': () => frame(1), '?': () => void menu(panel === 'keys' ? '' : 'keys'),
      N: () => next && app.view(next[0], true), P: () => before && app.view(before[0], true),
    } as Record<string, () => unknown>)[e.key.length === 1 && !e.shiftKey ? e.key.toLowerCase() : e.key];
    if (f) { e.preventDefault(); f(); show(); }
  }
  function walk(e: KeyboardEvent) {
    const d = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!panel || !d) return;
    e.preventDefault();
    const b = [...sheet!.querySelectorAll('button')];
    b[(b.indexOf(document.activeElement as HTMLButtonElement) + d + b.length) % b.length]?.focus();
  }

  onMount(() => {
    const c = new AbortController(), el = v!, o = { signal: c.signal };
    void open(c);
    show();
    const w = setInterval(watch, 1000);
    addEventListener('pagehide', () => { save(); if (id) stop(id); }, o);
    document.addEventListener('visibilitychange', () => document.hidden && save(), o);
    document.addEventListener('fullscreenchange', () => (big = !!document.fullscreenElement), o);
    big = !!document.fullscreenElement;
    // The iPhone shows its own player in full screen. It must also show the subtitles.
    el.addEventListener('webkitbeginfullscreen', () => { if (text) text.mode = 'showing'; }, o);
    el.addEventListener('webkitendfullscreen', () => { if (text) text.mode = 'hidden'; }, o);
    const m = navigator.mediaSession, acts: [MediaSessionAction, MediaSessionActionHandler | null][] = [['play', () => void el.play()], ['pause', () => el.pause()], ['seekbackward', (d) => seek(now - (d.seekOffset ?? 10))], ['seekforward', (d) => seek(now + (d.seekOffset ?? 10))], ['seekto', (d) => seek(d.seekTime ?? now)],
      ['previoustrack', before ? () => before && app.view(before[0], true) : null], ['nexttrack', next ? () => next && app.view(next[0], true) : null]];
    const set = (on: boolean) => acts.forEach(([a, f]) => { try { m?.setActionHandler(a, on ? f : null); } catch { /* this browser does not know the action */ } });
    if (m) m.metadata = new MediaMetadata({ title: name, artist: base(parent(p)) || 'Koppu', artwork: app.me?.videoThumbs ? [{ src: thumbURL(p, changed) }] : [] });
    set(true);
    return () => {
      save(); c.abort(); get?.abort();
      clearInterval(w); [t, nt, st, hold, later].forEach(clearTimeout);
      v = el; drop();
      set(false); if (m) m.metadata = null;
    };
  });
</script>

<svelte:window onkeydowncapture={key} />
{#snippet row(to: Panel, title: string, value: string)}
  <button class="opt" onclick={() => menu(to)}><span>{title}</span><small>{value}</small><Icon n="next" /></button>
{/snippet}
{#snippet opt(on: boolean, title: string, run: () => void, loading = false)}
  <button class="opt" aria-pressed={on} onclick={run}><i class="tick">{#if loading}<b class="turn"></b>{:else if on}<Icon n="check" />{/if}</i><span>{title}</span></button>
{/snippet}

<div class="cinema" class:quiet class:touch class:fill bind:this={box} role="presentation">
  <div class="pane" role="presentation" onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} ontouchend={(e) => e.preventDefault() /* If not, the same tap also presses the button that appears here. */} onclick={click} ondblclick={() => mouse && !fail && full()} style:transform={pull ? `translateY(${pull / 2}px) scale(${1 - Math.min(pull, 300) / 2000})` : undefined}>
    <!-- svelte-ignore a11y_media_has_caption -->
    <video bind:this={v} hidden={!!fail} poster={!began && app.me?.videoThumbs ? thumbURL(p, changed, 1600) : undefined} playsinline preload="auto"
      onplay={() => { paused = false; want = true; document.querySelector<HTMLAudioElement>('.player audio')?.pause(); show(); }} onpause={() => { paused = true; if (ready) { want = false; quiet = false; save(); } }} onended={ended}
      onloadedmetadata={metadata} onloadeddata={() => { if (plan?.how === 'direct' && !v!.videoWidth) trouble('way'); }} ontimeupdate={ticks} onprogress={ticks} ondurationchange={ticks}
      onplaying={() => { wait = false; began = shown = true; }} oncanplay={() => (wait = false)} onwaiting={() => (wait = true)} onseeking={() => (wait = true)} onseeked={() => { wait = false; shown = true; }}
      onerror={broken}></video>
    <canvas bind:this={canvas} hidden={!began || shown || !!fail}></canvas>
  </div>

  {#if fail}
    <div class="say">
      {#if fail === 'way'}
        <p>Your browser cannot play this {ext(name).toUpperCase()} file{film && !film.convert ? ', and this server does not convert videos' : ''}. Download it, and open it in a video app.</p><a class="btn" href={rawURL(p, true)} download>Download</a>
      {:else}
        <p>{fail === 'busy' ? 'The server converts too many videos now. Try again in some minutes.' : 'Koppu cannot reach the server. Check your connection.'}</p>
        <button class="btn" onclick={() => { fail = undefined; if (film || !tools) begin(at); else void open(new AbortController()); }}>Try again</button>
      {/if}
    </div>
  {:else}
    {#if words.length}<div class="words">{#each words as w}<p class:slant={w.slant}><span>{w.text}</span></p>{/each}</div>{/if}
    {#if wait && !done && !(began && paused && ready)}<span class="wait" role="status" aria-label="Loading"></span>{/if}
    {#if skip}<div class="skip" class:right={skip.side > 0}><Icon n={skip.side > 0 ? 'f10' : 'b10'} /><b>{skip.s} seconds</b></div>{/if}
    <div class="flash" class:show={!!note || (aim !== undefined && mode === 'seek')} role="status">
      {#if aim !== undefined && mode === 'seek'}
        {#if shot}<img src={shot} alt="" />{/if}<b>{time(aim)}</b><small>{aim < from.now ? '−' : '+'}{time(Math.abs(aim - from.now))}</small>
      {:else if note}<span>{note}</span>{#if again}<button onclick={() => { seek(0); note = ''; }}>Start again</button>{/if}{/if}
    </div>

    {#if done}
      <div class="after">
        {#if next}
          <p>{count ? `The next film starts in ${count} s` : 'Next film'}</p><b>{next[0]}</b>
          <div><button class="btn go" onclick={() => app.view(next[0], true)}><Icon n="play" />Play</button>{#if count}<button class="btn" onclick={() => (count = 0)}>Cancel</button>{:else}<button class="btn" onclick={toggle}>Play again</button>{/if}</div>
        {:else}<div><button class="btn go" onclick={toggle}><Icon n="undo" />Play again</button></div>{/if}
      </div>
    {/if}

    <!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
    <div class="ctl" inert={quiet} onclick={(e) => { if (e.detail && !panel) view().focus({ preventScroll: true }); }}>
      {#if touch && !done}
        <div class="mid">
          <button aria-label="Back 10 seconds" onclick={() => { jump(-10); show(); }}><Icon n="b10" /><small>10</small></button>
          <button class="play" aria-label={paused ? 'Play' : 'Pause'} onclick={toggle}><Icon n={paused ? 'play' : 'pause'} /></button>
          <button aria-label="Forward 10 seconds" onclick={() => { jump(10); show(); }}><Icon n="f10" /><small>10</small></button>
        </div>
      {/if}
      <div class="low">
        <div class="line" class:held={aim !== undefined} bind:this={line} role="slider" tabindex="0" aria-label="Position" aria-valuemin="0" aria-valuemax={Math.round(length)} aria-valuenow={Math.round(aim ?? now)} aria-valuetext="{time(aim ?? now)} of {time(length)}"
          onpointerdown={grab} onpointermove={slide} onpointerup={let_go} onpointercancel={() => (aim = tip = undefined)} onpointerleave={() => (tip = undefined)}>
          <div class="track"><i class="load" style:transform="scaleX({part(ahead)})"></i>{#if tip !== undefined}<i class="look" style:transform="scaleX({part(tip)})"></i>{/if}<i class="past" style:transform="scaleX({part(aim ?? now)})"></i>
            {#each film?.chapters ?? [] as c}{#if c.at > 1}<u class:by={c.at < (aim ?? now)} style:left="{part(c.at) * 100}%"></u>{/if}{/each}</div>
          <i class="knob" style:left="{part(aim ?? now) * 100}%"></i>
          {#if spot !== undefined && mode !== 'seek'}
            <div class="tip" style:left="clamp(84px, {part(spot) * 100}%, 100% - 84px)">{#if shot}<img src={shot} alt="" />{/if}<b>{time(spot)}</b>{#if chapter(spot)}<small>{chapter(spot)}</small>{/if}</div>
          {/if}
        </div>
        <div class="btns">
          {#if !touch}
            <button class="ib play" aria-label={paused ? 'Play' : 'Pause'} onclick={toggle}><Icon n={paused ? 'play' : 'pause'} /></button>
            <button class="ib" aria-label="Back 10 seconds" onclick={() => jump(-10)}><Icon n="b10" /></button>
            <button class="ib" aria-label="Forward 10 seconds" onclick={() => jump(10)}><Icon n="f10" /></button>
          {/if}
          {#if next}<button class="ib" aria-label="Next film" title={next[0]} onclick={() => app.view(next[0], true)}><Icon n="skip" /></button>{/if}
          {#if !touch}
            <div class="vol"><button class="ib" aria-label={muted ? 'Sound on' : 'Sound off'} onclick={mute}><Icon n={muted ? 'mute' : 'loud'} /></button>
              <input type="range" min="0" max="1" step="0.05" value={muted ? 0 : volume} aria-label="Volume" style:--at="{(muted ? 0 : volume) * 100}%" oninput={(e) => loud(Number(e.currentTarget.value))} onpointerup={() => view().focus({ preventScroll: true })} /></div>
          {/if}
          <span class="time">{time(aim ?? now)} <small>/ {time(length)}</small></span>
          <span class="chapter">{chapter(now)}</span>
          {#if choices.length}<button class="ib" class:on={!!sub} aria-label="Subtitles" onclick={() => menu(panel === 'subs' ? '' : 'subs')}><Icon n="cc" /></button>{/if}
          <button class="ib" aria-label="Settings" aria-expanded={!!panel} onclick={() => menu(panel ? '' : 'main')}><Icon n="gear" /></button>
          {#if hasPip && !touch}<button class="ib" aria-label="Small window" onclick={pip}><Icon n="pip" /></button>{/if}
          <button class="ib" aria-label={big ? 'Leave full screen' : 'Full screen'} onclick={full}><Icon n={big ? 'small' : 'full'} /></button>
        </div>
      </div>
    </div>

    {#if panel}
      {#if touch}<button class="shade" tabindex="-1" aria-label="Close the settings" onclick={() => menu('')}></button>{/if}
      <div class="panel" bind:this={sheet} role="group" aria-label="Settings">
        {#if panel !== 'main'}<button class="opt head" onclick={() => menu('main')}><Icon n="back" /><span>{{ speed: 'Speed', size: 'Quality', sound: 'Sound', subs: 'Subtitles', keys: 'Keys' }[panel]}</span></button>{/if}
        {#if panel === 'main'}
          {@render row('speed', 'Speed', rate === 1 ? 'Normal' : `${rate}×`)}
          {#if sizes.length > 1}{@render row('size', 'Quality', height ? `${height}p` : original ? 'Original' : sizeName(0))}{/if}
          {#if film && film.audio.length > 1 && audio}{@render row('sound', 'Sound', label(audio, film.audio.indexOf(audio)))}{/if}
          {#if choices.length}{@render row('subs', 'Subtitles', choices.find((c) => c.key === sub)?.label ?? 'Off')}{/if}
          <button class="opt" onclick={() => { zoom(!fill); void menu(''); }}><span>{fill ? 'Show the complete picture' : 'Fill the screen'}</span><Icon n="wide" /></button>
          {#if !touch}{@render row('keys', 'Keys', '?')}{/if}
        {:else if panel === 'speed'}
          {#each RATES as r}{@render opt(r === rate, r === 1 ? 'Normal' : `${r}×`, () => { speedTo(r); void menu(''); })}{/each}
        {:else if panel === 'size'}
          {#each sizes as h}{@render opt(h === height, sizeName(h), () => size(h))}{/each}
          <p>{hows}</p>
        {:else if panel === 'sound'}
          {#each film!.audio as a, i}{@render opt(a === audio, label(a, i), () => sound(a))}{/each}
        {:else if panel === 'subs'}
          {@render opt(!sub, 'Off', () => { subs(''); void menu(''); })}
          {#each choices as c}{@render opt(c.key === sub, c.label, () => subs(c.key), busy === c.key)}{/each}
        {:else}
          <dl>{#each KEYS as [k, w]}<dt>{k}</dt><dd>{w}</dd>{/each}</dl>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .cinema { grid-area: 1 / 1 / -1 / -1; position: relative; overflow: hidden; background: #000; min-height: 0; --low: calc(12px + env(safe-area-inset-bottom)); --edge: max(16px, env(safe-area-inset-left), env(safe-area-inset-right)); user-select: none; -webkit-user-select: none; -webkit-touch-callout: none; }
  .cinema.quiet { cursor: none; }
  .pane { position: absolute; inset: 0; touch-action: none; }
  video, canvas { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: contain; display: block; }
  video[hidden], canvas[hidden] { display: none; }
  .fill video, .fill canvas { object-fit: cover; }
  .say { position: absolute; inset: 0; margin: auto; height: fit-content; }

  .ctl { position: absolute; inset: 0; pointer-events: none; transition: opacity 0.18s; background: linear-gradient(transparent 55%, rgb(0 0 0 / 0.78)); }
  .touch .ctl { background: linear-gradient(transparent 60%, rgb(0 0 0 / 0.7)), rgb(0 0 0 / 0.3); }
  .quiet .ctl { opacity: 0; }
  .ctl > * { pointer-events: auto; }
  .quiet .ctl > * { pointer-events: none; }

  .mid { position: absolute; inset: 0; margin: auto; width: min(300px, 84%); height: 76px; display: flex; align-items: center; justify-content: space-between; }
  .mid button { width: 60px; height: 60px; border-radius: 50%; display: grid; place-items: center; color: #fff; }
  .mid button > :global(*) { grid-area: 1 / 1; }
  .mid small { font-size: 11px; font-weight: 700; text-shadow: 0 1px 3px rgb(0 0 0 / 0.6); }
  .mid button :global(svg) { width: 42px; height: 42px; stroke-width: 1.4; filter: drop-shadow(0 1px 3px rgb(0 0 0 / 0.6)); }
  .mid .play { width: 76px; height: 76px; background: var(--cord); color: #2d1f00; }
  .mid .play :global(svg) { width: 36px; height: 36px; fill: currentColor; filter: none; }
  .mid button:active { transform: scale(0.94); }

  .low { position: absolute; left: 0; right: 0; bottom: 0; padding: 0 var(--edge) var(--low); }
  .btns { display: flex; align-items: center; gap: 2px; margin: 0 -10px; }
  .btns .play :global(svg) { fill: currentColor; width: 26px; height: 26px; }
  .btns .ib { color: #fff; flex: none; }
  .btns .ib.on { color: var(--cord); }
  .time { padding: 0 10px; white-space: nowrap; font-weight: 600; }
  .time small { font-size: inherit; font-weight: 500; color: rgb(255 255 255 / 0.72); }
  .chapter { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: rgb(255 255 255 / 0.72); }
  .vol { display: flex; align-items: center; }
  .vol input { -webkit-appearance: none; appearance: none; width: 84px; height: 24px; background: none; cursor: pointer; margin: 0 6px 0 2px; }
  .vol input::-webkit-slider-runnable-track { height: 4px; border-radius: 2px; background: linear-gradient(90deg, #fff var(--at), rgb(255 255 255 / 0.3) var(--at)); }
  .vol input::-moz-range-track { height: 4px; border-radius: 2px; background: linear-gradient(90deg, #fff var(--at), rgb(255 255 255 / 0.3) var(--at)); }
  .vol input::-webkit-slider-thumb { -webkit-appearance: none; width: 12px; height: 12px; margin-top: -4px; border-radius: 50%; background: #fff; }
  .vol input::-moz-range-thumb { width: 12px; height: 12px; border: 0; border-radius: 50%; background: #fff; }

  /* The cord of the file list is also the line of the film. A chapter is a hole. */
  .line { position: relative; height: 28px; cursor: pointer; touch-action: none; outline-offset: 0; }
  .touch .line { height: 44px; }
  .track { position: absolute; left: 0; right: 0; top: 50%; height: 4px; margin-top: -2px; border-radius: 3px; background: rgb(255 255 255 / 0.24); transition: height 0.12s, margin 0.12s; }
  .line:hover .track, .line.held .track { height: 6px; margin-top: -3px; }
  .track i { position: absolute; inset: 0; border-radius: inherit; transform-origin: 0 0; }
  .load { background: rgb(255 255 255 / 0.3); }
  .look { background: rgb(255 255 255 / 0.3); }
  .past { background: var(--cord); }
  .track u { position: absolute; top: 50%; width: 8px; height: 8px; margin: -4px 0 0 -4px; border-radius: 50%; background: #16211c; box-shadow: 0 0 0 1.5px rgb(255 255 255 / 0.6); }
  .track u.by { box-shadow: 0 0 0 1.5px var(--cord); }
  .knob { position: absolute; top: 50%; width: 14px; height: 14px; margin: -7px 0 0 -7px; border-radius: 50%; background: var(--cord); box-shadow: 0 0 0 1.5px #5f3f00; transition: transform 0.12s; pointer-events: none; }
  .line.held .knob { transform: scale(1.5); }
  .tip { position: absolute; bottom: 100%; transform: translateX(-50%); display: grid; justify-items: center; pointer-events: none; text-shadow: 0 1px 4px #000; white-space: nowrap; }
  .tip img { width: 168px; max-height: 190px; object-fit: contain; border-radius: 8px; box-shadow: 0 0 0 2px #fff, 0 6px 24px rgb(0 0 0 / 0.5); margin-bottom: 4px; background: #000; }
  .tip small { max-width: 240px; overflow: hidden; text-overflow: ellipsis; }

  .words { position: absolute; left: 5%; right: 5%; bottom: calc(5% + env(safe-area-inset-bottom)); display: grid; gap: 4px; justify-items: center; text-align: center; pointer-events: none; z-index: 1; transition: transform 0.18s; font-size: clamp(18px, 2.5vmax, 44px); line-height: 1.3; font-weight: 500; }
  .cinema:not(.quiet) .words { transform: translateY(calc(-74px + 3dvh)); }
  .words p { white-space: pre-line; text-wrap: balance; }
  .words span { background: rgb(0 0 0 / 0.62); color: #fff; padding: 0.06em 0.36em 0.1em; border-radius: 0.2em; -webkit-box-decoration-break: clone; box-decoration-break: clone; }
  .slant { font-style: italic; }

  .wait { position: absolute; inset: 0; margin: auto; width: 96px; height: 96px; pointer-events: none; opacity: 0; animation: appear 0.2s 0.35s forwards; }
  .wait::after, .turn { content: ''; display: block; width: 100%; height: 100%; border-radius: 50%; border: 4px solid rgb(255 255 255 / 0.2); border-top-color: var(--cord); animation: turn 0.9s linear infinite; }
  .turn { width: 18px; height: 18px; border-width: 2.5px; }
  .cinema:not(.touch) .wait { width: 56px; height: 56px; }
  @keyframes appear { to { opacity: 1; } }
  @keyframes turn { to { transform: rotate(1turn); } }

  .skip { position: absolute; top: 0; bottom: 0; left: 0; width: 34%; display: grid; place-content: center; justify-items: center; gap: 4px; color: #fff; pointer-events: none; background: rgb(255 255 255 / 0.1); border-radius: 0 50% 50% 0 / 0 100% 100% 0; }
  .skip.right { left: auto; right: 0; border-radius: 50% 0 0 50% / 100% 0 0 100%; }
  .skip :global(svg) { width: 32px; height: 32px; }
  .flash { position: absolute; left: 0; right: 0; top: calc(64px + env(safe-area-inset-top)); margin: auto; width: fit-content; max-width: 90%; display: flex; flex-wrap: wrap; justify-content: center; align-items: center; gap: 4px 10px; border-radius: 20px; color: #fff; font-weight: 600; pointer-events: none; z-index: 1; }
  .flash.show { background: rgb(6 18 13 / 0.82); }
  .flash > span { padding: 7px 14px; }
  .flash > b { padding: 6px 0 6px 14px; }
  .flash > small { padding: 6px 14px 6px 0; color: rgb(255 255 255 / 0.75); font-size: 15px; }
  .flash img { flex: 0 0 100%; width: 190px; max-height: 190px; object-fit: contain; border-radius: 14px 14px 0 0; }
  .flash button { pointer-events: auto; color: var(--cord); font-weight: 700; height: 40px; padding: 0 14px 0 0; }

  .after { position: absolute; inset: 0; margin: auto; width: min(420px, 88%); height: fit-content; display: grid; gap: 6px; justify-items: center; text-align: center; color: #fff; z-index: 1; }
  .after p { color: rgb(255 255 255 / 0.75); }
  .after b { font-size: 19px; font-weight: 600; overflow-wrap: anywhere; }
  .after div { display: flex; gap: 10px; margin-top: 10px; }
  .after .btn { background: rgb(255 255 255 / 0.16); color: #fff; }
  .after .btn.go { background: var(--cord); color: #2d1f00; }
  .after .go :global(svg) { width: 20px; height: 20px; }

  .shade { position: absolute; inset: 0; background: rgb(0 0 0 / 0.45); z-index: 2; }
  .panel { position: absolute; z-index: 3; right: 16px; bottom: 92px; width: 320px; max-height: min(460px, calc(100% - 170px)); overflow: auto; background: #14271f; color: #eef5f1; border-radius: 16px; padding: 6px; box-shadow: 0 12px 40px rgb(0 0 0 / 0.5); scrollbar-width: thin; scrollbar-color: #3d5a4d transparent; }
  .touch .panel { left: 8px; right: 8px; bottom: calc(8px + env(safe-area-inset-bottom)); width: auto; max-width: 460px; margin: auto; max-height: calc(100% - 24px); border-radius: 20px; padding: 8px; }
  .opt { width: 100%; min-height: 44px; display: flex; align-items: center; gap: 12px; padding: 6px 12px; border-radius: 11px; text-align: left; font-weight: 500; }
  .touch .opt { min-height: 50px; }
  @media (hover: hover) { .opt:hover { background: rgb(255 255 255 / 0.08); } }
  .opt span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .opt small { color: #a9bfb4; font-size: 15px; max-width: 55%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .opt :global(svg) { width: 20px; height: 20px; color: #a9bfb4; }
  .opt.head { font-weight: 600; }
  .tick { width: 20px; height: 20px; flex: none; display: grid; place-items: center; }
  .tick :global(svg) { color: var(--cord); }
  .panel p { padding: 8px 12px 10px; color: #a9bfb4; font-size: 15px; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: 8px 16px; padding: 6px 12px 12px; font-size: 15px; }
  dt { font-weight: 600; }
  dd { margin: 0; color: #a9bfb4; }
  @media (max-width: 480px) { .chapter { visibility: hidden; } }
  @media (max-height: 480px) { .touch .line { height: 34px; } .flash { top: 12px; } }
</style>
