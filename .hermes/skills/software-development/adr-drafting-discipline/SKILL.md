---
name: adr-drafting-discipline
description: 'Use when drafting ADR deltas with unpinned values.'
version: 1.0.0
author: Hermes Agent
license: MIT
platform: [linux, macos, windows]
metadata:
  hermes:
    tags: [ADR, drafting, security, process]
    related_skills: [architecture-design, requesting-code-review]
---

# ADR Drafting Discipline

## When to Use

- Drafting a new ADR delta or amendment
- Proposing a new registry row, pin, or construction
- Recording a security posture or requirement
- Any time an ADR section leaves values unpinned

## The Recommendation-Note Rule

**When a value is natural or inferable from existing patterns, it MUST be recorded as a recommendation note with an explicit "do not infer" flag.**

This prevents the silent-gap problem where readers must infer that inferring is forbidden from the absence of a note.

### What counts as "natural/inferable"

- A value that follows mechanically from already-pinned values (e.g., key length = 32B because every other L1 key is 32B)
- A value that follows from an accepted scope ruling (e.g., AAD tenant binding = tenant UUID because per-(person,tenant) scope is accepted)
- A value that follows from an existing naming convention (e.g., label = `csprng-*-v1` because that's the established pattern)

### What does NOT count

- A genuine design decision with multiple valid options (e.g., verify-before-DH mechanism)
- A construction that has no in-repo precedent (e.g., `KEK_identity` construction)
- A value that would require inventing a new pattern

## Format

```markdown
### Recommendation note — <factor name>

**Recommended value:** <the natural inference>

**Reasoning:** <why this follows from existing pins>

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before this value is in force.
```

## Enforcement

1. **When drafting a delta:** For every unpinned value, ask "is this natural/inferable?" If yes, add a recommendation note. If no, leave it blank with a note explaining why it's not inferable.
2. **When reviewing a delta:** Check that every natural/inferable value has a recommendation note. Flag any silent gaps.
3. **When recording a pin:** The recommendation note is the starting point for the formal pin — the security agent drafts the pin from the recommendation, not from scratch.

## Why this matters

- The 2026-10-02 Proposed delta (rootKEK auth-unlock leg) left `rootKEK` length and AAD credential identifier blank without a recommendation note. This forced readers to infer that inferring is forbidden, which is a process gap.
- The repo's doctrine is "never invent a construction" (ADR-026:45). A recommendation note records the natural inference without violating this rule.
- It gives the security agent a starting point for a formal pin, rather than leaving them to guess what the natural inference would be.

## Pitfalls

- Do NOT record a recommendation note for a value that is genuinely undecided — that would be inventing a construction.
- Do NOT use a recommendation note as a substitute for a formal pin — the note is a starting point, not a ruling.
- Do NOT leave a natural/inferable value blank without either a recommendation note or an explicit statement that it is not inferable.
