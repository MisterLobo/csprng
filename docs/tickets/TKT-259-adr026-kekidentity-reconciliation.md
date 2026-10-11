# Ticket: TKT-259 — ADR-026 KEK_identity wording reconciliation (derive → CSPRNG+wrap)

- **Type:** docs
- **Priority:** P6
- **Tags:** docs, security
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); supervisor (implementer); architect (reviewer); security (acceptor)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Refs:** [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) (the record being reconciled), [TKT-181](TKT-181-recording-kdf-aead-finals.md) (owns the accepted resolution), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (parent), [TKT-125c](TKT-125c-l1-rootkek-wrap-derivation.md) (implements the wrap), [TKT-257](TKT-257-login-unwrap-export-key-length.md) (the code the implementation pins)

## Goal

ADR-026 reads as one voice on `KEK_identity`: an appended reconciliation
section names every stale "derive `KEK_identity`" site as superseded by the
accepted TKT-181 appendix (32B CSPRNG per-(person,tenant), wrapped under
`rootKEK` per registry row 5), so a reader hitting §2 first is not told the
construction is derived — or derived under `rootKEK` — when it is neither.

## Background / context

**Report (2026-10-11):** "ADR states KEK_identity is derived on-the-fly under
rootKEK in client but ceremony just generates random32."

**Verdict: the code is right; the ADR is stale.** The accepted TKT-181
appendix (ADR-026 `:219`, accepted + security-signed-off 2026-10-07) resolves
the §2 `verify`-which explicitly: "**Identity leg:** `KEK_identity` = 32B
CSPRNG per-(person,tenant), wrapped under client-held `rootKEK` per registry
row 5 (vector W1). The `verify`-which (§2) resolves as WRAP" — and registry
row 5 (`:217`) is titled "WRAP, not KDF". The implementation matches:
`ceremony.ts:727-728` draws CRK and `KEK_identity` fresh (`random32()`), wraps
`KEK_identity` under `rootKEK` per row 5, and the CRK under `KEK_identity`
per row 6; the W1 vector and the ceremony/unwrap specs pin it. Nothing derives
`KEK_identity` from anything — least of all "under `rootKEK`" (which would be
an HKDF the accepted appendix rejects; `rootKEK` is the WRAPPING key of the
`wrapped-KEK_identity` blob, not a KDF parent).

**The staleness is real and §2 reads first.** At least four ADR sites still
carry the pre-resolution "derive" wording, and the §2 Key Types table — the
first table a reader meets — is one of them:

| Site | Stale text |
| --- | --- |
| `ADR-026:45` (§2 Key Types, `KEK_identity` row) | Location column "Derived on-the-fly in client"; Type cell also still says the construction is "unpinned" |
| `ADR-026:54` (§2) | "Login ceremony is now: authenticate → derive KEK_identity → unwrap CRK directly → …" |
| `ADR-026:126` (§6 unwrap-slip fix) | "the ceremony is derive-KEK_identity → unwrap-CRK → …" |
| `ADR-026:461` (§9 bundle) | "authenticate → derive KEK_identity → unwrap CRK directly" |

