import { randomBytes } from 'node:crypto';
import { writeFileSync } from 'node:fs';
import { expect, test as base, type Page } from '@playwright/test';

const test = base.extend<{ wide: boolean }>({ wide: async ({ viewport }, use) => use(viewport!.width > 800) });
let problems: string[] = [];
test.beforeEach(async ({ page }) => {
  problems = [];
  page.on('pageerror', (e) => problems.push(e.message));
  // Safari does not know "interactive-widget" and ignores it. Its Linux version calls this an error.
  page.on('console', (m) => { if (m.type() === 'error' && !/404|415|net::ERR|Failed to load resource|"interactive-widget" not recognized/.test(m.text())) problems.push(m.text()); });
});
test.afterEach(() => expect(problems).toEqual([]));

const row = (p: Page, n: string) => p.locator('.row:not(.up)', { hasText: n }).first();
const open = async (p: Page, n: string, wide: boolean) => { const a = p.getByRole('link', { name: n, exact: true }).first(); await a.click(); if (wide && (await p.locator('.peek').count())) await p.locator('.peek .btn.primary').click(); };
const tie = (p: Page, n: string) => p.getByRole('checkbox', { name: `Select ${n}`, exact: true }).click();

test('list, folders and the back button', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  await expect(row(page, 'Photos')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole('link', { name: 'Documents' }).last().click();
  await expect(page).toHaveURL('/Files/Documents');
  await expect(row(page, 'main.go')).toBeVisible();
  await page.goBack();
  await expect(row(page, 'Photos')).toBeVisible();
  await page.goto('/Files/none');
  await expect(page.getByText('This folder does not exist.')).toBeVisible();
});

test('10,000 files: only the visible rows are in the page', async ({ page }) => {
  await page.goto('/Files/Many');
  await expect(row(page, 'File 0.txt')).toBeVisible();
  expect(await page.locator('.row').count()).toBeLessThan(60);
  await page.evaluate(() => { const m = document.querySelector('main')!; (getComputedStyle(m).overflowY === 'auto' ? m : document.scrollingElement!).scrollTop = 1e9; });
  await expect(row(page, 'File 9999.txt')).toBeVisible();
  expect(await page.locator('.row').count()).toBeLessThan(60);
});

test('select, cord, delete and undo', async ({ page }) => {
  await page.goto('/Files/Documents');
  await tie(page, 'big.log');
  await tie(page, 'Report.pdf');
  await expect(page.locator('.dock.sel')).toContainText('2 items');
  expect(await page.locator('.cord .line').getAttribute('d')).toMatch(/^M26 .*C/);
  await page.getByRole('button', { name: 'Delete' }).click();
  await expect(row(page, 'big.log')).toHaveCount(0);
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(row(page, 'big.log')).toBeVisible();
  await expect(row(page, 'Report.pdf')).toBeVisible();
});

test('make, rename and move', async ({ page, wide }, info) => {
  const a = `A ${info.project.name}`, b = `B ${info.project.name}`;
  await page.goto('/Files/Empty');
  await page.getByRole('button', { name: 'Add', exact: true }).first().click();
  await page.getByRole('button', { name: 'New folder' }).click();
  await page.getByRole('textbox', { name: 'Name' }).fill(a);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: a })).toBeVisible();
  await page.goto('/Files/Empty');
  if (wide) { await tie(page, a); await page.getByRole('button', { name: 'Rename' }).click(); }
  else { await page.getByRole('button', { name: `Actions for ${a}` }).click(); await page.getByRole('button', { name: 'Rename' }).click(); }
  await page.getByRole('textbox', { name: 'Name' }).fill(b);
  await page.getByRole('button', { name: 'Rename' }).last().click();
  await expect(row(page, b)).toBeVisible();
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(row(page, a)).toBeVisible();
  await tie(page, a);
  await page.getByRole('button', { name: 'Move' }).click();
  await page.getByRole('button', { name: 'Folder above' }).click();
  await page.locator('.pick').getByRole('button', { name: 'Movies' }).click();
  await page.getByRole('button', { name: 'Move 1 item here' }).click();
  await expect(page.getByText(`${a} moved to Movies`)).toBeVisible();
  await page.goto('/Files/Movies');
  await expect(row(page, a)).toBeVisible();
});

