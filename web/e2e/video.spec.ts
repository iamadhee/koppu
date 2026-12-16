import { expect, test as base, type CDPSession, type Page } from '@playwright/test';

const test = base.extend<{ wide: boolean }>({ wide: async ({ viewport }, use) => use(viewport!.width > 800) });
let problems: string[] = [];
test.beforeEach(async ({ page }) => {
  problems = [];
  page.on('pageerror', (e) => problems.push(e.message));
  // Each test starts without a place in the film.
  for (const path of ['Coast.mkv', 'Delta.webm', 'Old.avi']) await page.request.post('/api/video/place', { data: { path: '/Files/Films/' + path, at: 0, length: 200 } });
});
test.afterEach(() => expect(problems).toEqual([]));

const now = (p: Page) => p.evaluate(() => document.querySelector('video')?.currentTime ?? -1);
const rate = (p: Page) => p.evaluate(() => document.querySelector('video')!.playbackRate);
const paused = (p: Page) => p.evaluate(() => document.querySelector('video')!.paused);
const url = (n: string) => '/Files/Films?open=' + n;
async function play(p: Page, n: string) {
  await p.goto('/Files/Films');
  await p.goto(url(n));
  const big = p.getByRole('button', { name: 'Play', exact: true });
  // A page that the user did not touch must not start the sound. Then the film waits for the button.
  await expect.poll(async () => (await now(p)) > 0.1 || (await p.locator('.say').count()) > 0 || ((await p.evaluate(() => (document.querySelector('video')?.readyState ?? 0) > 2)) && (await paused(p)))).toBe(true);
  if ((await big.isVisible()) && (await paused(p))) await big.click();
  await expect.poll(() => now(p), { timeout: 15_000 }).toBeGreaterThan(0.1);
}
const controls = async (p: Page, wide: boolean) => { if (wide) { await p.mouse.move(300, 300); await p.mouse.move(310, 310); } else if (await p.locator('.cinema.quiet').count()) await p.locator('.pane').tap({ position: { x: 180, y: 200 } }); };
async function setting(p: Page, wide: boolean, list: string, value: string | RegExp) {
  await controls(p, wide);
  await p.getByRole('button', { name: 'Settings', exact: true }).click();
  await p.locator('.panel .opt', { hasText: list }).click();
  await p.locator('.panel .opt', { hasText: value }).first().click();
}
/** Playwright's Chromium cannot play H.264, so it cannot play a converted film. */
const h264 = (p: Page) => p.evaluate(() => !!globalThis.MediaSource?.isTypeSupported('video/mp4; codecs="avc1.640028"'));

test('a film plays, jumps, and continues at the same place later', async ({ page, wide }) => {
  await play(page, 'Coast.mkv');
  await expect(page.locator('.time')).toContainText('3:20');
  await page.keyboard.press('5');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(100.2);
  expect(await now(page)).toBeLessThan(110);
  if (wide) await expect(page.locator('.chapter')).toHaveText('Low tide');
  await controls(page, wide);
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.locator('.view')).toHaveCount(0);
  await page.goto(url('Coast.mkv'));
  await expect(page.getByText('Continues at 1:4')).toBeVisible();
  await page.getByRole('button', { name: 'Start again' }).click();
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeLessThan(20);
});

test('speed, sound and subtitles', async ({ page, wide }) => {
  await play(page, 'Coast.mkv');
  await setting(page, wide, 'Speed', '1.5×');
  expect(await rate(page)).toBe(1.5);
  await setting(page, wide, 'Sound', 'English');
  // The film continues with the other sound, at the same place and speed.
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(1.5);
  expect(await rate(page)).toBe(1.5);
  expect(await now(page)).toBeLessThan(25);
  await controls(page, wide);
  await page.getByRole('button', { name: 'Subtitles', exact: true }).click();
  await expect(page.locator('.panel')).toContainText('English, separate file');
  await page.locator('.panel .opt', { hasText: /^English$/ }).click();
  await expect(page.locator('.words')).toContainText(/Slanted|Line/, { timeout: 10_000 });
  await page.locator('.panel .opt', { hasText: 'separate file' }).click();
  await expect(page.locator('.words')).toContainText(/Slanted|Line/, { timeout: 10_000 });
  await page.keyboard.press('Escape'); // The first Escape closes the menu, and not the film.
  await expect(page.locator('.panel')).toHaveCount(0);
  await expect(page.locator('.view')).toBeVisible();
  // The choice stays for the next time.
  await page.goto(url('Coast.mkv'));
  await controls(page, wide);
  await page.getByRole('button', { name: 'Settings', exact: true }).click();
  await expect(page.locator('.panel')).toContainText('English, Stereo');
});

