<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-043a — the collected-PII inventory for the minor/guardian path

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** architect (author/cutter); architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A lettered sibling `ADR-043a-minor-guardian-pii-inventory.md` that pins the **closed inventory of personal information the minor/guardian path may collect at v1** — taken from the user's 2026-11-13 conversation ruling and the 2026-11-12 minor-safeguarding packet — with the banner honesty this corpus demands: PII discipline at HEAD is enforced nowhere (the path is not built), so the ADR pins the inventory as binding text that the D-12 build must consume, with reject-at-the-edge semantics for anything not named.

## Background / context

- The user directed (2026-11-13, conversation): "the ADR should pin the PIIs collected eg inherit PII fields from guardian + DOB/gender/preferences"; after one clarification pass, the rulings pinned on 2026-11-13:
  1. **Notices only** — the ward never copies guardian personal data; guardian contact channel is the delivery path for ward notices (ADR-030 carrier). The guardian link stays UUID-bound (`users.id`).
  2. **Gender + preferences** are optional ordinary-consumer-profile fields (same class as the standard consumer account), never required, never gates; gender mandatory is rejected.
  3. **DOB stays out of v1** pending the separate ruling on DOB collection (open: re-rule at D-11 lane, or collect under a product/legal-ruled legal basis); the ADR carries no DOB, and any DOB field would enter only by amendment.
  4. The inventory lives in a **new ADR** — this one — not folded into ADR-043's accepted text.
- Authority lineage: **ADR-043** is the parent (it pins the minor path itself — D3 guardian_links carrier, D12 PII posture summary rows, D13 copy contract, D14 not-decided list); **ADR-043a carries the positive inventory**: exactly which PII fields the minor path may collect at v1, which never, and how (if ever) the boundary expands. It amends, never supersedes, ADR-043.
- **Input availability (2026-11-13, this cut):** rulings in-session; packet in-tree (`docs/architecture/minor-safeguarding-ruling-packet-2026-11-12.md`); security memo; buildability memo; `signup-fields.md` is **non-binding input only** per the user's 2026-11-13 ruling — cited as history, never as authority. `TKT-131` (done) is the mechanism grain, not a ruling.
- Current state: **nothing PII-collecting exists for minors at HEAD** (no age handling, no guardian handling — ADR-043 C2 measured; re-verified by the author at cut time). The pending ADR-043 acceptance is not a gate on this draft — this is `proposed` alongside it; `accepted` remains the user's alone for both.

## Scope