test('upload with a connection drop', async ({ page, context, browserName }, info) => {
  const name = `up-${info.project.name}.bin`, file = info.outputPath(name), data = randomBytes(30e6 + 11);
  writeFileSync(file, data);
  await page.goto('/Files/Empty');
  let n = 0;
  await context.route('**/api/uploads/*/*', async (r) => { if (++n > 3 && n < 9) await r.abort(); else { await new Promise((ok) => setTimeout(ok, 30)); await r.continue(); } });
  await page.locator('[aria-label="Add"], .btn.primary.desk').locator('visible=true').first().click();
  const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload files' }).click()]);
  await c.setFiles(file);
  const cut = browserName !== 'webkit'; // Playwright cannot change the requests of a worker in WebKit.
  if (cut) await expect(page.locator('.row.up small')).toHaveText(/ of 30 MB|, [1-9]\d?%/);
  await expect(row(page, name)).toBeVisible({ timeout: 25_000 });
  await expect(page.locator('.row.up')).toHaveCount(0);
  const got = await page.request.get(`/raw/Files/Empty/${name}`);
  expect((await got.body()).equals(data)).toBe(true);
  if (cut) expect(n).toBeGreaterThan(15);
});

test('search', async ({ page, wide }) => {
  await page.goto('/');
  if (wide) await page.keyboard.press('ControlOrMeta+k'); else await page.getByRole('button', { name: 'Search' }).click();
  await page.getByLabel('Search', { exact: true }).last().fill('film test');
  await expect(page.locator('.find .item').filter({ hasText: 'Test film.mp4' })).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/Files/Movies');
  await expect(row(page, 'Test film.mp4')).toBeVisible();
});

test('search opens, also if the user presses the key before the page is ready', async ({ page, wide }) => {
  test.skip(!wide, 'A phone has no keyboard.');
  await page.route('**/api/me', async (r) => { await new Promise((ok) => setTimeout(ok, 400)); await r.continue(); });
  await page.goto('/');
  await page.keyboard.press('ControlOrMeta+k');
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  await page.getByLabel('Search', { exact: true }).last().fill('film test');
  await expect(page.locator('.find .item').filter({ hasText: 'Test film.mp4' })).toBeVisible();
});

test('photos: grid, next picture and close with the back button', async ({ page }) => {
  await page.goto('/Files/Photos');
  await expect(page.locator('.tile img').first()).toBeVisible();
  await expect.poll(() => page.evaluate(() => [...document.querySelectorAll<HTMLImageElement>('.tile img')].slice(0, 6).every((i) => i.naturalWidth === 480))).toBe(true);
  await page.getByRole('link', { name: 'Open IMG_4201.jpg' }).click();
  await expect.poll(() => page.evaluate(() => document.querySelector<HTMLImageElement>('.stage img')!.naturalWidth)).toBe(1600);
  await page.keyboard.press('ArrowRight');
  await expect(page.locator('.view .bar')).toContainText('IMG_4202.jpg');
  await page.goBack();
  await expect(page.locator('.view')).toHaveCount(0);
  await expect(page).toHaveURL('/Files/Photos');
  // The address of a picture has no list behind it. Close must not leave Koppu.
  await page.goto('/Files/Photos?open=IMG_4201.jpg');
  await expect(page.locator('.view .bar')).toContainText('IMG_4201.jpg');
  await page.keyboard.press('ArrowRight');
  await expect(page.locator('.view .bar')).toContainText('IMG_4202.jpg');
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(page.locator('.view')).toHaveCount(0);
  await expect(page).toHaveURL('/Files/Photos');
});

