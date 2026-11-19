/**
 * Tenant-journey client validation (TKT-049 Slice D, web wizard pages).
 *
 * Mirrors the frozen Step 1 contract (`apps/core/internal/journey/
 * contracts_draft.go`, gateway `apps/gateway/src/tenant-journey/dto.ts`):
 * canonical identity is `tenants.id` UUID, `{slug}` is a lookup key only,
 * every error body uses `ErrorEnvelope {code, message, request_id?}`.
 *
 * These checks are fail-fast UX only — the gateway boundary + core remain
 * authoritative. Pure functions (no DOM), unit-tested in
 * `validation.spec.ts`.
 */

/** Frozen slug rule: 1–63 chars, DNS label safe (RFC 1035). */
export const MAX_SLUG_LENGTH = 63;

/** Frozen slug shape: start with a lowercase letter (ADR-011). */
export const SLUG_PATTERN = /^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$/;

export const MAX_NAME_LENGTH = 200;
export const MAX_FIELD_LENGTH = 120;

/** Step-2 UI labels → frozen wire roles (`contracts_draft.go`). */
export const INVITE_ROLE_OPTIONS = [
  { label: 'Provider', value: 'c.provider' },
  { label: 'Admin', value: 'b2.org_admin' },
] as const;

export type InviteRoleValue = (typeof INVITE_ROLE_OPTIONS)[number]['value'];

/** Step-3 plan labels (TKT-044 mockup; re-pinned paying-only by TKT-316h — ADR-012 Context pin 8, ADR-012a D9: platform SaaS catalog is paid-only, no $0 cell). */
export const PLAN_OPTIONS = ['Pro', 'Scale', 'Enterprise'] as const;

export type PlanValue = (typeof PLAN_OPTIONS)[number];

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

export function isValidSlug(slug: string): boolean {
  return (
    slug.length >= 1 &&
    slug.length <= MAX_SLUG_LENGTH &&
    SLUG_PATTERN.test(slug)
  );
}

/** Human-readable slug error for accessible inline display. */
export function slugError(slug: string): string | null {
  if (slug.length === 0) {
    return 'Choose a URL slug for your organization (e.g. acme-tutoring).';
  }
  if (slug.length > MAX_SLUG_LENGTH) {
    return `Slug must be ${MAX_SLUG_LENGTH} characters or fewer.`;
  }
  if (!SLUG_PATTERN.test(slug)) {
    return 'Use lowercase letters, numbers, and hyphens, starting with a letter.';
  }
  return null;
}

/**
 * Derive an editable slug suggestion from an org name. The result is a
 * suggestion only — the user can edit it, and availability is confirmed
 * live via `GET /v1/slugs/{slug}/available`.
 */
export function slugify(name: string): string {
  return name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+/, '')
    .replace(/-+$/, '')
    .slice(0, MAX_SLUG_LENGTH);
}

/** Suggest an alternative when a slug is taken (actionable error UX). */
export function suggestSlug(slug: string): string {
  const base = slugify(slug).replace(/-+$/, '') || 'org';
  const suffix = Math.floor(100 + Math.random() * 900).toString();
  const candidate = `${base}-${suffix}`.slice(0, MAX_SLUG_LENGTH);
  return isValidSlug(candidate) ? candidate : `${base.slice(0, 57)}-${suffix}`;
}

export function isValidEmail(email: string): boolean {
  return EMAIL_PATTERN.test(email.trim());
}

export function isValidWebsite(website: string): boolean {
  const value = website.trim();
  if (value.length === 0) return true; // optional field
  try {
    const url = new URL(value);
    return url.protocol === 'http:' || url.protocol === 'https:';
  } catch {
    return false;
  }
}

export type TenantClassValue = 1 | 2;

export interface OrgFormValues {
  name: string;
  slug: string;
  adminEmail: string;
  industry: string;
  timezone: string;
  currency: string;
  website: string;
  /** TKT-316z — the ruling-A class pin; required on the SaaS lane (the edge refuses its absence). */
  tenantClass?: TenantClassValue | null;
}

export type OrgFormErrors = Partial<Record<keyof OrgFormValues, string>>;

/** Validate the full T1 org form; returns field errors (empty = valid). */
export function validateOrgForm(values: OrgFormValues): OrgFormErrors {
  const errors: OrgFormErrors = {};
  const name = values.name.trim();
  if (name.length === 0) {
    errors.name = 'Organization name is required.';
  } else if (name.length > MAX_NAME_LENGTH) {
    errors.name = `Organization name must be ${MAX_NAME_LENGTH} characters or fewer.`;
  }
  const slug = values.slug.trim().toLowerCase();
  const slugErr = slugError(slug);
  if (slugErr) errors.slug = slugErr;
  if (!isValidEmail(values.adminEmail)) {
    errors.adminEmail = 'Enter a valid admin email address.';
  }
  for (const field of ['industry', 'timezone', 'currency'] as const) {
    const value = values[field].trim();
    if (value.length === 0) {
      errors[field] = 'This field is required.';
    } else if (value.length > MAX_FIELD_LENGTH) {
      errors[field] = `Must be ${MAX_FIELD_LENGTH} characters or fewer.`;
    }
  }
  if (values.website.trim().length > 0 && !isValidWebsite(values.website)) {
    errors.website =
      'Enter a valid http(s) URL, e.g. https://acmetutoring.com.';
  }
  if (values.tenantClass !== 1 && values.tenantClass !== 2) {
    errors.tenantClass =
      'Choose whether this tenant is a tenant-as-org (1) or a tenant-market-operator (2).';
  }
  return errors;
}

export function validateInviteForm(email: string): string | null {
  if (!isValidEmail(email)) return 'Enter a valid email address.';
  return null;
}
