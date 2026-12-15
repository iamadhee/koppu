import { expect, test } from 'vitest';
import type { Item } from './api';
import { date, join, kindOf, left, order, parent, size, split, time } from './format';

test('size', () => {
  expect([0, 999, 1000, 84e3, 999_600, 2.44e6, 9.96e6, 642e6, 7_584_042_404, 2e12].map(size)).toEqual(['0 B', '999 B', '1 KB', '84 KB', '1.0 MB', '2.4 MB', '10 MB', '642 MB', '7.6 GB', '2.0 TB']);
});
test('kind', () => {
  expect(['a.JPG', 'x.mkv', 'Dockerfile', '.env', 'a', 'a.b.md', '.gitignore', 'noext.'].map(kindOf)).toEqual(['image', 'video', 'code', 'text', 'file', 'markdown', 'code', 'file']);
});
test('split keeps the end of the name', () => {
  expect(split('Tears of Steel with five subtitle languages.mkv')).toEqual(['Tears of Steel with five subtitle lang', 'uages.mkv']);
  expect(split('a.txt').join('')).toBe('a.txt');
  expect(split('no extension here').join('')).toBe('no extension here');
  expect(split('கோப்பு பெயர் மிக நீளம்.pdf').join('')).toBe('கோப்பு பெயர் மிக நீளம்.pdf');
});
test('date', () => {
  const now = new Date(2026, 11, 15, 12), s = (d: Date) => date(d.getTime() / 1000, now);
  expect(s(new Date(2026, 11, 15, 0, 1))).toBe('Today');
  expect(s(new Date(2026, 11, 14, 23))).toBe('Yesterday');
  expect(s(new Date(2025, 11, 15))).toContain('2025');
});
test('time', () => {
  expect([0, 65, 3725, NaN, Infinity].map(time)).toEqual(['0:00', '1:05', '1:02:05', '0:00', '0:00']);
  expect([0.2, 59, 61, 3700].map(left)).toEqual(['1 s left', '59 s left', '2 min left', '1 h 2 min left']);
});
test('paths', () => {
  expect([join('/', 'a'), join('/a', 'b'), parent('/a/b'), parent('/a')]).toEqual(['/a', '/a/b', '/a', '/']);
});
test('order keeps the directories first', () => {
  const l: Item[] = [['d1', 1, 5, 1], ['d2', 1, 9, 2], ['a', 0, 3, 9], ['b', 0, 7, 8]];
  const names = (x: Item[]) => x.map((i) => i[0]).join(' ');
  expect(names(order(l, { by: 'name', dir: -1 }))).toBe('d2 d1 b a');
  expect(names(order(l, { by: 'size', dir: -1 }))).toBe('d2 d1 b a');
  expect(names(order(l, { by: 'date', dir: 1 }))).toBe('d1 d2 b a');
  expect(names(l)).toBe('d1 d2 a b');
});
