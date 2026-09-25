# Ticket: Recording multi-party consent semantics

- **Type:** docs
- **Tags:** architecture, security
- **Status:** draft
- **Responsible agent:** architect
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (multi-party consent semantics)
- **Related:** TKT-179 (box 6 homes here); TKT-157 excludes multi-party consent/group behavior; TKT-182 (pairwise-or-MLS direction this builds on)

## Goal

Multi-party consent semantics decided (quorum, join/leave consent, withdrawal effect on playback) so future group work has normative rules, not ad-hoc checks.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass. TKT-157 was examined and rejected (excludes consent/group behavior); TKT-182 decides the mechanism direction this ticket's semantics constrain.

## Scope

- In scope: consent quorum/join/leave/withdrawal semantics + playback gating rules.
- Out of scope: mechanism construction (TKT-182 direction, later builds).

## Plan

1. architect: decide semantics with reasoning; security reviews gating.
2. Record back into ADR references.

## Decision log (reasoning required)

| Date       | Decision                                   | Reasoning                                                         | Alternatives rejected (and why)                       |
| ---------- | ------------------------------------------ | ----------------------------------------------------------------- | ----------------------------------------------------- |
| 2026-09-26 | Cut as TKT-179 box-6 home (proposed owner) | Semantics need a ticket before group construction references them | Force into TKT-157 (rejected: excluded on the record) |

## Acceptance criteria

- [ ] Quorum/join/leave/withdrawal semantics recorded with reasoning.
- [ ] ADR reference updated.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- None yet; reviewers may append findings in place.