test('grid: a file without a picture shows its name, and the sort menu marks the order', async ({ page }) => {
  await page.goto('/Files/Long');
  await page.getByRole('button', { name: 'Show as grid' }).click();
  // The file "avi" is not a film, so its picture fails. The tile then shows the icon and the name.
  const avi = page.locator('.tile', { has: page.getByRole('link', { name: /\.avi$/ }) });
  await expect(avi.locator('.cap .nm')).toContainText('.avi');
  await expect(avi.locator('img:not(.thumb)')).toHaveCount(0);
  await page.getByRole('button', { name: 'Sort' }).click();
  await expect(page.getByRole('button', { name: /^Name/ })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByRole('button', { name: /^Size/ })).not.toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: /^Size/ }).click();
  await expect(page.getByRole('button', { name: /^Size/ })).toHaveAttribute('aria-pressed', 'true');
});

test('video plays, and a bad video gives a download', async ({ page, wide }) => {
  await page.goto('/Files/Movies');
  await open(page, 'Test film.mp4', wide);
  // The test browser has no H.264. Thus the app must show the message and not an empty page.
  await expect.poll(async () => (await page.locator('.view .say').count()) || page.evaluate(() => document.querySelector('video')?.currentTime ?? 0)).toBeGreaterThan(0);
  await page.goBack();
  await open(page, 'old.avi', false);
  if (wide && !(await page.locator('.view').count())) await open(page, 'old.avi', false);
  await expect(page.getByText('cannot play this AVI file')).toBeVisible();
});

test('PDF: pages and search', async ({ page, wide }) => {
  await page.goto('/Files/Documents');
  await open(page, 'Report.pdf', wide);
  await expect(page.locator('.view .bar small')).toHaveText('1 of 3');
  await expect(page.locator('.page canvas').first()).toBeVisible();
  await page.locator('.view').getByRole('button', { name: 'Search in this file' }).click();
  await page.getByLabel('Search in this file').last().fill('garden');
  await expect(page.locator('.seek small')).toHaveText('1 of 3');
});

test('Markdown is clean, and links work', async ({ page, wide }) => {
  await page.goto('/Files/Documents');
  await open(page, 'Balcony garden.md', wide);
  await expect(page.locator('article h1')).toHaveText('Balcony garden');
  await expect.poll(() => page.evaluate(() => document.querySelector<HTMLImageElement>('article img')!.naturalWidth)).toBe(1600);
  expect(await page.evaluate(() => (window as unknown as { hacked?: number }).hacked)).toBeUndefined();
  await page.locator('article a').click();
  await expect(page.locator('.cm-content')).toContainText('fmt.Println');
});

test('large text file', async ({ page, wide }) => {
  await page.goto('/Files/Documents');
  await open(page, 'big.log', wide);
  await expect(page.locator('.cm-content')).toContainText('line 0 of');
  await page.getByRole('button', { name: 'Load all' }).click();
  await expect(page.locator('.view .bar small')).toHaveText('60,000 lines');
});

test('a web page in the folder cannot run its code', async ({ page }) => {
  await page.goto('/raw/Files/evil.html');
  expect(await page.title()).not.toBe('bad');
  problems = []; // The browser reports the blocked script. That is correct here.
});

test('music continues in a different folder', async ({ page, wide }) => {
  await page.goto('/');
  await open(page, 'Voice note.mp3', wide);
  await expect(page.locator('.player')).toContainText('Voice note.mp3');
  await page.getByRole('link', { name: 'Documents' }).last().click();
  await expect(page).toHaveURL('/Files/Documents');
  await expect(page.locator('.player')).toBeVisible();
});

test('a change by a different program appears', async ({ page, request }) => {
  await page.goto('/Files/Empty');
  await page.waitForTimeout(300);
  const n = 'live ' + Date.now();
  await request.post('/api/mkdir', { data: { path: '/Files/Empty/' + n } });
  await expect(row(page, n)).toBeVisible();
});

