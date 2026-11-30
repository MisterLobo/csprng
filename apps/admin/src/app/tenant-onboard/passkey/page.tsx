'use client';

/**
 * Tenant-admin onboard — PassKey enable / device enrollment (TKT-316ab
 * Phase-2 stub home, R10).
 *
 * Consumes the design-lane mockup
 * `docs/design/tenant-admin-onboard/tenant-admin-onboard-passkey.html` and
 * its by-addition spec extension BY REFERENCE only — neither file is edited
 * here. Stub semantics: inert enable control and a mock enrolled-device
 * list with disabled device actions. Zero WebAuthn / credentials calls,
 * zero fetch / RPC / write, zero persistence, zero credential or secret
 * value rendered. No rpId, attestation value or PRF capability claim is
 * made: ADR-017 §6 (accepted, OPEN values) and ADR-017a (accepted, PRF-salt
 * ruling) are cited, not decided. Real enrollment waits on a future
 * dispatched sibling under those ADRs plus TKT-242 evidence and TKT-388.
 *
 * By addition 2026-11-25 (USER REVERSAL, AC11): the Back / Continue footer
 * controls navigate the FA walk like the sibling steps, preserving `slug`;
 * the enable / device controls stay inert (R10).
 */

import { Suspense } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';

import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnSecondary,
  wzBtnPrimary,
  wzContainer,
  wzField,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzPage,
} from '@/app/onboarding/wizard-ui';

const STUB_NOTICE =
  'STUB — no WebAuthn enrollment. Enable/Add/Remove and the device rows are inert mock controls; only the walk navigation (Back / Continue to Complete) is live. Nothing here is wired to a credential store or an enrollment flow.';

const PERIMETER_NOTICE =
  'FA perimeter: tenant origin, tenant-session gated — the same admission rule as /settings. The bootstrap credential is never requested, accepted or stored here.';

const DEVICE_ROWS = [
  {
    id: 'mock-device-1',
    name: 'Example laptop — Touch ID',
    meta: 'Mock row — no device metadata',
  },
] as const;

function PassKeyInner() {
  const searchParams = useSearchParams();
  const router = useRouter();
  const slug = searchParams?.get('slug')?.trim() ?? '';

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>PassKey (stub)</h1>
          <p className={wzHeaderSub}>
            FA-lane staff step — sibling to settings, before complete. Steps:
            settings → passkey → complete.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="note">
            {STUB_NOTICE}
          </div>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="note">
            {PERIMETER_NOTICE}
          </div>

          <div className={wzField}>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnSecondary}`}
              data-testid="passkey-enable"
              disabled
            >
              Enable PassKey (stub)
            </button>
            <p className={wzHelp}>
              Inert on purpose — no ceremony, no key material, no state change.
              Coming soon.
            </p>
          </div>

          <div className={wzField}>
            <ul data-testid="passkey-devices" className="m-0 list-none p-0">
              {DEVICE_ROWS.map((device) => (
                <li key={device.id} className="mb-3">
                  <strong>{device.name}</strong>
                  <p className={wzHelp}>{device.meta}</p>
                  <button
                    type="button"
                    className={`${wzBtn} ${wzBtnSecondary}`}
                    data-testid="passkey-remove-device"
                    disabled
                  >
                    Remove
                  </button>
                </li>
              ))}
            </ul>
            <button
              type="button"
              className={`${wzBtn} ${wzBtnSecondary}`}
              data-testid="passkey-add-device"
              disabled
            >
              Add device (stub)
            </button>
            <p className={wzHelp}>
              Add and Remove are disabled. No attestation, UV or PRF-salt value
              is shown — those values are deliberately absent, not defaulted.
            </p>
          </div>

          <div className={wzField}>
            <p className={wzHelp}>
              Real enrollment is a future dispatched lane gated on ADR-017 §6
              OPEN values, TKT-242 device-matrix and recovery-kit evidence, and
              the TKT-388 design spec. This stub fixes none of them.
            </p>
          </div>

          <div className={wzField}>
            <div className="flex gap-3 max-[400px]:flex-col">
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary}`}
                data-testid="passkey-back"
                onClick={() =>
                  router.push(
                    `/tenant-onboard/settings?slug=${encodeURIComponent(slug)}`,
                  )
                }
              >
                Back
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary}`}
                data-testid="passkey-continue"
                onClick={() =>
                  router.push(
                    `/tenant-onboard/complete?slug=${encodeURIComponent(slug)}`,
                  )
                }
              >
                Continue to Complete
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

export default function TenantOnboardPassKeyPage() {
  return (
    <Suspense fallback={null}>
      <PassKeyInner />
    </Suspense>
  );
}
