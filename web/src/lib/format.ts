import type { Item } from './api';

export function size(n: number): string {
  if (n < 1000) return `${Math.round(n)} B`;
  for (const [u, f] of [['KB', 1e3], ['MB', 1e6], ['GB', 1e9], ['TB', 1e12]] as const) {
    const v = n / f;
    if (v < 999.5 || u === 'TB') return `${v < 9.95 && u !== 'KB' ? v.toFixed(1) : Math.round(v)} ${u}`;
  }
  return '';
}

export const many = (n: number, w: string) => `${n.toLocaleString('en')} ${w}${n === 1 ? '' : 's'}`;

const day = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' });
const year = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
const full = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

export function date(sec: number, now = new Date()): string {
  const d = new Date(sec * 1000);
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  if (d.getTime() >= start && d.getTime() < start + 864e5) return 'Today';
  if (d.getTime() >= start - 864e5 && d.getTime() < start) return 'Yesterday';
  return (d.getFullYear() === now.getFullYear() ? day : year).format(d);
}
/** The day, also for a time that is not in the past. */
export const dayOf = (sec: number) => year.format(new Date(sec * 1000));
export const dateTime = (sec: number) => full.format(new Date(sec * 1000));

export function time(s: number): string {
  if (!Number.isFinite(s)) return '0:00';
  const t = Math.max(0, Math.floor(s)), h = Math.floor(t / 3600), m = Math.floor(t / 60) % 60;
  return (h ? `${h}:${String(m).padStart(2, '0')}` : `${m}`) + ':' + String(t % 60).padStart(2, '0');
}
export function left(s: number): string {
  if (!Number.isFinite(s)) return '';
  if (s < 60) return `${Math.max(1, Math.ceil(s))} s left`;
  if (s < 3600) return `${Math.ceil(s / 60)} min left`;
  return `${Math.floor(s / 3600)} h ${Math.ceil((s % 3600) / 60)} min left`;
}

export type Kind = 'folder' | 'image' | 'video' | 'audio' | 'pdf' | 'markdown' | 'text' | 'code' | 'sheet' | 'zip' | 'doc' | 'file';
const K: Record<string, Kind> = {};
const add = (k: Kind, s: string) => s.split(' ').forEach((e) => (K[e] = k));
add('image', 'jpg jpeg png gif webp avif svg bmp ico heic heif tif tiff dng cr2 nef arw');
add('video', 'mp4 mkv mov m4v webm avi mpg mpeg ts 3gp wmv flv');
add('audio', 'mp3 m4a aac flac ogg opus wav wma aiff');
add('pdf', 'pdf');
add('markdown', 'md markdown');
add('text', 'txt log srt vtt ass csv tsv ini conf env nfo rtf');
add('code', 'js mjs cjs ts tsx jsx json yml yaml toml xml html htm css scss py go rs java kt swift c h cpp hpp cs rb php sh bash zsh fish sql lua r dart vue svelte tf gradle diff patch lock');
add('sheet', 'xls xlsx ods numbers');
add('zip', 'zip rar 7z tar gz tgz bz2 xz zst iso');
add('doc', 'doc docx odt pages ppt pptx odp key epub');
const NAMES: Record<string, Kind> = { dockerfile: 'code', makefile: 'code', license: 'text', readme: 'text', '.gitignore': 'code', '.env': 'text' };

export const ext = (n: string) => { const i = n.lastIndexOf('.'); return i > 0 ? n.slice(i + 1).toLowerCase() : ''; };
export const kindOf = (n: string): Kind => K[ext(n)] ?? NAMES[n.toLowerCase()] ?? 'file';
export const kind = (i: Item): Kind => (i[1] ? 'folder' : kindOf(i[0]));

const THUMB = new Set('jpg jpeg png gif webp'.split(' '));
export const hasThumb = (n: string, video: boolean) => THUMB.has(ext(n)) || (video && kindOf(n) === 'video');
const SHOWN = new Set('jpg jpeg png gif webp avif svg bmp ico'.split(' '));
/** The browser can show this picture without a conversion. */
export const canShow = (n: string) => SHOWN.has(ext(n));

/** Split a name so that a long name loses its middle, and the end stays visible. */
export function split(n: string): [string, string] {
  const m = /^(.{6,}?)(.{0,5}\.[^.\s]{1,8})$/su.exec(n);
  return m ? [m[1]!, m[2]!] : [n, ''];
}

export const join = (dir: string, n: string) => (dir === '/' ? '/' + n : dir + '/' + n);
export const parent = (p: string) => p.slice(0, p.lastIndexOf('/')) || '/';
export const base = (p: string) => p.slice(p.lastIndexOf('/') + 1);

export type Sort = { by: 'name' | 'size' | 'date'; dir: 1 | -1 };
/** The server sends the items in name order with the directories first. */
export function order(items: Item[], s: Sort): Item[] {
  if (s.by === 'name' && s.dir === 1) return items;
  const n = items.findIndex((i) => !i[1]), cut = n < 0 ? items.length : n;
  const part = (a: Item[]) => {
    if (s.by === 'name') return a.reverse();
    const k = s.by === 'size' ? 2 : 3;
    return a.sort((x, y) => (x[k] - y[k]) * s.dir);
  };
  return [...part(items.slice(0, cut)), ...part(items.slice(cut))];
}
