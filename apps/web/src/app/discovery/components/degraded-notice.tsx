/**
 * C2 degraded-ranking notice — fixture-driven slice (TKT-106m, ADR-018a CONTRACT-REQUIRED).
 *
 * CONTRACT (frozen input, ADR-018a Consequences product verdict 2026-10-09):
 * result metadata carries single-valued `degraded:graph-fallback` (or equivalent
 * enum) alongside `rubric_version`; the notice fires only when the affinity signal
 * was actually dropped (fallback path — never neutral-score or cold-start paths).
 *
 * DECOUPLED SEAM (explicit): the live flag producer is the 106d rescope
 * implementer, running in parallel. This component builds against the CONTRACTED
 * shape only — never live wiring. Reconciliation follow-up (live-flag wiring once
 * the 106d flag emits) is owned by frontend-lead, not this slice.
 *
 * COPY REQUEST (tokens only — exact strings owned by ui-ux-design via
 * glossary/TKT-098): `NOTICE_DEGRADED_SUBTLE` (general verticals, subtle inline)
 * and `NOTICE_DEGRADED_BANNER` (regulated verticals incl. counselling, explicit
 * banner). Copy-tone rule (`docs/design/glossary.md` "Copy tone"): plain product
 * language — short sentences, no mechanism words, every restriction carries its
 * plain-language why. The token placeholders already read plain by that rule;
 * final strings land via ui-ux-design and must never expose mechanism words
 * (graph, fallback, rubric, affinity) or reflect query text.
 *
 * PRIVACY BAR (ADR-018a advisory SEC-A3): notices NEVER reflect query text.
 * Structural guarantee — this component accepts no query prop at all, so there is
 * no channel by which query text could reach the rendered notice. Asserted in
 * the companion spec.
 *
 * Server-first: no client interactivity, so this stays a Server Component
 * (no 'use client' directive).
 */

/** Canonical wire form of the single-valued degraded flag. */
export const DEGRADED_FLAG_CANONICAL = 'degraded:graph-fallback';

/** Equivalent enum spelling of the same single-valued flag. */
export const DEGRADED_FLAG_ENUM = 'GRAPH_FALLBACK';

/** Copy token — general verticals, subtle inline (final string: ui-ux-design). */
export const NOTICE_DEGRADED_SUBTLE = 'NOTICE_DEGRADED_SUBTLE';

/** Copy token — regulated verticals incl. counselling, explicit banner. */
export const NOTICE_DEGRADED_BANNER = 'NOTICE_DEGRADED_BANNER';

/** Contracted result-metadata shape (fixture-driven; see seam note above). */
export interface DegradedResultMetadata {
  readonly degraded?: unknown;
  readonly rubric_version?: unknown;
}

/**
 * Vertical class drives the notice variant: `general` → subtle-inline,
 * `regulated` (incl. counselling) → explicit-banner. Silent reorder is never
 * acceptable for regulated verticals regardless of duration.
 */
export type DegradedVerticalClass = 'general' | 'regulated';

export interface DegradedNoticeProps {
  readonly metadata: DegradedResultMetadata | null | undefined;
  /** True only when the affinity signal was actually dropped (fallback path). */
  readonly degradedAffinityLost: boolean;
  readonly verticalClass: DegradedVerticalClass;
}

/** Local adapter: accept EITHER string form of the single-valued degraded flag. */
export function isGraphFallbackFlag(raw: unknown): boolean {
  return raw === DEGRADED_FLAG_CANONICAL || raw === DEGRADED_FLAG_ENUM;
}

function hasRubricVersion(metadata: DegradedResultMetadata): boolean {
  return (
    typeof metadata.rubric_version === 'string' &&
    metadata.rubric_version.length > 0
  );
}

/**
 * Fires only when affinity was actually dropped AND the contracted flag is
 * present with a rubric version — never on neutral-score or cold-start paths.
 */
export function shouldShowDegradedNotice(
  metadata: DegradedResultMetadata | null | undefined,
  degradedAffinityLost: boolean,
): boolean {
  if (metadata === null || metadata === undefined) return false;
  if (degradedAffinityLost !== true) return false;
  if (!isGraphFallbackFlag(metadata.degraded)) return false;
  if (!hasRubricVersion(metadata)) return false;
  return true;
}

export function DegradedNotice({
  metadata,
  degradedAffinityLost,
  verticalClass,
}: DegradedNoticeProps) {
  if (!shouldShowDegradedNotice(metadata, degradedAffinityLost)) return null;
  if (verticalClass === 'regulated') {
    return (
      <div role="alert" data-testid="degraded-notice-banner">
        {NOTICE_DEGRADED_BANNER}
      </div>
    );
  }
  return (
    <p role="status" data-testid="degraded-notice-subtle">
      {NOTICE_DEGRADED_SUBTLE}
    </p>
  );
}