- In scope:
  - Cut this ticket; README index mirror (on promotion); doc-integrity gate green.
  - Author `docs/adr/ADR-043a-minor-guardian-pii-inventory.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone.
  - Pin, as D-blocks:
    - **The closed v1 inventory** (the exact fields the minor path may collect): bracket attestation enum (A/B/C class per ADR-043 R6-a); ordinary consumer fields already in the standard consumer shape (email, display-name) plus the optional classes above (gender, preferences); `guardian_links` record (`guardian_user_id`, `ward_user_id`, enumerated separately-revocable grant scope, `consented_at`, `policy_version`, expiry — ADR-043 D3); consent receipts + recording per-artefact confirmations (IDs/versions/hashes/timestamps/`session_id` binding); notification delivery channels for ward notices (ADR-030 D5/D9 carrier constraints); audit payload shape (IDs/versions/hashes only — ADR-043 D12).
    - **The negative list (fail-closed, as ADR-043 stands today)**: no DOB at v1 — **status under review**: the user questioned the pin on 2026-11-13 ("why forbid DOB is there ADR that rules this"); the only binding source is ADR-043's own D12 row, signup-fields.md is non-binding input; DOB would enter only by amendment with a user re-ruling + product/legal legal basis. The list also binds: no exact age (bracket only), no relationship free-text, no geolocation, no document artifacts at v1, no guardian PII copied into any ward record (notices-only inheritance), no other fields at all — anything not on the closed list is reject-at-the-edge, never silently admitted.
    - **Entry rule**: new PII enters ONLY by amendment naming its reviewers plus its D-11/D-2 trigger; admit-at-amendment, refuse-at-edge otherwise.
    - **Attribution and audits unchanged** (IDs/versions/hashes — reaffirm ADR-043 D12; mask-only render of the inventory classes at every surface).
    - **do not decide**: retention/erasure window (ADR-043 D-2); verification-ladder PII (ADR-043 D-11 — artifacts enter only under that lane's amendment); values; D-12/build dispatch.
    - **Not** a build ticket; no code.
  - Session-log append on completion.
- Out of scope / non-goals:
  - Any decision on whether the minor path itself is accepted (ADR-043's acceptance is the user's alone).
  - The full platform privacy & retention ADR (D-2's lane) — separate instrument; this one is the minor-guardian inventory only.
  - Any edit to ADR-043 (it cites, never edits; ADR-043's D12 "not decided" pointer row may name this ADR at the same amendment pass that edits the D-9 pointer — owed after both ADRs' reviews close; not in this ticket).
  - Any product value (age-floor values, pricing, verification strength) — product/legal lane.
  - Acceptance of ADR-043a — user's alone.
- Deferred (with owner + trigger):
  - The D-11 ladder artifact set (document/ID classes) — enters only at ADR-043 D-11 amendment, owner product/legal + security.
  - The privacy & retention ADR folding D-2's lane — owner to be ruled by the user after ADR-043 decides; any overlap merges by amendment.

## Implementation details

- House ADR shape; fresh decision numbers `D1…`; every ruling cites attribution, never para-phrases the packet.
- Re-measure at HEAD: the guardian/PII absences (rg `guardian`), consumer-model columns (`users`, `consumers`), `TenantIdent`/household record absence; name the `verify` lanes honestly rather than pin silently.
- Record in the Decision log: the user's 2026-11-13 rulings verbatim (notices-only; gender/preferences optional class; inventory lives in a new ADR; DOB not decided here).
- Review record: two PENDING rows (security, backend-lead), floor `B−`, verdict discipline as ADR-043.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list the cites the draft must land against.
2. `architect` authors the amendment, commits on this ticket, Status stays `proposed`.
3. `security` full read; `backend-lead` full read; ACCEPT at ≥B− both.
4. Supervisor promotes to `reviewed` only on both ACCEPT; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut the minor-path PII inventory as a new lettered sibling `ADR-043a` rather than adding a PII block inside ADR-043 or TKT-357's build brief | User ruling 2026-11-13: "we could defer the collected PIIs to a new ADR". ADR-043 is user-accepted-only and `reviewed` — a silent in-text edit forks a reviewed artifact and loses the review loop; a ticket checklist fails open at build time, not at the seam | In-place amendment to ADR-043 now (rejected: reviewed artifact; amendments to it re-open its loop unnecessarily for an orthogonal concern); pinning at D-12 dispatch brief only (rejected: build-time invented fields fail open on trust — the pin must fail closed at the seam); a full platform privacy & retention ADR right now (rejected: D-2's lane is unruled; one lettered scope at a time) |

## Acceptance criteria

- [ ] AC1: ADR-043a exists; Status is `proposed`; the closed inventory is explicit, enumerated field-by-field with layer/surface/owner; nothing invents a value
- [ ] AC2: The negative list is binding; the entry rule (amendment naming reviewers + D-11/D-2 trigger) fails closed
- [ ] AC3: security + backend-lead both ACCEPT at ≥B− recorded in the amendment
- [ ] AC4: integrity gates exit 0 at every commit on this ticket; nothing outside the amendment + session log touched
- [ ] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-043a-minor-guardian-pii-inventory.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | architect | Round-2 carve-out — my one-line C2 fix was swept by the other lane (commit `9fa7a5d32`, `docs(adr-043a): record user ruling - names collect, DOB stands out`) | PASS (as recorded) — the corrected C2 truth (enrich-graph `Preference` vertex at `schema.go:44-54`) landed at HEAD inside `9fa7a5d32`; subject-mismatch noted, not re-attributed; no content lost; gate outputs unaffected |
| 2026-11-13 | architect | Round-3 (D1(h) names fold) — commit `01c2bec9` | PASS — `given_name`/`family_name` closed class (not present at HEAD, D-12 landing contract); `display_name` = nickname cited verbatim; one enforcement line; D2 verbatim; Status `proposed` |
| 2026-11-13 | security | Round-1 — ACCEPT, grade B+ — commit `da4da656` | PASS vs floor B− — PROPAGATE ×1 (D4 line for (h) owed, non-blocking); MECHANIC ×3 non-blocking (logger.go `:75-94`/`:59`/`:62`/`:81`; recording_consent `:59`/`:79`; C2 count imprecise); anti-order PASS — no DOB-settlement anywhere; backend-lead round owed |
| 2026-11-13 | supervisor | Cut — TKT-359 created | PASS |
| 2026-11-13 | architect | Draft | <pending> |
| 2026-11-13 | security | Round-1 verdict | <pending> |
| 2026-11-13 | backend-lead | Round-1 verdict | <pending> |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | <pending> |
| 2026-11-13 | architect | Fold — dependent-party re-pin | PASS vs floor B− — D1(e) becomes guardian confirmation bound to session_id; D1/D2 verbatim posture; both halves owe re-read |
| 2026-11-13 | supervisor | Close verdict | <pending> |

## Risks / open questions

- Parent-child lettering vs a top-level privacy ADR — lettering chosen by precedent (ADR-012a/024a pattern); a future fold into a platform-wide privacy & retention ADR is possible by amendment and is named as such in the file.
- DOB remains unsettled (needs a user ruling; D-11/D-2 lanes carry the escape hatch) — this ADR does not decide it.
- ADR-043's acceptance gates any build; ADR-043a gates the inventory audit at review but does not unblock ADR-043's acceptance by itself; the two ADRs' fates are separate and both remain the user's alone.