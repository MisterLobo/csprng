'use client';

/**
 * Tenant-admin onboard calendar integration (TKT-316b Slice B).
 * Config UI only: Add-to-Calendar toggles are component state; availability
 * sync and visibility are display-only; no backend is wired in this slice
 * and no timezone is refetched here (it comes from Settings).
 */

import { useRef, useState } from 'react';
import { useStore } from 'zustand';

import {
  createCalendarUiStore,
  type CalendarAddKey,
} from '@/lib/stores/integrations-calendar';
import {
  wzAlert,
  wzAlertInfo,
  wzBody,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
  wzBtnPrimary,
  wzBtnSecondary,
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
import { usePassportRefresh } from '@/lib/use-passport-refresh';

const STUB_NOTICE =
  'Not connected — backend wiring is out of scope for this slice (TKT-316b)';

export default function TenantOnboardCalendarPage() {
  usePassportRefresh('integrations');
  const [notice, setNotice] = useState(STUB_NOTICE);
  // Bounded ephemeral UI state (ADR-034 D1): instance-scoped store — the
  // three toggles die with the component and carry no server value.
  const storeRef = useRef(createCalendarUiStore());
  const cal = useStore(storeRef.current, (s) => s);
  const toggleCal = (key: CalendarAddKey) => () => cal.toggle(key);

  return (
    <div className={wzPage}>
      <div className={wzContainer}>
        <div className={wzHeader}>
          <h1 className={wzHeaderTitle}>Calendar — availability</h1>
          <p className={wzHeaderSub}>
            Display of calendar affordances only. Nothing is synced or stored
            from this page.
          </p>
        </div>
        <div className={wzBody}>
          <div className={`${wzAlert} ${wzAlertInfo}`} role="status">
            {notice}.
          </div>

          <fieldset className={wzField}>
            <legend className={wzLabel}>Add to Calendar</legend>
            <label className="mb-2 flex items-center gap-3 text-sm text-slate-800 dark:text-slate-200">
              <input
                type="checkbox"
                checked={cal.googleAdd}
                onChange={toggleCal('googleAdd')}
              />
              Google
            </label>
            <label className="mb-2 flex items-center gap-3 text-sm text-slate-800 dark:text-slate-200">
              <input
                type="checkbox"
                checked={cal.appleAdd}
                onChange={toggleCal('appleAdd')}
              />
              Apple
            </label>
            <label className="mb-2 flex items-center gap-3 text-sm text-slate-800 dark:text-slate-200">
              <input
                type="checkbox"
                checked={cal.outlookAdd}
                onChange={toggleCal('outlookAdd')}
              />
              Outlook
            </label>
            <p className={wzHelp}>
              Consumer-facing Add to Calendar buttons. Toggles are component
              state for this session only; defaults shown are mock values.
            </p>
          </fieldset>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="calendar-sync-source">
              Availability sync — source
            </label>
            <select
              id="calendar-sync-source"
              className={wzInput}
              disabled
              aria-disabled="true"
              defaultValue="platform-slots"
            >
              <option value="platform-slots">
                Platform availability slots (provider calendar surface)
              </option>
              <option value="external">
                External calendar import — not decided
              </option>
            </select>
            <p className={wzHelp}>
              Display-only. Sync execution is not wired in this slice.
            </p>
          </div>

          <div className={wzField}>
            <label className={wzLabel} htmlFor="calendar-sync-cadence">
              Availability sync — cadence
            </label>
            <select
              id="calendar-sync-cadence"
              className={wzInput}
              disabled
              aria-disabled="true"
              defaultValue="display-only"
            >
              <option value="display-only">
                Display only — no sync is scheduled
              </option>
            </select>
            <p className={wzHelp}>{STUB_NOTICE}.</p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Public calendar visibility</span>
            <p className="text-sm text-slate-800 dark:text-slate-200">
              Public slots only — no personal data is shown to anonymous
              viewers.
            </p>
            <p className={wzHelp}>Public slots only; display-only.</p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Timezone</span>
            <p className="text-sm text-slate-800 dark:text-slate-200">
              From Settings (tenant timezone). Not refetched on this page.
            </p>
            <p className={wzHelp}>
              Set the timezone on the tenant Settings page; this display does
              not edit or reload it.
            </p>
          </div>

          <div className={wzField}>
            <span className={wzLabel}>Status &amp; actions</span>
            <p className={wzHelp}>
              Status: not connected (static mock state — stub).
            </p>
            <div className={wzBtnGroup}>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnPrimary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Connect Calendar
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Disconnect
              </button>
              <button
                type="button"
                className={`${wzBtn} ${wzBtnSecondary} ${wzBtnGroupBtn}`}
                onClick={() => setNotice(STUB_NOTICE)}
              >
                Preview public calendar
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
