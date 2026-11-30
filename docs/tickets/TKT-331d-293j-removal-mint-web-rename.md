<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331d — 293j supersession + 293g removal + mint removal + web rename

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, frontend
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The superseded service-identity machinery for `SubmitEvidence` is actually gone (or explicitly kept, with the ruling recorded), the interceptor exemption is removed on the Core side, and the web transport speaks the renamed response field — so no service-identity residue pretends the old chain still exists.

## Background / context

[ADR-040 Ticket consequences](../adr/ADR-040-unauthenticated-provider-intake.md#L124) §§1–2,4–5: (1) TKT-293j superseded whole — `MintServiceIdentity` RPC, gateway acquisition/cache (`ServiceIdentityProvider`, `provider-journey.module.ts` `PROVIDER_JOURNEY_SERVICE_*` env), Core allowlist (`CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, `server.go:1274`) replaced by anonymous + config-forced tenancy; remove-or-keep is the implementer's decision (Deferred row 3, owner backend-lead); the mint handler stays as the general Transit-signed pattern (D5). (4) TKT-293g's exemption removed for `SubmitEvidence`; `pjDeps` re-keys (TKT-331b lands the re-key; this ticket lands the removal bookkeeping — de-duplicate ownership in the Decision log at implementation). (5) No ticket may re-add a service-identity requirement on this RPC without a new ADR. Verified at HEAD 2026-11-09: `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` at `apps/core/internal/server/server.go:1271-1274`; gateway env surface at `apps/gateway/src/provider-journey/provider-journey.module.ts:36-47,93`; TKT-293f is the web transport (`docs/tickets/TKT-293f-web-submit-evidence-transport.md`). Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Remove the 293j surface (delete outcome): `MintServiceIdentity` RPC, `ServiceIdentityProvider`, `PROVIDER_JOURNEY_SERVICE_*` env vars + `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` reading. A keep ruling is possible only via an AC waiver (inline `WAIVED` on AC1/AC2 plus an `## AC waivers` row naming owner + trigger), never by editing the AC text; the ruling and its reasoning go in the Decision log either way.
  - Core: `ServiceIdentityIssuers` allowlist removal for `SubmitEvidence`; ensure no other RPC's exemption changes.
  - Web: TKT-293f transport updated to the renamed response field (from TKT-331c); stale gateway/controller comments corrected.
  - Tests: gateway + web compile/tests; Core wiring test updated.
- Out of scope / non-goals:
  - Deprecating the mint handler as a general pattern (D5: it stays).
  - Any re-introduction of service identity on `SubmitEvidence` (forbidden without a new ADR).
  - Core anonymous attach (TKT-331b), gateway merge (TKT-331c) — this ticket removes residue, it does not add the replacement.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Service-identity surface | Removal/keep ruling + deletion diff | TKT-331b/c own the replacement attach/merge; this ticket never re-adds an auth requirement |
| Renamed response field | Web (293f) consumer migration | TKT-331c owns proto/gateway producer; the rename itself is not duplicated here |
| `pjDeps` re-key | Not owned here (no `server.go` pjDeps hunk) | TKT-331b owns the `pjDeps` literal at `server.go:1477-1485` and `jwt_tenant_interceptor.go` in full; this ticket never edits either file |
| `ServiceIdentityIssuers` read + gateway env | This ticket owns the `server.go:1271-1274` hunk (`CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` read) and the gateway env surface (`provider-journey.module.ts:36-47` `serviceIdentityConfigFromEnv` + `PROVIDER_JOURNEY_SERVICE_*` reads) | TKT-331b owns the interceptor and the `pjDeps` literal; the two `server.go` hunks are disjoint (:1274 vs :1477) and never both edited by one lane |

## Implementation details

- **Removal (committed):** the diff deletes `ServiceIdentityProvider` from the evidence path, the `PROVIDER_JOURNEY_SERVICE_*` env reads in `provider-journey.module.ts` (subject/tenant/roles/issuer/mint-URL), and the `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` read at `server.go:1274` — **unless** a keep ruling is recorded as an AC waiver (inline `WAIVED` on AC1/AC2 plus an `## AC waivers` row with owner + trigger), never by editing these bars. Either ruling is landable; silence is not.
- **Core (committed):** no `SubmitEvidence` entry in any service-identity allowlist/exemption after this ticket; other RPCs untouched.
- **Web (committed):** `submitIntakeEvidence` converts the renamed field; no `membership_id` references remain in `apps/web` provider-journey code.
- **Tests (committed):** gateway jest + web specs green; existing wiring test updated.
- **Mint RPC files (named, not deleted as a pattern):** `proto/csprng/auth/v1/auth.proto:137` (`rpc MintServiceIdentity`), messages at `:499` and `:512`; Core mint `apps/core/internal/authz/mint.go:207` `MintServiceIdentity`; mesh handler `apps/core/internal/server/auth_grpc.go:1423` `MintServiceIdentity`. This ticket removes the mint from the SubmitEvidence path only (gateway acquisition + Core allowlist read); the mint RPC, `mint.go`, and the handler stay as the general Transit-signed pattern per D5 — they are named here so a later reader does not mistake path removal for pattern deprecation.
- Boundary: TKT-331b owns `jwt_tenant_interceptor.go` and the `pjDeps` literal; this ticket owns the `ServiceIdentityIssuers` read hunk and the gateway env surface, and lands the web half.

## Plan

1. Record the delete-vs-keep ruling (Decision log) with owner + trigger if keeping.
2. Delete the ruled surface (gateway env, provider, Core allowlist read); update wiring test.
3. Migrate the web transport to the renamed field; correct stale comments.
4. QA gate (owner: testing + QA agents + team lead): scoped per runtime — Go: `go test ./apps/core/internal/server/ -coverprofile=coverage.out` + `go vet ./apps/core/internal/server/`; TS gateway: `npx tsc --noEmit` (apps/gateway) + `npx jest src/provider-journey`; TS web: `npx tsc --noEmit` (apps/web touched paths); then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Delete-vs-keep ruling is mandatory and recorded here, not inferred from the diff | ADR-040 Deferred row 3 makes this an explicit backend-lead decision with a trigger; an unrecorded residue reads as an accidental leftover. | Silent deletion — rejected: the ADR explicitly defers the call. Silent keeping — rejected: dead auth surface invites reuse. |
| 2026-11-09 | No service-identity requirement may return on `SubmitEvidence` via this ticket | ADR-040 Ticket consequences §5: re-adding requires a new ADR. This ticket enforces it by grepping the residue away (AC1–AC2). | A "fallback" service token — rejected: re-imposes the credential the ADR removes. |
| 2026-11-09 | Pass-2 fix: AC1/AC2 pinned to the delete outcome with the keep-ruling escape removed from the AC text; keep path moved to an AC waiver; ownership split (331b owns interceptor + pjDeps literal, 331d owns ServiceIdentityIssuers read + gateway env); MintServiceIdentity RPC files named | An AC whose pass bar reads exit 1 or a cited ruling is two bars in one box, so QA cannot tick it. The ADR defers delete-vs-keep to backend-lead, but the ticket must still state one executable outcome; a waiver is the recorded mechanism for deviating from it, not a rewrite of the bar. | Editing AC1/AC2 at landing to match a keep ruling — rejected: unreviewable bar drift. Silent keep — rejected: dead auth surface invites reuse. |
| 2026-11-09 | Pass-3 polish: Scope and Implementation-details prose aligned to delete-only-by-waiver; AC4 notes TKT-331b owns the wiring test and 331d re-runs it | Pass-2 already pinned AC1/AC2 to delete with keep-as-waiver, but the Scope bullet still read "Remove (or keep-with-ruling)" and the Impl detail still routed the keep decision through the Decision log alone, which drifted from the pinned AC rule. One rule everywhere: keep means waiver. AC4 re-running the 331b-owned wiring test without naming the owner repeats the interleave ambiguity the pass-2 ownership split was meant to kill. | Leaving the prose — rejected: drifted contract readings. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-10 | Delete-vs-keep ruling: DELETE the 293j surface from the SubmitEvidence path (owner backend-lead, trigger: ADR-040 D1 anonymous intake has landed via TKT-331b/c) | The interceptor no longer calls `serviceIdentityAllowed` (helper retained only for this removal), the gateway controller already presents no service identity and forces Host tenancy, and no caller of `ServiceIdentityProvider.getToken()` remains. Keeping would preserve a dead auth surface that invites reuse, which ADR-040 §5 forbids re-adding without a new ADR. Deletion is limited to the SubmitEvidence path: the `MintServiceIdentity` RPC, Core mint handler, and general Transit-signed pattern stay per D5. | Keep (AC waiver) — rejected: dead credential path with no consumer; a keep ruling would need owner + trigger in `## AC waivers` and none exists. Silent keep — rejected: residue pretends the old chain still exists. Deleting the mint RPC — rejected: D5 keeps it as the general pattern, only its use on SubmitEvidence is removed. |

## Acceptance criteria

- [x] AC1 — Gateway residue gone: `grep -rn 'ServiceIdentityProvider' apps/gateway/src/ --include='*.ts'` → exit 1 (no matches). This bar is the delete outcome; a keep ruling is recorded as an AC waiver (inline `WAIVED` + `## AC waivers` row), never by editing this line.
- [x] AC2 — Core allowlist residue gone: `grep -n 'CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS' apps/core/internal/server/server.go` → exit 1 (no matches). Same waiver rule as AC1.
- [x] AC3 — Web rename migrated: `grep -rn 'membership_id' apps/web/src/lib/provider-journey/` → exit 1; `npx tsc --noEmit` (apps/web touched paths) → exit 0.
- [x] AC4 — Suites green: `npx jest src/provider-journey` (apps/gateway) → exit 0; `go test ./apps/core/internal/server/ -run '^TestSubmitEvidenceWiringDepsNonNil$' -count=1 -v` → exit 0 with exactly 1 PASS line. The wiring test is owned by TKT-331b (pinned at `submit_evidence_wiring_test.go:106`); this ticket re-runs it after its removal hunk and updates it if the interleave so requires, but does not re-own it.
- [x] AC5 — Static gate: `go vet ./apps/core/internal/server/` run from the repo root → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| ---- | ------ | -------- | ---- |

## Verification

```
AC1  grep ServiceIdentityProvider apps/gateway/src/  → exit 1
AC2  grep CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS server.go  → exit 1
AC3  grep membership_id apps/web/src/lib/provider-journey/  → exit 1;  npx tsc --noEmit (apps/web touched)  → exit 0
AC4  npx jest src/provider-journey (apps/gateway)  → exit 0;  go test ./apps/core/internal/server/ -run '^TestSubmitEvidenceWiringDepsNonNil$' -count=1 -v  → exit 0, exactly 1 PASS line
AC5  go vet ./apps/core/internal/server/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331d-293j-removal-mint-web-rename.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-10 | backend-dev | Implementation: delete ruling executed — gateway `service-identity.ts` + spec deleted, module env/mint-client/provider/export removed, controller stale comment corrected; Core `server.go` `ServiceIdentityIssuers` read removed (interceptor/`pjDeps` untouched per scope boundary); web `IntakeResponse.submission_id` added | AC1 grep exit 1, AC2 grep exit 1, AC3 grep exit 1 + web `npx tsc --noEmit` exit 0, AC4 gateway `npx jest src/provider-journey` exit 0 + `TestSubmitEvidenceWiringDepsNonNil` exactly 1 PASS, AC5 `go vet ./internal/server/` exit 0. Full server suite run: 5 failures in foreign dirty areas (wrapped-keys live-venue, composed-search venue-env, enrollment orphan) unrelated to this slice, disclosed not claimed green. Mint RPC/Core handler kept per D5. Status stays open for team-lead QA code review (A floor) + close-out; never pushed |
| 2026-11-10 | backend-lead | Team-lead code review (QA-stage, reviewer is not the implementer), slice 962799195763143ba653061b9cd4b33576ec9449 + mechanical gofmt fix 69cd15b3bb4ccc6b3d1fd1d73dda798d346bbd92 (2 lines, `Denied`/`Enforced` realign in the reviewer's run of `gofmt -w`; disclosed, no design change). Preconditions: scoped status clean over all slice production paths (only foreign M `docs/sessions/2026-11-09.md`, TKT-336 sections, not in this slice, disclosed untouched); both commits carry `Refs: TKT-331d`; toolchain re-run personally. Grade A. Per-criterion: A-Quality — deletions follow established module/DI patterns, net −449/+25, no invented patterns; retained `ServiceIdentityIssuers` field + `serviceIdentityAllowed` helper live in the TKT-331b-owned `jwt_tenant_interceptor.go:88-103,283-287`, which this ticket's Scope boundary forbids editing — dead code predates the slice, recorded as follow-up for the 331b/parent lane, not introduced here. B-Pragmatic — smallest change meeting the Goal; mint RPC/`mint.go`/handler kept per D5 (verified `auth.proto:137`, `mint.go:207`, `auth_grpc.go:1458`); no drive-bys. C-Secure — credential surface deleted, no secrets/PII added; anonymous forced-tenancy path unchanged (331b/c); fail-closed preserved. D-Production-grade — deletion only, no new modes required; suite runs no-infra (gateway 5 suites/26 PASS, web 1/9 PASS, wiring 1 PASS); deployable as committed. E-Testability — deleted `service-identity.spec.ts` removed with its subject; remaining suites green. F-Goal/Scope — AC1 grep `ServiceIdentityProvider` exit 1, AC2 grep `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` exit 1, AC3 grep `membership_id` exit 1 + web tsc exit 0, AC4 gateway jest exit 0 + wiring exactly 1 PASS, AC5 vet exit 0; boundary respected. G-Hygiene — `go vet` exit 0, `gofmt -l` clean after fix commit, gateway/web `tsc --noEmit` + `eslint` on touched paths exit 0, `staticcheck SA1019` only pre-existing `provider_embeddings_writer.go:187` in an untouched file (baseline-pinned, pre-commit gate PASS NEW=0). Pre-commit gates at fix commit: doc-integrity REGRESSION=0, stamp-order/future PASS, atomic-commit PASS. | Verdict: grade A (floor met); close-out follows |
| 2026-11-10 | backend-lead | Close-out: 100% ACs ticked and verified, all commits landed (962799195763143ba653061b9cd4b33576ec9449, 69cd15b3bb4ccc6b3d1fd1d73dda798d346bbd92), QA green cited above, Status open→done, README index mirrored, Files touched SHAs filled | Status done; never pushed |
| 2026-11-10 | backend-lead | Gate-compliance fix before close commit: removed the template's `(none at cut)` AC-waivers row (pre-existing boilerplate, F4/F5 REGRESSION only once ticket is `done`; template instructs leaving the table empty when no waivers). No AC waived; delete ruling stood. | `gate-done-ac-ticked` REGRESSION 2→0; close commit proceeds |

## Risks / open questions

- Overlap with TKT-331b on the interceptor/`pjDeps`: the first landing lane records ownership of `server.go`/`jwt_tenant_interceptor.go` hunks here; the other does not re-edit them.
- The keep-ruling path is an AC waiver, never an AC edit: AC1/AC2 text above is the delete outcome and does not change. A keep ruling adds `WAIVED` inline on the AC line plus a row in `## AC waivers` naming owner + trigger (see the section below); the Decision log row recording the ruling is separate from the AC text.

## Files touched (TKT-331d)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/gateway/src/provider-journey/provider-journey.module.ts (+ deleted service-identity.ts/spec, controller comment) | Env/provider surface removal (per ruling) | 962799195763143ba653061b9cd4b33576ec9449 |
| apps/core/internal/server/server.go | `ServiceIdentityIssuers` read removal (per ruling) + gofmt realign | 962799195763143ba653061b9cd4b33576ec9449, 69cd15b3bb4ccc6b3d1fd1d73dda798d346bbd92 |
| apps/web/src/lib/provider-journey/* | Renamed-field migration (`submission_id`) | 962799195763143ba653061b9cd4b33576ec9449 |
| apps/core/internal/server/*_test.go, gateway specs, web specs | Updated tests (deleted spec removed with subject) | 962799195763143ba653061b9cd4b33576ec9449 |
| docs/tickets/TKT-331d-293j-removal-mint-web-rename.md | This ticket + ruling + grade A review + close-out | this commit |
