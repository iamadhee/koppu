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
