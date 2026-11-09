<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331o — Forced-tenant config key name + CLI/config surface (Deferred row 2)

- **Type:** feature
- **Priority:** P5
- **Tags:** backend, architecture
- **Status:** closed
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The explicit config key name and CLI/config surface for the forced tenant id (ADR-040 Deferred row 2) are landed and documented — the TKT-331c proposal (`CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID`, proposal-only) becomes the real key or is superseded by a recorded alternative, so the gateway's forced tenancy has a named, operator-visible configuration surface.

## Background / context

[ADR-040 Deferred row 2](../adr/ADR-040-unauthenticated-provider-intake.md#L137): owner `backend-lead`, blocks the implementation tickets' gateway half, trigger "the first implementation ticket's cut" — that trigger has fired (TKT-331c cut and landed). TKT-331c's Decision log (2026-11-09) proposes `CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID` "proposal only, NOT landed". The audit found no family ticket landing it (TKT-331c explicitly excludes landing from its gate). Config vocabulary precedent: `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` (ADR-040:24) and `CSPRNG_DEFAULT_TENANT_SLUG` (`apps/core/internal/config/config.go:83`).

> **Supersede note (2026-11-10, history row above untouched):** the `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` precedent cite in the paragraph above is stale — that allowlist read was deleted by TKT-331d (`96279919`, closed `cb56eba4`) together with the `PROVIDER_JOURNEY_SERVICE_*` surface. The live config-vocabulary precedent is `CSPRNG_DEFAULT_TENANT_SLUG` (`apps/core/internal/config/config.go:83`). See the 2026-11-10 Decision-log row.

## Scope

- In scope:
  - Land the explicit forced-tenant config key (adopt the 331c proposal or record a superseding name in the Decision log first) in the gateway/Core config surface it belongs to (named at implementation: gateway env surface beside `PROVIDER_JOURNEY_SERVICE_*`'s removal, or Core `config.go` — one surface, named here). **STALE annotation (2026-11-10):** the `PROVIDER_JOURNEY_SERVICE_*` surface cited here was deleted by TKT-331d (`96279919`, closed `cb56eba4`) — the live config-vocabulary precedent is Core `config.go:83` (`CSPRNG_DEFAULT_TENANT_SLUG`). See the 2026-11-10 Decision-log row superseding the Background precedent cites.
  - Document the key (name, meaning, fail-closed behavior when unset on the evidence route) in the owning config doc/readme.
  - If the key is load-bearing for the evidence route's forced tenancy, wire it; if it remains Host-derived only, the landing records that and the key is reserved-documented (either outcome is landable, silence is not).
- Out of scope / non-goals:
  - Changing the Host-derived tenancy resolution itself (TKT-331c's committed wiring stands).
  - Deleting the 293j env surface (TKT-331d).
  - Any caller-visible tenancy field (forbidden by D2).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Config key name + surface | Key landing + documentation | TKT-331c owns the Host-derived wiring; this ticket never changes the resolution |
| 293j env removal | Nothing | TKT-331d owns `PROVIDER_JOURNEY_SERVICE_*` removal (deleted 2026-11-10 by `96279919`, closed `cb56eba4` — historical ownership, surface no longer exists) |

## Implementation details

- **Key (committed):** `CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID` as proposed in TKT-331c, unless a superseding name is recorded in the Decision log before landing (with reasoning).
- **Surface (committed):** exactly one config surface (gateway env or Core `config.go:83` vocabulary) — named in this ticket at implementation; the other surface documents the key as reserved if not wired.
- **Fail-closed (committed):** unset on the evidence route never silently scopes submissions to a default tenant (ADR-040 D2 fail-closed rule); the behavior when unset is documented.

## Plan

1. Record adopt-or-supersede for the proposed key name in the Decision log.
2. Land the key on exactly one config surface + documentation.
3. Wire it if load-bearing; otherwise record the reserved-documented outcome.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as the Deferred-row-2 landing ticket (P5: config enablement, no product behaviour change) | The Deferred trigger (first implementation ticket's cut) fired at TKT-331c, which proposed the name but excluded landing from its gate. The audit found the proposal unlanded and unowned elsewhere. P5 per README bands: build/config enablement with no product behaviour change. | Leaving the proposal as the landing — rejected: a proposal in another ticket's Decision log is not a configuration surface. Folding into TKT-331d — rejected: 331d owns 293j removal; the config key is a separate surface with a separate close bar. |
| 2026-11-10 | Supersede the Background/Scope precedent cites of `PROVIDER_JOURNEY_SERVICE_*` and `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` — both deleted by TKT-331d (`96279919`, closed `cb56eba4`); the live config-vocabulary precedent is `CSPRNG_DEFAULT_TENANT_SLUG` (`apps/core/internal/config/config.go:83`). Scope and scope-boundary cites annotated as removed-by-331d in place. | Verified by execution: `96279919` deleted `serviceIdentityConfigFromEnv` and the `PROVIDER_JOURNEY_SERVICE_*` reads from `apps/gateway/src/provider-journey/provider-journey.module.ts` (grep for `PROVIDER_JOURNEY_SERVICE` in that file now exits 1), so presenting the deleted envs as the current landing surface would misdirect the implementer to a dead surface. Append-only history is preserved: the 2026-11-09 row and the Background paragraph stand untouched and this row supersedes them. Status stays draft; no AC or scope change. | Rewriting the Background paragraph or the 2026-11-09 row in place — rejected: decision logs and history are append-only, correction is by superseding row. Leaving the cites unannotated — rejected: a stale precedent reads as a live surface. Redirecting the landing to the gateway env surface beside the deleted reads — rejected: that surface no longer exists, the Core `config.go` vocabulary is the live precedent. |
| 2026-11-10 | Closed as superseded/moot: the proposed key `CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID` was proposal-only and never needed, and the env surface it would have landed beside was deleted — the Deferred row 2 purpose (an operator-visible tenancy config surface) is already served by slug resolution | Verified at HEAD `3a4df4fe`: TKT-331c closed the name as proposal-only (its Decision row at `docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md:68` — Host-derived tenancy, no key needed); TKT-331d `96279919` (closed `cb56eba4`) deleted the `PROVIDER_JOURNEY_SERVICE_*` reads (grep in `apps/gateway/src/provider-journey/provider-journey.module.ts` exits 1); `grep -rn FORCED_TENANT apps/` returns no hits outside ticket docs; the live surface is `x-tenant-slug` resolution (TKT-332, `8ceff639c`) with `CSPRNG_DEFAULT_TENANT_SLUG` at `apps/core/internal/config/config.go:83`, consumed at `apps/core/internal/server/jwt_tenant_interceptor.go:414-415`. Landing a reserved-only key that nothing reads would be dead config beside a working surface. | Building the key as reserved-documented — rejected: a name nothing reads forks the operator mental model (this ticket's own Risks row) beside the slug surface that actually resolves tenancy. Superseding with a second default-tenant name — rejected: `CSPRNG_DEFAULT_TENANT_SLUG` already names that surface. |
| 2026-11-10 | Close verdict: Status draft to closed (superseded), AC boxes left unticked by design | Same form as the TKT-331r moot close (`a14dc570c`): `closed` means canceled/superseded with the why recorded here and in the Audit row; unticked ACs on a closed ticket are exempt from the done-AC and audit-placeholder gates; no code-review grade because no code was written, so L8 (done-only) does not apply. README index row mirrored to closed in the same commit. | Marking done — rejected: no AC passed and no gate ran; done would assert a QA verdict that never happened. |

## Acceptance criteria

- [ ] AC1 — Key landed: `grep -rn 'CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID\|FORCED_TENANT' apps/gateway/src/ apps/core/internal/config/ --include='*.ts' --include='*.go'` → exit 0 with ≥1 match (or the superseding name recorded in the Decision log with the same grep green under that name).
- [ ] AC2 — Documented: the owning config doc/readme names the key and its unset behavior → `grep -rn '<key name>' docs/ apps/gateway/README.md apps/core/README.md` → exit 0 with ≥1 match.
- [ ] AC3 — Fail-closed unset: `go test ./apps/core/internal/config/ -run '^TestForcedTenantKeyUnsetFailsClosed$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line (or the gateway equivalent named at implementation, recorded here).
- [ ] AC4 — Static gate: `go vet ./apps/core/internal/config/` run from the repo root → exit 0.

## Verification

```
AC1  grep -rn 'CSPRNG_PROVIDER_JOURNEY_FORCED_TENANT_ID|FORCED_TENANT' apps/gateway/src/ apps/core/internal/config/  → exit 0, ≥1 match
AC2  grep -rn '<key name>' docs/ apps/gateway/README.md apps/core/README.md  → exit 0, ≥1 match
AC3  go test ./apps/core/internal/config/ -run '^TestForcedTenantKeyUnsetFailsClosed$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  go vet ./apps/core/internal/config/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331o-forced-tenant-config-key-landing.md` | draft; cut by the ADR-040 coverage audit (ruling → owner mapping in TKT-331 parent); no code, no ACs ticked |
| 2026-11-10 | backend-dev (moot close) | Doc-integrity gate `node scripts/gate-doc-integrity.mjs --quiet` (FINAL, read-only) | MOOT / SUPERSEDED — no code written, no ACs run, no code-review grade (L8 is done-only and does not apply). Evidence at HEAD `3a4df4fe`: proposal-only key per `docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md:68`; landing surface deleted by TKT-331d `96279919` (closed `cb56eba4`, grep exits 1 in `provider-journey.module.ts`); zero `FORCED_TENANT` hits in `apps/`; live tenancy surface is `x-tenant-slug` + `CSPRNG_DEFAULT_TENANT_SLUG` (`apps/core/internal/config/config.go:83`, `jwt_tenant_interceptor.go:414-415`, TKT-332 `8ceff639c`). Status draft to closed; README index row mirrored draft to closed; unticked ACs exempt under the closed-ticket rule. Commit SHA in session log, never pushed. |

## Risks / open questions

- If the key stays reserved-documented (Host-derived only), a future lane may assume it is wired; the documentation must state the reserved outcome in the same commit that lands the name.
- Two surfaces (gateway + Core) both reading a tenant key would fork tenancy; exactly one surface is load-bearing.

## Files touched (TKT-331o)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331o-forced-tenant-config-key-landing.md | New ticket (this file) | — |
| docs/tickets/TKT-331o-forced-tenant-config-key-landing.md | Supersede stale `PROVIDER_JOURNEY_SERVICE_*` / `CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS` cites (2026-11-10 Decision row + annotations) | — |
| docs/tickets/TKT-331o-forced-tenant-config-key-landing.md | Close as superseded/moot (2026-11-10 Decision + Audit rows, Status draft to closed) | — |
