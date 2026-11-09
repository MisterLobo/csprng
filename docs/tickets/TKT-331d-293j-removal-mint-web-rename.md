<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331d — 293j supersession + 293g removal + mint removal + web rename

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The superseded service-identity machinery for `SubmitEvidence` is actually gone (or explicitly kept, with the ruling recorded), the interceptor exemption is removed on the Core side, and the web transport speaks the renamed response field — so no service-identity residue pretends the old chain still exists.

## Background / context

[ADR-040 Ticket consequences](../adr/ADR-040-unauthenticated-provider-intake.md#L124) §§1–2,4–5: (1) TKT-293j superseded whole — `MintServiceIdentity` RPC, gateway acquisition/cache (`ServiceIdentityProvider`, `provider-journey.module.ts` `PROVIDER_JOURNEY_SERVICE_*` env), Core allowlist (`CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS`, `server.go:1274`) replaced by anonymous + config-forced tenancy; remove-or-keep is the implementer's decision (Deferred row 3, owner backend-lead); the mint handler stays as the general Transit-signed pattern (D5). (4) TKT-293g's exemption removed for `SubmitEvidence`; `pjDeps` re-keys (TKT-331b lands the re-key; this ticket lands the removal bookkeeping — de-duplicate ownership in the Decision log at implementation). (5) No ticket may re-add a service-identity requirement on this RPC without a new ADR. Verified at HEAD 2026-11-09: `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` at `apps/core/internal/server/server.go:1271-1274`; gateway env surface at `apps/gateway/src/provider-journey/provider-journey.module.ts:36-47,93`; TKT-293f is the web transport (`docs/tickets/TKT-293f-web-submit-evidence-transport.md`). Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Remove (or keep-with-ruling) the 293j surface: `MintServiceIdentity` RPC, `ServiceIdentityProvider`, `PROVIDER_JOURNEY_SERVICE_*` env vars + `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` reading. The ruling and its reasoning go in the Decision log either way.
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
| `pjDeps` re-key | Removal bookkeeping only | TKT-331b owns the re-key; any overlap is resolved in the Decision log, not by double-editing `server.go` |

## Implementation details

- **Removal (committed):** the diff deletes `ServiceIdentityProvider` from the evidence path, the `PROVIDER_JOURNEY_SERVICE_*` env reads in `provider-journey.module.ts` (subject/tenant/roles/issuer/mint-URL), and the `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` read at `server.go:1274` — **unless** the Decision log rules "keep unused-but-landed" with a named owner and a removal trigger (the ADR-040 Deferred row's own trigger). Either ruling is landable; silence is not.
- **Core (committed):** no `SubmitEvidence` entry in any service-identity allowlist/exemption after this ticket; other RPCs untouched.
- **Web (committed):** `submitIntakeEvidence` converts the renamed field; no `membership_id` references remain in `apps/web` provider-journey code.
- **Tests (committed):** gateway jest + web specs green; existing wiring test updated.
- Boundary: TKT-331b's Core exemption removal is the code change; this ticket verifies residue + rules the keep/delete, and lands the web half.

## Plan

1. Record the delete-vs-keep ruling (Decision log) with owner + trigger if keeping.
2. Delete the ruled surface (gateway env, provider, Core allowlist read); update wiring test.
3. Migrate the web transport to the renamed field; correct stale comments.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/...`, gateway jest, `npx tsc --noEmit` for web touched paths), run static analysis (`go vet ./...` for Core paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Delete-vs-keep ruling is mandatory and recorded here, not inferred from the diff | ADR-040 Deferred row 3 makes this an explicit backend-lead decision with a trigger; an unrecorded residue reads as an accidental leftover. | Silent deletion — rejected: the ADR explicitly defers the call. Silent keeping — rejected: dead auth surface invites reuse. |
| 2026-11-09 | No service-identity requirement may return on `SubmitEvidence` via this ticket | ADR-040 Ticket consequences §5: re-adding requires a new ADR. This ticket enforces it by grepping the residue away (AC1–AC2). | A "fallback" service token — rejected: re-imposes the credential the ADR removes. |

## Acceptance criteria

- [ ] AC1 — Gateway residue gone: `grep -rn 'ServiceIdentityProvider' apps/gateway/src/ --include='*.ts'` → exit 1 (or, if the ruling is keep, the Decision log names the keep + owner + trigger and this AC is evaluated against that ruling verbatim).
- [ ] AC2 — Core allowlist residue gone: `grep -n 'CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS' apps/core/internal/server/server.go` → exit 1 (same keep-ruling escape as AC1, with the ruling cited by date).
- [ ] AC3 — Web rename migrated: `grep -rn 'membership_id' apps/web/src/lib/provider-journey/` → exit 1; web compile `npx tsc --noEmit` (apps/web, touched paths) → exit 0.
- [ ] AC4 — Suites green: `npx jest src/provider-journey` (gateway) → exit 0; `go test ./apps/core/internal/server/ -run Wiring` → exit 0.
- [ ] AC5 — Static gate: `go vet ./...` in `apps/core` → exit 0.

## Verification

```
AC1  grep ServiceIdentityProvider apps/gateway/src/  → exit 1 (or keep-ruling cited)
AC2  grep CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS server.go  → exit 1 (or keep-ruling cited)
AC3  grep membership_id apps/web/src/lib/provider-journey/  → exit 1;  npx tsc --noEmit  → exit 0
AC4  npx jest src/provider-journey  → exit 0;  go test ./apps/core/internal/server/ -run Wiring  → exit 0
AC5  go vet ./...  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331d-293j-removal-mint-web-rename.md` + index row | draft; commit SHA recorded at close |

## Risks / open questions

- Overlap with TKT-331b on the interceptor/`pjDeps`: the first landing lane records ownership of `server.go`/`jwt_tenant_interceptor.go` hunks here; the other does not re-edit them.
- If the keep-ruling wins, AC1/AC2 are waived-by-ruling only when the Decision log row names owner + trigger; otherwise they fail.

## Files touched (TKT-331d)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/gateway/src/provider-journey/provider-journey.module.ts | Env/provider surface removal (per ruling) | this commit |
| apps/core/internal/server/server.go | `ServiceIdentityIssuers` read removal (per ruling) | this commit |
| apps/web/src/lib/provider-journey/* | Renamed-field migration | this commit |
| apps/core/internal/server/*_test.go, gateway specs, web specs | Updated tests | this commit |
| docs/tickets/TKT-331d-293j-removal-mint-web-rename.md | This ticket + ruling | this commit |
