/**
 * Test-only hermetic OPAQUE dummy server (TKT-111).
 *
 * Speaks OUR gateway envelope (`POST /api/v1/auth/enroll`, `POST /api/v1/auth/login`)
 * as a thin field-name adapter over the REAL `opaque.server.*` crypto from the
 * in-tree `@serenity-kit/opaque` module (same version the browser client uses).
 *
 * - Pure ephemeral in-memory store per run. NO file persistence, NO login TTL.
 * - No-enumeration: unknown-sub login starts return 200 dummy bytes (same
 *   observable shape as the real gateway), so the client fail-safes generically.
 * - IDENTIFIERS (verified 2026-09-16 against installed @serenity-kit/opaque
 *   1.1.0): the handshake ONLY completes when dummy and client agree.
 *   (a) With client identifiers {client:sub} (opaque-client.ts as of ticket
 *   writing), the dummy had to pass matching `identifiers:{client:sub}` to
 *   `server.startLogin`/`server.finishLogin` — omitting them reproduced the
 *   TKT-110 `finishLogin -> undefined` failure (negative control confirmed).
 *   (b) The worktree client has since DROPPED identifiers entirely (mid-flight
 *   TKT-110 debugging: conversions commented out, identifiers removed), so
 *   the dummy now passes NONE (upstream server default) — passing
 *   {client:sub} against the identifier-less client fails symmetrically.
 *   Rule: mirror the CURRENT client exactly; never the reverse. Registration
 *   needs none either way — `createRegistrationResponse` takes no identifiers
 *   param, and identifier-less finishRegistration verifies against it.
 * - Dummy-minted login tokens are NOT Core JWTs: spike assertions must stop at
 *   cookie + success UI and NEVER touch /dashboard.
 *
 * Zero dependencies (node:http only). Never imported by product code.
 */

import http from 'node:http';
import crypto from 'node:crypto';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);

function loadOpaque() {
  try {
    return {
      mod: require('@serenity-kit/opaque'),
      version: require('@serenity-kit/opaque/package.json').version,
      via: 'resolved @serenity-kit/opaque',
    };
  } catch {
    // Fallback to the pinned in-tree copy used by apps/web.
    const dir = path.resolve(
      here,
      '..',
      '..',
      'web',
      'node_modules',
      '@serenity-kit',
      'opaque',
    );
    return {
      mod: require(dir),
      version: require(path.join(dir, 'package.json')).version,
      via: dir,
    };
  }
}

const { mod: opaque, version: OPAQUE_VERSION, via } = loadOpaque();
await opaque.ready;

const PORT = Number(process.env['DUMMY_OPAQUE_PORT'] ?? 3031);
const serverSetup = opaque.server.createSetup(); // ephemeral per run

/** sub -> { record: base64url registrationRecord } (no TTL, no persistence). */
const users = new Map();
/** attempt_id (base64url) -> { serverLoginState, sub } (no TTL). */
const logins = new Map();

const log = (...args) => console.log('[dummy-opaque]', ...args);

/** Normalize standard-base64 or base64url input to unpadded base64url (WASM input shape). */
function toBase64Url(s) {
  return String(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=/g, '');
}

function decodeLen16(attemptId) {
  try {
    const normalized = toBase64Url(attemptId)
      .replace(/-/g, '+')
      .replace(/_/g, '/');
    const padded = normalized + '='.repeat((4 - (normalized.length % 4)) % 4);
    return Buffer.from(padded, 'base64').length;
  } catch {
    return -1;
  }
}

function readBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    let size = 0;
    req.on('data', (c) => {
      size += c.length;
      if (size > 64 * 1024) {
        reject(new Error('body too large'));
        req.destroy();
        return;
      }
      chunks.push(c);
    });
    req.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
    req.on('error', reject);
  });
}

function send(res, status, obj, origin) {
  const body = JSON.stringify(obj);
  res.writeHead(status, {
    'Content-Type': 'application/json',
    'Content-Length': Buffer.byteLength(body),
    'Access-Control-Allow-Origin': origin ?? '*',
    'Access-Control-Allow-Methods': 'GET, POST, OPTIONS',
    'Access-Control-Allow-Headers':
      'Content-Type, Authorization, Idempotency-Key',
  });
  res.end(body);
}

const errEnvelope = (code, message) => ({
  code,
  message,
  request_id: crypto.randomUUID(),
});

function validSub(sub) {
  return typeof sub === 'string' && sub.length > 0 && sub.length <= 256;
}

