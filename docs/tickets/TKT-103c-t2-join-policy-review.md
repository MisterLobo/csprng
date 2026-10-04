# Ticket: T2 join-policy review — plain-language defaults beside invites

- **Type:** feature
- **Priority:** P8
- **Tags:** frontend, design
- **Status:** open
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); ui-ux-design (copy + interaction spec, pending); frontend-qa (QA, pending); supervisor (closer)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent:** `docs/tickets/TKT-103-vertical-policy-approval.md` (policy + approval workflow — this is the T2-facing slice; TKT-103a is the policy core, TKT-103b the tenant-admin console)
- **Depends:** TKT-103a (the precedence engine whose resolved values this review displays)

## Goal

A provider or org admin sees, beside their invites, the effective policy they are
being asked to accept — in plain language, with every platform default labelled as
an assumption and overridable where their permissions allow, so joining is never a
silent acceptance of rules they were not shown.

## Background / context

TKT-103's Scope, 2026-09-15: "T2 gets a 'join policy' review section next to
invites; full management in admin console settings (TKT-092 area)", plus "B1
provisioning override input; T2 join-policy review section (frontend, plain
language per glossary)".

Cut as its own ticket on 2026-10-05 for two reasons. The audience surface is
genuinely different from TKT-103b's — a provider deciding whether to join, not an
admin reviewing someone else's submission — and TKT-098 already owns the
plain-language vocabulary this surface must use, so the copy work is its own
dependency. More importantly, the 2026-10-05 uniform-onboarding ruling removed
invites from the regulated path: **any provider can now join any tenancy, subject to
verification.** That makes this surface load-bearing in a way the old
invite-centric design was not — it is where a self-joining provider learns what
proof will be required of them, before they submit anything.

## Scope

- In scope:
  - Join-policy review beside the join/invite flow, showing the effective policy for
    each vertical the provider would join under.
  - Assumption labelling: every B1-set default shown as an assumption with the
    reason ("we assumed X because you're a Y practice") and an override affordance
    **where this actor's permission class allows one**.
  - Required-evidence preview: what proof will be needed, in plain language, before
    submission — so the provider is not surprised after submitting.
  - Glossary-faithful vocabulary per `docs/tickets/TKT-098` (glossary for copy) and
    the audience-word rules in `docs/tickets/README.md`: an Organization is
    "Organization", never "tenant" in user-facing prose; "Organization admin" is
    never shortened to "Admin" (collides with the B1 platform operator per
    `docs/design/glossary.md:77`).
  - Respecting the actor rules: B2 admin = Organization admin, never B1 — this
    surface must not offer an override the actor cannot use.
- Out of / non-goals:
  - **Any policy or precedence logic** (TKT-103a decides; this surfaces).
  - **The admin console** (TKT-103b) — different audience, different permissions.
  - **Document upload** — no storage path exists; this surface states what is
    required, not where to put it.
  - Changing the audience table, the slug/tid or membership-authority rules.
  - Real SMTP/vendor email.
  - Plan-tier gating of safety features — open product question, default
    available-on-all-tiers.

## Prerequisites

- WHAT infra: TKT-103a's resolved-policy read surface and TKT-098's copy vocabulary.
- HOW to reach it: `npx nx show projects` then the web targets — never guess target
  names.
- WHO provisions it: TKT-103a owns the read surface; TKT-098 owns the vocabulary.
- STOP LINE: if the read surface is absent or its shape differs from TKT-103a's
  AC6 contract, STOP and record the mismatch here — do not invent a contract in the
  frontend.

## Plan

1. Read TKT-103's Decision log rows dated 2026-10-05 and TKT-103a end to end.
2. ui-ux-design writes the copy + interaction spec first, using TKT-098's
   vocabulary, and it is filed in this ticket. Do not write UI copy ad hoc.
3. Confirm with product whether a self-joining provider may override anything at
   join time, or only later — record the answer as a dated decision-log row. This
   determines whether the override affordance appears here at all.
4. Build the review section against TKT-103a's contract, with assumption labelling
   and evidence preview.
