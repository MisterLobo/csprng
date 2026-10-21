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
- **Depends on:** [TKT-277a](TKT-277a-ops-edge-foundation.md) (ops edge foundation — auth/CORS/rate-limit/session/allowlist); [TKT-277b](TKT-277b-accept-entry-point-security.md) (the security ruling on the unauthenticated accept entry point); [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (the C# reimplementation in `apps/ops` — the new home's API side); [TKT-277e](TKT-277e-admin-nextjs-ui.md) (the `apps/admin` Next.js UI — the new home's UI side); [TKT-277f](TKT-277f-host-routing-edge-wiring.md) (host routing / edge wiring). TKT-277c is NOT a dependency of this slice — the trim waits on this proof (see `Blocks:` and the 2026-10-22 directive in `## Background / context`).
- **Wave:** 3
- **Blocks:** TKT-277c (the apps/web trim waits on this proof)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1/D2/D4/D5/D6(e)/D6(f)/D8 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§1 operator trust function, §5 accept-branches-by-audience); [TKT-049 tenant journey implementation](TKT-049-tenant-journey-impl.md) (owns the frozen endpoint table — the reference oracle the path-preservation proof is anchored to)

## Goal

The parent's ONE parent-owned end-to-end AC: composed behavior on a real venue — an invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session; the same token replayed is denied; a founder session cannot act on another tenant; a cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution). This is the parent's proof — children-closed alone never closes the parent.

PLUS the path-preservation proof the `apps/web` trim now waits on: a differential comparison of the OLD tenant-onboarding path (`apps/web`'s wizard lane + the frozen NestJS oracle in `apps/gateway/src/tenant-journey/`) against the NEW home (`apps/admin`'s UI + the C# journey APIs in `apps/ops`), anchored to TKT-049's frozen endpoint table — for every one of the 10 frozen endpoints the two paths must produce the SAME observable outcome (status code, `ErrorEnvelope` shape on failure, tenant state transition / completion semantics), and the wizard journey's terminal state (org/team/billing/complete) must be equivalent. Per the 2026-10-22 user directive, TKT-277c's trim may land only once this proof exists — this slice IS that proof, and it runs BEFORE the trim.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277g — the wave-3 end-to-end composed verification.

Per the parent's plan, this slice is the parent's proof. The parent's AC13 (in the parent ticket) is the aggregate end-to-end bar; this ticket's ACs are the individual composed-behavior bars. The composed behavior spans: the ops edge (277a), the accept ruling (277b), the C# reimplementation (277d), the admin UI (277e), and the host routing (277f).

The end-to-end proof requires ALL prior slices to be landed. It is the final slice — wave 3, gated on 277a, 277b, 277d, 277e, 277f.

**The 2026-10-22 user directive re-sequenced the family.** The user ruled, verbatim: "277c must be on the last wave. tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user". Three consequences for this slice:

1. **TKT-277c moves to the last wave** (wave 4), and the `apps/web` trim is conditional on the new home proving that it preserves the path.
2. **The dependency between this slice and TKT-277c flips.** TKT-277c leaves this ticket's `Depends on:` list; this ticket now carries `Blocks: TKT-277c`. The reason it FLIPS rather than cycles: path preservation is a DIFFERENTIAL property — "the old path" can only be compared against "the new home" while BOTH exist. A proof that ran after the old path was deleted would prove that the new home works; that is a liveness proof, not a preservation proof. So the proof runs FIRST, and the trim waits on it.
3. **The directive is NOT the removal authorization.** The directive itself says removal happens only with explicit authorization from the user — a separate, later, explicit act of the user's. This ticket's proof is what the trim waits on; it is not that authorization. The authorization is the user's act, and it is enforced at commit time by TKT-277h (devops-ci), which freezes the tenant-onboarding lane and blocks TKT-277c.

The family's re-sequencing is implemented in parallel by other lanes: TKT-277c → wave 4 (last), and the new sibling TKT-277h (devops-ci) → the freeze + the commit-time authorization gate. This slice edits neither file.

## Scope

- In scope:
  - The composed end-to-end proof on a real venue: accept creates a tenant-scoped session; token replay is denied; a founder session cannot act on another tenant; the audit trail distinguishes operator from founder.
  - The `EndToEnd` test suite in `apps/ops/Tests/` — the composed-behavior tests.
  - The path-preservation proof — the differential comparison of the OLD tenant-onboarding path against the NEW home, per TKT-049's frozen endpoint table.
- Out of scope / non-goals:
  - The individual slice implementations (owned by 277a–277f) — this slice verifies the COMPOSITION, not the components.
  - The parent's other ACs (AC1–AC12) — those are structural/composition ACs verified by the individual slices.
  - Any change to the frozen contract fields — placement only.
  - Production cutover — the wiring (277f) proceeds behind a config switch; this slice verifies the composed behavior on a real venue.
  - The apps/web trim itself (TKT-277c — it now waits on this proof; this ticket never touches `apps/web`).
  - The user's removal authorization (the user's act; enforced by TKT-277h).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| All prior slices (277a, 277b, 277d, 277e, 277f) | consumer — the end-to-end proof exercises the composition | each slice owns its own implementation |
| `apps/ops/Tests/` test project | adds the `EndToEnd` and `PathPreservation` test suites | this slice owns the end-to-end and path-preservation tests |
| The parent's AC13 | the parent's aggregate end-to-end bar; this ticket's ACs are the component bars | the parent owns AC13 |
| The frozen NestJS reference (`apps/gateway/src/tenant-journey/`) + TKT-049's frozen endpoint table | consumed read-only — this ticket compares the NEW home against it; the oracle must not drift | [TKT-049](TKT-049-tenant-journey-impl.md) owns the frozen contract (pristine oracle); the gateway keeps the reference spec and the participant half |
| The C# reimplementation in `apps/ops` | consumed — this ticket compares the NEW home against the OLD path; it does not change the port | [TKT-277d](TKT-277d-journey-rest-reimplementation.md) owns the reimplementation and its contract tests |
| The old `apps/web` wizard path (`apps/web/src/app/onboarding/`) | consumed — the comparison's other side; this ticket exercises it and never edits it | [TKT-277c](TKT-277c-web-wizard-trim.md) owns the eventual removal of the lane |
| The `apps/admin` wizard | consumed — the new home's UI side of the comparison | [TKT-277e](TKT-277e-admin-nextjs-ui.md) owns the admin UI |

## Implementation details

- **The end-to-end proof is a test suite, not a manual check.** The `EndToEnd` filter in `apps/ops/Tests/` runs the composed-behavior tests. The tests exercise the full path: accept → session creation → tenant-scoped action → replay denial → cross-tenant denial → audit attribution.
- **The four composed behaviors (the parent's AC13):**
  1. An invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session.
  2. The same token replayed is denied.
  3. A founder session cannot act on another tenant.
  4. A cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution).
- **The test names.** The implementer creates tests named to match the four behaviors: `AcceptCreatesTenantScopedSession`, `TokenReplayDenied`, `FounderCannotActOnOtherTenant`, `AuditDistinguishesOperatorFromFounder`.
- **The path-preservation proof is differential and must run while both paths exist.** The OLD path and the NEW home are compared side by side, in one run, against the same frozen endpoint table. The old path must NOT be removed before the comparison runs — a comparison against a path that no longer exists proves liveness, not preservation. This is why the trim (TKT-277c) is sequenced AFTER this slice, and why AC6 asserts that the old lane is still present when this proof closes.
- **What is compared (the question set this ticket commits to):** for every endpoint in TKT-049's frozen endpoint table (10 endpoints: slugs available; tenants POST/GET/PATCH; tenants status; tenants complete; tenants retry; invitations POST/GET) — the OLD path (`apps/gateway/src/tenant-journey/`, the frozen NestJS oracle) and the NEW home (the C# implementation in `apps/ops`) must produce the SAME observable outcome: the same status code, the same `ErrorEnvelope` shape on failure, and the same tenant state transition / completion semantics. The wizard journey's terminal state (org/team/billing/complete) must be equivalent. The comparison asserts equivalence — a difference is a defect in the C# port (TKT-277d) or in the admin UI (TKT-277e), never a licence to restate the frozen contract (TKT-049 stays pristine).
- **Where the tests live:** the new suite runs under the `PathPreservation` filter in `apps/ops/Tests/` (the same test project and conventions TKT-277d owns), with these test names: `OldPathAndNewPathSameTenantState`, `OldPathAndNewPathSameErrorEnvelope`, `WizardCompletionEquivalent`.
- **The consumed boundaries for the comparison.** The OLD side of the comparison is read-only to this slice: the frozen NestJS module, TKT-049's frozen endpoint table and the `apps/web` wizard lane are consumed, never edited — the oracle's owner is TKT-049, the C# port's owner is TKT-277d, the admin UI's owner is TKT-277e, the trim's owner is TKT-277c. The comparison itself lives only in this slice's own test files under `apps/ops/Tests/`.
- **The existing four composed behaviours (AC1–AC4) are unchanged** — the trim's ordering does not weaken them. The re-sequencing ADDS a proof; it removes no bar.
- **Note on the bars.** `dotnet test` exits 0 even when no test matches the filter. The `grep -q` assertions are the load-bearing checks, not the exit code.

## Plan

1. backend-lead + frontend-lead: build and run the path-preservation comparison FIRST — the `PathPreservation` suite in `apps/ops/Tests/`, comparing the OLD path (`apps/gateway/src/tenant-journey/` + the `apps/web` wizard lane) against the NEW home (the C# implementation in `apps/ops` + the `apps/admin` wizard) per TKT-049's frozen endpoint table — while the old path still exists (this step precedes the trim; see AC6).
2. backend-lead + frontend-lead: implement the `EndToEnd` test suite in `apps/ops/Tests/` — the four composed-behavior tests.
3. backend-lead + frontend-lead: verify the full path on a real venue — accept → session → tenant-scoped action → replay denial → cross-tenant denial → audit attribution.
4. QA gate (owner: backend-testing + frontend-testing + backend-qa + frontend-qa): run `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~PathPreservation|FullyQualifiedName~EndToEnd" --logger "console;verbosity=minimal"` → exit 0, all tests pass; record results in `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277g, wave 3, deps 277a–277f | The end-to-end proof requires ALL prior slices to be landed. It is the final slice — wave 3, gated on 277a–277f. The parent's plan names this as the parent's proof: "children-closed alone never closes the parent." | Wave 2 (rejected: the proof exercises the composition — all slices must land first); wave 1 (rejected: nothing to verify yet) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The proof's substrate exists: the test project, the ops runtime, the frozen contract. | `draft` (rejected: the open bar is met — the proof's scope is fixed by the parent's AC13) |
| 2026-10-19 | 4 ACs — one per composed behavior (accept→session, replay denial, cross-tenant denial, audit attribution) | The parent's AC13 names exactly four composed behaviors. One AC per behavior forces each to be independently verified. A single "end-to-end works" AC would let one green test satisfy the whole proof. | A single "end-to-end proof" AC (rejected: vacuous — one green test would pass it); 2+ ACs splitting each behavior further (rejected: the four behaviors are the natural granularity — the parent's AC13 names them) |
| 2026-10-19 | AC bars use `dotnet test --filter "FullyQualifiedName~EndToEnd"` + grep for named tests | The TKT-277 lesson applied: bars must be anchored to real artifacts and mechanically satisfiable. The `dotnet test` exit code alone is NOT reliable. The `FullyQualifiedName~EndToEnd` filter scopes each AC to the end-to-end test class. The named-test greps are the load-bearing assertions. | Relying on `dotnet test` exit code alone (rejected: vacuous — exits 0 on build failure); using a manual "verify in the UI" bar (rejected: the AC standard requires a command-based pass bar, not a manual check) |
| 2026-10-22 | The dependency between 277g and 277c FLIPS: TKT-277c leaves this ticket's `Depends on:` list, and this ticket now carries `Blocks: TKT-277c` | Path preservation is a DIFFERENTIAL property — "the old path" can only be compared against "the new home" while BOTH exist. A proof that ran after the old path was deleted would prove that the new home works; that is a liveness proof, not a preservation proof. The user's 2026-10-22 directive ("tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path") requires exactly this ordering: the proof first, the trim after. The dependency therefore flips rather than cycles. | Leaving TKT-277c in this ticket's dependencies (rejected: it makes the proof run AFTER the removal, which is not a preservation proof — it proves only that the new home works); keeping both directions (rejected: a cycle no wave order can satisfy); making the proof wait on the trim and the trim wait on the proof (rejected: same cycle) |
| 2026-10-22 | The comparison is anchored to TKT-049's frozen endpoint table, field by field | The oracle is the only statement of what the path WAS; a comparison not anchored to it measures the two implementations against each other, not against the path. TKT-049's frozen table (10 endpoints: slugs available; tenants POST/GET/PATCH; tenants status; tenants complete; tenants retry; invitations POST/GET) plus the frozen state machine and the `ErrorEnvelope` shapes are the reference the comparison asserts against, so a difference is legible as a defect in the port. | Comparing the two implementations to each other only (rejected: measures agreement, not preservation — the two could agree on a path that was never the old one); restating the frozen fields in this ticket (rejected: D7 supersedes PLACEMENT only and the amendment forbids restating the contract — TKT-049 stays pristine); a field-level diff of the two code bases (rejected: a source diff is not an observable-outcome comparison and would not catch a status-code or `ErrorEnvelope`-shape difference) |
| 2026-10-22 | The `PathPreservation` filter and the three named tests (`OldPathAndNewPathSameTenantState`, `OldPathAndNewPathSameErrorEnvelope`, `WizardCompletionEquivalent`) | Named tests make the bar checkable and the failure legible — the repo's TKT-277 lesson about bars anchored to real artifacts. The filter scopes the suite so the AC bar cannot be satisfied by an unrelated test; the three names are the three load-bearing observations (tenant state, error envelope, wizard completion), so a regression names the property that broke. The suite lives in the same test project and under the same conventions TKT-277d owns, so there is one test project and one convention. | A single "path preserved" test (rejected: one green test would pass the whole proof — the exact vacuity the four-AC cut avoided for the composed behaviours); a bar on `dotnet test`'s exit code alone (rejected: `dotnet test` exits 0 when nothing matches the filter — the `grep -q` assertions are the load-bearing checks); a separate test project for the comparison (rejected: one test project is the existing convention; a second project buys no coverage) |
| 2026-10-22 | AC6 (the old lane present at proof time) is deliberately the INVERSE of TKT-277c's AC1 (the old lane's absence) | It makes the differential requirement explicit and mechanically checked at the moment the proof closes: the proof must SEE BOTH SIDES. 277c's own AC1 asserts `test ! -d apps/web/src/app/onboarding` — the lane's absence after the trim. The two bars are mutually exclusive by design and each is true at its own slice's close; that asymmetry is the point, and it makes the sequencing self-enforcing (if the trim landed first, this AC6 would fail and the proof would be void). | Leaving the requirement as prose only (rejected: prose is not a bar — the family has been bitten by requirements that cannot be checked mechanically); dropping AC6 as redundant with AC5 (rejected: AC5 asserts the comparison RAN, not that the old side still existed — a comparison that silently ran against a removed path would pass AC5); asserting the old lane's absence here too (rejected: that would make this proof depend on the trim, which is the cycle the directive forbids) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at the 2026-10-22 re-scope: AC1–AC5 correctly unsatisfied (no `EndToEnd` or `PathPreservation` tests exist); AC6 PASSES (the old onboarding lane is present — this proof runs before the trim). Observed results in ## Verification. -->

- [ ] AC1 — An invitee accepts a `b2.org_admin` invite on the tenant origin and lands a tenant-scoped session. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AcceptCreatesTenantScopedSession" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AcceptCreatesTenantScopedSession"` → exit 0. (The accept creates a tenant-scoped session bound to the tenant established by accept.)
- [ ] AC2 — The same token replayed is denied. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.TokenReplayDenied" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TokenReplayDenied"` → exit 0. (The single-use token is consumed at accept; a replay is denied.)
- [ ] AC3 — A founder session cannot act on another tenant. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.FounderCannotActOnOtherTenant" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed FounderCannotActOnOtherTenant"` → exit 0. (The tenant-scoped session is bound to one tenant; cross-tenant acts are denied.)
- [ ] AC4 — A cross-tenant operator act and a tenant-scoped founder act are distinguishable in the audit trail (per-identity attribution). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AuditDistinguishesOperatorFromFounder" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AuditDistinguishesOperatorFromFounder"` → exit 0. (The audit trail names BOTH origin and identity class for each act — operator vs founder are never confusable.)
- [ ] AC5 — the new home preserves the tenant-onboarding path (differential proof against the frozen oracle). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~PathPreservation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OldPathAndNewPathSameTenantState" && echo "$out" | grep -q "OldPathAndNewPathSameErrorEnvelope" && echo "$out" | grep -q "WizardCompletionEquivalent" && ! echo "$out" | grep -q "Failed"` → exit 0. (The three named tests are the comparison's load-bearing assertions: tenant state, error envelope, wizard completion.)
- [ ] AC6 — the differential comparison is real: the old path is still present when the proof runs. Pass bar: `test -d apps/web/src/app/onboarding && echo "old onboarding lane still present for the differential proof"` → exit 0, prints the message. (This AC is satisfied at THIS ticket's close — it runs before TKT-277c's trim — and it is superseded afterwards by TKT-277c's AC1, which asserts the old lane's absence. That asymmetry is the point: the proof must see both sides.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at the 2026-10-22 re-scope (AC1–AC5 correctly unsatisfied — no `EndToEnd` or `PathPreservation` tests exist; AC6 passes — the old onboarding lane is present, because this proof runs before the trim):

```
out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AcceptCreatesTenantScopedSession" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AcceptCreatesTenantScopedSession"
  → exit 1 — FAIL (correctly unsatisfied) [AC1]
  (dotnet test itself exited 0 and printed: No test matches the given testcase filter `FullyQualifiedName~EndToEnd.AcceptCreatesTenantScopedSession`)

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.TokenReplayDenied" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TokenReplayDenied"
  → exit 1 — FAIL (correctly unsatisfied) [AC2]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.FounderCannotActOnOtherTenant" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed FounderCannotActOnOtherTenant"
  → exit 1 — FAIL (correctly unsatisfied) [AC3]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~EndToEnd.AuditDistinguishesOperatorFromFounder" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed AuditDistinguishesOperatorFromFounder"
  → exit 1 — FAIL (correctly unsatisfied) [AC4]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~PathPreservation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "OldPathAndNewPathSameTenantState" && echo "$out" | grep -q "OldPathAndNewPathSameErrorEnvelope" && echo "$out" | grep -q "WizardCompletionEquivalent" && ! echo "$out" | grep -q "Failed"
  → exit 1 — FAIL (correctly unsatisfied) [AC5]
  The FIRST run of this bar ERRORED before any test ran: `error MSB3030: Could not copy the file ".../apps/ops/Tests/bin/Debug/net10.0/Tests/bin/Debug/net10.0/MvcTestingAppManifest.json" because it was not found` — a transient build-artifact race in the shared tree (a concurrent `dotnet` build under `apps/ops/Tests/bin/`), not a property of the bar. The re-run built cleanly, printed `No test matches the given testcase filter 'FullyQualifiedName~PathPreservation' in .../CsPrng.Ops.Tests.dll`, and the bar exited 1. Recorded as observed; nothing predicted.

test -d apps/web/src/app/onboarding && echo "old onboarding lane still present for the differential proof"
  → exit 0, prints `old onboarding lane still present for the differential proof` — PASS [AC6]
```

Note: `dotnet test` exits 0 even when no tests match the filter. The `grep -q` assertions are the load-bearing checks, not the exit code.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | backend-lead | Re-scope (user directive 2026-10-22): the dependency with TKT-277c FLIPPED — TKT-277c removed from `Depends on:`, this ticket now `Blocks: TKT-277c` — and the path-preservation proof added (AC5, AC6) | the directive: "277c must be on the last wave … tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path … no removal without explicit authorization from user". The directive is NOT the removal authorization — that is the user's separate, later act, enforced at commit time by TKT-277h. refs: TKT-277g, TKT-277c, TKT-277h, TKT-049, ADR-027 D1/D4/D6(e)/D6(f)/D8. Gates run pre-commit — see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The end-to-end proof requires ALL prior slices.** If any of 277a, 277b, 277d, 277e, 277f is not landed, the proof cannot run. The wave structure handles this: 277g is wave 3, gated on 277a, 277b, 277d, 277e, 277f. (TKT-277c is no longer among them — see the 2026-10-22 re-scope.)
- **`dotnet test` exits 0 on build failure.** Same hazard as TKT-277a/277d. The AC bars use `grep -q` assertions, not the exit code.
- **The proof exercises the composition, not the components.** Each component is verified by its own slice (277a, 277b, 277d, 277e, 277f). This slice verifies that the components COMPOSE — the whole is greater than the sum of its parts.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The implementers stage only `apps/ops/Tests/` paths by explicit pathspec.
- **The proof can only run while the old path exists.** If TKT-277c's trim were to land first, this proof would be void and must be re-established — the comparison would have no old side left to compare against. The wave order now prevents that: 277g runs BEFORE 277c, and 277c is the last wave. This is the risk that motivated the dependency flip.
- **The comparison's fidelity depends on the old path remaining runnable.** The old path and the new home are compared through the C# implementation's own harness, so the gateway's frozen NestJS module (`apps/gateway/src/tenant-journey/`) must stay runnable until this proof closes — freezing or removing it earlier would silently weaken the comparison rather than fail it.
- **A discovered difference is a defect, never a licence to restate the contract.** A difference found by the comparison is a defect in the C# port (TKT-277d) or in the admin UI (TKT-277e). It is never a licence to edit the frozen oracle — TKT-049 stays pristine.
- **Shared-tree rule for this slice.** When this slice is implemented it touches only `apps/ops/Tests/` paths (the `PathPreservation` and `EndToEnd` suites) by explicit pathspec — never `apps/web`, never the frozen NestJS module.

## Files touched (TKT-277g)

- `docs/tickets/TKT-277g-end-to-end-verification.md` — new ticket (this file); landing SHA appended at close.
- `docs/tickets/TKT-277g-end-to-end-verification.md` — 2026-10-22 re-scope (backend-lead): the dependency with TKT-277c FLIPPED (TKT-277c removed from `Depends on:`; this ticket now `Blocks: TKT-277c`) and the path-preservation proof added (AC5, AC6, the `PathPreservation` suite, the comparison's question set, and the new Risks); landing SHA appended at close.
- `docs/sessions/2026-10-22.md` — this slice's session section (the re-scope record: decisions with reasoning, the observed AC-bar output, and the follow-ups).