None of these was ever superseded in place — the ADR's own delta discipline
("lands its pin as a new `Accepted delta` appendix …, never as an in-place §6
edit", `ADR-026:393`) appends resolutions and leaves prior text standing, so
the stale wording survives by design. The appendix at `:219` even cites "§2"
as the thing it resolves, which makes the supersession findable in one
direction only — the reader who starts at §2 gets no pointer.

## Scope

- In scope:
  - ONE appended EOF section on ADR-026 — `## Accepted delta — KEK_identity
    construction reconciliation (2026-10-11, appendix; supersedes §2/§6/§9
    wording only)` — naming the four sites as superseded-by-appendix (never
    editing them), stating the operative construction (CSPRNG 32B +
    wrap under `rootKEK` per row 5), and recording the reader-facing reason.
  - This ticket records the ruling + the reconciliation + verification.
- Out of scope / non-goals:
  - Rewriting lines 45/54/126/461 in place — forbidden by the ADR's own
    delta discipline and the content-pin posture (`009acef3`); the appendix
    carries the supersession.
  - Any code change — `ceremony.ts` already implements the accepted pin.
  - The `wrapped-KEK_identity` column placement residual (owner TKT-141) and
    TKT-183's reuse-vs-mint recommendation — unrelated, already tracked.
  - Downstream stale quotes in OTHER files (e.g. `session-recording.md:241`
    "derive KEK_identity → …") — named here for the doc lane; their fix is a
    separate sweep.

## Plan

1. **Append the reconciliation section** to ADR-026 at EOF, in the
   established delta style ("Section placed at EOF. It edits no line of …"),
   naming each superseded site by line + quoting the stale phrase, and
   stating the operative construction with its pin home (registry row 5,
   vector W1, `ceremony.ts:727-736`).
2. **Verify**: the ADR diff is append-only (zero edits to pre-existing
   lines); the code claim re-verified by direct read; the doc-integrity gate
   exit 0.
3. **Review**: architect review + security accept on the reconciliation
   wording (the construction itself was already accepted — only the
   supersession record is new).

## Acceptance criteria

- [ ] **AC1** — ADR-026 carries the new appended reconciliation section at
  EOF naming all four stale sites (`:45`, `:54`, `:126`, `:461`) as
  superseded by the accepted appendix (`:217`/`:219`), with the operative
  construction stated (32B CSPRNG per-(person,tenant), wrapped under
  `rootKEK` per registry row 5, vector W1). Pass bar: `rg -n 'KEK_identity
  construction reconciliation' docs/adr/ADR-026-recording-key-hierarchy.md`
  returns the section; `rg -n 'derive KEK_identity' <same file>` lists the
  four stale sites AND the new section's supersession naming of them.
- [ ] **AC2** — append-only preserved: the ADR diff is insertions only. Pass
  bar: `git diff --stat` shows one file, N insertions / 0 deletions, and
  `git diff | rg '^-[^-]'` returns nothing.
- [ ] **AC3** — the reconciliation records the report + verdict (code
  correct, doc stale) with the implementation evidence cited
  (`ceremony.ts:727-728`, row 5/6 wraps, W1 vector).
- [ ] **AC4** — gates green: `node scripts/gate-doc-integrity.mjs --quiet`
  exit 0, and the architect + security review verdicts recorded in this
  ticket's Decision log.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their outcomes — filled by the implementing lane.>

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <reviewer agent> | Architect review of the reconciliation wording | <verdict> |
| <YYYY-MM-DD> | <acceptor agent> | Security accept on the supersession record | <verdict> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only)** | <exit 0; REGRESSION 0> |

## Risks / open questions

- Other files still carry the stale "derive KEK_identity" phrasing
  (`session-recording.md:241` quoted at `ADR-026:20`; `key-hierarchy-auth.md`
  §4:172 "rootKEK unwraps purpose-specific KEKs" reads correctly only under
  the wrap reading) — named for a doc sweep; not this ticket's scope.
- The reconciliation is wording, not a new pin: if TKT-183's reuse-vs-mint
  recommendation ever lands as a construction change, it lands as its own
  appendix, and this section stays superseded-record history.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-259 (renumbered from 258 on collision with another lane's committed TKT-258; see session 2026-10-11) and reconcile by APPENDIX, not in-place edit | The report is accurate as a reader experience (§2 says "derive", code does CSPRNG) but the code implements the accepted appendix — so this is record staleness, not a construction defect. The ADR's own delta discipline (`:393`) forbids in-place §6/§2 edits and the content pin `009acef3` covers the original text; the corpus-wide precedent for stale-superseded wording is an appended naming section (TKT-204/TKT-226 pattern). P6: changes no runtime behaviour; keeps the doc trustworthy. | In-place fix of the four stale sites (rejected: forbidden by the ADR's delta discipline + content pin; would also make the accepted appendix's own "§2 resolves as WRAP" pointer dangle). Reopen TKT-181 / re-pin the construction (rejected: the pin is accepted and implemented; nothing to re-decide). Ticket the code change (rejected: no code defect — verified against row 5/6 + W1 + specs). P0/P1 (rejected: docs staleness, no runtime consequence). |
