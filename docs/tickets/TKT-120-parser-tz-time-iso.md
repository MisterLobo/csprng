# Ticket: Parser timezone/time/date_time normalization

- **Type:** feature
- **Tags:** frontend
- **Status:** qa
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-19.md`

## Goal

The TS parser (`apps/web/src/lib/auth/search-pipeline/hf-intent-parser.ts`) must emit:
1. `timezone` as a UTC offset (`±HH:MM`) resolved from abbreviations, Region/City, or `UTC±N`.
2. `time` as a UTC clock (`HH:MM`) when detected, else the semantic marker label.
3. `date_time` as ISO 8601 (UTC) resolved from day anchor + clock using a reference date.

## Background / context

The schema (`reference-phrases.json`) specifies:
- `timezone`: string (IANA, e.g. UTC) — currently emits abbreviation words like "EST", "CET".
- `time`: currently emits semantic labels ("morning"/"afternoon"/"evening").
- `date_time`: "ISO 8601 format" — currently emits anchor strings like "Friday 18:00".

Since there's a separate `timezone` field, `time` and `date_time` can carry the UTC instant.

## Scope

- In scope:
  - `extractTimezone(haystack)` → `±HH:MM` offset (static abbreviation table, Region/City via Intl, UTC±N normalization, browser fallback).
  - `extractTime(haystack)` → UTC clock `HH:MM` when detected, else semantic label.
  - `extractDateTime(haystack, referenceISO?)` → ISO 8601 (UTC) with reference date from `defaults.datetime`.
  - Remove unused `TIME_HOUR_RANGES` table.
  - Update tests in `hf-intent-parser.spec.ts` and comments in `client-pipeline.ts`.

- Out of scope / non-goals:
  - Rust `deterministic.rs` changes (separate slice).
  - DST adjustment logic (server-side).
  - New dependencies or API changes.

## Plan

1. Add `TIMEZONE_OFFSET_TABLE` (abbreviation → static offset).
2. Add helpers: `normalizeOffset`, `resolveRegionCityOffset`, `resolveTimezoneOffset`.
3. Rewrite `extractTimezone` to return `±HH:MM`; fall back to browser timezone via `Intl.DateTimeFormat().resolvedOptions().timeZone` when no match in query.
4. Update `extractTime` to return `clock.text` directly; remove `TIME_HOUR_RANGES`.
5. Rewrite `extractDateTime` to accept optional `referenceISO` and return `.toISOString()`.
6. Update call site in `parseIntentWithHF` to pass `defaults.datetime` as reference; resolve `defaults.timezone` via `resolveTimezoneOffset`.
7. Update tests to expect ISO 8601 and `±HH:MM` offsets.
8. Run tests, verify all 47 pass.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | --------- | --------- | ------------------------------- |
| 2026-09-19 | Abbreviation table uses standard time offsets (winter) as baseline | DST adjustments happen server-side per ADR conventions; client emits baseline. | Full DST-aware table (rejected: requires date-dependent lookup, server owns calendar logic). |
| 2026-09-19 | Region/City uses `Intl.DateTimeFormat` with `timeZoneName: 'shortOffset'` | Browser-native, zero deps, handles DST automatically. | Static IANA→offset map (rejected: huge maintenance burden). |
| 2026-09-19 | Browser timezone fallback when no match in query | `timezone` is additive-default — browser provides authoritative zone. | Returning abbreviation verbatim (rejected: downstream needs numeric offset for arithmetic). |
| 2026-09-19 | `time` returns UTC clock `HH:MM` | Separate `timezone` field carries the zone; `time` carries the instant. | Semantic labels (rejected: loses precision, redundant with clock detection). |

## Acceptance criteria

- [x] `extractTimezone('session CET')` → `'+01:00'`
- [x] `extractTimezone('session EST')` → `'-05:00'`
- [x] `extractTimezone('session Asia/Manila')` → `'+08:00'` (via Intl)
- [x] `extractTimezone('session UTC+8')` → `'+08:00'`
- [x] `extractTimezone('session')` → browser timezone offset via Intl
- [x] `extractTime('6PM')` → `'18:00'`
- [x] `extractTime('morning')` → `'morning'` (label when no clock)
- [x] `extractDateTime('Friday 6PM', '2026-09-18T00:00:00.000Z')` → `'2026-09-18T18:00:00.000Z'`
- [x] `extractDateTime('tomorrow', '2026-09-18T00:00:00.000Z')` → `'2026-09-19T00:00:00.000Z'`
- [x] All 51 tests pass
- [x] No new dependencies added

## Verification

```
bun test src/lib/auth/search-pipeline/hf-intent-parser.spec.ts
→ 51 pass, 0 fail, 230 expect calls

bunx tsc --project tsconfig.json
→ clean (no hf-intent-parser errors)
```

## Risks / open questions

- Browser timezone fallback in test environment — tests must account for this (may not be deterministic across CI environments).
- `Intl.DateTimeFormat` availability in all target environments (Node 18+ has it).