const server = http.createServer(async (req, res) => {
  const origin = req.headers.origin ?? '*';
  if (req.method === 'OPTIONS') {
    res.writeHead(204, {
      'Access-Control-Allow-Origin': origin,
      'Access-Control-Allow-Methods': 'GET, POST, OPTIONS',
      'Access-Control-Allow-Headers':
        'Content-Type, Authorization, Idempotency-Key',
      'Content-Length': '0',
    });
    res.end();
    return;
  }

  const url = new URL(req.url ?? '/', 'http://dummy');
  if (req.method === 'GET' && url.pathname === '/health') {
    send(res, 200, { ok: true, users: users.size }, origin);
    return;
  }

  if (req.method !== 'POST') {
    send(res, 404, errEnvelope('not_found', 'Not found.'), origin);
    return;
  }

  let body;
  try {
    body = JSON.parse(await readBody(req));
  } catch {
    send(
      res,
      400,
      errEnvelope('validation_failed', 'request body required'),
      origin,
    );
    return;
  }

  // --- POST /api/v1/auth/enroll (multiplexed start/finish, mirrors gateway dto) ---
  if (url.pathname === '/api/v1/auth/enroll') {
    if (typeof body.registration_request === 'string') {
      const { sub, registration_request } = body;
      if (!validSub(sub)) {
        send(
          res,
          400,
          errEnvelope('validation_failed', 'sub is required'),
          origin,
        );
        return;
      }
      try {
        const out = opaque.server.createRegistrationResponse({
          serverSetup,
          userIdentifier: sub,
          registrationRequest: toBase64Url(registration_request),
        });
        log(`POST /api/v1/auth/enroll start sub=${sub} -> 200`);
        send(
          res,
          200,
          { registration_response: out.registrationResponse },
          origin,
        );
      } catch {
        log(`POST /api/v1/auth/enroll start sub=${sub} -> 400 crypto`);
        send(
          res,
          400,
          errEnvelope(
            'validation_failed',
            'registration_request must be base64 bytes',
          ),
          origin,
        );
      }
      return;
    }
    if (typeof body.registration_upload === 'string') {
      const { sub, registration_upload } = body;
      if (!validSub(sub)) {
        send(
          res,
          400,
          errEnvelope('validation_failed', 'sub is required'),
          origin,
        );
        return;
      }
      users.set(sub, { record: toBase64Url(registration_upload) });
      log(
        `POST /api/v1/auth/enroll finish sub=${sub} -> 200 {registered:true} (users=${users.size})`,
      );
      send(res, 200, { registered: true }, origin);
      return;
    }
    send(
      res,
      400,
      errEnvelope(
        'validation_failed',
        'body must carry registration_request or registration_upload, not both',
      ),
      origin,
    );
    return;
  }

  // --- POST /api/v1/auth/login (multiplexed start/finish, mirrors gateway dto) ---
  if (url.pathname === '/api/v1/auth/login') {
    if (typeof body.credential_request === 'string') {
      const { sub, credential_request } = body;
      if (!validSub(sub)) {
        send(
          res,
          400,
          errEnvelope('validation_failed', 'sub is required'),
          origin,
        );
        return;
      }
      const attemptId = crypto.randomBytes(16).toString('base64url');
      const stored = users.get(sub);
      if (!stored) {
        // No-enumeration: same 200 shape as an enrolled start; unusable bytes.
        const dummyBytes = crypto.randomBytes(64).toString('base64url');
        log(
          `POST /api/v1/auth/login start sub=${sub} unknown -> 200 dummy-bytes (no-enumeration)`,
        );
        send(
          res,
          200,
          { attempt_id: attemptId, credential_response: dummyBytes },
          origin,
        );
        return;
      }
      try {
        const out = opaque.server.startLogin({
          serverSetup,
          registrationRecord: stored.record,
          startLoginRequest: toBase64Url(credential_request),
          userIdentifier: sub,
          // No identifiers: mirrors the current identifier-less client.
        });
        logins.set(attemptId, { serverLoginState: out.serverLoginState, sub });
        log(
          `POST /api/v1/auth/login start sub=${sub} -> 200 (pending=${logins.size})`,
        );
        send(
          res,
          200,
          { attempt_id: attemptId, credential_response: out.loginResponse },
          origin,
        );
      } catch {
        log(`POST /api/v1/auth/login start sub=${sub} -> 400 crypto`);
        send(
          res,
          400,
          errEnvelope(
            'validation_failed',
            'credential_request must be base64 bytes',
          ),
          origin,
        );
      }
      return;
    }
    if (typeof body.attempt_id === 'string') {
      const { attempt_id, credential_finalization } = body;
      if (
        decodeLen16(attempt_id) !== 16 ||
        typeof credential_finalization !== 'string' ||
        credential_finalization.length === 0
      ) {
        send(
          res,
          400,
          errEnvelope(
            'validation_failed',
            'attempt_id must be 16 base64 bytes',
          ),
          origin,
        );
        return;
      }
      const pending = logins.get(attempt_id);
      if (!pending) {
        log(`POST /api/v1/auth/login finish attempt=invalid -> 401`);
        send(
          res,
          401,
          errEnvelope('invalid_or_expired', 'Authentication failed.'),
          origin,
        );
        return;
      }
      logins.delete(attempt_id); // one-shot
      try {
        opaque.server.finishLogin({
          serverLoginState: pending.serverLoginState,
          finishLoginRequest: toBase64Url(credential_finalization),
          // No identifiers: mirrors the current identifier-less client.
        });
      } catch {
        log(
          `POST /api/v1/auth/login finish sub=${pending.sub} -> 401 bad-finalization`,
        );
        send(
          res,
          401,
          errEnvelope('invalid_or_expired', 'Authentication failed.'),
          origin,
        );
        return;
      }
      const token = crypto.randomBytes(32).toString('base64url');
      log(
        `POST /api/v1/auth/login finish sub=${pending.sub} -> 200 token (dummy-minted, NOT a Core JWT)`,
      );
      send(
        res,
        200,
        {
          token,
          token_type: 'Bearer',
          expires_in: 3600,
          subject: pending.sub,
          tenant_id: 'spike-tenant',
          roles: ['user'],
        },
        origin,
      );
      return;
    }
    send(
      res,
      400,
      errEnvelope('validation_failed', 'body must carry sub or attempt_id'),
      origin,
    );
    return;
  }

  send(res, 404, errEnvelope('not_found', 'Not found.'), origin);
});

server.listen(PORT, '127.0.0.1', () => {
  log(
    `boot opaque=${OPAQUE_VERSION} via ${via} port=${PORT} (ephemeral mem store, no TTL)`,
  );
});
