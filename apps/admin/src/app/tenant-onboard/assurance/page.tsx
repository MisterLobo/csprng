/**
 * Tenant-admin onboard — assurance (TKT-316ab Phase-2 stub home).
 *
 * R2 / R5 / R6: the attested-list acknowledgement ceremony renders ONLY
 * when product names a dated, approved list at dispatch. No such list was
 * named at this dispatch, so this is an inert placeholder with ZERO policy
 * options: nothing to acknowledge, nothing to select, nothing to send.
 * No carrier is minted, no API is called, and no option is invented here.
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

const PLACEHOLDER_NOTICE =
  'This step is a placeholder. Product has not named a dated, approved attested list, so no options are rendered and nothing can be acknowledged here.';

export default function TenantOnboardAssurancePage() {
  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Assurance</h1>
          <p className={wzHeaderSub}>
            Evidence intake acknowledgement — FA-lane Phase-2 stub.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {PLACEHOLDER_NOTICE}
          </div>
          <div data-testid="assurance-attested-list" className={wzHelp}>
            No attested list is named at this dispatch. Zero options render.
          </div>
          <p className={wzHelp}>
            No acknowledgement is recorded here and nothing leaves this page.
          </p>
        </div>
      </div>
    </div>
  );
}
