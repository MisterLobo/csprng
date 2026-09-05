# Ticket: Update read.txt with agreed privacy principles

- **Type:** docs
- **Tags:** docs, vision, security
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-05
- **Linked sessions:** `docs/sessions/2026-09-05.md`

## Goal

`read.txt` records the four privacy principles agreed with the user in conversation (explicit-consent disclosure, E2EE scope covering live sessions + confidential docs, stored-PII blinding under tenant/org keys, opt-in doc storage/holding), with all pre-existing content preserved verbatim. When done, the file is the single authoritative vision statement and this ticket is closed.

## Background / context

User iterated on `read.txt` across several turns (B1/B2/C model, booking, org-vs-independent providers, TLS/mTLS + forward-secret transport, OSS/self-hosted constraint) and then stated three terse principles: (1) "disclosure only by explicit consent authorized clients", (2) "E2EE is for live sessions. PIIs blinded by tenant/org keys", (3) "also E2EE for confidential docs. but storage/holding is opt-in". Supervisor proposed exact sentences for each; user replied "ok update the contents of read.txt". Related session discussion in `docs/sessions/2026-09-05.md` (vision review sections); E2EE/key-hierarchy ADR ticket still a follow-up.

## Scope

- In scope:
  - Appending the four agreed sentences to `read.txt` as one privacy paragraph (placed with the existing privacy content, existing lines untouched)
  - Ticket + session record
- Out of scope / non-goals:
  - Rewording, typo-fixing, or restructuring existing `read.txt` lines (user's words preserved verbatim; cleanup belongs to a later editing pass if wanted)
  - The E2EE/key-hierarchy ADR, tenancy/booking design, or any `apps/*` code changes
  - Any Nx commands, cloud enablement, or agent-file changes

## Plan

1. Append agreed principles paragraph to `read.txt`.
2. Read back to verify (existing content intact + new paragraph present).
3. Mark done + append session record.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                               | Reasoning                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                       |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| 2026-09-05 | Scope the edit to append-only; existing `read.txt` lines preserved verbatim (no typo fixes)                                            | The file is the user's own vision wording; the instruction was to add the agreed principles. Silent copy-editing (e.g. "Conselling", "privilage") would pollute the diff and risk overwriting intentional phrasing — cleanup, if wanted, is a separate explicit pass.              | Fixing typos inline (rejected: scope creep, surprises user on diff)                                                   |
| 2026-09-05 | E2EE scoped to live sessions + confidential docs; stored PII blinded under tenant/org keys (not E2EE)                                  | Server must query bookings/directories/billing, which E2EE would break; blinding keeps the zero-knowledge posture (opaque fields + blind indexes) while preserving queryability. Per-doc/session keys stay separate from tenant KEKs so rotation/compromise domains don't overlap. | E2EE-everything (rejected: breaks search/scheduling/payments) / plaintext-PII-at-rest (rejected: voids privacy claim) |
| 2026-09-05 | Doc storage/holding opt-in only, owner-set scope + retention; disclosure only by explicit client consent, no standing decryption right | Default-no-retention plus explicit-consent disclosure is the only posture consistent with zero-knowledge: it rules out admin break-glass, silent retention, and server-side AI/recording without consent, forcing those flows to be explicit, scoped, and audited.                 | Opt-out retention / admin break-glass (rejected: creates standing decryption paths that void zero-knowledge)          |
| 2026-09-05 | No QA subagents for this ticket (docs-only, no source code)                                                                            | User policy gates source-change tickets on QA+Testing; this ticket touches only `read.txt` prose plus its own ticket file, so the gate does not trigger. Supervisor read-back verification suffices.                                                                               | Spinning QA passes on prose (rejected: no executable surface, no signal)                                              |

## Acceptance criteria

- [x] `read.txt` contains the four agreed principles with existing content unchanged
- [x] Read-back verification confirms intact old lines + present new paragraph
- [x] Ticket `done` + session appended

## Verification

Supervisor read-back of `read.txt` (2026-09-05, no commands needed — prose-only change, no Nx Cloud involvement):

- Lines 1–13 identical to pre-edit version (CSPRNG letters, B1/B2/C, privacy/booking paragraph untouched, including original spellings).
- New paragraph present as line 15: E2EE scope (live + confidential docs), PII blinding (tenant/org keys, opaque fields + blind indexes), opt-in storage/holding (owner scope + retention), explicit-consent disclosure (no standing decryption right).
- Line 17 (OSS/self-hosted/local-mirror) untouched. Total 17 lines (was 15: +1 paragraph +1 blank line).
- Docs-only change: no source code touched, so QA gate not triggered per policy.

## Risks / open questions

- Wording will be superseded/refined by the forthcoming E2EE/key-hierarchy ADR (blind-index fields, per-doc key scope, opt-in shapes) — this paragraph is the vision constraint, not the design.
