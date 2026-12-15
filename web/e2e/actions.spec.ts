import { spawnSync } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test as base, type Page } from '@playwright/test';
import { xxhash64 } from 'hash-wasm';

/** Each test gets an empty folder with its own name. */
const test = base.extend<{ dir: string; wide: boolean }>({
  wide: async ({ viewport }, use) => use(viewport!.width > 800),
  dir: async ({ request }, use, info) => {
    const d = `/Files/Work/${info.project.name}-${info.title.slice(0, 12).replace(/\W/g, '')}-${Date.now() % 1e6}`;
    await request.post('/api/mkdir', { data: { path: d } });
    await use(d);
  },
});
let problems: string[] = [];
test.beforeEach(({ page }) => { problems = []; page.on('pageerror', (e) => problems.push(e.message)); });
test.afterEach(() => expect(problems).toEqual([]));

const row = (p: Page, n: string) => p.locator('.row:not(.up)', { hasText: n }).first();
const names = (p: Page) => p.locator('.row:not(.up) a.name').evaluateAll((l) => l.map((a) => a.getAttribute('aria-label')));
const tie = (p: Page, n: string) => p.getByRole('checkbox', { name: `Select ${n}`, exact: true }).click();
const add = (p: Page) => p.getByRole('button', { name: 'Add', exact: true }).locator('visible=true').first().click();
async function put(p: Page, dir: string, files: Record<string, string>) {
  let t = 1_700_000_000_000;
  for (const [name, body] of Object.entries(files)) expect((await p.request.put(`/api/file?${new URLSearchParams({ dir, name, mtime: String((t += 60_000)) })}`, { data: Buffer.from(body), headers: { 'X-Koppu-Hash': await xxhash64(Buffer.from(body)) } })).status()).toBe(200);
}

test('folder upload keeps the folders', async ({ page, dir }, info) => {
  const top = info.outputPath('Trip');
  for (const d of ['', 'day 1', 'day 2/evening']) mkdirSync(join(top, d), { recursive: true });
  writeFileSync(join(top, 'plan.txt'), 'plan');
  writeFileSync(join(top, 'day 1', 'a.txt'), 'a');
  writeFileSync(join(top, 'day 2/evening', 'கோப்பு.txt'), 'b');
  await page.goto(dir);
  await add(page);
  const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload a folder' }).click()]);
  await c.setFiles(top);
  await expect(row(page, 'Trip')).toBeVisible();
  await expect.poll(async () => (await page.request.get(`/raw${dir}/Trip/day 2/evening/${encodeURIComponent('கோப்பு.txt')}`)).text()).toBe('b');
  expect(await (await page.request.get(`/raw${dir}/Trip/plan.txt`)).text()).toBe('plan');
});

test('drop files on the page', async ({ page, dir }) => {
  await page.goto(dir);
  await expect(page.getByRole('button', { name: 'Add files' })).toBeVisible();
  const dt = await page.evaluateHandle(() => { const d = new DataTransfer(); d.items.add(new File(['dropped'], 'drop.txt')); return d; });
  await page.dispatchEvent('main', 'dragenter', { dataTransfer: dt });
  await expect(page.getByText('Drop to upload to')).toBeVisible();
  await page.dispatchEvent('main', 'drop', { dataTransfer: dt });
  await expect(row(page, 'drop.txt')).toBeVisible();
  await expect(page.getByText('Drop to upload to')).toHaveCount(0);
  expect(await (await page.request.get(`/raw${dir}/drop.txt`)).text()).toBe('dropped');
});

test('the same name two times keeps both files', async ({ page, dir }, info) => {
  await put(page, dir, { 'a.txt': 'old' });
  const f = info.outputPath('a.txt');
  writeFileSync(f, 'new file');
  await page.goto(dir);
  await add(page);
  const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload files' }).click()]);
  await c.setFiles(f);
  await expect(row(page, 'a (2).txt')).toBeVisible();
  expect(await (await page.request.get(`/raw${dir}/a.txt`)).text()).toBe('old');
});

test('download one file, and many files as ZIP', async ({ page, dir }, info) => {
  await put(page, dir, { 'one.txt': 'one', 'two.txt': 'two', 'naïve கோப்பு.txt': 'three' });
  await page.goto(dir);
  const get = async () => { const [d] = await Promise.all([page.waitForEvent('download'), page.locator('.dock').getByRole('button', { name: 'Download' }).click()]); const p = info.outputPath(d.suggestedFilename()); await d.saveAs(p); return p; };
  await tie(page, 'naïve கோப்பு.txt');
  const one = await get();
  expect(one.normalize()).toContain('naïve கோப்பு.txt');
  expect(readFileSync(one, 'utf8')).toBe('three');
  await tie(page, 'one.txt');
  await tie(page, 'two.txt');
  const zip = await get();
  expect(zip).toMatch(/\.zip$/);
  const t = spawnSync('unzip', ['-t', zip], { encoding: 'utf8' });
  expect(t.stdout).toContain('No errors detected');
  expect(t.stdout).toContain('one.txt');
  expect(t.stdout).toContain('two.txt');
});

