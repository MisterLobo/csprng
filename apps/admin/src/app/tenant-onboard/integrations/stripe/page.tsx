'use client';

/**
 * Tenant-admin onboard Stripe integration (TKT-316r paste slice).
 *
 * The paste block wraps the tenant's restricted access key LOCALLY in this
 * browser and sends exactly one opaque blob — `{ct, wrap_kid}` — to
 * the ops absorber. Plaintext never leaves component state into any
 * serialization surface, is never logged, and is zeroized at call end.
 * The page never renders key bytes, never renders a kid, and renders the
 * pubkey DER half byte-exactly (base64) after the fetch, per AC1.
 *
 * The wrap binding (kid mint) needs the tenant's opaque id, which the
 * pubkey endpoint does NOT carry at HEAD (it serves `application/octet-stream`
 * DER bytes only — see `lib/market-wrap/types.ts`); the tid rides the
 * already-frozen same-origin `GET /v1/tenants/{slug}` contract (`getTenant`,
 * the onboarding family's hydration precedent). The market KEK version
 * stays `v1` until a dedicated rotation ruling bumps it.
 *
 * Refusals render `code` only (plus `request_id` when the envelope carries
 * one) — never `message`, `detail`, `stack`, driver text, or anything from
 * the provider. Error bytes from the boundary fail closed.
 */

import { useCallback, useRef, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { useStore } from 'zustand';

import { createStripeUiStore } from '@/lib/stores/integrations-stripe';

import {
  attachCsrfToken,
  newRequestId,
  opsBase,
  tenantJourneyApi,
} from '@/lib/tenant-journey/api';
import {
  bytesToBase64,
  computeWrap,
  toPlaintextKey,
  MarketWrapKeyRefusal,
} from '@/lib/market-wrap/wrap';
import type { WrapBody } from '@/lib/market-wrap/types';

import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzAlertSuccess,
  wzBody,
  wzBtn,
  wzBtnPrimary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzInput,
  wzLabel,
  wzPage,
} from '@/app/onboarding/wizard-ui';

const PUBKEY_CONTENT_TYPE = 'application/octet-stream';
const STORED_LINE = 'Stored — blob ready for mint (masked prefix/suffix only)';

interface WireError {
  code: string;
  requestId?: string;
}

/** Code-only failure class for this wire. Never reads `message`. */
function codeOnlyError(resp: Response): WireError {
  switch (resp.status) {
    case 400:
      return { code: 'validation_failed' };
    case 404:
      return { code: 'not_found' };
    case 503:
      return { code: 'upstream_unavailable' };
    default:
      return { code: 'unexpected_error' };
  }
}

async function readEnvelopeCode(resp: Response): Promise<WireError> {
  let code: string | null = null;
  let requestId: string | undefined;
  try {
    const body = (await resp.json()) as {
      code?: unknown;
      request_id?: unknown;
    } | null;
    if (body && typeof body.code === 'string' && body.code.length > 0) {
      code = body.code;
    }
    if (
      body &&
      typeof body.request_id === 'string' &&
      body.request_id.length > 0
    ) {
      requestId = body.request_id;
    }
  } catch {
    // Non-JSON body — fall back to the status-class mapping, code only.
  }
  return code ? { code, requestId } : { ...codeOnlyError(resp), requestId };
}

