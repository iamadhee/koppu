import { expect, test } from 'vitest';
import { cordPath } from './cord';

const g = { x: 26, side: 10, pitch: 62, mid: 30 };
const sel = (...n: number[]) => (i: number) => n.includes(i);
const count = (s: string, c: string) => s.split(c).length - 1;

test('rows that touch have a straight cord', () => {
  expect(cordPath(g, 0, 5, sel(1, 2), false, false)).toMatch(/^M26 92L26 154C26 [\d.]+ 10 [\d.]+ 10 188$/);
});
test('the cord goes around the rows that are not selected', () => {
  const d = cordPath(g, 0, 5, sel(0, 3), false, true);
  expect(count(d, 'C')).toBe(3);
  expect(d.endsWith('L10 372')).toBe(true);
});
test('a part of the list between two selected rows has only a line', () => {
  expect(cordPath(g, 100, 110, sel(), true, true)).toBe('M10 0L10 682');
});
test('no cord before the first selected row', () => {
  expect(cordPath(g, 0, 5, sel(), false, true)).toBe('');
});