test('copy and undo', async ({ page, dir, wide }) => {
  await put(page, dir, { 'c.txt': 'copy me' });
  await page.request.post('/api/mkdir', { data: { path: `${dir}/to` } });
  await page.goto(dir);
  if (wide) await tie(page, 'c.txt'); else await page.getByRole('button', { name: 'Actions for c.txt' }).click();
  await page.getByRole('button', { name: 'Copy', exact: true }).click();
  await page.locator('.pick').getByRole('button', { name: 'to' }).click();
  await page.getByRole('button', { name: 'Copy 1 item here' }).click();
  await expect(page.getByText('c.txt copied to to')).toBeVisible();
  expect(await (await page.request.get(`/raw${dir}/to/c.txt`)).text()).toBe('copy me');
  expect(await (await page.request.get(`/raw${dir}/c.txt`)).text()).toBe('copy me');
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect.poll(async () => (await page.request.get(`/raw${dir}/to/c.txt`)).status()).toBe(404);
  expect((await page.request.get(`/raw${dir}/c.txt`)).status()).toBe(200);
});

test('sort by name, size and time, also after a reload', async ({ page, dir, wide }) => {
  await put(page, dir, { 'file 10.txt': 'xxxx', 'file 9.txt': 'x', 'file 1.txt': 'xxxxxxx' });
  await page.goto(dir);
  await expect(row(page, 'file 1.txt')).toBeVisible();
  expect(await names(page)).toEqual(['file 1.txt', 'file 9.txt', 'file 10.txt']);
  const by = async (wideName: string, phoneName: string) => {
    if (wide) return page.locator('.colhead').getByRole('button', { name: wideName }).click();
    if (!(await page.locator('.tray').count())) await page.getByRole('button', { name: 'Sort', exact: true }).click();
    await page.locator('.tray').getByRole('button', { name: phoneName }).click();
    await page.keyboard.press('Escape');
  };
  await by('Size', 'Size');
  expect(await names(page)).toEqual(['file 1.txt', 'file 10.txt', 'file 9.txt']);
  await by('Size', 'Size');
  expect(await names(page)).toEqual(['file 9.txt', 'file 10.txt', 'file 1.txt']);
  await by('Changed', 'Time of the last change');
  expect(await names(page)).toEqual(['file 1.txt', 'file 9.txt', 'file 10.txt']);
  await by('Changed', 'Time of the last change');
  await page.reload();
  await expect(row(page, 'file 1.txt')).toBeVisible();
  expect(await names(page)).toEqual(['file 10.txt', 'file 9.txt', 'file 1.txt']);
});

test('trash page: restore one file, then empty the trash', async ({ page, dir }) => {
  await put(page, dir, { 'keep.txt': 'keep', 'gone.txt': 'gone' });
  await page.request.post('/api/trash', { data: { paths: [`${dir}/keep.txt`, `${dir}/gone.txt`] } });
  await page.goto('/~trash');
  await expect(page.getByRole('heading', { name: 'Trash' })).toBeVisible();
  await page.locator('.row', { hasText: 'keep.txt' }).getByRole('button', { name: 'Restore' }).click();
  await expect(page.getByText('keep.txt is back in')).toBeVisible();
  expect(await (await page.request.get(`/raw${dir}/keep.txt`)).text()).toBe('keep');
  await page.getByRole('button', { name: 'Empty the trash' }).click();
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(row(page, 'gone.txt')).toBeVisible();
  await page.getByRole('button', { name: 'Empty the trash' }).click();
  await page.getByRole('button', { name: 'Delete permanently' }).click();
  await expect(page.getByText('The trash is empty').first()).toBeVisible();
  expect(await (await page.request.get('/api/trash')).json()).toEqual([]);
  expect((await page.request.get(`/raw${dir}/keep.txt`)).status()).toBe(200);
});

test('close the page during an upload, then add the same file again', async ({ page, dir, browserName }, info) => {
  test.skip(browserName === 'webkit', 'Playwright cannot change the requests of a worker in WebKit.');
  const f = info.outputPath('resume.bin');
  writeFileSync(f, Buffer.alloc(40e6, 'koppu'));
  const choose = async () => {
    await page.goto(dir);
    await add(page);
    const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload files' }).click()]);
    await c.setFiles(f);
  };
  let parts = 0;
  page.on('dialog', (d) => void d.accept()); // The browser asks before it leaves the page.
  await page.context().route('**/api/uploads/*/*', async (r) => { if (++parts > 10) return; await r.continue(); });
  await choose();
  await expect.poll(() => parts).toBeGreaterThan(10);
  await page.goto('about:blank'); // This page stops, and the rest of the parts with it.
  await page.context().unrouteAll({ behavior: 'ignoreErrors' });
  parts = 0;
  await page.context().route('**/api/uploads/*/*', async (r) => { parts++; await r.continue(); });
  await choose();
  await expect(row(page, 'resume.bin')).toBeVisible({ timeout: 20_000 });
  expect(parts).toBeLessThanOrEqual(12); // 20 parts in all. The server has 10 of them, some can be on the way.
  expect((await (await page.request.get(`/raw${dir}/resume.bin`)).body()).equals(readFileSync(f))).toBe(true);
});

