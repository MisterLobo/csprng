/**
 * Tenant-admin onboard — booking deposit (TKT-316ab Phase-2 stub home).
 *
 * R9: an inert sibling of the booking-fee settings step. It renders a
 * read-only placeholder readout only — no editable control, no save
 * affordance, no persisted value, no charge / port / RPC call and no wire
 * field is copied from the fee configuration. Any real figure or charge
 * belongs to a future TKT-188 sibling named at dispatch, never here.
 */

import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzContainer,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzHelp,
  wzPage,
} from '@/app/onboarding/wizard-ui';

const STUB_NOTICE =
  'This step is a read-only placeholder. No value is stored, sent or charged here; product has not named a booking-deposit figure.';

export default function TenantOnboardDepositPage() {
  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Booking deposit</h1>
          <p className={wzHeaderSub}>
            Booking-deposit settings — FA-lane Phase-2 stub.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {STUB_NOTICE}
          </div>
          <div className={wzHelp}>
            Current setting:{' '}
            <span data-testid="deposit-readout">Not configured</span>
          </div>
          <p className={wzHelp}>
            No field on this page can be edited or saved. Real configuration
            belongs to a future booking-saga lane, not to tenant onboarding.
          </p>
        </div>
      </div>
    </div>
  );
}
