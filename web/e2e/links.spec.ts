import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test as base, type Browser, type Page } from '@playwright/test';
import { xxhash64 } from 'hash-wasm';

/** A folder with files, and a second browser without any data: the visitor. */
const test = base.extend<{ dir: string; wide: boolean; visitor: Page }>({
  wide: async ({ viewport }, use) => use(viewport!.width > 800),
  dir: async ({ request }, use, info) => {
    const d = `/Files/Work/${info.project.name}-link-${Date.now() % 1e6}`;
    for (const p of [d, `${d}/trip`, `${d}/trip/day 1`]) await request.post('/api/mkdir', { data: { path: p } });
    for (const [dir, name, body] of [[d, 'private.txt', 'private'], [`${d}/trip`, 'plan.txt', 'the plan'], [`${d}/trip/day 1`, 'கோப்பு & notes.md', '# Notes\n\n[plan](../plan.txt)']] as const)
      expect((await request.put(`/api/file?${new URLSearchParams({ dir, name, mtime: '1700000000000' })}`, { data: Buffer.from(body), headers: { 'X-Koppu-Hash': await xxhash64(Buffer.from(body)) } })).status()).toBe(200);
    await use(d);
  },
  visitor: async ({ browser }: { browser: Browser }, use) => {
    const c = await browser.newContext(), p = await c.newPage();
    p.on('pageerror', (e) => problems.push(e.message));
    await use(p);
    await c.close();
  },
});
let problems: string[] = [];
test.beforeEach(({ page }) => { problems = []; page.on('pageerror', (e) => problems.push(e.message)); });
test.afterEach(() => expect(problems).toEqual([]));

const row = (p: Page, n: string) => p.locator('.row:not(.up)', { hasText: n }).first();
const add = (p: Page) => p.getByRole('button', { name: 'Add', exact: true }).locator('visible=true').first().click();
const make = async (p: Page, path: string, access = 'read', password = '') => '/s/' + (await (await p.request.post('/api/links', { data: { path, access, days: 1, password } })).json()).id;

test('share a folder, open the link as a visitor, and stop the link', async ({ page, dir, wide, visitor }, info) => {
  await page.goto(dir);
  if (wide) await page.getByRole('checkbox', { name: 'Select trip' }).click(); else await page.getByRole('button', { name: 'Actions for trip' }).click();
  await page.getByRole('button', { name: 'Share', exact: true }).click();
  await page.getByLabel('The link ends').selectOption('After 30 days');
  await page.getByRole('button', { name: 'Make link' }).click();
  const link = await page.getByLabel('Link', { exact: true }).inputValue();
  expect(link).toMatch(/^http:\/\/127\.0\.0\.1:8099\/s\/\w{26}$/);
  await page.getByRole('button', { name: 'Copy link' }).click();
  await expect(page.getByText('Link copied')).toBeVisible();

  await visitor.goto(link);
  await expect(visitor.getByRole('heading', { name: 'trip' })).toBeVisible();
  await expect(visitor.locator('.sum')).toContainText('This link ends on');
  await expect(row(visitor, 'plan.txt')).toBeVisible();
  // The visitor sees nothing of the owner, and cannot change the files.
  for (const n of ['Search', 'Add', 'Trash']) await expect(visitor.getByRole('button', { name: n, exact: true })).toHaveCount(0);
  await expect(visitor.getByText('private.txt')).toHaveCount(0);
  await visitor.keyboard.press('Control+k');
  await expect(visitor.getByRole('dialog')).toHaveCount(0);
  await visitor.getByRole('checkbox', { name: 'Select plan.txt' }).click();
  for (const n of ['Delete', 'Move', 'Rename', 'Copy', 'Share']) await expect(visitor.locator('.dock').getByRole('button', { name: n })).toHaveCount(0);
  await visitor.getByRole('checkbox', { name: 'Select day 1' }).click();
  const [z] = await Promise.all([visitor.waitForEvent('download'), visitor.locator('.dock').getByRole('button', { name: 'Download' }).click()]);
  await z.saveAs(info.outputPath('x.zip'));
  expect(readFileSync(info.outputPath('x.zip')).includes('the plan')).toBe(true);

  await visitor.getByRole('link', { name: 'day 1' }).click();
  await expect(visitor).toHaveURL(link + '/day%201');
  await visitor.reload();
  await visitor.goto(link + '/day%201?open=' + encodeURIComponent('கோப்பு & notes.md'));
  await expect(visitor.getByRole('heading', { name: 'Notes' })).toBeVisible();
  await visitor.getByRole('link', { name: 'plan' }).click(); // A link in the document stays in the shared folder.
  await expect(visitor).toHaveURL(link);
  await expect(row(visitor, 'plan.txt')).toBeVisible();

  await page.goto('/~links');
  await expect(row(page, 'trip')).toContainText('See and download');
  await row(page, 'trip').getByRole('button', { name: 'Stop the link to trip' }).click();
  await page.getByRole('button', { name: 'Stop the link', exact: true }).click();
  await expect(page.getByText('The link to trip is stopped')).toBeVisible();
  await visitor.goto(link);
  await expect(visitor.getByText('This link does not exist, or it ended.')).toBeVisible();
  expect((await visitor.request.get(link.replace('/s/', '/api/s/') + '/raw/plan.txt')).status()).toBe(404);
});

