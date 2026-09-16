/**
 * Test-only spike web launcher (TKT-111).
 *
 * Serves an independent copy of the web app for the hermetic spike run.
 * Why a copy: the shared dev server (if any) holds the Next dev lock for
 * `apps/web`, and its bundle bakes ITS OWN `NEXT_PUBLIC_*` env — the spike
 * needs `NEXT_PUBLIC_GATEWAY_URL` pointed at the dummy OPAQUE server.
 * Copying the app tree leaves every product file untouched while giving this
 * run a private `.next` lock dir and a privately-baked bundle.
 *
 * Copies: src, public, configs. Mirrors node_modules entries by name (plus
 * TS/@types seeds from the workspace root so Next never auto-installs).
 * All other env (notably NEXT_PUBLIC_GATEWAY_URL / NEXT_PUBLIC_TENANT_DOMAIN)
 * passes through from the caller (Playwright webServer `env`).
 *
 * Usage: node apps/web-e2e/dummy-opaque/run-spike-web.mjs [--port 3100]
 *        [--app apps/web] [--workdir <dir>]
 */

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const workspaceRoot = path.resolve(here, '..', '..', '..');

function arg(name, fallback) {
  const i = process.argv.indexOf(name);
  return i >= 0 && process.argv[i + 1] ? process.argv[i + 1] : fallback;
}

const port = arg('--port', process.env['SPIKE_WEB_PORT'] ?? '3100');
const appDir = path.resolve(workspaceRoot, arg('--app', 'apps/web'));
const workDir = path.resolve(
  arg('--workdir', path.join(os.tmpdir(), 'csprng-spike-web')),
);

const COPY_ENTRIES = [
  'src',
  'public',
  'next.config.js',
  'postcss.config.mjs',
  'tailwind.config.mjs',
  'tsconfig.json',
  'next-env.d.ts',
  '.env',
];

fs.rmSync(workDir, { recursive: true, force: true });
fs.mkdirSync(workDir, { recursive: true });
for (const entry of COPY_ENTRIES) {
  const from = path.join(appDir, entry);
  if (!fs.existsSync(from)) continue;
  fs.cpSync(from, path.join(workDir, entry), { recursive: true });
}
const appModules = path.join(appDir, 'node_modules');
const rootModules = path.join(workspaceRoot, 'node_modules');
const workModules = path.join(workDir, 'node_modules');
fs.mkdirSync(workModules, { recursive: true });
// Mirror every app module entry by name (webpack follows these exactly like a
// dir symlink, which Turbopack forbids). A per-name mirror additionally lets
// us seed packages the pnpm-isolated app tree lacks, so Next's
// hasNecessaryDependencies check passes and its dependency auto-installer
// NEVER fires (it once wrote typescript@latest into the product tree).
for (const entry of fs.readdirSync(appModules)) {
  const link = path.join(workModules, entry);
  if (!fs.existsSync(link)) {
    fs.symlinkSync(path.join(appModules, entry), link);
  }
}
// Seed from the workspace root when the app tree lacks them.
const seedGroups = [
  ['typescript'],
  ['@types', 'react'],
  ['@types', 'node'],
  ['@types', 'react-dom'],
];
for (const parts of seedGroups) {
  const link = path.join(workModules, ...parts);
  if (fs.existsSync(link)) continue;
  const src = path.join(rootModules, ...parts);
  if (!fs.existsSync(src)) continue;
  fs.mkdirSync(path.dirname(link), { recursive: true });
  fs.symlinkSync(src, link);
}
// The copied tsconfig extends ../../tsconfig.base.json, which escapes the
// copy dir — repoint it at the workspace base config (ephemeral copy only).
try {
  const tsconfigPath = path.join(workDir, 'tsconfig.json');
  const tsconfig = JSON.parse(fs.readFileSync(tsconfigPath, 'utf8'));
  if (
    typeof tsconfig.extends === 'string' &&
    tsconfig.extends.startsWith('.')
  ) {
    tsconfig.extends = path.resolve(appDir, tsconfig.extends);
    fs.writeFileSync(tsconfigPath, JSON.stringify(tsconfig, null, 2));
  }
} catch {
  // No tsconfig in the copy — nothing to repoint.
}
const tailwindPluginDir = fs.realpathSync(
  path.join(appModules, '@tailwindcss', 'postcss'),
);
// Absolute FILE path: Next's loadPlugin uses require.resolve(name, {paths})
// which fails for directory paths — a file path resolves verbatim.
const tailwindPlugin = path.join(tailwindPluginDir, 'dist', 'index.js');
fs.writeFileSync(
  path.join(workDir, 'postcss.config.mjs'),
  `export default { plugins: { ${JSON.stringify(tailwindPlugin)}: {} } };\n`,
);

const nextBin = path.join(
  appDir,
  'node_modules',
  'next',
  'dist',
  'bin',
  'next',
);
if (!fs.existsSync(nextBin)) {
  console.error(`[spike-web] next binary not found at ${nextBin}`);
  process.exit(1);
}

console.log(`[spike-web] serving ${appDir} copy at ${workDir} on :${port}`);
const child = spawn(
  process.execPath,
  // --webpack: Turbopack forbids node_modules symlinks escaping the project
  // root (FATAL); webpack follows them. Test-only serving concern.
  [nextBin, 'dev', workDir, '--port', String(port), '--webpack'],
  {
    stdio: 'inherit',
    env: process.env,
  },
);
child.on('exit', (code) => process.exit(code ?? 1));
// Forward signals so killing this wrapper never orphans the dev server.
for (const sig of ['SIGTERM', 'SIGINT']) {
  process.on(sig, () => {
    child.kill(sig);
  });
}