export default function TenantOnboardStripePage() {
  const searchParams = useSearchParams();
  const slug = searchParams?.get('slug') ?? '';

  const [stored, setStored] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<WireError | null>(null);
  const [input, setInput] = useState('');
  const [pubkeyB64, setPubkeyB64] = useState<string | null>(null);

  // Bounded ephemeral UI state (ADR-034 D1): instance-scoped store — the
  // payout/settlement selectors die with the component and carry no
  // server value. The paste itself never lives in the store.
  const storeRef = useRef(createStripeUiStore());
  const s_ = useStore(storeRef.current, (st) => st);
  const payout = s_.payout;
  const settlement = s_.settlement;
  const setPayout = s_.setPayout;
  const setSettlement = s_.setSettlement;

  const resetForRepaste = useCallback(() => {
    setStored(false);
    setError(null);
    setInput('');
    setPubkeyB64(null);
  }, []);

  const onWrap = useCallback(async () => {
    if (busy) return;
    setError(null);
    const trimmed = input.trim();

    // Loud refusal of full-access secret keys — before any network call.
    if (trimmed.startsWith('sk_')) {
      setError({
        code: 'full_access_refused',
      });
      return;
    }

    if (!slug) {
      setError({ code: 'missing_slug' });
      return;
    }

    // Mint the branded carrier early so the paste never flows as a plain
    // string past this point (and zeroizes at call end).
    let carrier: ReturnType<typeof toPlaintextKey> | null = null;
    try {
      carrier = toPlaintextKey(trimmed);
    } catch (err) {
      setError({
        code: err instanceof MarketWrapKeyRefusal ? err.reason : 'key_rejected',
      });
      return;
    }

    setBusy(true);
    try {
      // 1 + 2. Pubkey fetch — octet-stream DER bytes only at HEAD.
      const pubkeyResp = await fetch(
        `${opsBase()}/v1/tenants/${encodeURIComponent(slug)}/stripe/market-wrap-pubkey`,
        {
          method: 'GET',
          credentials: 'same-origin',
          headers: { 'x-request-id': newRequestId() },
        },
      );
      if (!pubkeyResp.ok) {
        setError(await readEnvelopeCode(pubkeyResp));
        return;
      }
      const contentType = pubkeyResp.headers.get('Content-Type') ?? '';
      if (!contentType.toLowerCase().includes(PUBKEY_CONTENT_TYPE)) {
        // Fail closed — never parse a non-octet-stream body as key bytes.
        setError({ code: 'unexpected_error' });
        return;
      }
      const derBytes = new Uint8Array(await pubkeyResp.arrayBuffer());
      if (derBytes.length === 0) {
        setError({ code: 'unexpected_error' });
        return;
      }
      // AC1 — byte-exact base64 render; never a placeholder fiction.
      setPubkeyB64(bytesToBase64(derBytes));

      // The kid mint needs the tenant's opaque id; the pubkey wire does
      // not carry it (HEAD truth) — resolve via the frozen tenant GET.
      const detail = await tenantJourneyApi.getTenant(slug);

      // 3. Local wrap — plaintext never leaves component memory.
      //    The fetched DER SPKI public half is imported in-memory,
      //    used once, never persisted, never re-encoded.
      const wrapped = await computeWrap(carrier, derBytes, {
        tenantId: detail.id,
      });
      carrier = null; // zeroized inside computeWrap's finally

      // 4. Opaque POST — exactly {ct, wrap_kid}; the slug rides
      //    the URL path only.
      const body: WrapBody = {
        ct: wrapped.ct,
        wrap_kid: wrapped.wrap_kid,
      };
      const headers: Record<string, string> = {
        'Content-Type': 'application/json',
        'x-request-id': newRequestId(),
      };
      attachCsrfToken(headers, 'POST');
      const postResp = await fetch(
        `${opsBase()}/v1/tenants/${encodeURIComponent(slug)}/stripe/market-wrap`,
        {
          method: 'POST',
          credentials: 'same-origin',
          headers,
          body: JSON.stringify(body),
        },
      );
      if (postResp.status !== 200) {
        setError(await readEnvelopeCode(postResp));
        return;
      }
      const postBody = (await postResp.json().catch(() => null)) as {
        wrapped?: unknown;
      } | null;
      if (!postBody || postBody.wrapped !== true) {
        setError({ code: 'unexpected_error' });
        return;
      }
      setStored(true);
      setInput('');
    } catch (err) {
      // JourneyApiError carries the boundary `code`; anything else fails
      // closed to a generic class. `message` is never read into the UI.
      const code =
        err &&
        typeof err === 'object' &&
        'code' in err &&
        typeof (err as { code?: unknown }).code === 'string'
          ? ((err as { code: string }).code as string)
          : 'unexpected_error';
      const requestId =
        err &&
        typeof err === 'object' &&
        'requestId' in err &&
        typeof (err as { requestId?: unknown }).requestId === 'string'
          ? (err as { requestId: string }).requestId
          : undefined;
      setError({ code, requestId });
    } finally {
      carrier?.fill?.(0);
      setBusy(false);
    }
  }, [busy, input, slug]);

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Stripe — payments</h1>
          <p className={wzHeaderSub}>
            Restricted access key paste. The key is encrypted locally in this
            browser and stored only as an opaque blob — plaintext never crosses
            the wire.
          </p>
        </div>
        <div className={wzBody}>
          {error ? (
            <div className={`${wzAlert} ${wzAlertError}`} role="alert">
              <p className="m-0 font-semibold">Refusal ({error.code}).</p>
              {error.requestId ? (
                <p className="m-0 mt-1 text-xs opacity-80">
                  Request id: {error.requestId}
                </p>
              ) : null}
            </div>
          ) : null}

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-mode">
              Mode
            </label>
            <input
              id="stripe-mode"
              className={wzInput}
              type="text"
              readOnly
              autoComplete="off"
              aria-readonly="true"
              value="Test (testmode) — pre-configured by the platform"
            />
            <p className={wzHelp}>
              Not editable here. Live mode requires the TKT-156c cutover, not
              this page.
            </p>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-webhook-endpoint">
              Webhook endpoint
            </label>
            <input
              id="stripe-webhook-endpoint"
              className={wzInput}
              type="text"
              readOnly
              autoComplete="off"
              aria-readonly="true"
              value={`${opsBase()}/v1/stripe/webhook`}
            />
            <p className={wzHelp}>
              Display-only. Signature-verified webhook with persistent event.id
              dedup (verify → dedup → assert → transition). Path reserved by
              TKT-156b; not verified or configured from this page.
            </p>
          </div>

          {stored ? (
            <div
              className={`${wzAlert} ${wzAlertSuccess}`}
              role="status"
              data-testid="market-wrap-receipt"
            >
              <p className="m-0 font-semibold">{STORED_LINE}</p>
              <button
                type="button"
                className="mt-3 text-[13px] font-semibold text-brand underline underline-offset-2"
                onClick={resetForRepaste}
              >
                Wrap another key
              </button>
            </div>
          ) : (
            <div className={wzField} data-testid="market-wrap-block">
              <label className={wzLabel} htmlFor="market-wrap-key">
                Market restricted key
              </label>
              <div className="flex gap-2 max-[480px]:flex-col">
                <input
                  id="market-wrap-key"
                  className={wzInput}
                  type="password"
                  autoComplete="off"
                  autoCorrect="off"
                  autoCapitalize="off"
                  spellCheck={false}
                  value={input}
                  onChange={(event) => setInput(event.target.value)}
                  aria-describedby="market-wrap-key-help"
                />
                <button
                  type="button"
                  className={`${wzBtn} ${wzBtnPrimary} shrink-0`}
                  disabled={busy || input.trim().length === 0}
                  onClick={() => void onWrap()}
                >
                  {busy ? 'Wrapping…' : 'Wrap key'}
                </button>
              </div>
              <p className={wzHelp} id="market-wrap-key-help">
                Paste the restricted access key once — full-access keys are
                refused. The paste is encrypted in this browser; only an opaque
                ciphertext blob is sent. Nothing is minted or billed from this
                page.
              </p>
            </div>
          )}

          {pubkeyB64 ? (
            <div className={wzField} data-testid="market-wrap-pubkey-der">
              <span className={wzLabel}>
                Public key half (byte-exact base64)
              </span>
              <code className="block max-h-40 overflow-auto break-all rounded-input border border-slate-200 bg-slate-50 p-3 font-mono text-[11px] leading-relaxed dark:border-slate-700 dark:bg-slate-800">
                {pubkeyB64}
              </code>
              <p className={wzHelp}>
                The public half the blob was sealed against. Safe to read — it
                authorises nothing on its own.
              </p>
            </div>
          ) : null}

          {/* Authorized scopes (ADR-041f D6 + ADR-041g reviewed 2026-11-16),
              in the pinned order. Nothing here collects, transmits or
              saves anything. */}
          <div className={wzField} data-testid="authorized-scope-checkboxes">
            <span className={wzLabel}>Authorized scopes (inert)</span>
            <div className="mt-2 flex flex-col gap-2">
              <label
                className="flex items-start gap-2 text-sm text-slate-800 dark:text-slate-100"
                htmlFor="scope-identity"
              >
                <input
                  id="scope-identity"
                  type="checkbox"
                  disabled
                  aria-disabled="true"
                />
                <span>
                  I authorize CSPRNG to perform Identity checks on behalf of
                  this account
                </span>
              </label>
              <label
                className="flex items-start gap-2 text-sm text-slate-800 dark:text-slate-100"
                htmlFor="scope-catalogue-artefacts"
              >
                <input
                  id="scope-catalogue-artefacts"
                  type="checkbox"
                  disabled
                  aria-disabled="true"
                />
                <span>
                  I authorize CSPRNG to create and manage catalogue artefacts in
                  Stripe on behalf of this account
                </span>
              </label>
            </div>
            <p className={wzHelp}>
              Inert checkboxes — they gate nothing and commit nothing. Scope set
              pinned by ADR-041f D6 (restricted-key operation-kind allowlist)
              and ADR-041g `reviewed` 2026-11-16 (the platform never runs
              Identity; yes/no verdict tag only).
            </p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Deposit &amp; capture</span>
            <div className={`${wzAlert} ${wzAlertInfo}`} role="note">
              Deposit is captured manually (PaymentIntent capture_method:
              manual) per ADR-008 — PENDING → HELD on charge.succeeded; HELD →
              CONFIRMED within the confirmation window, else full refund.
            </div>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-payout">
              Payout
            </label>
            <select
              id="stripe-payout"
              className={wzInput}
              value={payout}
              onChange={(event) =>
                setPayout(event.target.value as typeof payout)
              }
            >
              <option value="transfer">
                Transfer/Payout to connected account
              </option>
              <option value="platform-balance">
                Platform-balance settlement
              </option>
            </select>
            <p className={wzHelp}>
              Payouts via Transfer/Payout; disputes hold payout. Values are kept
              in this session only.
            </p>
          </div>
          <div className={wzField}>
            <label className={wzLabel} htmlFor="stripe-settlement">
              Settlement
            </label>
            <select
              id="stripe-settlement"
              className={wzInput}
              value={settlement}
              onChange={(event) =>
                setSettlement(event.target.value as typeof settlement)
              }
            >
              <option value="connected-account">
                Settle to connected account (default)
              </option>
              <option value="platform">Platform-balance settlement</option>
            </select>
            <p className={wzHelp}>
              Settlement beyond the Transfer/Payout default is undecided —
              nothing is persisted or sent from this page.
            </p>
          </div>
        </div>
      </div>
    </div>
  );
}
