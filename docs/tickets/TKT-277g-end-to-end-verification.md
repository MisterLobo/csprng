<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277g — end-to-end composed verification

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend, security
- **Status:** open
- **Responsible agent:** backend-lead + frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (implementer, pending); frontend-lead (implementer, pending); backend-testing (testing, pending); frontend-testing (testing, pending); backend-qa (QA, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** [TKT-277a](TKT-277a-ops-edge-foundation.md), [TKT-277b](TKT-277b-accept-entry-point-security.md), [TKT-277c](TKT-277c-web-wizard-trim.md), [TKT-277d](TKT-277d-journey-rest-reimplementation.md), [TKT-277e](TKT-277e-admin-nextjs-ui.md), [TKT-277f](TKT-277f-host-routing-edge-wiring.md)
- **Wave:** 3
- **Blocks:** — (no children depend on this slice; this is the parent's proof)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D2/D5/D6(e)/D6(f)/D8 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§1 operator trust function, §5 accept-branches-by-audience)

## Goal

The parent's ONE parent-owned end-to-end AC: composed behavior on a real venue — an invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session; the same token replayed is denied; a founder session cannot act on another tenant; a cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution). This is the parent's proof — children-closed alone never closes the parent.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277g — the wave-3 end-to-end composed verification.

Per the parent's plan, this slice is the parent's proof. The parent's AC13 (in the parent ticket) is the aggregate end-to-end bar; this ticket's ACs are the individual composed-behavior bars. The composed behavior spans: the ops edge (277a), the accept ruling (277b), the apps/web trim (277c), the C# reimplementation (277d), the admin UI (277e), and the host routing (277f).

The end-to-end proof requires ALL prior slices to be landed. It is the final slice — wave 3, gated on 277a–277f.

## Scope

- In scope:
  - The composed end-to-end proof on a real venue: accept creates a tenant-scoped session; token replay is denied; a founder session cannot act on another tenant; the audit trail distinguishes operator from founder.
  - The `EndToEnd` test suite in `apps/ops/Tests/` — the composed-behavior tests.
- Out of scope / non-goals:
  - The individual slice implementations (owned by 277a–277f) — this slice verifies the COMPOSITION, not the components.
  - The parent's other ACs (AC1–AC12) — those are structural/composition ACs verified by the individual slices.
  - Any change to the frozen contract fields — placement only.
  - Production cutover — the wiring (277f) proceeds behind a config switch; this slice verifies the composed behavior on a real venue.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| All prior slices (277a–277f) | consumer — the end-to-end proof exercises the composition | each slice owns its own implementation |
| `apps/ops/Tests/` test project | adds the `EndToEnd` test suite | this slice owns the end-to-end tests |
| The parent's AC13 | the parent's aggregate end-to-end bar; this ticket's ACs are the component bars | the parent owns AC13 |

## Implementation details

- **The end-to-end proof is a test suite, not a manual check.** The `EndToEnd` filter in `apps/ops/Tests/` runs the composed-behavior tests. The tests exercise the full path: accept → session creation → tenant-scoped action → replay denial → cross-tenant denial → audit attribution.
- **The four composed behaviors (the parent's AC13):**
  1. An invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session.
  2. The same token replayed is denied.
  3. A founder session cannot act on another tenant.
  4. A cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution).
- **The test names.** The implementer creates tests named to match the four behaviors: `AcceptCreatesTenantScopedSession`, `TokenReplayDenied`, `FounderCannotActOnOtherTenant`, `AuditDistinguishesOperatorFromFounder`.

## Plan

1. backend-lead + frontend-lead: implement the `EndToEnd` test suite in `apps/ops/Tests/` — the four composed-behavior tests.
2. backend-lead + frontend-lead: verify the full path on a real venue — accept → session → tenant-scoped action → replay denial → cross-tenant denial → audit attribution.
3. QA gate (owner: backend-testing + frontend-testing + backend-qa + frontend-qa): run `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd" --logger "console;verbosity=minimal"` → exit 0, all tests pass; record results in `## Audit`.
4. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277g, wave 3, deps 277a–277f | The end-to-end proof requires ALL prior slices to be landed. It is the final slice — wave 3, gated on 277a–277f. The parent's plan names this as the parent's proof: "children-closed alone never closes the parent." | Wave 2 (rejected: the proof exercises the composition — all slices must land first); wave 1 (rejected: nothing to verify yet) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The proof's substrate exists: the test project, the ops runtime, the frozen contract. | `draft` (rejected: the open bar is met — the proof's scope is fixed by the parent's AC13) |
| 2026-10-19 | 4 ACs — one per composed behavior (accept→session, replay denial, cross-tenant denial, audit attribution) | The parent's AC13 names exactly four composed behaviors. One AC per behavior forces each to be independently verified. A single "end-to-end works" AC would let one green test satisfy the whole proof. | A single "end-to-end proof" AC (rejected: vacuous — one green test would pass it); 2+ ACs splitting each behavior further (rejected: the four behaviors are the natural granularity — the parent's AC13 names them) |
| 2026-10-19 | AC bars use `dotnet test --filter "FullyQualifiedName~EndToEnd"` + grep for named tests | The TKT-277 lesson applied: bars must be anchored to real artifacts and mechanically satisfiable. The `dotnet test` exit code alone is NOT reliable. The `FullyQualifiedName~EndToEnd` filter scopes each AC to the end-to-end test class. The named-test greps are the load-bearing assertions. | Relying on `dotnet test` exit code alone (rejected: vacuous — exits 0 on build failure); using a manual "verify in the UI" bar (rejected: the AC standard requires a command-based pass bar, not a manual check) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (no EndToEnd tests exist). Observed results in ## Verification. -->

- [ ] AC1 — An invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AcceptCreatesTenantScopedSession" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AcceptCreatesTenantScopedSession"` → exit 0. (The accept creates a tenant-scoped session bound to the tenant established by accept.)
- [ ] AC2 — The same token replayed is denied. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.TokenReplayDenied" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TokenReplayDenied"` → exit 0. (The single-use token is consumed at accept; a replay is denied.)
- [ ] AC3 — A founder session cannot act on another tenant. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.FounderCannotActOnOtherTenant" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed FounderCannotActOnOtherTenant"` → exit 0. (The tenant-scoped session is bound to one tenant; cross-tenant acts are denied.)
- [ ] AC4 — A cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AuditDistinguishesOperatorFromFounder" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AuditDistinguishesOperatorFromFounder"` → exit 0. (The audit trail names BOTH origin and identity class for each act — operator vs founder are never confusable.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — no EndToEnd tests exist):

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AcceptCreatesTenantScopedSession" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AcceptCreatesTenantScopedSession"
  → exit 1 — FAIL (correctly unsatisfied) [AC1]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.TokenReplayDenied" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TokenReplayDenied"
  → exit 1 — FAIL (correctly unsatisfied) [AC2]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.FounderCannotActOnOtherTenant" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed FounderCannotActOnOtherTenant"
  → exit 1 — FAIL (correctly unsatisfied) [AC3]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AuditDistinguishesOperatorFromFounder" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AuditDistinguishesOperatorFromFounder"
  → exit 1 — FAIL (correctly unsatisfied) [AC4]
```

Note: `dotnet test` exits 0 even when no tests match the filter. The `grep -q` assertions are the load-bearing checks, not the exit code.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The end-to-end proof requires ALL prior slices.** If any of 277a–277f is not landed, the proof cannot run. The wave structure handles this: 277g is wave 3, gated on 277a–277f.
- **`dotnet test` exits 0 on build failure.** Same hazard as TKT-277a/277d. The AC bars use `grep -q` assertions, not the exit code.
- **The proof exercises the composition, not the components.** Each component is verified by its own slice (277a–277f). This slice verifies that the components COMPOSE — the whole is greater than the sum of its parts.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The implementers stage only `apps/ops/Tests/` paths by explicit pathspec.

## Files touched (TKT-277g)

- `docs/tickets/TKT-277g-end-to-end-verification.md` — new ticket (this file); landing SHA appended at close.