test('the server converts an old film, and a film for a slow connection', async ({ page, wide }) => {
  await page.goto('/');
  test.skip(!(await h264(page)), 'This browser cannot play H.264.');
  await play(page, 'Old.avi');
  await page.keyboard.press('8');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(24.1);
  await play(page, 'Coast.mkv');
  await page.keyboard.press('3');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(60.1);
  expect(await page.evaluate(() => document.querySelector('video')!.videoWidth)).toBe(320);
});

test('the preview pictures and the line', async ({ page, wide }) => {
  test.skip(!wide, 'A phone has no pointer.');
  await play(page, 'Coast.mkv');
  await controls(page, wide);
  const b = (await page.locator('.line').boundingBox())!;
  await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
  await expect(page.locator('.tip')).toContainText('1:40');
  await expect(page.locator('.tip')).toContainText('Low tide');
  await expect.poll(() => page.locator('.tip img').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(320);
  await page.mouse.down();
  await page.mouse.move(b.x + b.width * 0.75, b.y + b.height / 2, { steps: 4 });
  await page.mouse.up();
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(149);
});

test('keys', async ({ page, wide }) => {
  test.skip(!wide, 'A phone has no keys.');
  await play(page, 'Coast.mkv');
  await page.keyboard.press(' ');
  await expect.poll(() => paused(page)).toBe(true);
  const t = await now(page);
  await page.keyboard.press('l');
  await page.keyboard.press('l');
  await expect(page.locator('.skip')).toHaveText('20 seconds');
  await expect.poll(() => now(page)).toBeCloseTo(t + 20, 0);
  await page.keyboard.press('ArrowLeft');
  await expect.poll(() => now(page)).toBeCloseTo(t + 15, 0);
  await page.keyboard.press('m');
  expect(await page.evaluate(() => document.querySelector('video')!.muted)).toBe(true);
  await page.keyboard.press('ArrowDown');
  await expect(page.locator('.flash')).toContainText('Volume 90%');
  await page.keyboard.press('>');
  expect(await rate(page)).toBe(1.25);
  await page.keyboard.press('?');
  await expect(page.locator('.panel')).toContainText('Next or previous film');
  await page.keyboard.press('Escape');
  await page.keyboard.press('f');
  await expect.poll(() => page.evaluate(() => document.fullscreenElement?.className ?? '')).toContain('film');
  await expect(page.locator('.view .bar')).toContainText('Coast.mkv');
  await page.keyboard.press('f');
  await page.keyboard.press('k');
  await expect.poll(() => paused(page)).toBe(false);
  await page.mouse.move(400, 300);
  await expect(page.locator('.cinema.quiet')).toHaveCount(1, { timeout: 8000 }); // The controls hide while the film plays.
  await page.mouse.click(500, 300);
  await expect.poll(() => paused(page)).toBe(true);
  await expect(page.locator('.cinema.quiet')).toHaveCount(0);
});

test('after the film, the next film starts', async ({ page, wide }) => {
  await play(page, 'Coast.mkv');
  await page.keyboard.press('9');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(180);
  await page.evaluate(() => { const v = document.querySelector('video')!; v.currentTime = v.duration - 0.6; });
  await expect(page.locator('.after')).toContainText('The next film starts in', { timeout: 15_000 });
  await expect(page.locator('.after')).toContainText('Delta.webm');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.locator('.after')).toContainText('Play again');
  await page.locator('.after .go').click();
  await expect(page.locator('.view .bar')).toContainText('Delta.webm');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(0.1);
  await page.goBack(); // One step goes back to the list, also after some films.
  await expect(page.locator('.view')).toHaveCount(0);
});

