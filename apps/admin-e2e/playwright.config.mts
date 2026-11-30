import { defineConfig, devices } from '@playwright/test';

/**
 * TKT-316f AC7 — fee-scoped live Playwright harness.
 *
 * The admin app is ALREADY RUNNING on port 3002 (reused, never started or
 * restarted by this config). There is deliberately no `webServer` block.
 * The Nx `@nx/playwright` plugin infers the `e2e` target from this config's
 * filename; no project.json is needed. `nxE2EPreset` is intentionally NOT
 * imported: at this HEAD its `@nx/devkit` chain crashes the Playwright
 * loader (`TypeError: Cannot convert undefined or null to object` in
 * nx/dist/src/native/index.js) — the same failure the sibling web-e2e
 * config shows. A plain defineConfig keeps the harness runnable.
 *
 * `.mts` is required so Playwright's ESM loader loads the config directly.
 */
const baseURL = process.env['BASE_URL'] || 'http://localhost:3002';

export default defineConfig({
  testDir: './src',
  outputDir: 'test-output/playwright/output',
  reporter: [
    ['list'],
    ['html', { outputFolder: 'test-output/playwright/report', open: 'never' }],
  ],
  forbidOnly: !!process.env['CI'],
  retries: 0,
  use: {
    baseURL,
    trace: 'on-first-retry',
  },
  // One browser, one worker: the invite is single-use and the fee PATCH is
  // asserted by exact count, so no parallel interleaving is permitted.
  workers: 1,
  fullyParallel: false,
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],
});