test('a link with a password', async ({ page, dir, visitor }) => {
  const link = await make(page, `${dir}/trip`, 'read', 'open sesame');
  await visitor.goto(link + '/day%201');
  await expect(visitor.getByText('This link has a password.')).toBeVisible();
  await expect(visitor.getByText('trip')).toHaveCount(0);
  await visitor.getByLabel('Password').fill('wrong word');
  await visitor.getByRole('button', { name: 'Open' }).click();
  await expect(visitor.locator('.err')).toBeVisible();
  await visitor.getByLabel('Password').fill('open sesame');
  await visitor.getByRole('button', { name: 'Open' }).click();
  await expect(row(visitor, 'notes.md')).toBeVisible();
  await visitor.reload();
  await expect(row(visitor, 'notes.md')).toBeVisible();
});

test('a link to one file opens the file', async ({ page, dir, wide, visitor }) => {
  const link = await make(page, `${dir}/trip/plan.txt`);
  await visitor.goto(link);
  await expect(visitor.getByRole('dialog', { name: 'plan.txt' })).toContainText('the plan');
  const d = visitor.getByRole('dialog').getByRole('link', { name: 'Download' });
  expect(await (await visitor.request.get((await d.getAttribute('href'))!)).text()).toBe('the plan');
  await visitor.getByRole('button', { name: 'Close' }).click();
  await expect(visitor.getByRole('dialog')).toHaveCount(0);
  await expect(visitor).toHaveURL(link);
  await visitor.getByRole('link', { name: 'plan.txt', exact: true })[wide ? 'dblclick' : 'click']();
  await expect(visitor.getByRole('dialog', { name: 'plan.txt' })).toBeVisible();
  await visitor.goBack();
  await expect(visitor.getByRole('dialog')).toHaveCount(0);
});

test('a visitor adds files', async ({ page, dir, visitor }, info) => {
  const big = info.outputPath('big.bin'), top = info.outputPath('Set');
  writeFileSync(big, Buffer.alloc(9e6, 'koppu'));
  mkdirSync(join(top, 'in'), { recursive: true });
  writeFileSync(join(top, 'in', 'a.txt'), 'a');
  const send = async (button: string, file: string) => {
    await add(visitor);
    const [c] = await Promise.all([visitor.waitForEvent('filechooser'), visitor.getByRole('button', { name: button }).click()]);
    await c.setFiles(file);
  };
  await visitor.goto(await make(page, `${dir}/trip`, 'both'));
  await expect(row(visitor, 'plan.txt')).toBeVisible();
  await send('Upload files', big);
  await expect(row(visitor, 'big.bin')).toBeVisible();
  await add(visitor);
  await expect(visitor.getByRole('button', { name: 'New folder' })).toHaveCount(0);
  await visitor.keyboard.press('Escape');
  await send('Upload a folder', top);
  await expect(row(visitor, 'Set')).toBeVisible();
  expect((await (await page.request.get(`/raw${dir}/trip/big.bin`)).body()).equals(readFileSync(big))).toBe(true);
  expect(await (await page.request.get(`/raw${dir}/trip/Set/in/a.txt`)).text()).toBe('a');

  await visitor.goto(await make(page, `${dir}/trip`, 'add'));
  await expect(visitor.getByText('You can add files to this folder.')).toBeVisible();
  await expect(visitor.getByText('plan.txt')).toHaveCount(0);
  await send('Upload files', big);
  await expect(visitor.getByText('Added, 9.0 MB')).toBeVisible();
  expect((await page.request.get(`/raw${dir}/trip/big (2).bin`)).status()).toBe(200);
});

test('a visitor sees a shared film, and it continues at the same place on this device', async ({ page, visitor }) => {
  const link = await make(page, '/Files/Films/Coast.mkv');
  const now = () => visitor.evaluate(() => document.querySelector('video')?.currentTime ?? -1);
  const asked: string[] = [];
  visitor.on('request', (r) => asked.push(new URL(r.url()).pathname));
  await visitor.goto(link);
  await expect(visitor.locator('.time')).toContainText('3:20', { timeout: 10_000 });
  await visitor.keyboard.press('5');
  await expect.poll(now, { timeout: 15_000 }).toBeGreaterThanOrEqual(100);
  if (await visitor.evaluate(() => document.querySelector('video')!.paused)) await visitor.keyboard.press('k');
  await expect.poll(now, { timeout: 15_000 }).toBeGreaterThan(100.3);
  await visitor.reload();
  await expect(visitor.getByText('Continues at 1:4')).toBeVisible();
  expect(asked.filter((a) => /^\/(api|raw)/.test(a) && !a.startsWith('/api' + link))).toEqual([]);
  // The place of the visitor is not the place of the owner.
  expect((await (await page.request.get('/api/video?p=/Files/Films/Coast.mkv')).json()).at).not.toBeCloseTo(100, 0);
});
