<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-168 follow-up — abort/error-mapping tests and bundle-impact record

- **Type:** feature
- **Priority:** P5
- **Tags:** frontend, testing, performance
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-168](TKT-168-client-state-management.md) (parent; foundations + canary landed)

## Goal

Close the two ACs left open by TKT-168: deterministic test coverage for abort/latest-request-wins, error mapping, auth/token/PII exclusion, and cache cleanup (AC13), and a recorded bundle-impact delta (AC11).

## Background / context

TKT-168 landed the client-state foundations and the organization slug-availability canary (commits `4d3da1d5`, `23a23e11`). It left two ACs unticked because they need separate, focused work:
- AC13: abort/latest-request-wins, error mapping, and cache-cleanup tests are not yet written. Provider isolation, key construction, store isolation, and `resetBrowserQueryClient` are covered.
- AC11: no before/after bundle delta was captured.

## Scope

- In scope: tests for the canary's abort and stale-response suppression, typed error mapping (JourneyApiError codes, backend-unavailable), auth/token/PII exclusion in keys and cache, and cache cleanup on logout/context change; a before/after bundle-size record.
- Out of scope: any new feature work, backend changes, or further canary migrations.

## Implementation details

- **Abort/latest-request-wins:** drive the org page with fake timers and a controlled `tenantJourneyApi.slugAvailable` mock; assert a slow first response does not overwrite the latest input's state.
- **Error mapping:** assert `JourneyApiError` codes (`slug_taken`, `invalid_slug`, `invalid_or_expired`) and `isBackendAbsent` map to the existing status/error copy; `AbortError` is ignored.
- **PII/token exclusion:** assert `slugKeys.available` contains only the normalized slug; extend `slug.spec.ts`.
- **Cache cleanup:** assert `resetBrowserQueryClient()` drops the cached client so data cannot cross a logout/context boundary.
- **Bundle:** run `bun nx build @csprng/web` and record the static chunk total before/after; flag material increases.

## Acceptance criteria

- [ ] Deterministic tests cover abort/latest-request-wins, error mapping (success, typed error, backend-unavailable), and cache cleanup on logout/context change. No test uses persistence or a live production service.
- [ ] Bundle impact is recorded before and after the package additions, with an explicit review decision if material.
- [ ] `@csprng/web` lint, test, typecheck, and build gates pass (pre-existing baseline failures recorded separately).

## Verification

```bash
NX_CLOUD=false bun nx run @csprng/web:lint
NX_CLOUD=false bun nx run @csprng/web:test
NX_CLOUD=false bun nx run @csprng/web:typecheck
NX_CLOUD=false bun nx run @csprng/web:build
```

## Audit (QA result + close-out)

_Not yet run — ticket just cut._

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Split from TKT-168 rather than hold TKT-168 open indefinitely | TKT-168's foundations and canary are landed and verified; the remaining ACs are test/bundle hygiene that can proceed independently. Splitting keeps the parent's close bar honest while unblocking downstream work. | Hold TKT-168 in-progress until both ACs land (rejected: mixes verified foundations with unverified hygiene and delays any downstream consumer) |
EOF
echo created