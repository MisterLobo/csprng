'use client';

/**
 * TKT-316z — the contract-acknowledgement step (S4; R13/R14; AC16).
 *
 * The act is a ceremonial, single-bit affirmation that the
 * platform-services agreement for this tenant is settled and
 * executed-in-fact on behalf of this tenant — rendered inside the
 * SaaS-lane wizard walk only, after the team step, before complete.
 *
 * Honest posture at this cut: the single-bit carrier
 * (`public.tenants.contract_settled`) is NOT at this build — neither
 * the column nor the wire carrier exists at HEAD, and this lane's sole
 * migration ride is 000059_plan_prices. So at this cut this page:
 *   - renders only after the team step records completion
 *     (`teamStepConfirmed` in the wizard draft, set by the team step's
 *     forward/skip act); mounting it pre-team renders the refusal and
 *     the recovery affordance, never the affirmation;
 *   - renders the affirmation control with LOCAL state only — checking
 *     it records nothing, anywhere, on this cut;
 *   - never dispatches a signed artifact anywhere — no vendor, no
 *     signature flow, no envelope (doc-signing is explicitly deferred,
 *     S6, never at this lane);
 *   - never admits anything — the `/complete` gate is the sole
 *     admission path; this page is not an admission surface of any
 *     class;
 *   - renders the ADR-041 D6 recovery affordance on refusal.
 *
 * AC17/AC18 (the byte, the gate reading it) are pinned to the carrier
 * ruling owed at this cut and are not implementable here without it.
 */

import { Suspense, useState } from 'react';
import Link from 'next/link';
import { useRouter, useSearchParams } from 'next/navigation';
import { loadWizardDraft } from '@/lib/tenant-journey/wizard-state';
import { WizardShell } from '../WizardShell';
import { clsx } from 'clsx';
import {
  wzAlert,
  wzAlertError,
  wzAlertInfo,
  wzBtn,
  wzBtnGroup,
  wzBtnGroupBtn,
  wzBtnPrimary,
  wzBtnSecondary,
  wzHelp,
} from '../wizard-ui';

function ContractStepInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const slug = searchParams.get('slug') ?? loadWizardDraft()?.slug ?? '';
  const [acknowledged, setAcknowledged] = useState(false);

  // The wizard draft only ever lives in the browser; guard SSR.
  const draft = typeof window !== 'undefined' ? loadWizardDraft() : null;
  const teamConfirmed = draft?.teamStepConfirmed === true;

  if (!slug) {
    return (
      <WizardShell
        activeStep={4}
        title="Platform Services Agreement"
        subtitle="Confirm the agreement is settled for this tenant"
      >
        <div className={clsx(wzAlert, wzAlertInfo)} role="status">
          No organization selected yet. Complete step 1 first, then the team
          step, so this affirmation attaches to the right tenant.
        </div>
        <Link
          className={clsx(
            wzBtn,
            wzBtnPrimary,
            'block text-center no-underline',
          )}
          href="/onboarding/organization"
        >
          ← Back to Organization
        </Link>
      </WizardShell>
    );
  }

  if (!teamConfirmed) {
    return (
      <WizardShell
        activeStep={4}
        title="Platform Services Agreement"
        subtitle="Confirm the agreement is settled for this tenant"
      >
        <div className={clsx(wzAlert, wzAlertError)} role="alert">
          The team step has not completed yet. This affirmation is not available
          until the team seats are accounted for — go back, finish the team step
          (or skip it explicitly there), and return here.
        </div>
        <Link
          className={clsx(
            wzBtn,
            wzBtnPrimary,
            'block text-center no-underline',
          )}
          href={`/onboarding/team?slug=${encodeURIComponent(slug)}`}
        >
          ← Back to Team
        </Link>
      </WizardShell>
    );
  }

  return (
    <WizardShell
      activeStep={4}
      title="Platform Services Agreement"
      subtitle="Confirm the agreement is settled for this tenant"
    >
      <div className={clsx(wzAlert, wzAlertInfo)} role="note">
        This step affirms — on your word as the operator of the SaaS lane — that
        the platform-services agreement for this tenant is settled and
        executed-in-fact on behalf of this tenant. The affirmation is ceremonial
        at this cut: it records nothing anywhere yet — the settlement byte lands
        with a forthcoming carrier change. Nothing is dispatched; no document
        leaves this page.
      </div>

      <label
        className="mt-4 flex cursor-pointer items-start gap-3 rounded-xl border border-slate-200 bg-white p-4 dark:border-slate-700 dark:bg-slate-900"
        htmlFor="contract-ack"
      >
        <input
          id="contract-ack"
          type="checkbox"
          className="mt-1 h-5 w-5 accent-brand"
          checked={acknowledged}
          onChange={(e) => setAcknowledged(e.target.checked)}
        />
        <span className="text-sm leading-6 text-slate-800 dark:text-slate-100">
          I affirm the platform-services agreement for this tenant is settled
          and executed-in-fact on behalf of this tenant — settled by the SaaS
          lane, carried on no signature flow, dispatched as no artifact.
        </span>
      </label>

      <div className={wzHelp} role="note">
        Recording the affirmation requires the settlement carrier which is not
        at this build. The acknowledgement you make here today is carried by
        your forward act only — no byte is written, no audit row is minted by
        this page, the wizard proceeds only when you choose to continue.
      </div>

      <div className={wzBtnGroup}>
        <Link
          className={clsx(
            wzBtn,
            wzBtnGroupBtn,
            wzBtnSecondary,
            'block text-center no-underline',
          )}
          href={`/onboarding/billing?slug=${encodeURIComponent(slug)}`}
        >
          ← Back
        </Link>
        <button
          type="button"
          className={clsx(wzBtn, wzBtnGroupBtn, wzBtnPrimary)}
          onClick={() =>
            router.push(`/onboarding/complete?slug=${encodeURIComponent(slug)}`)
          }
        >
          Continue to Complete →
        </button>
      </div>
    </WizardShell>
  );
}

export default function ContractStep() {
  return (
    <Suspense
      fallback={
        <div className={wzHelp} role="status">
          Loading…
        </div>
      }
    >
      <ContractStepInner />
    </Suspense>
  );
}
