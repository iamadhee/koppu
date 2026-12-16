// How a film plays. This file has no user interface, so the tests can use it directly.
import { API, link, type Item } from './api';
import { ext } from './format';

export interface Track { i: number; codec: string; type?: string; lang?: string; title?: string; default?: boolean; forced?: boolean; w?: number; h?: number; hdr?: boolean; channels?: number }
export interface Film {
  length: number; format: string; video: Track; audio: Track[]; subs: Track[]; chapters: { at: number; title: string }[];
  /** The server can change the picture. */
  convert: boolean;
  /** The place where the user stopped. */
  at: number;
}

/** One way to play a film. "direct" is the file. "copy" puts it in a different container without a loss of quality. */
export type Plan = { how: 'direct' } | { how: 'copy'; audio: number; same: boolean } | { how: 'convert'; audio: number; same: boolean; height: number };

/** What the browser can play. */
export interface Can { file(type: string): boolean; part(type: string): boolean; apple: boolean }

export const side = (f: Film) => Math.min(f.video.w ?? 0, f.video.h ?? 0);
/** The heights that the user can select. A larger picture than the film has no use. */
export const heights = (f: Film) => (f.convert ? [1080, 720, 480, 360].filter((h) => h < side(f) * 0.95) : []);

/** The browser plays the first sound track, or the track with a mark. */
export const usual = (f: Film) => f.audio.find((a) => a.default) ?? f.audio[0];

/** All ways to play a film, with the best one first. The player uses the next way if one does not work. */
export function plans(f: Film | undefined, name: string, can: Can, audio?: Track, height = 0): Plan[] {
  if (!f) return [{ how: 'direct' }];
  const v = f.video, a = audio ?? usual(f), out: Plan[] = [];
  const i = a ? a.i : -1;
  const types = (c: string) => `${c}; codecs="${[v.type, a?.type].filter(Boolean).join(', ')}"`;
  const same = !!a?.type && (can.apple ? ['aac', 'ac3', 'eac3'] : ['aac', 'ac3', 'eac3', 'opus', 'flac']).includes(a.codec) && can.part(`video/mp4; codecs="${a.type}"`);
  if (!height) {
    const box = { mp4: 'video/mp4', mkv: ext(name) === 'webm' ? 'video/webm' : 'video/x-matroska' }[f.format];
    if (box && v.type && (!a || (a.type && a === usual(f))) && can.file(types(box))) out.push({ how: 'direct' });
    if (v.type && (can.apple ? ['h264', 'hevc', 'av1'] : ['h264', 'hevc', 'av1', 'vp9']).includes(v.codec) && can.part(`video/mp4; codecs="${v.type}"`)) out.push({ how: 'copy', audio: i, same });
  }
  if (f.convert) out.push({ how: 'convert', audio: i, same, height: height || Math.max(144, Math.min(1080, side(f))) });
  // The browser possibly knows more than it tells.
  return out.length ? out : [{ how: 'direct' }];
}

/** The name of the film that the server sends in parts. */
export function partType(f: Film, p: Exclude<Plan, { how: 'direct' }>): string {
  const a = f.audio.find((x) => x.i === p.audio);
  return `video/mp4; codecs="${[p.how === 'convert' ? 'avc1.640033' : f.video.type, a && (p.same ? a.type : 'mp4a.40.2')].filter(Boolean).join(', ')}"`;
}

const q = (o: Record<string, string | number>) => new URLSearchParams(Object.entries(o).map(([k, v]) => [k, String(v)])).toString();
export const listURL = (p: string, s: Exclude<Plan, { how: 'direct' }>, id: string, at: number) =>
  `${API}/video/list?` + q({ p, id, a: s.audio, t: at.toFixed(1), ...(s.how === 'convert' ? { h: s.height } : {}), ...(s.same ? { c: 1 } : {}) });
export const subsURL = (p: string, v: number, i: number) => `${API}/video/subs?` + q({ p, i, v });
/** The server has one picture for some seconds of film. The same address lets the browser use its copy. */
export const frameURL = (p: string, v: number, t: number, length: number) => { const s = length < 600 ? 2 : 10; return `${API}/video/frame?` + q({ p, t: Math.floor(t / s) * s, v }); };

export async function getFilm(p: string, signal: AbortSignal): Promise<Film> {
  const r = await fetch(`${API}/video?` + q({ p }), { signal });
  if (!r.ok) throw new Error(((await r.json().catch(() => ({}))) as { code?: string }).code ?? 'server');
  return r.json() as Promise<Film>;
}
export const stop = (id: string) => void fetch(`${API}/video/stop?id=${id}`, { method: 'POST', keepalive: true }).catch(() => {});

// A visitor with a link has no account, so the place stays on the device.
const KEY = 'koppu.places', mine = (p: string) => link + p;
const places = (): [string, number][] => { try { return JSON.parse(localStorage.getItem(KEY) ?? '[]') as [string, number][]; } catch { return []; } };
export const placeOf = (p: string, f: Film) => (link ? places().find((x) => x[0] === mine(p))?.[1] ?? 0 : f.at);
export function keep(path: string, at: number, length: number) {
  if (!link) { void fetch('/api/video/place', { method: 'POST', keepalive: true, body: JSON.stringify({ path, at, length }) }).catch(() => {}); return; }
  const l = places().filter((x) => x[0] !== mine(path));
  if (length >= 180 && at >= 15 && at <= length - Math.max(15, length * 0.03)) l.unshift([mine(path), Math.round(at)]);
  try { localStorage.setItem(KEY, JSON.stringify(l.slice(0, 100))); } catch { /* private mode */ }
}

