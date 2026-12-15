import { expect, test, type CDPSession, type Page } from '@playwright/test';

test.skip(({ browserName, isMobile }) => browserName !== 'chromium' || !isMobile, 'These tests send real touch events, and only Chromium can do it.');

type P = [number, number];
const send = (c: CDPSession, type: 'touchStart' | 'touchMove' | 'touchEnd', ...pts: P[]) => c.send('Input.dispatchTouchEvent', { type, touchPoints: pts.map(([x, y], id) => ({ x, y, id })) });
async function slide(c: CDPSession, from: P[], to: P[], hold = 0) {
  await send(c, 'touchStart', ...from);
  if (hold) await new Promise((ok) => setTimeout(ok, hold));
  for (let i = 1; i <= 12; i++) { await send(c, 'touchMove', ...from.map(([x, y], k): P => [x + ((to[k]![0] - x) * i) / 12, y + ((to[k]![1] - y) * i) / 12])); await new Promise((ok) => setTimeout(ok, 16)); }
  await send(c, 'touchEnd');
}
const mid = async (p: Page, n: string): Promise<P> => { const b = (await p.locator('.row', { hasText: n }).first().boundingBox())!; return [b.x + 180, b.y + b.height / 2]; };
const scroll = (p: Page) => p.evaluate(() => document.scrollingElement!.scrollTop);

test('hold a file and move the finger to select more files', async ({ page, context }) => {
  await page.goto('/Files/Many');
  const c = await context.newCDPSession(page);
  await slide(c, [await mid(page, 'File 1.txt')], [await mid(page, 'File 4.txt')], 500);
  await expect(page.locator('.dock.sel')).toContainText('4 items');
  expect(await scroll(page)).toBe(0); // The list does not move during the selection.
  await expect(page.locator('.view')).toHaveCount(0); // The file does not open.
  // Near the bottom of the screen, the list scrolls and the selection continues.
  await page.getByRole('button', { name: 'Clear the selection' }).tap();
  await send(c, 'touchStart', await mid(page, 'File 2.txt'));
  await page.waitForTimeout(500);
  for (let y = 300; y <= 740; y += 40) await send(c, 'touchMove', [180, y]);
  await page.waitForTimeout(1200);
  await send(c, 'touchEnd');
  expect(await scroll(page)).toBeGreaterThan(200);
  expect(parseInt((await page.locator('.knot').innerText()).replace(',', ''))).toBeGreaterThan(12);
});

test('a normal swipe scrolls and does not select', async ({ page, context }) => {
  await page.goto('/Files/Many');
  await mid(page, 'File 8.txt');
  await slide(await context.newCDPSession(page), [[180, 600]], [[180, 200]]);
  await expect.poll(() => scroll(page)).toBeGreaterThan(200);
  await expect(page.locator('.dock.sel')).toHaveCount(0);
});

test('photos: swipe, zoom with two fingers, double tap and swipe down', async ({ page, context }) => {
  await page.goto('/Files/Photos?open=IMG_4205.jpg');
  const c = await context.newCDPSession(page), bar = page.locator('.view .bar'), img = page.locator('.stage img');
  const zoom = () => img.evaluate((i) => new DOMMatrix(getComputedStyle(i).transform).a);
  await expect(img).toBeVisible();
  await slide(c, [[300, 400]], [[60, 400]]);
  await expect(bar).toContainText('IMG_4206.jpg');
  await slide(c, [[60, 400]], [[300, 400]]);
  await expect(bar).toContainText('IMG_4205.jpg');
  await slide(c, [[160, 400], [200, 400]], [[60, 400], [300, 400]]);
  await expect.poll(zoom).toBeGreaterThan(3);
  await slide(c, [[300, 400]], [[200, 400]]); // With zoom, one finger moves the photo.
  await expect(bar).toContainText('IMG_4205.jpg');
  for (let i = 0; i < 2; i++) { await send(c, 'touchStart', [180, 400]); await send(c, 'touchEnd'); }
  await expect.poll(zoom).toBe(1);
  await page.waitForTimeout(350);
  await slide(c, [[180, 300]], [[180, 600]]);
  await expect(page.locator('.view')).toHaveCount(0);
});

test('PDF: zoom with two fingers', async ({ page, context }) => {
  await page.goto('/Files/Documents?open=Report.pdf');
  const first = page.locator('.pdfViewer .page').first();
  await expect(first.locator('canvas')).toBeVisible();
  const w = (await first.boundingBox())!.width;
  await slide(await context.newCDPSession(page), [[160, 300], [200, 300]], [[100, 300], [260, 300]]);
  await expect.poll(async () => (await first.boundingBox())!.width).toBeGreaterThan(w * 1.5);
});
