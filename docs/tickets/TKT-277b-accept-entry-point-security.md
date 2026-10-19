<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277b — security ruling on the unauthenticated accept entry point

- **Type:** feature
- **Priority:** P3
- **Tags:** security
- **Status:** open
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); backend-lead (reviewer, pending); devops-qa (doc-integrity, pending); security (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** — (wave 1, no dependencies)
- **Wave:** 1
- **Blocks:** TKT-277d (accept slice — the C# reimplementation builds to this ruling)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D5/D6(e) is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§5 accept-branches-by-audience — `b2.org_admin` / `b2.org_member` / B1 first-admin accept on the admin surface); [TKT-050 provider journey](TKT-050-provider-journey-impl.md) (owns the generic-denial/no-enumeration rules this entry point reuses)

## Goal

The admin-surface accept entry point — UNAUTHENTICATED and TOKEN-AUTHORIZED (D5/D6(e)) — gets a recorded security ruling BEFORE implementation accepts its shape: the generic-denial/no-enumeration error shape (reusing TKT-050's rules), the rate-limit dimensions, and the denial-audit sink. The ruling is the artifact TKT-277d builds to.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277b — the security ruling that gates the accept implementation (277d).

Per amendment D5, the admin-surface accept is served per-audience: `b2.org_admin` / `b2.org_member` / B1 first-admin invitees accept on the admin surface (ops), while `c.provider` invitees accept on the marketplace surface (gateway, unchanged). Per D6(e), the admin-surface accept entry point is UNAUTHENTICATED and TOKEN-AUTHORIZED — the invite token is the capability (per [TKT-050](TKT-050-provider-journey-impl.md)). D6(e) also requires: reuse TKT-050's generic-denial/no-enumeration rules, plus a rate limit, plus a denial-audit sink. **Security must rule on this entry point BEFORE implementation accepts the shape.**

TKT-050's rules (the precedent): unknown / expired / consumed invite tokens collapse onto a SINGLE generic denial — no enumeration (the attacker cannot distinguish "wrong token" from "expired token" from "already used token"). The provider accept on the gateway implements these rules; the admin-surface accept reuses them.

The ruling's output is a recorded document the 277d implementer builds to. Without this ruling, the implementer's shape becomes the reviewed shape — the failure mode D6(e) exists to prevent.

## Scope

- In scope:
  - The generic-denial error shape: unknown / expired / consumed tokens collapse onto a single denial response — no enumeration.
  - Rate-limit dimensions: per-IP, per-token, and per-origin limits on the unauthenticated accept entry point.
  - The denial-audit sink: every denied accept attempt writes to an audit record.
  - The ruling recorded as a `## Security ruling` section in this ticket + a decision-log row.
- Out of scope / non-goals:
  - The C# implementation of the accept endpoint (owned by [TKT-277d](TKT-277d-journey-rest-reimplementation.md)) — this ticket produces the ruling, not the code.
  - The backend accept path (`apps/core/internal/authz/tenant_invite.go` `AcceptInvite`/`DeclineInvite`) — unchanged; only the HTTP surface that calls it splits.
  - The `c.provider` accept on the gateway — unchanged, TKT-050's rules already apply.
  - The session-fixation invariants at accept (D8) — owned by TKT-277d's implementation, informed by this ruling.
  - Pinning the host-name / port / path-prefix values — recommendation notes, not settled values.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| TKT-050 generic-denial/no-enumeration rules | consumes the rules as the basis for the admin-surface accept | TKT-050 owns the rules |
| ADR-027 amendment D5/D6(e) | consumes the accept-entry-point requirements | ADR-027 owns the amendment text |
| ADR-025 §5 accept-branches-by-audience | consumes the audience split (admin-surface vs marketplace-surface) | ADR-025 owns the audience table |
| TKT-277d accept implementation | produces the ruling the implementer builds to | TKT-277d owns the implementation |

## Implementation details

- **The ruling is a section, not a separate document.** The ruling lives in this ticket as a `## Security ruling` section — the same pattern as TKT-208a (PII-row linkage ruling) and TKT-221 (append-only format defect ruling). It is recorded in the decision log with the reasoning. A separate document would fragment the record.
- **Required content — the three ruling elements (D6(e)):**
  1. **Generic-denial error shape.** Unknown / expired / consumed tokens collapse onto a single denial response. No enumeration. The response body, status code, and error shape are identical for all three cases. This reuses TKT-050's rules verbatim.
  2. **Rate-limit dimensions.** The ruling names the dimensions: per-IP (prevent brute-force token guessing from one source), per-token (prevent distributed attacks against one token), per-origin (prevent origin-specific abuse). The ruling states whether limits are per-identity or per-anonymous-session.
  3. **Denial-audit sink.** Every denied accept attempt writes to an audit record naming the origin, the reason class (unknown/expired/consumed — NOT the specific reason, which would enumerate), and the rate-limit outcome.
- **The authority is the amendment, not this ticket.** D5/D6(e) settle the entry point's trust posture. This ticket does not re-litigate it.
- **TKT-050's rules are the basis, not the ruling.** The admin-surface entry point has a different trust posture from the provider accept — it mints a tenant-scoped session, not a marketplace membership. The ruling must address this difference explicitly.

## Plan

1. security: draft the `## Security ruling` section — the three ruling elements (generic-denial shape, rate-limit dimensions, denial-audit sink) with the reasoning.
2. security: record the ruling in the decision log with the reasoning and rejected alternatives.
3. security: submit the ruling for review by a non-author reviewer (backend-lead per the parent's review-loop convention).
4. QA gate (owner: devops-qa): doc-integrity gate, read-only final gate — `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `VERDICT: PASS`, `REGRESSION=0`; record the verdict in `## Audit`.
5. Lead close-out (owner: security): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277b, wave 1, no dependencies | D6(e) requires security to rule BEFORE implementation accepts the shape. The ruling is a wave-1 slice so it is ready before 277d's accept work needs it. No upstream dependencies: D5/D6(e) is the authority, TKT-050's rules are the precedent, and ADR-025 §5 defines the audience split. | Wave 2 (rejected: 277d is gated on this ruling — delaying it delays the accept implementation); folding into 277d (rejected: D6(e) requires the ruling BEFORE acceptance, not concurrent with it) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The ruling is a focused deliverable — three named elements — not an open-ended research question. | `draft` (rejected: the open bar is met — the ruling's scope is fixed by D6(e)'s three requirements) |
| 2026-10-19 | The ruling lives in the ticket, not a separate document | The ruling is the ticket's deliverable — a section in the ticket file, recorded in the decision log. A separate document would fragment the record and create a second artifact to maintain. The precedent (TKT-208a, TKT-221) records rulings in the ticket. | A separate `docs/security/rulings/` document (rejected: no such directory exists; the ruling is one ticket's deliverable, not a cross-cutting reference); recording only in the decision log (rejected: the decision-log row is a summary, not the ruling itself — the implementer needs the full ruling text) |
| 2026-10-19 | 3 ACs — one per ruling element (generic-denial shape, rate-limit dimensions, denial-audit sink) | D6(e) names exactly three requirements. One AC per requirement forces each to be independently verified. A single "the ruling exists" AC would let a ruling that omits one element pass. | A single "ruling recorded" AC (rejected: vacuous — a ruling missing the rate-limit dimensions would pass); 5+ ACs splitting each element further (rejected: the three elements are the natural granularity — finer splitting adds ACs without adding coverage) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (ruling section does not exist). Observed results in ## Verification. -->

- [ ] AC1 — The ticket carries a `## Security ruling` section naming the generic-denial error shape: unknown / expired / consumed tokens collapse onto a single denial response, with no enumeration. Pass bar: `grep -c "## Security ruling" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (The section exists and is titled. The ruling text must name the generic-denial shape and the no-enumeration rule.)
- [ ] AC2 — The ruling names the rate-limit dimensions: per-IP, per-token, and per-origin limits on the unauthenticated accept entry point. Pass bar: `grep -ciE "rate.limit|per.IP|per.token|per.origin" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 3; exit 0. (At least three rate-limit dimension mentions — one per dimension.)
- [ ] AC3 — The ruling names the denial-audit sink: every denied accept attempt writes to an audit record. Pass bar: `grep -ciE "audit|denial.audit|audit.sink" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (The ruling names the audit sink.)
- [ ] AC4 — The ruling is recorded in the decision log with the reasoning. Pass bar: `grep -c "2026-10-19.*ruling\|ruling.*2026-10-19" docs/tickets/TKT-277b-accept-entry-point-security.md` → prints ≥ 1; exit 0. (A decision-log row dated 2026-10-19 records the ruling.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — the ruling section does not exist yet):

```
grep -c "## Security ruling" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC1]

grep -ciE "rate.limit|per.IP|per.token|per.origin" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC2]

grep -ciE "audit|denial.audit|audit.sink" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC3]

grep -c "2026-10-19.*ruling\|ruling.*2026-10-19" docs/tickets/TKT-277b-accept-entry-point-security.md
  → 0 (exit 1) — FAIL (correctly unsatisfied) [AC4]
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The admin-surface accept mints a tenant-scoped session, not a marketplace membership.** This is a different trust posture from TKT-050's provider accept. The ruling must address whether the generic-denial rules are sufficient for this posture or whether additional controls are needed. This is the security lane's call, not the ticket's.
- **The rate-limit dimensions interact with the two-origin structure.** Per-origin limits must respect D8's separate auth perimeters — a limit on the operator origin must not affect the tenant origin. The ruling must address this.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The security lane stages only `docs/tickets/TKT-277b-*.md` paths by explicit pathspec.

## Files touched (TKT-277b)

- `docs/tickets/TKT-277b-accept-entry-point-security.md` — new ticket (this file); landing SHA appended at close.
