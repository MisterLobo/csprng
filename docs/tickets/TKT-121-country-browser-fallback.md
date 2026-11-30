# Ticket: Country browser fallback

- **Type:** feature
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-18
- **Linked sessions:** `docs/sessions/2026-09-18.md`

## Goal

Add browser API (`Intl.DateTimeFormat().resolvedOptions().region`) as fallback for country detection when no country is mentioned explicitly in the query.

## Background / context

Currently `extractCountry` returns undefined when no country is mentioned. The browser's locale/region can provide a reasonable default at 0.5 confidence.

## Scope

- In scope:
  - `getBrowserRegion()` helper using `Intl.DateTimeFormat().resolvedOptions().region`
  - Fallback chain: explicit mention → browser region → undefined
  - Confidence 0.5 for browser fallback
- Out of scope:
  - Timezone-based region inference (separate enhancement)
  - Locale parsing (handled separately)

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
|------|----------|-----------|----------------------|
| 2026-09-18 | Browser region as fallback | Device-authoritative at 0.5 confidence | No fallback (rejected: country useful default) |

## Acceptance criteria

- [ ] `extractCountry('find tutor')` returns browser region when Intl available
- [ ] Confidence 0.5 for browser fallback
- [ ] Returns undefined when Intl unavailable

## Verification

<bun test unit test for getBrowserRegion>
