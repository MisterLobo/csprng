import { clsx } from 'clsx';

/**
 * Wizard styling (TKT-116): Tailwind utilities + centralized tokens.
 * Replaces `wizard.module.css` with the identical visual language
 * (desktop card collapses to the stacked mobile layout at <=480px).
 * Dark variants follow the next-themes `.dark` class (see globals.css).
 */

export const wzPage =
  'flex min-h-screen flex-col items-center bg-slate-100 px-5 py-10 font-sans dark:bg-slate-950 max-sm:p-0';
export const wzContainer =
  'w-full max-w-[600px] overflow-hidden rounded-xl bg-white shadow-card dark:bg-slate-900 dark:shadow-slate-950/40 max-sm:min-h-screen max-sm:rounded-none max-sm:shadow-none';
export const wzHeader =
  'bg-gradient-to-br from-brand to-brand-dark px-8 py-6 text-white max-sm:px-4 max-sm:py-5';
export const wzHeaderTitle = 'mb-1 text-xl font-semibold';
export const wzHeaderSub = 'm-0 text-sm opacity-90';
export const wzAuthRow =
  'flex justify-end gap-3 bg-slate-50 px-8 py-2 text-[13px] dark:bg-slate-800/50 max-sm:px-4';
export const wzAuthLink =
  'text-brand no-underline hover:underline dark:text-violet-300';
export const wzSteps =
  'm-0 flex list-none border-b border-slate-200 bg-slate-50 px-8 py-5 dark:border-slate-800 dark:bg-slate-800/50 max-sm:p-4';
export const wzStep = 'relative flex-1 text-center';
export const wzStepNum =
  'mb-1 inline-flex h-6 w-6 items-center justify-center rounded-full bg-slate-300 text-xs font-semibold text-slate-500 dark:bg-slate-700 dark:text-slate-300';
export const wzStepNumActive = 'bg-brand text-white dark:bg-brand';
export const wzStepLabel = 'text-[11px] text-slate-400 dark:text-slate-500';
export const wzStepLabelActive = 'font-medium text-brand dark:text-violet-300';
export const wzBody = 'p-8 max-sm:px-4 max-sm:py-5';

export const wzField = 'mb-5';
export const wzLabel =
  'mb-2 block text-sm font-medium text-slate-800 dark:text-slate-200';
export const wzInput =
  'w-full rounded-input border border-slate-300 bg-white px-4 py-3 text-sm text-slate-900 focus-visible:border-brand dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 max-sm:text-base';
export const wzInputInvalid = 'border-red-500 dark:border-red-400';
export const wzRow =
  'flex gap-4 max-sm:grid max-sm:grid-cols-2 max-sm:gap-3 max-[400px]:grid-cols-1';
export const wzRowField = 'flex-1';
export const wzHelp = 'mt-1.5 text-xs text-slate-400 dark:text-slate-500';
export const wzFieldError = 'mt-1.5 text-xs text-red-700 dark:text-red-300';
export const wzSlugOk = 'mt-1.5 text-xs text-emerald-600 dark:text-emerald-400';

export const wzIndustryGrid =
  'grid grid-cols-3 gap-2 max-sm:flex max-sm:gap-2 max-sm:overflow-x-auto max-sm:py-1';
export function wzIndustryOption(pressed: boolean): string {
  return clsx(
    'min-h-[44px] cursor-pointer rounded-input border bg-white px-3 py-3 text-center text-[13px] text-slate-700 transition-colors dark:bg-slate-800 dark:text-slate-200 max-sm:shrink-0 max-sm:whitespace-nowrap max-sm:rounded-full max-sm:px-4 max-sm:text-base',
    pressed
      ? 'border-brand bg-violet-50 text-brand dark:border-violet-400 dark:bg-violet-950/50 dark:text-violet-200 max-sm:bg-brand max-sm:text-white max-sm:dark:bg-brand'
      : 'border-slate-300 dark:border-slate-600',
  );
}

export const wzBtn =
  'min-h-[44px] w-full cursor-pointer rounded-btn border-0 px-6 py-3.5 text-sm font-semibold disabled:cursor-not-allowed disabled:opacity-60 max-sm:text-base';
export const wzBtnPrimary =
  'bg-gradient-to-br from-brand to-brand-dark text-white';
export const wzBtnSecondary =
  'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-200';