// ---------- names of the tracks ----------

// Films often have the older three-letter codes of some languages.
const OLD: Record<string, string> = { ger: 'de', fre: 'fr', chi: 'zh', dut: 'nl', gre: 'el', per: 'fa', rum: 'ro', slo: 'sk', cze: 'cs', ice: 'is', may: 'ms', mac: 'mk', baq: 'eu', arm: 'hy', geo: 'ka', alb: 'sq', bur: 'my', wel: 'cy', tib: 'bo' };
const names = new Intl.DisplayNames('en', { type: 'language', fallback: 'none' });
export function language(code = ''): string {
  const c = code.toLowerCase();
  try { return (c && names.of(OLD[c] ?? c)) || ''; } catch { return ''; }
}
export function label(t: Track, n: number): string {
  const l = language(t.lang), ch = t.channels ? (t.channels > 2 ? `${t.channels - 1}.1` : t.channels === 2 ? 'Stereo' : 'Mono') : '';
  const title = t.title && t.title.toLowerCase() !== l.toLowerCase() ? t.title : '';
  return [[l || (title ? '' : `Track ${n + 1}`), title].filter(Boolean).join(', '), ch].filter(Boolean).join(', ') + (t.forced ? ' (forced)' : '');
}

// ---------- subtitles ----------

export interface Cue { from: number; to: number; text: string; slant: boolean }
/** Subtitle files with the name of the film: "Film.srt", or "Film.en.srt". */
export function beside(items: Item[], name: string): { name: string; label: string; lang: string }[] {
  const b = name.slice(0, name.length - ext(name).length - 1).toLowerCase();
  return items.filter((i) => !i[1] && ['srt', 'vtt'].includes(ext(i[0])) && i[2] < 10e6).flatMap((i) => {
    const n = i[0].slice(0, -4);
    if (n.toLowerCase() !== b && !n.toLowerCase().startsWith(b + '.')) return [];
    const rest = n.slice(b.length + 1), lang = rest.split('.').find((x) => /^[a-z]{2,3}(-\w+)?$/i.test(x) && language(x)) ?? '';
    return [{ name: i[0], label: language(lang) || rest || 'Subtitle file', lang }];
  });
}
const at = (h: string | undefined, m: string, s: string, ms: string) => Number(h ?? 0) * 3600 + Number(m) * 60 + Number(s) + Number(ms.padEnd(3, '0')) / 1000;
const CHARS: Record<string, string> = { amp: '&', lt: '<', gt: '>', nbsp: ' ', lrm: '‎', rlm: '‏', quot: '"' };
/** Reads WebVTT and SRT. The text goes on the screen as text, so a file cannot add HTML. */
export function cues(s: string): Cue[] {
  const out: Cue[] = [];
  for (const b of s.replace(/^﻿/, '').replace(/\r\n?/g, '\n').split(/\n[ \t]*\n/)) {
    const l = b.split('\n'), n = l.findIndex((x) => x.includes('-->'));
    if (n < 0) continue;
    const m = /(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{1,3})\s*-->\s*(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{1,3})/.exec(l[n]!);
    if (!m) continue;
    const raw = l.slice(n + 1).join('\n').trim();
    const text = raw.replace(/<[^>]*>|\{\\[^}]*\}/g, '').replace(/&(\w+);/g, (a, k: string) => CHARS[k] ?? a).trim();
    const from = at(m[1], m[2]!, m[3]!, m[4]!), to = at(m[5], m[6]!, m[7]!, m[8]!);
    if (text && to > from) out.push({ from, to, text, slant: /^<i>[^]*<\/i>$/i.test(raw) });
  }
  return out;
}
/** Old subtitle files are not in UTF-8. */
export function decode(b: ArrayBuffer): string {
  const u = new Uint8Array(b);
  if ((u[0] === 0xff && u[1] === 0xfe) || (u[0] === 0xfe && u[1] === 0xff)) return new TextDecoder(u[0] === 0xff ? 'utf-16le' : 'utf-16be').decode(b);
  try { return new TextDecoder('utf-8', { fatal: true }).decode(b); } catch { return new TextDecoder('windows-1252').decode(b); }
}

// ---------- a choice that stays on the device ----------

export interface Wish { volume: number; muted: boolean; sound: string; subs: string; height: number }
export const wish: Wish = { volume: 1, muted: false, sound: '', subs: '', height: 0 };
try { Object.assign(wish, JSON.parse(localStorage.getItem('koppu.film') ?? '{}')); } catch { /* no storage, or a test */ }
export function remember(w: Partial<Wish>) {
  Object.assign(wish, w);
  try { localStorage.setItem('koppu.film', JSON.stringify(wish)); } catch { /* private mode */ }
}