5. Verify the actor rules hold: no control shown that this actor cannot use.
6. QA gate (owner: frontend-qa): a11y pass, scoped suite green, coverage recorded;
   then devops-qa for the doc-integrity gate. Record all rows in `## Audit`.
7. Lead close-out (owner: supervisor): verify 100% ACs ticked, SHAs cited, flip
   `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Cut as its own ticket, P8, `Depends: TKT-103a`, with ui-ux-design owning copy before any code. | Different audience and different permissions from TKT-103b's console — a provider deciding whether to join versus an admin reviewing a submission. Under uniform onboarding this surface is now where a self-joiner learns what proof is required, so skipping it would mean providers submit blind, which is the failure mode the whole verification model exists to prevent. Copy-first because TKT-098 already owns this vocabulary and ad-hoc copy is how a glossary gets quietly contradicted. | Folding into TKT-103b (two audiences, two permission models, one screen set — the exact coupling that left TKT-218c unstarted); building copy in-code (contradicts TKT-098's ownership of the copy vocabulary) |
| 2026-10-05 | This surface shows required evidence but offers no upload. | No object-storage path exists — `recording_consent.go:17` deliberately stores no ciphertext, no wrapped key blobs and no SeaweedFS object. Telling a provider what is required, then having nowhere to submit it, is a dead end; the honest sequence is state the requirement, land the storage, then add submission. The gap is recorded in TKT-103's Risks. | Building upload here (a different security class — per-object key wrapping, retention, revocation on rejection — inside a frontend ticket); omitting the requirement display (worse: back to silent acceptance of unseen rules) |

## Acceptance criteria

- [ ] **AC1.** Effective policy is shown before join completes, per vertical. Pass
      bar: a component test asserts the review section renders the resolved values
      TKT-103a returns — name the command, paste the output.
- [ ] **AC2.** Every platform default is labelled as an assumption with its reason.
      Pass bar: a test asserts the assumption label and reason text are present
      where a B1-set value is rendered — paste the output.
- [ ] **AC3.** Required evidence is previewed in plain language before submission.
      Pass bar: a test asserts the provider sees the requirement list for their
      vertical — name the command, paste it.
- [ ] **AC4.** No control is rendered that the viewing actor cannot use. Pass bar: a
      test renders the section as a non-privileged actor and asserts no override
      affordance is present — paste the output. This is the AC that keeps the
      B2/B1 actor rules from leaking into the UI.
- [ ] **AC5.** Copy follows TKT-098's vocabulary — no "tenant" in user-facing prose,
      no bare "Admin". Pass bar: `rg -ni '\btenant\b' apps/web/src/app/<path>` over
      the new surface returns no user-facing hit, and a glossary spot-check is
      cited — paste both. Judge only strings rendered to a user; internal identifiers
      and code identifiers are exempt and the paste must show which is which.
- [ ] **AC6.** Frontend checks green. Pass bar: `npx nx show projects` pasted first,
      then the web typecheck / lint / test targets all exit 0 — paste each.
- [ ] **AC7.** Accessibility passes. Pass bar: the a11y check already in the web
      target exits 0 — name and paste it. If none exists, say so and record a
      follow-up rather than claiming a pass.
- [ ] **AC8.** Doc-integrity gate green as the final gate. Pass bar:
      `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`.

## Verification

_(fill at close)_

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | devops-qa (pending) | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | pending |
| 2026-10-05 | supervisor (pending) | Close verdict + commits: _(SHAs)_ | pending |

## Risks / open questions

- **The evidence-preview-without-upload gap is real and user-visible.** A provider is
  told what proof is needed and given no way to provide it. That is a product
  decision, not a bug to be quietly worked around — the storage slice has to land.
- **`verify` (product):** may a self-joining provider override anything at join
  time, or only after? Unanswered since the uniform-onboarding ruling, and it
  determines whether an override affordance belongs on this surface at all.
- **TKT-098's copy vocabulary may not cover the evidence-preview strings.** If it
  does not, that is a TKT-098 extension, recorded and handed over — do not invent
  parallel vocabulary here.
- **Audience-word discipline is enforced by grep and reviewed by eye.** AC5's grep is
  necessary, not sufficient; a reviewer must confirm the rendered strings read
  correctly, since a correct identifier can still render as the wrong word.