export const wzBtnGroup = 'mt-2 flex gap-3 max-[400px]:flex-col';
export const wzBtnGroupBtn = 'flex-1';
export const wzBtnSm =
  'cursor-pointer whitespace-nowrap rounded-md border-0 bg-brand px-4 py-2.5 text-[13px] text-white disabled:cursor-not-allowed disabled:opacity-60';

export const wzAlert = 'mb-4 rounded-input px-4 py-3 text-[13px]';
export const wzAlertError =
  'border border-rose-200 bg-rose-50 text-red-800 dark:border-rose-500/40 dark:bg-rose-950/50 dark:text-rose-200';
export const wzAlertInfo =
  'border border-sky-200 bg-sky-50 text-sky-800 dark:border-sky-500/40 dark:bg-sky-950/50 dark:text-sky-200';
export const wzAlertSuccess =
  'border border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-500/40 dark:bg-emerald-950/50 dark:text-emerald-200';

export const wzInviteCard =
  'mb-6 rounded-input border border-dashed border-slate-300 bg-slate-50 p-6 dark:border-slate-700 dark:bg-slate-800/50';
export const wzInviteCardTitle =
  'mb-4 text-sm font-semibold text-slate-800 dark:text-slate-100';
export const wzInviteRow = 'mb-3 flex gap-2 max-sm:flex-wrap';
export const wzInviteInputWrap = 'flex-1 max-sm:basis-full';

export const wzInvitedList = 'm-0 mt-4 list-none p-0';
export const wzInvitedItem =
  'flex items-center justify-between gap-3 border-b border-slate-200 py-2.5 dark:border-slate-800';
export const wzInvitedInfo = 'flex min-w-0 items-center gap-3';
export const wzAvatar =
  'flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-slate-300 text-xs text-slate-500 dark:bg-slate-700 dark:text-slate-300';
export const wzInvitedEmail =
  'break-all text-[13px] font-medium text-slate-900 dark:text-slate-100';
export const wzInvitedMeta = 'text-xs text-slate-400 dark:text-slate-500';
export const wzRoleBadge =
  'shrink-0 rounded bg-violet-100 px-2 py-1 text-[11px] font-medium text-brand dark:bg-violet-500/20 dark:text-violet-200';

export const wzPlanCards = 'mb-6 grid grid-cols-3 gap-3 max-sm:grid-cols-1';
export function wzPlanCard(pressed: boolean): string {
  return clsx(
    'cursor-pointer rounded-xl border-2 bg-white p-4 text-center dark:bg-slate-800',
    pressed
      ? 'border-brand bg-violet-50/60 dark:border-violet-400 dark:bg-violet-950/40'
      : 'border-slate-200 dark:border-slate-700',
  );
}
export const wzPlanName =
  'mb-1 text-sm font-semibold text-slate-900 dark:text-slate-100';
export const wzPlanPrice =
  'text-2xl font-bold text-slate-900 dark:text-slate-100';
export const wzPlanPeriod = 'text-xs text-slate-400 dark:text-slate-500';
export const wzPlanFeatures =
  'm-0 mt-3 list-none p-0 text-left text-[11px] text-slate-600 dark:text-slate-300';
export const wzPlanFeature = 'mb-1 before:text-brand before:content-["✓_"]';

export const wzProgressList = 'm-0 mb-4 list-none p-0';
export const wzProgressItem =
  'flex items-start gap-3 border-b border-slate-200 py-2.5 text-[13px] dark:border-slate-800';
export const wzProgressDot =
  'inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-slate-200 text-xs text-slate-500 dark:bg-slate-700 dark:text-slate-300';
export const wzProgressDone =
  'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-200';
export const wzProgressActive =
  'bg-violet-100 text-brand dark:bg-violet-500/20 dark:text-violet-200';
export const wzProgressFailed =
  'bg-rose-100 text-red-800 dark:bg-rose-500/20 dark:text-rose-200';

export const wzSkipLink = 'mt-4 text-center';
export const wzSkipAnchor =
  'text-[13px] text-slate-400 no-underline hover:underline dark:text-slate-500';

export const wzChecklist = 'm-0 mb-4 list-none p-0';
export const wzChecklistItem =
  'border-b border-slate-200 py-2 text-[13px] text-slate-700 last:border-b-0 dark:border-slate-800 dark:text-slate-200';

export const wzSuccessHeader =
  'bg-gradient-to-br from-emerald-500 to-emerald-600 p-10 text-center text-white';
export const wzSuccessTitle = 'm-0 mb-2 text-2xl font-semibold';
export const wzSuccessSub = 'm-0 text-sm opacity-90';
