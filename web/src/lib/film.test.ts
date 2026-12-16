import { expect, test, vi } from 'vitest';
import type { Item } from './api';
import { beside, cues, decode, heights, label, language, plans, type Can, type Film, type Track } from './film';

vi.hoisted(() => vi.stubGlobal('location', { pathname: '/' }));
const film = (video: Partial<Track>, audio: Partial<Track>[], more: Partial<Film> = {}): Film => ({
  length: 6000, format: 'mkv', subs: [], chapters: [], convert: true, at: 0, ...more,
  video: { i: 0, codec: 'h264', type: 'avc1.640028', w: 1920, h: 1080, ...video },
  audio: audio.map((a, i) => ({ i: i + 1, codec: 'aac', type: 'mp4a.40.2', channels: 2, ...a })),
});
const browser = (no: RegExp, mkv = false, apple = false): Can => ({ file: (t) => !no.test(t) && (mkv || !t.includes('matroska')), part: (t) => !no.test(t), apple });
const chrome = browser(/ac-3|ec-3|hvc1/), safari = browser(/opus|vp09|webm|av01/, false, true), all = browser(/^$/, true);
const how = (p: ReturnType<typeof plans>) => p.map((x) => (x.how === 'direct' ? 'direct' : `${x.how} ${x.audio}${x.same ? ' same' : ''}${x.how === 'convert' ? ' ' + x.height : ''}`));

test('the player uses the best way first', () => {
  const ac3 = { codec: 'ac3', type: 'ac-3' }, hevc = { codec: 'hevc', type: 'hvc1.2.4.L150.B0', w: 3840, h: 1600 };
  expect(how(plans(film({}, [{}], { format: 'mp4' }), 'a.mp4', chrome))).toEqual(['direct', 'copy 1 same', 'convert 1 same 1080']);
  expect(how(plans(film({}, [{}]), 'a.mkv', chrome))).toEqual(['copy 1 same', 'convert 1 same 1080']);
  expect(how(plans(film({}, [{}]), 'a.mkv', all))[0]).toBe('direct');
  expect(how(plans(film({}, [ac3]), 'a.mkv', chrome))[0]).toBe('copy 1');
  expect(how(plans(film({}, [ac3]), 'a.mkv', safari))[0]).toBe('copy 1 same');
  expect(how(plans(film(hevc, [{}]), 'a.mkv', chrome))).toEqual(['convert 1 same 1080']);
  expect(how(plans(film(hevc, [{}]), 'a.mkv', safari))).toEqual(['copy 1 same', 'convert 1 same 1080']);
  expect(how(plans(film({ codec: 'mpeg4', type: '' }, [{}], { format: 'other' }), 'a.avi', all))).toEqual(['convert 1 same 1080']);
});
test('a different sound track or a smaller picture needs the server', () => {
  const f = film({}, [{}, { default: true }], { format: 'mp4' });
  expect(how(plans(f, 'a.mp4', all))[0]).toBe('direct');
  expect(how(plans(f, 'a.mp4', all, f.audio[0]))[0]).toBe('copy 1 same');
  expect(how(plans(f, 'a.mp4', all, undefined, 720))).toEqual(['convert 2 same 720']);
  expect(how(plans(film({}, []), 'a.mkv', chrome))[0]).toBe('copy -1');
});
test('without a conversion, the player tries the file', () => {
  expect(how(plans(undefined, 'a.mkv', chrome))).toEqual(['direct']);
  expect(how(plans(film({ codec: 'mpeg4', type: '' }, [], { convert: false, format: 'other' }), 'a.avi', chrome))).toEqual(['direct']);
});
test('the sizes are smaller than the film', () => {
  expect(heights(film({ w: 3840, h: 2160 }, []))).toEqual([1080, 720, 480, 360]);
  expect(heights(film({ w: 720, h: 1280 }, []))).toEqual([480, 360]); // a film from a phone
  expect(heights(film({}, [], { convert: false }))).toEqual([]);
});
test('names of the tracks', () => {
  expect(['tam', 'en', 'ger', 'chi', 'xx-bad-code-1', '', undefined].map(language)).toEqual(['Tamil', 'English', 'German', 'Chinese', '', '', '']);
  expect(label({ i: 1, codec: 'aac', lang: 'tam', channels: 6 }, 0)).toBe('Tamil, 5.1');
  expect(label({ i: 1, codec: 'aac', lang: 'eng', title: 'Commentary', channels: 2 }, 0)).toBe('English, Commentary, Stereo');
  expect(label({ i: 1, codec: 'srt', title: 'English', lang: 'eng', forced: true }, 0)).toBe('English (forced)');
  expect(label({ i: 1, codec: 'srt' }, 2)).toBe('Track 3');
});
test('subtitle files with the name of the film', () => {
  const l = ['Film.srt', 'film.en.srt', 'Film.forced.ta.vtt', 'Film.txt', 'Film 2.srt', 'Other.srt'].map((n): Item => [n, 0, 100, 0]);
  expect(beside(l, 'Film.mkv').map((x) => x.label)).toEqual(['Subtitle file', 'English', 'Tamil']);
});
test('SRT and WebVTT', () => {
  const srt = '﻿1\r\n00:00:01,500 --> 00:00:04,000\r\n<i>Hello</i>\r\n\r\n2\r\n01:00:31,5 --> 01:00:34,000 X1:0\r\n{\\an8}Two <b>lines</b>\r\n<script>x</script> &amp; more\r\n';
  expect(cues(srt)).toEqual([{ from: 1.5, to: 4, text: 'Hello', slant: true }, { from: 3631.5, to: 3634, text: 'Two lines\nx & more', slant: false }]);
  expect(cues('WEBVTT\n\nNOTE x\n\nid\n00:31.500 --> 00:34.000 align:start\nA\n\n00:40.000 --> 00:39.000\nwrong\n')).toEqual([{ from: 31.5, to: 34, text: 'A', slant: false }]);
  expect(cues('not a subtitle')).toEqual([]);
});
test('old text formats', () => {
  expect(decode(new Uint8Array([0xe9, 0x74, 0xe9]).buffer)).toBe('été');
  expect(decode(new TextEncoder().encode('தமிழ்').buffer as ArrayBuffer)).toBe('தமிழ்');
  expect(decode(new Uint8Array([0xff, 0xfe, 0x41, 0]).buffer)).toContain('A');
});
test('the list of the parts', async () => {
  vi.stubGlobal('navigator', { vendor: '' });
  const { partAt, readList } = await import('./play');
  const l = readList('#EXTM3U\n#EXT-X-MAP:URI="part?n=-1"\n#EXTINF:6.500000,\npart?n=0\n#EXTINF:2.0,\npart?n=1\n#EXT-X-ENDLIST\n', 'http://h/api/video/list?p=x');
  expect(l).toEqual({ head: 'http://h/api/video/part?n=-1', starts: [0, 6.5], urls: ['http://h/api/video/part?n=0', 'http://h/api/video/part?n=1'], length: 8.5 });
  expect([0, 6.4, 6.5, 99].map((t) => partAt(l.starts, t))).toEqual([0, 0, 1, 1]);
});
