<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331l — General (non-empty) D4 release transaction carrier

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

A non-empty `pending_review` submission is consumed by the pinned single-transaction release promotion (membership + provider rows created, `active` written, pending row hard-deleted) through a named production carrier — so the general path's approval is the sole producer of the membership/provider row, as ADR-040 D4 rules for every type.

## Background / context

[ADR-040 D4](../adr/ADR-040-unauthenticated-provider-intake.md#L86) pins the promotion shape (read `pending_review` → create membership with the TKT-103e columns → create provider non-active and write `active` in the same transaction → hard-delete the pending row; rollback leaves it untouched) but defers the carrier (Deferred row, ADR-040:139 — no approval/release handler exists, `VerificationWriter` at `apps/core/internal/providerjourney/service.go:71-74` touches only the membership row). Landed since: the empty-set automatic release (`apps/core/internal/providerjourney/auto_release.go:56-61`, `AutoReleaseWriter` seam; trigger `policy.ReleaseDecision` at `evidence.go:161-169`) covers ONLY the empty requirement set — `auto_release.go:8` states a non-empty set keeps `pending_review` exactly as before. The general (non-empty) carrier is the residual unowned half of D4. ADR-038 Deferred item 2 owns the attach mechanism this promotion consumes (cited, never rewritten).

## Scope

- In scope:
  - Design + build the general release carrier: a production `ReleaseWriter`-style seam (mirroring `BunAutoReleaseWriter`'s pattern, `auto_release.go:135-150`) executing the D4 four-step promotion in one tenant-handle transaction for a non-empty set, invoked from the approval edge (a new approval/review entry point — carrier file/function named at implementation, recorded here; never invented beyond the pinned shape).
  - Wire the seam in `server.go` pjDeps beside the landed `AutoRelease` wiring; the empty-set path stays byte-identical.
  - Promotion reads only key, requirement-set key, status, and the r9 email columns (anchor binding per D4 round-9); evidence values were discarded at submission (D3 obligation 3).
  - Tests: happy-path promotion (rows created + `active` + pending gone), rejected-row refusal, absent-row no-op, rollback survival, duplicate-promotion idempotence.
- Out of scope / non-goals:
  - The empty-set automatic release (landed, `auto_release.go`) — consumed unchanged; this ticket generalizes the transaction, it does not reroute the empty path.
  - ADR-038 Deferred item 2's attach mechanism — consumed, never duplicated (if it has not landed, this ticket records the dependency and stops at the seam, it does not invent the attach).
  - Approval-send ordering (D7 Step 2 runs BEFORE the release transaction deletes the pending row — TKT-331f's send unit is the ordering precedent).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Release promotion transaction | General-path carrier + seam + wiring | Empty-set path (`auto_release.go`) owned by TKT-331k/parent slices; this ticket never changes its trigger |
| Attach mechanism (ADR-038 Deferred item 2) | Consumption point (tenant-local `user_id` derivation at promotion) | Architect/backend-lead own the attach; derivation here mirrors the landed deterministic pattern (`DeriveAutoReleaseUserID`, `auto_release.go:115`) unless the attach lands first |
| Approval entry point | New approval/review carrier (named at implementation) | TKT-331f owns approval-send; this ticket never sends email |

## Implementation details

- **Promotion (committed):** one tenant-handle transaction in D4 order — (1) read pending by `submission_key`/`id`, require `status = 'pending_review'`; (2) create `models.TenantMembership` (PK `(user_id, role)`) with the six TKT-103e columns (`verification_status` from the review outcome, `verified_requirement_list` ← `requirement_set_key`, `verified_at` set, `rejection_reason` NULL); (3) create `models.Provider` (`tenant.go:202`) non-active and write `status = 'active'` in the same transaction (ADR-038 D6g only-writer); (4) hard-DELETE the pending row. Any failure rolls back; the pending row survives untouched.
- **Seam (committed):** a `ReleaseWriter`-shaped interface in `apps/core/internal/providerjourney/` mirroring `AutoReleaseWriter` (`service.go:85-92`); production impl `BunReleaseWriter` in a new `release.go` beside `auto_release.go`; wired in `server.go` pjDeps.
- **Boundary:** the empty-set trigger (`policy.ReleaseDecision` at `evidence.go:161-169`) is not this ticket's gate — a non-empty set that reaches the approval edge promotes here regardless of the empty trigger.

## Plan

1. Confirm ADR-038 Deferred item 2's attach state at implementation start; record here whether the promotion consumes a landed attach or the deterministic derivation.
2. Build the promotion transaction + seam + wiring (single commit per logical change).
3. Add the approval/review entry point; order it AFTER the D7 Step 2 send unit (send reads the `pending_review` row the release deletes).
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as a new child rather than reusing TKT-331g or amending the parent's D4-deferred row | The coverage audit found the D4 carrier half-landed: empty-set auto-release landed via TKT-331k/parent slices, but `auto_release.go:8` proves the non-empty path never promotes — no approval handler exists. ADR-040's Deferred row (owner architect with backend-lead) still names this carrier, so it needs a build ticket with its own close bar, not a parent-map note. | Amending the parent to claim D4 done — rejected: the non-empty path demonstrably does not promote. Reusing TKT-331g — rejected: 331g owns the post-activation outbox worker, a downstream consumer of `active`, not the promotion itself. |

## Acceptance criteria

- [ ] AC1 — General promotion happy path: `go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleasePromotesPending$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; the test asserts membership + provider rows created, provider `status = 'active'`, pending row absent.
- [ ] AC2 — Rejected row never consumable: `go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleaseRefusesRejected$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; a `rejected` pending row yields no membership/provider row.
- [ ] AC3 — Rollback survival: `go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleaseRollbackSurvives$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; an injected writer failure leaves the pending row `pending_review` with no partial rows.
- [ ] AC4 — Empty-set path unchanged: `go test ./apps/core/internal/providerjourney/ -run '^TestAutoRelease' -count=1` → exit 0; the landed empty-set tests pass unmodified.
- [ ] AC5 — Static gate: `go vet ./apps/core/internal/providerjourney/` run from the repo root → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleasePromotesPending$' -count=1 -v  → exit 0, exactly 1 PASS line
AC2  go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleaseRefusesRejected$' -count=1 -v  → exit 0, exactly 1 PASS line
AC3  go test ./apps/core/internal/providerjourney/ -run '^TestGeneralReleaseRollbackSurvives$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  go test ./apps/core/internal/providerjourney/ -run '^TestAutoRelease' -count=1  → exit 0
AC5  go vet ./apps/core/internal/providerjourney/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331l-general-release-transaction.md` | draft; cut by the ADR-040 coverage audit (ruling → owner mapping in TKT-331 parent); no code, no ACs ticked |

## Risks / open questions

- The approval/review entry point's caller (admin surface vs internal edge) is the main open question; the ADR pins the transaction, not the caller — the implementer names it here before building.
- If ADR-038 Deferred item 2 has not landed, the tenant-local `user_id` derivation is the deterministic pattern, recorded as a deviation to supersede when the attach lands.

## Files touched (TKT-331l)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331l-general-release-transaction.md | New ticket (this file) | — |