test('cancel an upload', async ({ page, dir, browserName }, info) => {
  test.skip(browserName === 'webkit', 'Playwright cannot change the requests of a worker in WebKit.');
  const f = info.outputPath('stop.bin');
  writeFileSync(f, Buffer.alloc(20e6));
  await page.context().route('**/api/uploads/*/*', () => {}); // No answer.
  await page.goto(dir);
  await add(page);
  const [c] = await Promise.all([page.waitForEvent('filechooser'), page.getByRole('button', { name: 'Upload files' }).click()]);
  await c.setFiles(f);
  await page.getByRole('button', { name: 'Cancel the upload of stop.bin' }).click();
  await expect(page.locator('.row')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Add files' })).toBeVisible();
});

test('keyboard, and move a file with the mouse', async ({ page, dir, wide }) => {
  test.skip(!wide, 'For the desktop.');
  await put(page, dir, { 'a.txt': 'a', 'b.txt': 'b', 'c.txt': 'c' });
  await page.request.post('/api/mkdir', { data: { path: `${dir}/box` } });
  await page.goto(dir);
  await expect(row(page, 'a.txt')).toBeVisible();
  for (const k of ['ArrowDown', 'ArrowDown', 'Shift+ArrowDown']) await page.keyboard.press(k);
  await expect(page.locator('.dock.sel')).toContainText('2 items');
  await page.keyboard.press('Escape');
  await expect(page.locator('.dock.sel')).toHaveCount(0);
  const from = (await row(page, 'c.txt').boundingBox())!, to = (await row(page, 'box').boundingBox())!;
  await page.mouse.move(from.x + 130, from.y + 20);
  await page.mouse.down();
  for (let i = 1; i <= 10; i++) await page.mouse.move(from.x + 130, from.y + 20 + ((to.y - from.y) * i) / 10);
  for (const d of [1, 2]) await page.mouse.move(from.x + 130 + d, to.y + 20);
  await page.waitForTimeout(300); // Firefox sends the drag events later.
  await expect(page.locator('.row.into')).toBeVisible(); // The folder stays in its place and shows a border.
  expect((await row(page, 'box').boundingBox())!.y).toBe(to.y);
  await page.mouse.up();
  await expect(page.getByText('c.txt moved to box')).toBeVisible();
  expect((await page.request.get(`${'/raw' + dir}/box/c.txt`)).status()).toBe(200);
  await expect(row(page, 'c.txt')).toHaveCount(0);
});

test('light and dark colors stay after a reload', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Use dark colors' }).click();
  await page.reload();
  await expect(page.getByRole('button', { name: 'Use light colors' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe('dark');
});

test('the menu of one file: download, rename, copy and delete', async ({ page, dir, wide }, info) => {
  test.skip(wide, 'The phone has this menu.');
  await put(page, dir, { 'm.txt': 'menu' });
  await page.request.post('/api/mkdir', { data: { path: `${dir}/box` } });
  await page.goto(dir);
  const menu = async (n: string, action: string) => { await page.getByRole('button', { name: `Actions for ${n}`, exact: true }).click(); await page.locator('.tray').getByRole('button', { name: action, exact: true }).click(); };
  const [d] = await Promise.all([page.waitForEvent('download', { timeout: 8000 }), menu('m.txt', 'Download')]);
  await d.saveAs(info.outputPath('m.txt'));
  expect(readFileSync(info.outputPath('m.txt'), 'utf8')).toBe('menu');
  await expect(page.locator('.tray')).toHaveCount(0);
  const [z] = await Promise.all([page.waitForEvent('download', { timeout: 8000 }), menu('box', 'Download as ZIP')]);
  expect(z.suggestedFilename()).toBe('box.zip');
  await menu('m.txt', 'Rename');
  await page.getByRole('textbox', { name: 'Name' }).fill('n.txt');
  await page.keyboard.press('Enter');
  await expect(row(page, 'n.txt')).toBeVisible();
  await menu('n.txt', 'Copy');
  await page.locator('.pick').getByRole('button', { name: 'box' }).click();
  await page.getByRole('button', { name: 'Copy 1 item here' }).click();
  await expect(page.getByText('n.txt copied to box')).toBeVisible();
  await menu('n.txt', 'Delete');
  await expect(row(page, 'n.txt')).toHaveCount(0);
  await expect(page.getByText('n.txt moved to trash')).toBeVisible();
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(row(page, 'n.txt')).toBeVisible();
});
