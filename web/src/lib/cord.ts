/**
 * The cord goes through the holes of the selected rows. It passes the holes of the
 * other rows on their left side.
 */
export type Geometry = { x: number; side: number; pitch: number; mid: number };

/**
 * The path for the rows from `from` to `to`. `on` tells if a row is selected.
 * `before` and `after` tell if there are selected rows outside this part of the list.
 */
export function cordPath(g: Geometry, from: number, to: number, on: (i: number) => boolean, before: boolean, after: boolean): string {
  const y = (i: number) => (i - from) * g.pitch + g.mid;
  const k = Math.min(34, g.pitch);
  const out = (yy: number) => `C${g.x} ${yy + k * 0.6} ${g.side} ${yy + k * 0.4} ${g.side} ${yy + k}`;
  const into = (yy: number) => `L${g.side} ${yy - k}C${g.side} ${yy - k * 0.4} ${g.x} ${yy - k * 0.6} ${g.x} ${yy}`;
  let d = before ? `M${g.side} 0` : '', last = -1;
  for (let i = from; i <= to; i++) {
    if (!on(i)) continue;
    if (last < 0) d += d ? into(y(i)) : `M${g.x} ${y(i)}`;
    else if (last === i - 1) d += `L${g.x} ${y(i)}`;
    else d += out(y(last)) + into(y(i));
    last = i;
  }
  const bottom = (to - from + 1) * g.pitch;
  if (last >= 0) {
    d += out(y(last)); // The tail of the list continues from here to the action bar.
    if (after) d += `L${g.side} ${Math.max(bottom, y(last) + k)}`;
  } else if (before && after) d += `L${g.side} ${bottom}`;
  return d;
}
