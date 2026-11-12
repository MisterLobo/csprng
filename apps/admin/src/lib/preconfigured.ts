/**
 * TKT-353 — user ruling 2026-11-12: "pre-configured input fields
 * (name, slug, currency, tz, industry, plan, etc) are readonly for now".
 *
 * Flip procedure: set this one boolean to `false` and the four
 * tenant-admin pages revert to editable.
 *
 * Removal trigger: product owner rules tenants may edit; flip to false
 * and delete the notes ("Pre-configured by your administrator —
 * read-only for now.") from the four pages.
 */
export const PRECONFIGURED_READONLY = true as const;