for (const ext of ['pdf', 'go', 'md', 'avi', 'xyz', 'jpg'])
  test(`a long name fits on the screen: ${ext}`, async ({ page }) => {
    const n = `Some.Movie.2024.2160p.4K.WEB.x265.10bit.AAC5.1-[GROUP.NAME-OTHER].${ext}`;
    await page.goto('/Files/Long?open=' + encodeURIComponent(n));
    await expect(page.locator('.view .bar')).toBeVisible();
    await page.waitForTimeout(300);
    const down = (await page.locator('.view .bar').getByRole('link', { name: 'Download' }).boundingBox())!;
    expect(down.x + down.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    expect(await page.evaluate(() => [...document.querySelectorAll('.view > *, .say')].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).map((e) => e.className))).toEqual([]);
    // Also in the list, the menu and the toast.
    await page.goto('/Files/Long');
    await expect(page.locator('.row, .tile').first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  });

test('the phone keeps the screen on during an upload', async ({ page, browserName }, info) => {
  test.skip(browserName !== 'chromium', 'One browser is sufficient.');
  await page.addInitScript(() => {
    const w = window as unknown as { locks: string[] };
    w.locks = [];
    navigator.wakeLock.request = async () => { w.locks.push('on'); return Object.assign(new EventTarget(), { release: async () => { w.locks.push('off'); } }) as unknown as WakeLockSentinel; };
  });
  const f = info.outputPath('lock.bin');
  writeFileSync(f, randomBytes(5e6));
  await page.goto('/Files/Work');
  await page.locator('[aria-label="Add"], .btn.primary.desk').locator('visible=true').first().click();
  const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload files' }).click()]);
  await c.setFiles(f);
  await expect.poll(() => page.evaluate(() => (window as unknown as { locks: string[] }).locks.join())).toBe('on,off');
});

test('a new version arrives at the next start, and the page opens without a connection', async ({ page, context, browserName }) => {
  test.skip(browserName !== 'chromium', 'Playwright supports service workers only in Chromium.');
  await page.goto('/');
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.reload(); // This start makes the copy on the device.
  await expect.poll(() => page.evaluate(async () => !!(await caches.match('/')))).toBe(true);
  await page.evaluate(async () => {
    for (const k of await caches.keys()) await (await caches.open(k)).put('/', new Response('<h1>old version</h1>', { headers: { 'Content-Type': 'text/html' } }));
  });
  for (let i = 0; i < 2; i++) {
    await page.reload();
    expect(await page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  }
  await context.setOffline(true);
  await page.reload();
  await expect(page.locator('.gate')).toBeVisible(); // The app starts and tells the problem.
  await context.setOffline(false);
  await page.getByRole('button', { name: 'Try again' }).click();
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  problems = [];
});

test('the list of licenses opens, also after the page is on the device', async ({ page }) => {
  // Firefox reports an error if the test leaves the page before its font arrives.
  const ready = async () => { await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible(); await page.evaluate(() => document.fonts.ready.then(() => 0)); };
  await page.goto('/');
  await ready();
  await page.reload();
  await ready();
  const r = await page.goto('/licenses.txt');
  expect(r!.headers()['content-type']).toContain('text/plain');
  await expect(page.locator('body')).toContainText('GNU Affero General Public License');
  await expect(page.locator('body')).toContainText('Source code: https://github.com/iamadhee/koppu');
});

test('the scroll position: a slow frame does not change it, and the back button returns to it', async ({ page, wide }) => {
  const scroll = (y?: number) => page.evaluate((y) => { const m = document.querySelector('main')!, b = getComputedStyle(m).overflowY === 'auto' ? m : document.scrollingElement!; if (y !== undefined) b.scrollTop = y; return b.scrollTop; }, y);
  await page.addInitScript(() => { const f = window.requestAnimationFrame; window.requestAnimationFrame = (c) => f(() => setTimeout(() => c(performance.now()), 400)); });
  await page.goto('/');
  await open(page, 'Many', wide);
  await expect(row(page, 'File 0.txt')).toBeVisible();
  expect(await scroll()).toBe(0);
  await scroll(5000);
  await page.waitForTimeout(900);
  expect(await scroll()).toBe(5000);
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  await page.goForward();
  await expect(page.getByRole('heading', { name: 'Many' })).toBeVisible();
  await expect.poll(() => scroll()).toBe(5000);
});
