import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: 'e2e',
  reporter: 'line',
  fullyParallel: false, // One server and one folder for all tests.
  workers: 1,
  timeout: 30_000,
  expect: { timeout: 6_000 },
  use: { baseURL: 'http://127.0.0.1:8099', trace: 'retain-on-failure' },
  projects: [
    { name: 'phone', use: { viewport: { width: 360, height: 780 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true } },
    { name: 'desktop', use: { viewport: { width: 1440, height: 900 } } },
    { name: 'iphone', use: { browserName: 'webkit', viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true } },
    { name: 'firefox', use: { browserName: 'firefox', viewport: { width: 1440, height: 900 } } },
  ],
  webServer: [
    { command: 'node e2e/server.mjs', url: 'http://127.0.0.1:8099/healthz', reuseExistingServer: false, timeout: 60_000 },
    { command: 'node e2e/server.mjs', env: { E2E_PORT: '8098', E2E_AUTH: 'password' }, url: 'http://127.0.0.1:8098/healthz', reuseExistingServer: false },
  ],
});
