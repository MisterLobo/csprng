/**
 * Node-side loop harness (TKT-207g, 2026-10-16).
 *
 * Owns everything the specs need that is NOT the page-side peer logic:
 * venue env config (fail-closed with NOT-RUN reasons), the page-driver
 * bundle build, and the two-context browser launch.
 *
 * Driver bundle: `peer-driver.ts` plus the 207e modules it imports must run
 * inside Chromium (real `RTCPeerConnection`, real ICE, real
 * `crypto.subtle`), but `mediasoup-client` ships CJS only — no browser
 * import can reach it without a bundler. The bundler is the workspace's
 * already-adopted webpack 5 + babel toolchain (both MIT, both present;
 * zero new adoptions — license-first). The build runs in-process at venue
 * time and is content-hash cached under the OS tmpdir, so the tree gains
 * no artifacts and the AC bar command is unchanged. A missing toolchain
 * module fails the run LOUDLY (never vacuously, never skipped).
 *
 * STOP LINE implementation: connection-level failures (unreachable
 * signaling ingress, refused tickets) surface as `skip` with the exact
 * missing path/port/credential — the venue run records them NOT-RUN and
 * stops. Assertion-level failures (wrong router, zero counters, absent
 * markers) FAIL. The split lives in `isNotRunError`, mirroring the page
 * driver's `VENUE_UNREACHABLE` / `TICKET_REFUSED` codes.
 */

import { createHash, randomBytes } from 'crypto';
import { existsSync, mkdirSync, readFileSync, readdirSync } from 'fs';
import { tmpdir } from 'os';
import { join, resolve } from 'path';
import { chromium, type Browser, type Page } from '@playwright/test';
import type { Configuration } from 'webpack';
import type {
  BootReport,
  LeaveReport,
  LoopDriverApi,
  MediaReport,
  PeerBootArgs,
  PeerConsumeArgs,
} from './protocol';
import { DRIVER_GLOBAL } from './protocol';

/** Venue env contract — every value comes from the venue, none is invented. */
export interface LoopEnv {
  signalUrl: string;
  turnUrls: string[];
  ticketA: string;
  ticketB: string;
  ticketA2: string;
  ticketB2: string;
  relayTicketA: string;
  relayTicketB: string;
  opTimeoutMs: number;
}

const REQUIRED_VARS = [
  'RTC_SIGNAL_URL',
  'RTC_TURN_URLS',
  'RTC_TICKET_A',
  'RTC_TICKET_B',
  'RTC_TICKET_A2',
  'RTC_TICKET_B2',
  'RTC_RELAY_TICKET_A',
  'RTC_RELAY_TICKET_B',
] as const;

function reqEnv(name: string): string | null {
  const raw = process.env[name];
  if (typeof raw !== 'string' || raw.trim() === '') return null;
  return raw.trim();
}

/**
 * Read the venue env. Returns the parsed env, or the exact missing pieces
 * so the spec can `test.skip` with a NOT-RUN reason (STOP LINE).
 */
export function readLoopEnv(): { env: LoopEnv | null; missing: string[] } {
  const missing = REQUIRED_VARS.filter((v) => reqEnv(v) === null);
  if (missing.length > 0) return { env: null, missing: [...missing] };
  const turnUrls = (reqEnv('RTC_TURN_URLS') ?? '')
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
  if (turnUrls.length === 0)
    return { env: null, missing: ['RTC_TURN_URLS (no parsable URL)'] };
  const opTimeoutMs = Number(process.env['RTC_OP_TIMEOUT_MS'] ?? '30000');
  const get = (v: string): string => reqEnv(v) ?? '';
  return {
    env: {
      signalUrl: get('RTC_SIGNAL_URL'),
      turnUrls,
      ticketA: get('RTC_TICKET_A'),
      ticketB: get('RTC_TICKET_B'),
      ticketA2: get('RTC_TICKET_A2'),
      ticketB2: get('RTC_TICKET_B2'),
      relayTicketA: get('RTC_RELAY_TICKET_A'),
      relayTicketB: get('RTC_RELAY_TICKET_B'),
      opTimeoutMs:
        Number.isSafeInteger(opTimeoutMs) && opTimeoutMs > 0
          ? opTimeoutMs
          : 30000,
    },
    missing: [],
  };
}

/** Web app origin hosting the driver pages (secure context for subtle/GUM). */
export function baseUrl(): string {
  return process.env['BASE_URL'] ?? 'http://localhost:3000';
}

/** Print an AC marker to stdout (assertions live in the specs). */
export function emitMarker(marker: string): void {
  console.log(marker);
}

/** Fresh harness-mediated ephemeral media key, base64 (32 B). */
export function freshMediaKeyB64(): string {
  return randomBytes(32).toString('base64');
}

