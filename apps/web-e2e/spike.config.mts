import { defineConfig, devices } from '@playwright/test';

/**
 * Hermetic spike config (TKT-111) — chromium-only.
 *
 * Runs `src/auth/spike-e2e.spec.ts` against a test-only dummy OPAQUE server
 * (`apps/web-e2e/dummy-opaque/server.mjs`, port 3031) with the web app served
 * on port 3100 and `NEXT_PUBLIC_GATEWAY_URL` pointed at the dummy for THIS
 * run only. Browser auth traffic physically cannot reach the real backend
 * (`:3001`); shared configs (`playwright.config.mts`, `minimal.config.mts`)
 * stay pristine.
 *
 * `reuseExistingServer: true` so a manually pre-started pair (same ports +
 * same env) is reused for log-capture runs; otherwise Playwright spawns both.
 * Commands are relative to this config's directory (Playwright's default
 * `cwd`); no node: imports so the file stays clean under the e2e tsconfig.
 */
const DUMMY_URL = 'http://localhost:3031';
const WEB_URL = 'http://localhost:3100';

export default defineConfig({
  testDir: './src',
  testMatch: '**/spike-e2e.spec.ts',
  use: {
    baseURL: WEB_URL,
    trace: 'on-first-retry',
  },
  webServer: [
    {
      command: 'node dummy-opaque/server.mjs',
      url: `${DUMMY_URL}/health`,
      env: { DUMMY_OPAQUE_PORT: '3031' },
      reuseExistingServer: true,
    },
    {
      // Independent app copy on :3100 (see run-spike-web.mjs header for why:
      // the shared dev dir's lock/bundle cannot serve the spike's env).
      // Direct next binary (not `nx run`: pre-existing broken nx project
      // graph from apps/ops build artifacts), webpack mode (Turbopack
      // forbids node_modules symlinks escaping the project root).
      command: 'node dummy-opaque/run-spike-web.mjs --port 3100',
      url: `${WEB_URL}/auth/login`,
      env: {
        PORT: '3100',
        NEXT_PUBLIC_GATEWAY_URL: DUMMY_URL,
        NEXT_PUBLIC_TENANT_DOMAIN: 'localhost',
      },
      reuseExistingServer: true,
    },
  ],
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
