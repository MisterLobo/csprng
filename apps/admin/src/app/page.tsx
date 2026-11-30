import Link from 'next/link';
import {
  wzBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzContainer,
  wzHeader,
  wzHeaderSub,
  wzHeaderTitle,
  wzPage,
} from './onboarding/wizard-ui';

/**
 * Admin-surface landing (one deployment, two origins — ADR-027 D8).
 * Tenant-origin visitors start the onboarding wizard; operator-origin
 * visitors go to the provisioning console. The middleware gates which of
 * these routes each origin may reach; this page only links.
 */
export default function AdminIndex() {
  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>CSPRNG Admin</h1>
          <p className={wzHeaderSub}>
            Tenant administration: onboarding, settings, and provisioning.
          </p>
        </div>
        <div className="flex flex-col gap-3 p-8">
          <Link
            className={`${wzBtn} ${wzBtnPrimary} block text-center`}
            href="/onboarding/organization"
          >
            Start tenant onboarding
          </Link>
          <Link
            className={`${wzBtn} ${wzBtnSecondary} block text-center`}
            href="/provisioning"
          >
            Provisioning status
          </Link>
          <Link
            className={`${wzBtn} ${wzBtnSecondary} block text-center`}
            href="/settings"
          >
            Tenant settings
          </Link>
        </div>
      </div>
    </div>
  );
}
