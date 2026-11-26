<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Authoritative KYC and identity carriers for the composite gate (405a)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical); backend-qa (pre-flight lifecycle); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

The composite bookability gate has authoritative, tenant-scoped KYC and identity inputs: KYC read from tenant-side authoritative state (not the inert `Provider.kyc_status`), and identity reached from the provider's `user_id` ident. No new column is invented without the Go-first chain, and no `public.*` model carries either ref.

## Requirements

- **R1 — KYC authority.** The gate reads authoritative tenant-side KYC state; `Provider.kyc_status` stays inert and is never used as the predicate input. Supersedes: none
- **R2 — Identity link.** The gate reads identity-verification state from the provider's `user_id` ident using the existing enrollment/tenant-identity seam. Supersedes: none
- **R3 — Tenant-scoped carriers.** Any new column lives in `tenant_template` via Go-first: Bun model in `TenantModels()`, `migrate diff` SQL, model + SQL in one commit. No `public.*` carrier. Supersedes: none
- **R4 — Fail closed.** Missing/unresolvable KYC or identity state means unbookable, never assumed complete. Supersedes: none

## Background / context

Parent [TKT-405](TKT-405-adr029a-impl-family.md). ADR-029a G4 ([`:485`](../adr/ADR-029a-tenant-subscription-merchant-of-record.md#L485)) names both carriers as future-ticket gaps: `Provider.kyc_status` is an inert string ([`tenant.go:220`](../../apps/core/internal/models/tenant.go#L220)); `memberships.verification_status` is stored but not enforced ([`auto_release.go:91-95`](../../apps/core/internal/providerjourney/auto_release.go#L91)); enrollment writes the ident with `user_id = providers.user_id` ([`enrollment.go:1480-1539`](../../apps/core/internal/authz/enrollment.go#L1480)).

## Scope

- In scope: carrier model(s) + migration, a read seam returning `{kycComplete, identityComplete}` for a provider, and tests.
- Out of scope: the composite predicate itself (405b), discovery filtering (405c), subscriptions (405d/e).

### Interface boundaries consumed

- `authz` enrollment/tenant-identity seam — **owned by the auth lane;** read-only here.
- `tenant_template` schema + `TenantModels()` — **owned by the database lane;** this ticket appends to the chain, not rewrite it.

## Implementation details

- Define a `ProviderEligibilityState` struct with `KYCComplete`, `IdentityComplete bool` plus explicit `Unknown bool` for fail-closed; a single resolver takes `(ctx, kid, providerID)` and reads tenant-local state.
- KYC source: authoritative tenant-side verification state from membership/identity rows; no read of `Provider.kyc_status` as the predicate input.
- Identity source: resolve the ident via `providers.user_id`; treat absent ident or missing verification as `Unknown`/false.
- If any new column is required: Bun model field → register in `TenantModels()` → `migrate diff` against `tenant_template` → model + SQL in one commit with `Refs: TKT-405a`; nullable with no default (unset ≠ false).

## Plan

1. Pre-flight (TKT-258), promote with README mirror.
2. Implement carrier + seams (owner: backend-dev); commit `Refs: TKT-405a`.
3. QA gate (tests, static, `A`-floor review) recorded in `## Audit`.
4. Lead close-out: tick ACs, cite SHAs, flip status.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | Tenant-schema carriers only | Schema-per-tenant isolation and the gate's tenant-local read; ADR D2/D1. | Public table or `public.tenants` columns (wrong boundary). |
| 2026-11-26 | Nullable new columns | Fabricated zero/false would lie about existing rows (000064/TKT-208b lesson). | NOT NULL with default (rejected). |

## Acceptance criteria

- [ ] **AC1 — Resolver exists (R1,R2).** `grep -q 'ProviderEligibilityState' apps/core/internal/booking/*.go && echo OK` → `OK`.
- [ ] **AC2 — No inert KYC read (R1).** Named test asserts gate input does not use `Provider.kyc_status`; `git grep 'KYCStatus' -- <new carrier files>` → exit 1.
- [ ] **AC3 — Identity link (R2).** Named test resolves identity via `providers.user_id`; PASS line.
- [ ] **AC4 — Fail closed (R4).** Named test with missing ident asserts `Unknown=true` / unbookable; PASS line.
- [ ] **AC5 — Tenant-only (R3).** `test -z "$(git log --grep='Refs: TKT-405a' -- apps/core/internal/models/public.go apps/core/migrations/*public*)"` → `OK`.
- [ ] **AC6 — Toolchain (R1-R4).** `cd apps/core && go build ./... && go vet ./...` → exit 0.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, Status → done> |

## Files touched (TKT-405a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-405a-kyc-identity-carriers.md | 2026-11-26 | (cut, uncommitted) |

## Risks / open questions

- Exact carrier representation is pinned at dispatch, not inferred by implementer.