const DRIVER_REL = join('apps', 'web-e2e', 'src', 'rtc-driver');

/**
 * Workspace root without module-system-sensitive APIs (`__dirname` is CJS
 * only, `import.meta` is ESM only — this file must load under either
 * Playwright transform): walk up from the process CWD to the first
 * directory containing the driver sources. nx always runs targets from
 * the workspace root, so the first candidate hits; anything else fails
 * LOUD with the tried paths (never a silent wrong root).
 */
function workspaceRoot(): string {
  const candidates = [
    process.cwd(),
    resolve(process.cwd(), '..'),
    resolve(process.cwd(), '..', '..'),
  ];
  for (const c of candidates) {
    if (existsSync(join(c, DRIVER_REL, 'peer-driver.ts'))) return c;
  }
  throw new Error(
    `rtc-driver cannot locate the workspace (tried ${candidates.join(', ')}) — ` +
      `run the e2e target from the workspace root via nx`,
  );
}

/** Resolve a toolchain module dir or throw naming exactly what is absent. */
function requireToolDir(root: string, id: string): string {
  const dir = join(root, 'node_modules', id);
  if (!existsSync(join(dir, 'package.json')))
    throw new Error(
      `rtc-driver bundle toolchain missing module '${id}' ` +
        `(workspace has no new-dependency adoption on this ticket; ` +
        `restore the adopted toolchain and re-run)`,
    );
  return dir;
}

/** Read a toolchain module version for the bundle cache key. */
function toolVersion(root: string, id: string): string {
  const pkg = JSON.parse(
    readFileSync(join(requireToolDir(root, id), 'package.json'), 'utf8'),
  ) as { version: string };
  return pkg.version;
}

/** webpack compiler runner shape (in-process build, no CLI). */
type WebpackRunner = (config: Configuration) => {
  run: (
    cb: (
      err: Error | null,
      stats?: { hasErrors: () => boolean; toString: (opts: unknown) => string },
    ) => void,
  ) => void;
};

/**
 * Build (or reuse the cached) page-driver bundle. Returns the bundle file
 * path for `page.addScriptTag({ path })`.
 */
export async function ensurePeerDriverBundle(): Promise<string> {
  const root = workspaceRoot();
  const driverDir = join(root, DRIVER_REL);
  const entry = join(driverDir, 'peer-driver.ts');
  const rtcDir = join(root, 'apps', 'web', 'src', 'lib', 'rtc');
  const hash = createHash('sha1');
  hash.update(readFileSync(entry, 'utf8'));
  hash.update(readFileSync(join(driverDir, 'protocol.ts'), 'utf8'));
  for (const f of readdirSync(rtcDir).sort()) {
    if (f.endsWith('.ts') && !f.endsWith('.spec.ts'))
      hash.update(readFileSync(join(rtcDir, f), 'utf8'));
  }
  hash.update(
    `webpack@${toolVersion(root, 'webpack')}+babel@${toolVersion(root, '@babel/core')}`,
  );
  const digest = hash.digest('hex').slice(0, 16);
  const outDir = join(tmpdir(), `csprng-rtc-driver-${digest}`);
  const outFile = join(outDir, 'rtc-peer-driver.js');
  if (existsSync(outFile)) return outFile;
  mkdirSync(outDir, { recursive: true });

  const webpackMod = (await import('webpack')) as unknown as {
    default?: WebpackRunner;
  } & Record<string, unknown>;
  const webpackFn: WebpackRunner =
    typeof webpackMod === 'function'
      ? (webpackMod as unknown as WebpackRunner)
      : (webpackMod.default as WebpackRunner);
  const babelLoader = join(
    requireToolDir(root, 'babel-loader'),
    'lib',
    'index.js',
  );
  const presetEnv = requireToolDir(root, '@babel/preset-env');
  const presetTypescript = requireToolDir(root, '@babel/preset-typescript');
  const config: Configuration = {
    mode: 'development',
    devtool: false,
    target: 'web',
    entry,
    output: { path: outDir, filename: 'rtc-peer-driver.js' },
    resolve: {
      extensions: ['.ts', '.js'],
      modules: [join(root, 'node_modules'), 'node_modules'],
    },
    module: {
      rules: [
        {
          test: /\.tsx?$/,
          use: {
            loader: babelLoader,
            options: {
              presets: [
                [presetEnv, { targets: 'last 2 Chrome versions' }],
                presetTypescript,
              ],
            },
          },
        },
      ],
    },
  };
  await new Promise<void>((resolvePromise, rejectPromise) => {
    webpackFn(config).run((err, stats) => {
      if (err !== null && err !== undefined) {
        rejectPromise(err);
        return;
      }
      if (stats !== undefined && stats.hasErrors()) {
        rejectPromise(
          new Error(
            `rtc-driver bundle failed:\n${stats.toString({ colors: false })}`,
          ),
        );
        return;
      }
      resolvePromise();
    });
  });
  if (!existsSync(outFile))
    throw new Error(
      'rtc-driver bundle build reported success but emitted nothing',
    );
  return outFile;
}