test('a browser that waits without an end gets a different way', async ({ page, browserName }) => {
  test.skip(browserName === 'webkit', 'The test cannot stop the film requests of WebKit.');
  await page.route('**/raw/**', () => {}); // The file never arrives.
  await page.goto(url('Delta.webm'));
  await expect.poll(() => page.evaluate(() => document.querySelector('video')?.currentSrc ?? ''), { timeout: 20_000 }).toMatch(/^blob:|video\/list/);
  await expect.poll(() => page.evaluate(() => document.querySelector('video')!.readyState), { timeout: 15_000 }).toBeGreaterThan(2);
});

/** Opens a film in parts. The browser does not get the file itself. */
async function inParts(page: Page) {
  await page.route('**/raw/**', (r) => r.abort());
  await play(page, 'Coast.mkv');
  expect(await page.evaluate(() => document.querySelector('video')!.currentSrc)).toMatch(/^blob:/);
}
const onlyOwnLoader = 'WebKit plays the list itself, and the test cannot change its requests.';

test('the film ends after a jump back, and the next film starts', async ({ page, browserName }) => {
  test.skip(browserName === 'webkit', onlyOwnLoader);
  await inParts(page);
  await page.keyboard.press('9');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(180.2);
  await page.keyboard.press('8');
  await page.keyboard.press('0');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeLessThan(10);
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(0.3);
  await page.keyboard.press('9');
  await page.keyboard.press('l');
  await page.keyboard.press('ArrowRight');
  await expect.poll(() => page.evaluate(() => document.querySelector('video')!.ended), { timeout: 20_000 }).toBe(true);
});

test('a film that is not complete plays to its last picture', async ({ page, browserName }) => {
  test.skip(browserName === 'webkit', onlyOwnLoader);
  await page.route('**/video/part?**', (r) => (Number(new URL(r.request().url()).searchParams.get('n')) >= 2 ? r.fulfill({ status: 404, json: { error: 'part' } }) : r.continue()));
  await page.request.post('/api/video/place', { data: { path: '/Files/Films/Coast.mkv', at: 100, length: 200 } });
  await page.route('**/raw/**', (r) => r.abort());
  await page.goto(url('Coast.mkv')); // There is no picture at 100 seconds, so the film goes to its start.
  await expect(page.getByText('no picture at this time')).toBeVisible({ timeout: 15_000 });
  await expect(page.locator('.time')).toContainText(/0:1\d/, { timeout: 15_000 });
  const big = page.getByRole('button', { name: 'Play', exact: true });
  if (await paused(page)) await big.first().click();
  await page.keyboard.press('8');
  await expect.poll(() => page.evaluate(() => document.querySelector('video')!.ended), { timeout: 20_000 }).toBe(true);
});

test('a broken connection does not change the way or lose the place', async ({ page, browserName }) => {
  test.skip(browserName === 'webkit', onlyOwnLoader);
  await page.addInitScript(() => {
    const real = fetch; let cut = false;
    globalThis.fetch = async (u, o) => {
      const r = await real(u, o);
      if (cut || !/video\/part.*[?&]n=1(&|$)/.test(String(u))) return r;
      cut = true;
      (globalThis as { wasCut?: boolean }).wasCut = true;
      return new Response(new ReadableStream({ start(c) { c.enqueue(new Uint8Array(2000)); setTimeout(() => c.error(new TypeError('cut')), 50); } }));
    };
  });
  await inParts(page);
  const src = await page.evaluate(() => document.querySelector('video')!.currentSrc);
  await expect.poll(() => page.evaluate(() => (globalThis as { wasCut?: boolean }).wasCut), { timeout: 15_000 }).toBe(true);
  await page.keyboard.press('5');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(100.2);
  await page.keyboard.press('0');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeLessThan(10);
  await page.evaluate(() => { document.querySelector('video')!.currentTime = 8; });
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(13);
  expect(await page.evaluate(() => document.querySelector('video')!.currentSrc)).toBe(src);

  await page.route('**/video/part?**', (r) => r.fulfill({ status: 503, json: { error: 'busy' } }));
  await page.keyboard.press('7');
  await expect(page.getByText('The server converts too many videos now')).toBeVisible({ timeout: 15_000 });
  await page.keyboard.press('Escape');
  await expect.poll(async () => (await (await page.request.get('/api/video?p=/Files/Films/Coast.mkv')).json()).at).toBeGreaterThan(135);
});

