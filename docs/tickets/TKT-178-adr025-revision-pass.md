# Ticket: ADR-025 revision pass (R1–R11 + B1/B2)

- **Type:** docs
- **Tags:** architecture, security
- **Status:** done (13/13 boxes evidenced 2026-09-25; ADR-025 accepted, hash `9ee96577`)
- **Responsible agent:** architect (revision owner); acceptor: security
- **Created:** 2026-09-25
- **Linked sessions:** `docs/sessions/2026-09-25.md`
- **ADR:** `docs/adr/ADR-025-tenant-isolated-identity.md` (draft; review verdict REVISE 2026-09-25)
- **Deciding ticket:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (draft, HELD until ADR accepted)
- **Related:** TKT-143 (actor mapping consumes conditionally; build HOLD until ADR accepted)

## Goal

ADR-025 advances `draft` → `accepted` with every review finding below closed in-text, so TKT-141 un-HELDs and TKT-143's actor mapping converts from conditional to normative — one item at a time, each with its own evidence.

## Background / context

Supervisor review 2026-09-25 (`docs/sessions/2026-09-25.md`, `## 2026-09-25T23:15:14+08:00`): direction approved in substance by architect + security + PM; draft internally inconsistent (silent B2 reversal, undecided inventory rows, homeless B1 invite, unqualified no-migration, misplaced provisional entry, decided item under Deferred, unreconciled A-narrow, ownerless crypto/deferred items); audit-actor bullet never states the TKT-143 contract; correlator leaning satisfies no gate. Pinned hash `3c913dc` in TKT-141:9 is stale (file drifted 94→124 lines, blob `8988ddb`→`7613d37`).

## Scope

- In scope: exactly the checklist below (R1–R11 architect, B1–B2 security). Each item closes independently with quoted evidence.
- Out of scope / non-goals:
  - Implementation slices (TKT-141:45+) — stay HELD until acceptance.
  - N-credential UX, single-tenant portability, membership-link proposal — correctly deferred, untouched.
  - `verify` carries (ADR-004 amendment?, blind-index tag proof, shared-row scan, acceptor quorum) — recorded alongside, not decided here unless stated.

## Plan

1. architect: apply R1–R11 + B1–B2 in-text, one item per edit group, quoting the new lines per item below.
2. Freeze + re-pin TKT-141:9 to the frozen blob (never `3c913dc`); `pending` → `in-review` with named reviewers.
3. security: dated sign-off row with reasoning + residuals carried; `accepted` + hash at TKT-141:65; mirror index.

## Decision log (reasoning required)

| Date       | Decision                                               | Reasoning                                                                                                                | Alternatives rejected (and why)                                                                                           |
| ---------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Cut as one checklist ticket, items closable one-by-one | Single revision pass by one owner; phase children would fragment a coherent document edit and its single acceptance gate | Phase children per item (rejected: one ADR, one acceptor, one freeze — splitting multiplies ceremony without parallelism) |
| 2026-09-25 | TKT-143 posture unchanged during the pass              | Matrix/allowlist work is wire-format-independent and already conditioned; build stays HOLD until `accepted`              | Blocking 143 design on the pass (rejected: cheap prose idled behind document hygiene)                                     |

## Acceptance criteria

- [x] R1 — TKT-141 supersession row appended (B2 per-tenant, names what it replaces) + one ADR §1 sentence noting the `a386f54` reversal.
- [x] R2 — `memberships`/`invitations` decided NEW (B1 grants stay public) or moved out of the birth inventory to Deferred with owner + expiry.
- [x] R3 — B1 first-admin pre-provisioning invite home stated (platform-global pending location, consumed at accept, never a `users` row, outside anchor schema-test).
- [x] R4 — "No migration" scoped to greenfield journey + brownfield split given owner (backend-lead slice) + ADR-017 §7 fresh-`sub` citation.
- [x] R5 — Provisional entry in Decision §7 or Deferred-OPEN with DRI/acceptor; ephemeral store class defined; anonymous-vs-OTP precedence vs TKT-051 reconciled; ceiling negative-test hook added; TKT-141 reasoning row appended.
- [x] R6 — ADR:105 moved to Decision §4; Deferred heading holds OPEN items only.
- [x] R7 — A-narrow reconciliation sentence (centralized resolution under tenant-local `sub`s; tenancy server-derived, never client-presented).
- [x] R8 — Membership-link OPEN item carries acceptance constraints (§2 unlinkability, no shared credential/`sub`, generic errors).
- [x] R9 — Crypto ownership named: security DRI + acceptor + evidence for OPAQUE re-scoping and blind-index tag confirmation.
- [x] R10 — Correlator promoted to normative rule or OPEN-with-owner-and-expiry (leaning retired).
- [x] B1 — Explicit audit-actor paragraph (tenant-local ref only; never read/join `public.users`/global `sub`; opaque `tid`; `signer_kid` routing-only; TKT-150 negatives required).
- [x] B2 — Correlator principle ruled in-ADR (no persisted/logged cross-tenant correlator; per-tenant + dual-control + self-logged support); tooling only deferred. (May close jointly with R10; record both boxes with the shared evidence.)
- [x] Promotion complete: frozen blob re-pinned at TKT-141:9, `pending` → `in-review` → `accepted`, hash recorded at TKT-141:65, indexes mirrored.

## Verification

Evidence date: 2026-09-25. Architect hunks verified per-box by security acceptor against primary text with line cites (verdict ACCEPT, no REJECT defects; sign-off statement in session `## 2026-09-25T23:15:14+08:00` thread). Promotion: frozen blob `9ee9657787bd6dc9b0cd0b7a61311194c5b99586`, re-pinned at TKT-141:9, ADR `draft`→`accepted`, hash at TKT-141:65 (AC1 checked), indexes mirrored. `git diff --check` clean on all touched files.

## Risks / open questions

- `verify` carries: ADR-004 conforming amendment?, `000013` blind-index tag proof vs placement, dev/prod shared-row scan sizing, acceptor quorum (security-alone vs joint), ADR-026 status.
- Reviewers may add findings in `in-review`; new rows append here, never rewrite closed boxes without supersession note.
