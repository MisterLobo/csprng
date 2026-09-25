# Ticket: Recording L1+L2 opt-in + transcription artifact

- **Type:** docs
- **Tags:** architecture, security
- **Status:** draft
- **Responsible agent:** architect (split at cut if heavy)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (L1+L2 escrow opt-in; transcription as separate artifact)
- **Related:** TKT-179 (box 6 homes here); TKT-180 excludes transcription; TKT-124 `done` cannot own a new L2-copy ceremony

## Goal

L1+L2 escrow opt-in ceremony and transcription-as-separate-artifact rules decided, so neither ships ad hoc.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass. Split from TKT-184 at cut (consent semantics vs escrow/transcription are separable reviews); rejoins only if both stay trivial.

## Scope

- In scope: opt-in ceremony (explicit, audited, revocable) for L1+L2 escrow copies; transcription artifact separation rules (keys, retention, unlinkability from source envelope).
- Out of scope: construction (later builds reference the rules).

## Plan

1. architect: decide both rules with reasoning; security reviews escrow/transcript boundaries.
2. Record back into ADR references. Split into two tickets if either half grows heavy.

## Decision log (reasoning required)

| Date       | Decision                                               | Reasoning                                                       | Alternatives rejected (and why)                                                          |
| ---------- | ------------------------------------------------------ | --------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| 2026-09-26 | Cut as TKT-179 box-6 home, split from TKT-184 at birth | Consent semantics vs escrow/transcription are separable reviews | One combined ticket (rejected: halves have different reviewers' load; rejoin if trivial) |

## Acceptance criteria

- [ ] Opt-in ceremony recorded (explicit, audited, revocable).
- [ ] Transcription separation rules recorded.
- [ ] ADR reference updated.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- L2-copy ceremony must not weaken the L1 Postgres-only posture by accident (TKT-125:17,39) — state the boundary explicitly in the decision.