test('a problem shows what to do', async ({ page }) => {
  let busy = true;
  await page.route('**/api/video?*', async (r) => { const a = await r.fetch(); const j = await a.json(); await r.fulfill({ json: { ...j, format: 'other' } }); }); // Do not use the file directly.
  await page.route('**/api/video/part*', (r) => (busy ? r.fulfill({ status: 503, json: { code: 'busy', error: 'busy' } }) : r.continue()));
  await page.goto(url('Coast.mkv'));
  const apple = await page.evaluate(() => navigator.vendor.startsWith('Apple'));
  if (apple) return; // Safari does not tell why it cannot play.
  await expect(page.getByText('The server converts too many videos now')).toBeVisible({ timeout: 15_000 });
  busy = false;
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThanOrEqual(0);
  await expect(page.locator('.say')).toHaveCount(0);
});

// ---------- real fingers ----------

type P = [number, number];
const send = (c: CDPSession, type: 'touchStart' | 'touchMove' | 'touchEnd', ...pts: P[]) => c.send('Input.dispatchTouchEvent', { type, touchPoints: pts.map(([x, y], id) => ({ x, y, id })) });
const pause = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
async function slide(c: CDPSession, from: P[], to: P[], lift = true) {
  await send(c, 'touchStart', ...from);
  for (let i = 1; i <= 10; i++) { await send(c, 'touchMove', ...from.map(([x, y], k): P => [x + ((to[k]![0] - x) * i) / 10, y + ((to[k]![1] - y) * i) / 10])); await pause(16); }
  if (lift) await send(c, 'touchEnd');
}

test('fingers: tap, double tap, hold, slide, pinch and swipe down', async ({ page, context, browserName, isMobile }) => {
  test.skip(browserName !== 'chromium' || !isMobile, 'Only Chromium can send real touch events.');
  await play(page, 'Coast.mkv');
  const c = await context.newCDPSession(page), quiet = page.locator('.cinema.quiet');
  const tap = async (x: number, y = 250) => { await send(c, 'touchStart', [x, y]); await send(c, 'touchEnd'); };
  // A tap shows and hides the controls. It must not press the button that appears under the finger.
  if (await quiet.count()) await tap(180);
  await pause(350); await tap(180);
  await expect(quiet).toHaveCount(1);
  await tap(180, 390);
  await expect(quiet).toHaveCount(0);
  expect(await paused(page)).toBe(false);
  let t = await now(page);
  for (let i = 0; i < 3; i++) { await tap(320); await pause(120); }
  await expect(page.locator('.skip')).toHaveText('20 seconds');
  await expect.poll(() => now(page)).toBeGreaterThan(t + 19);
  await pause(900);
  t = await now(page);
  await tap(40); await pause(120); await tap(40);
  await expect.poll(() => now(page)).toBeLessThan(t - 5);
  await pause(900);
  await send(c, 'touchStart', [180, 250]);
  await pause(600);
  expect(await rate(page)).toBe(2);
  await send(c, 'touchEnd');
  await expect.poll(() => rate(page)).toBe(1);
  t = await now(page);
  await slide(c, [[60, 250]], [[240, 250]], false); // Half of the screen is one minute.
  await expect(page.locator('.flash')).toContainText(/\+0:(5|6)|\+1:0/);
  await expect(page.locator('.flash img')).toBeVisible();
  await send(c, 'touchEnd');
  await expect.poll(() => now(page), { timeout: 15_000 }).toBeGreaterThan(t + 50);
  await slide(c, [[160, 300], [200, 300]], [[80, 300], [280, 300]]);
  await expect(page.locator('.cinema.fill')).toHaveCount(1);
  await slide(c, [[80, 300], [280, 300]], [[160, 300], [200, 300]]);
  await expect(page.locator('.cinema.fill')).toHaveCount(0);
  await slide(c, [[180, 200]], [[185, 460]]);
  await expect(page.locator('.view')).toHaveCount(0);
});