export interface PeerPages {
  browser: Browser;
  pageA: Page;
  pageB: Page;
}

/**
 * Launch one chromium instance with fake media (deterministic frames) and
 * open two isolated contexts — the "two chromium contexts" of the ticket.
 * `--ignore-certificate-errors` is DEV-VENUE ONLY (self-signed ingress /
 * coturn TLS on the single-replica cluster); a venue with trusted certs
 * does not need it, and production must never set it.
 */
export async function launchPeerPages(bundlePath: string): Promise<PeerPages> {
  const browser = await chromium.launch({
    args: [
      '--use-fake-device-for-media-stream',
      '--use-fake-ui-for-media-stream',
      '--ignore-certificate-errors',
      '--autoplay-policy=no-user-gesture-required',
    ],
  });
  const pageA = await openDriverPage(browser, bundlePath);
  const pageB = await openDriverPage(browser, bundlePath);
  return { browser, pageA, pageB };
}

async function openDriverPage(
  browser: Browser,
  bundlePath: string,
): Promise<Page> {
  const context = await browser.newContext();
  await context.grantPermissions(['microphone']);
  const page = await context.newPage();
  // Absolute URL: this browser is launched by the harness (not the
  // fixture), so no baseURL applies — the web dev server from the
  // playwright `webServer` block provides the secure context.
  await page.goto(`${baseUrl()}/`);
  await page.addScriptTag({ path: bundlePath });
  const present = await page.evaluate(
    (global: string) =>
      (window as unknown as Record<string, unknown>)[global] !== undefined,
    DRIVER_GLOBAL,
  );
  if (!present)
    throw new Error(
      `page driver global ${DRIVER_GLOBAL} absent after script inject`,
    );
  return page;
}

export async function bootPeer(
  page: Page,
  args: PeerBootArgs,
): Promise<BootReport> {
  return page.evaluate<BootReport, { global: string; args: PeerBootArgs }>(
    ({ global, args: a }) => {
      const driver = (
        window as unknown as Record<string, LoopDriverApi | undefined>
      )[global];
      if (driver === undefined)
        throw new Error(`page driver global ${global} absent`);
      return driver.bootAndProduce(a);
    },
    { global: DRIVER_GLOBAL, args },
  );
}

export async function consumePeer(
  page: Page,
  args: PeerConsumeArgs,
): Promise<MediaReport> {
  return page.evaluate<MediaReport, { global: string; args: PeerConsumeArgs }>(
    ({ global, args: a }) => {
      const driver = (
        window as unknown as Record<string, LoopDriverApi | undefined>
      )[global];
      if (driver === undefined)
        throw new Error(`page driver global ${global} absent`);
      return driver.consumeAndVerifyMedia(a);
    },
    { global: DRIVER_GLOBAL, args },
  );
}

export async function leavePeer(
  page: Page,
  opTimeoutMs: number,
): Promise<LeaveReport> {
  return page.evaluate<LeaveReport, { global: string; ms: number }>(
    ({ global, ms }) => {
      const driver = (
        window as unknown as Record<string, LoopDriverApi | undefined>
      )[global];
      if (driver === undefined)
        throw new Error(`page driver global ${global} absent`);
      return driver.leaveAndDispose(ms);
    },
    { global: DRIVER_GLOBAL, ms: opTimeoutMs },
  );
}

/**
 * STOP LINE split: page errors whose message carries a connection-level
 * code are NOT-RUN (skip); everything else fails the run.
 */
export function pageErrorNotRunReason(e: unknown): string | null {
  const msg = e instanceof Error ? e.message : String(e);
  if (
    msg.startsWith('PeerError: VENUE_UNREACHABLE') ||
    msg.startsWith('VENUE_UNREACHABLE')
  )
    return `NOT-RUN: venue unreachable — ${msg}`;
  if (
    msg.startsWith('PeerError: TICKET_REFUSED') ||
    msg.startsWith('TICKET_REFUSED') ||
    /connect refused|unauthorized/i.test(msg)
  )
    return `NOT-RUN: ticket refused or missing issuance path — ${msg}`;
  return null;
}

/**
 * Missing Playwright browser executable on the runner (STOP LINE "missing
 * path"): NOT-RUN naming the install step, never a red plane.
 */
export function browserMissingNotRunReason(e: unknown): string | null {
  const msg = e instanceof Error ? e.message : String(e);
  if (
    /executable doesn't exist|has not been found|playwright install/i.test(msg)
  )
    return `NOT-RUN: chromium executable absent on this runner — run 'npx playwright install chromium' — ${msg}`;
  return null;
}
