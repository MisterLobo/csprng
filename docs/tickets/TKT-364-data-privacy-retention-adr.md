<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-045 — Data privacy and retention policy

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (cutter); architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A standalone `docs/adr/ADR-045-data-privacy-and-retention.md` that pins the platform-wide data-privacy and retention policy — which data classes exist, who is controller/processor for each, what the floor is, what erasure always wins over, who configures within what bounds (tenant-configurable within bounded floors and ceilings) — without deciding values (retention windows, jurisdiction specifics) that belong to product/legal.

## Background / context

- The corpus today: ADR-043a + ADR-044 pin the collected-PII inventories; ADR-043 (reviewed) pins the minor path; ADR-026/ADR-010/ADR-024 each pin their slice; `tenancy-data.md` §7 and `audit-trails.md` say "provisional / user-configurable per tenant and per regulation" in **architecture prose only — no ADR anywhere** binds the platform-wide policy; TKT-180 (accepted ADR-026's condition ticket) is the recording-retention owner; retention regulators vary by market; tenant-configurable retention with a hard platform floor is the natural shape (the 2026-11-13 conversation pointed at bounded tenant configuration).
- The **minor path** stays ADR-043/043a/D-2's lane — ADR-045 cites, never widens.
- **Nothing at HEAD enforces retention at all** — `tenant.retention_days` does not exist, no deleter at platform scale but TKT-180's recording lane (open), no platform-wide policy carrier.
- The user's 2026-11-13 question batched two distinct asks: (1) where is the privacy ADR (none), and (2) whether tenants should configure retention (my answer: yes within bounded floors/ceilings). Both fold here.

## Scope

- In scope:
  - Cut this ticket; README index mirror on promotion; doc-integrity green.
  - Author `docs/adr/ADR-045-data-privacy-and-retention.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; floor B−; acceptance is the user's alone.
  - Pin, as D-blocks:
    - **D1 scope fence** — only the platform-wide privacy/retention surface; ADR-043/043a/044 never widened by this file; every cited artifact carried forward; no values pinned.
    - **D2 controller/processor split** — a (tenant-scoped controller ↔ platform processor) mapping row per data class with hard I1/two-MoR compatibility; the platform is processor for marketplace classes, controller for its own SaaS billing and platform audit; the split per class is pinned, not the DPA text itself.
    - **D3 bounded tenant-configurable retention** — shape only: the bounded window `[floor, ceiling]` per data class; `floor` set by platform (hard), `ceiling` set by legal maximum for the class; tenant may move inside, never at the floor, never beyond the ceiling; per-class rows enumerated at the inventory-driven carrier; default inside the band if never configured; mask-only render; audit on change.
    - **D4 erasure-always-wins** — right to erasure / consent revocation overrides configured retention wherever lawful and not statutorily contradictory; the override is a concrete refusal class at the deleter seam; TKT-180 kind; audit.
    - **D5 retention class matrix (pins the matrix, never the numbers)** — classes enumerated: recordings; booking records; chats/preferences; tenant amendment classes; `payment_events`; `platform_audit_log` outbox rows; `audit_log` (tenant); `search_audit_log`; `provider_evidence_submissions`; `tenant.orgs`/schema deletion semantics per tenancy expiry; per-class row names its owner (controller), the platform floor's existence (not the value), erasure primacy (yes/no/constrained).
    - **D6 enforcement discipline** — fail-closed refusal on unreadable/ambiguous/corrupt retention config; mask-only render; audit rows on change; never silent defaults; no read-time hidden fallback windows; every config change audited; refusal class registered with the audit carrier.
    - **D7 backup bound** — configured deletion ≠ backup erasure; backup retention ≥ primary by a stated bound (value Deferred); access-controlled; restores do not resurrect expired-config rows' consumers; TKT-180 lane.
    - Deferred — every value: D-A floor/ceiling values per class (product/legal); D-B jurisdiction matrix (product/legal); D-C backup window bound (product/legal+ops); D-D DSR/right-to-erasure SLA (product/legal); D-E tenant-facing config UX surface (ui-ux-design at the ADR-041afix lane, if ruled); D-F the audit-trail carrier retention class binding to this ADR (`TKT-180`'s parent, add binding row if user rules).
  - Session-log append.
- Out of scope / non-goals:
  - Any value pin; any jurisdiction; any retention ceiling number; any SLA; any DPA text; any erasure-form text or workflow UI.
  - Any edit to any other ADR; everything cited, never edited; ADR-045 doesn't create build steps beyond D-1 lanes.
  - Acceptance — user's alone.

## Implementation details

- Every ruling carried with attribution; every HEAD claim re-measured (`retention_days` ABSENCE cited); every not-built-at-HEAD surface honestly named with owner+trigger; Status stays `proposed`.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead` full re-reads; both ACCEPT ≥B−.
4. Supervisor promotes to `reviewed`; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut a standalone privacy & retention ADR rather than folding into minor safeguarding or a UI lane | User 2026-11-13 stacked the question; ADR-043 pinned only the minor path; no ADR anywhere binds the platform-wide policy; tenant-configurable bounded retention is the only shape that's been polled for and so far tolerated | Overbearing single-tenant-config-knob everywhere (rejected: rides out gaps in audit class); no-tenant-config at all (rejected: the user asked; controller rule maps to processor role for marketplace lane); folding into ADR-041a/ADR-044 (rejected: open scope creep) |

## Acceptance criteria

- [ ] AC1: ADR-045 exists; Status is `proposed`; D1–D7 pin shape only; every value is an owned Deferred row
- [ ] AC2: bounded tenant config is fail-closed; erasure always wins; backup bound honest; mask-only everywhere
- [ ] AC3: security + backend-lead both ACCEPT ≥B− recorded in the ADR
- [ ] AC4: integrity gates exit 0 at every commit; nothing outside the ADR + ticket + session log touched
- [ ] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-045-data-privacy-and-retention.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-364 created | PASS |
| 2026-11-13 | architect | Draft | <pending> |
| 2026-11-13 | architect | Draft — commit `056bc5e1` | PASS — gates green; Status stayed `proposed`; the platform-wide retention purger `internal/audit/retention.go` exists unwired, disclosed (not used as baseline — proposed only as tie-out feed) |
| 2026-11-13 | security | Round-1 verdict | <pending> |
| 2026-11-13 | backend-lead | Round-1 verdict | <pending> |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | <pending> |
| 2026-11-13 | supervisor | Close verdict | <pending> |

## Risks / open questions

- Tenant-configurable retention in the audit class is the hardest sell — audit cannot be under-configured below statutory minimums; that floor belongs to product/legal; D-B shall land before any build.
- The erasure-always-wins class must not weaken dispute defense — TKT-247/ADR-026 needs the same tie-back if ruled; D-E rows handle the amendment-only entry.
- TKT-180 lane already owns the recording carrier — ADR-045 cites that owner and defers to it; no duplication.
