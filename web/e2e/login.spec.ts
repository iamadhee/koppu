import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';

test.use({ baseURL: 'http://127.0.0.1:8098' });

test('first account, log out and log in', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'A server makes its first account only one time.');
  const code = /code[= :"]+([A-Za-z0-9-]{6,})/.exec(readFileSync(join(tmpdir(), 'koppu-e2e-password.log'), 'utf8'))![1]!;
  await page.goto('/Files/Documents');
  await page.getByLabel('Setup code').fill(code);
  await page.getByLabel('Name').fill('meena');
  await page.getByLabel('Password').fill('a good password');
  await page.getByRole('button', { name: 'Make account' }).click();
  await expect(page.getByRole('heading', { name: 'Documents' })).toBeVisible();
  await page.locator('.dock .path').click();
  await page.getByRole('button', { name: 'Account' }).click();
  await page.getByRole('button', { name: 'Log out' }).click();
  await expect(page.getByLabel('Setup code')).toHaveCount(0);
  expect((await page.request.get('/api/list?p=/Files')).status()).toBe(401);
  await page.getByLabel('Name').fill('meena');
  await page.getByLabel('Password').fill('a wrong password');
  await page.getByRole('button', { name: 'Log in' }).click();
  await expect(page.locator('.err')).toBeVisible();
  await page.getByLabel('Password').fill('a good password');
  await page.getByRole('button', { name: 'Log in' }).click();
  await expect(page.locator('.dock')).toBeVisible();
});

/** The same command that an owner uses in a terminal, while the server runs. */
function koppu(input: string, ...args: string[]) {
  const env = JSON.parse(readFileSync(join(tmpdir(), 'koppu-e2e-password.json'), 'utf8'));
  const r = spawnSync(join(import.meta.dirname, '../../bin/koppu'), args, { input, env: { ...process.env, ...env }, encoding: 'utf8' });
  expect(r.stderr + r.status).toBe('0');
  return r.stdout;
}

test('a second user sees only the permitted folder, and changes the password', async ({ page, browser }, info) => {
  test.skip(info.project.name !== 'phone', 'One time is sufficient.');
  koppu('first password\n', 'user', 'add', 'arun', 'Files=r');
  expect(koppu('', 'user', 'list')).toMatch(/arun\s+Files:r/);
  const login = async (p: typeof page, pw: string) => {
    await p.goto('/');
    await p.getByLabel('Name').fill('arun');
    await p.getByLabel('Password').fill(pw);
    await p.getByRole('button', { name: 'Log in' }).click();
  };
  await login(page, 'first password');
  await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
  await expect(page.locator('.sum')).toContainText('read-only');
  await expect(page.getByText('Private')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Add', exact: true })).toHaveCount(0);
  await page.goto('/Private');
  await expect(page.getByText('This folder does not exist.')).toBeVisible();
  for (const u of ['/api/list?p=/Private', '/raw/Private/secret.txt', '/api/thumb?p=/Private/secret.txt&s=480', '/api/zip?p=/Private']) expect((await page.request.get(u)).status(), u).toBe(404);
  expect(JSON.stringify(await (await page.request.get('/api/search?q=secret')).json())).not.toContain('secret');
  expect((await page.request.post('/api/mkdir', { data: { path: '/Files/new' } })).status()).toBe(403);

  // Change the password on one device. The other device must log in again.
  const other = await (await browser.newContext({ baseURL: 'http://127.0.0.1:8098' })).newPage();
  await login(other, 'first password');
  await expect(other.getByRole('heading', { name: 'Files' })).toBeVisible();
  await page.goto('/');
  await page.locator('.dock .path').click();
  await page.getByRole('button', { name: 'Account' }).click();
  await page.getByLabel('Current password').fill('first password');
  await page.getByLabel('New password').fill('second password');
  await page.getByRole('button', { name: 'Change password' }).click();
  await expect(page.getByText('Your password is changed')).toBeVisible();
  expect((await page.request.get('/api/list?p=/Files')).status()).toBe(200);
  expect((await other.request.get('/api/list?p=/Files')).status()).toBe(401);
  await login(other, 'first password');
  await expect(other.locator('.err')).toBeVisible();
  await other.getByLabel('Password').fill('second password');
  await other.getByRole('button', { name: 'Log in' }).click();
  await expect(other.getByRole('heading', { name: 'Files' })).toBeVisible();

  // The owner gives more access while the server runs, and then removes the user.
  koppu('', 'user', 'access', 'arun', 'Files=r', 'Private=rw');
  // The server reads these changes every 2 seconds.
  const status = (u: string) => expect.poll(async () => (await page.request.get(u)).status());
  await status('/raw/Private/secret.txt').toBe(200);
  koppu('third password\n', 'user', 'password', 'arun');
  await status('/api/list?p=/Files').toBe(401); // A new password from the owner ends all sessions.
  await login(page, 'third password');
  await expect(page.getByRole('heading', { name: 'Koppu' })).toBeVisible();
  koppu('', 'user', 'remove', 'arun');
  await status('/api/list?p=/Files').toBe(401);
});
