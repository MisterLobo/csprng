# Ticket: Recording pairwise-or-MLS follow-on

- **Type:** docs
- **Tags:** architecture, security
- **Status:** draft
- **Responsible agent:** architect
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (follow-on with §8 required properties stated, before any construction ships)
- **Related:** TKT-179 (box 2 homes here); TKT-157 explicitly excludes group behavior/DHKE-combine and cannot home this

## Goal

Pairwise-or-MLS group direction is decided with §8 required properties stated, before any group construction ships.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass. TKT-157 was examined and rejected on the record (excludes group behavior).

## Scope

- In scope: direction decision (pairwise vs MLS) + §8 properties (participant-set agreement, transcript consistency, join/leave FS).
- Out of scope: construction/implementation (later build ticket references the properties).

## Plan

1. architect: decide direction with reasoning; security reviews properties.
2. Record in ADR-026 §8 reference.

## Decision log (reasoning required)

| Date       | Decision                                   | Reasoning                                                               | Alternatives rejected (and why)                                                |
| ---------- | ------------------------------------------ | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| 2026-09-26 | Cut as TKT-179 box-2 home (proposed owner) | Group direction needs a ticket or construction ships without properties | Force into TKT-157 (rejected: its scope excludes group behavior on the record) |

## Acceptance criteria

- [ ] Direction decided with reasoning + §8 properties stated.
- [ ] ADR-026 §8 reference updated.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- None yet; reviewers may append findings in place.
