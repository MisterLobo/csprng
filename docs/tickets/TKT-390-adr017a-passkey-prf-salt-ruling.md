<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-017a — pin the passkey PRF-salt capability ruling and its bindings

- **Type:** docs
- **Priority:** P3
- **Tags:** security, crypto, backend
- **Status:** done
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (ADR author, pending); security (reviewer, pending); backend-lead (reviewer + QA docs-class code review, pending); devops-qa (final gate, pending); architect (closer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`
- **Linked ADRs:** [ADR-017](../adr/ADR-017-auth-constructions.md) (parent, accepted, byte-frozen except the acceptance pointer); [ADR-025](../adr/ADR-025-tenant-isolated-identity.md); [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)

## Goal

`docs/adr/ADR-017a-passkey-prf-salt-policy.md` exists as a reviewed (`reviewed`, never `accepted` by an agent) lettered sibling of accepted ADR-017 that pins: PRF-salt capability as a distinct probed capability with non-blocking metadata; non-PRF-salt passkeys as first-class phishing-resistant login factors with an explicit OPAQUE key-unlock path under the same tenant-scoped `sub`; and the fail-closed `no silent downgrade` rule. It leaves ADR-017 §6's OPEN values open and gated on TKT-242, and binds the ruling to ADR-017 §0/§6, ADR-025 §§1–2 and ADR-026's passkey leg.

## Requirements

- **R1 — Distinct probed capability.** The ADR MUST pin `PRF-salt capability` as a capability probed separately from bare PRF support at enrollment, recorded as non-blocking metadata that never promotes, demotes or rejects a credential. `Supersedes: none`
- **R2 — Non-capable path and fail-closed rule.** The ADR MUST pin that a `non-PRF-salt` passkey still enrolls as a first-class phishing-resistant first factor and unlocks keys through the explicit OPAQUE fallback under the same tenant-scoped `sub`, with no `sub` fork and `no re-encryption`. It MUST pin `no silent downgrade` as fail-closed: no software-emulated salt, no server-known or server-stored PRF output, and no switch to an excluded factor. `Supersedes: none`
- **R3 — Lettered sibling mechanism.** The deliverable MUST be a new `docs/adr/ADR-017a-passkey-prf-salt-policy.md`; ADR-017's parent file MUST stay byte-frozen except a single added acceptance-pointer line naming the sibling; the ADR index MUST gain a mirrored `reviewed` row; and no agent may set `accepted` — the ADR MUST end at `reviewed` pending user acceptance. `Supersedes: none`
- **R4 — OPEN values stay open.** The ADR MUST name `attestation expectations`, `UV posture values`, and `fallback and linking` as still OPEN, cite TKT-242's device-matrix and recovery-kit evidence as their gate, and decide/narrow none of them. `Supersedes: none`
- **R5 — Review loop.** The ADR MUST carry a `## Review rubric` with at least six criterion rows and a `## Review record` with dated `ACCEPT` verdicts from both `security` and `backend-lead`, each with grade and class token, honoring the `B−` floor and 10-round cap. The author (architect) MUST NOT be the sole reviewer. `Supersedes: none`
- **R6 — Binding references.** The ADR MUST reference by path: `ADR-017-auth-constructions.md`, `ADR-025-tenant-isolated-identity.md`, and `ADR-026-recording-key-hierarchy.md`, stating that ADR-017 §0 owns the verify/mint/proxy boundary, ADR-025 §§1–2 own tenant isolation and observational unlinkability, and ADR-026 owns the non-PRF passkey leg. `Supersedes: none`
- **R7 — Document form and gates.** The ADR MUST follow `docs/adr/TEMPLATE.md` (including `## Purpose` and `## Audience`), change no code or `apps/*` path, and leave both `gate-doc-integrity.mjs` and `gate-adr-review-integrity.mjs` green. For L8 at close, a docs-class `-lead` code-review row with `grade A` is required (no docs exemption). `Supersedes: none`

## Background / context

TKT-388 delivered `docs/architecture/passkey-passwordless-auth.md`, a design/spec-only document that is non-binding on implementation. The user then asked for "an ADR for pinned rulings and bindings" and confirmed the request ("yes"), recorded verbatim in `docs/sessions/2026-11-23.md#2026-11-23t1421270800-tkt-390-cut-adr-017a-lettered-sibling-for-the-prf-salt-ruling`. The rulings to pin came from the user's own decisions during this work: passkey-first with OPAQUE fallback (not passkey-only), the architecture-doc location for the design spec, and explicitly that devices without PRF-salt capability must be taken into account.

ADR-017 §6 already ratifies dual-credential under one `sub`, `rpId fixed day one`, prefer-passkey with OPAQUE fallback, generic errors, the recovery-kit gate, step-up linking, UV floor and attestation expectation — but leaves attestation expectations, UV posture values and fallback/linking rule detail OPEN with a 2026-10-12 review expiry. ADR-025 §§1–2 pin per-tenant C-side identity and observational unlinkability. ADR-026 pins the passkey leg: non-PRF authenticators enroll, export nothing, use OPAQUE fallback, and a non-PRF assertion alone never unwraps L1 material. No ADR mentions PRF-*salt* capability — that distinction is currently pinned only by the non-binding design spec.

`docs/adr/README.md` requires verdict-level amendments to an accepted ADR to take a lettered suffix (`ADR-NNNa-…`), leaving the parent byte-frozen except a single acceptance-pointer line. `ADR-017a` is free (only `ADR-017-auth-constructions.md` exists). User ruling is required for `accepted`; no agent may set it.

## Scope

- In scope:
  - One new file: `docs/adr/ADR-017a-passkey-prf-salt-policy.md`.
  - One index row in `docs/adr/README.md` mirroring the sibling's status (`reviewed`).
  - One added acceptance-pointer line in `docs/adr/ADR-017-auth-constructions.md` (parent otherwise byte-identical).
  - Evidence fills in this ticket and the author's session section.
- Out of scope / non-goals:
  - Setting ADR status to `accepted` (user-only), or deciding any ADR-017 §6 OPEN value.
  - Editing ADR-017 §6 text, ADR-025, ADR-026, or the delivered design spec.
  - Code, schema, migration, route or UI work; no `apps/*` path.
  - Running the device-matrix or recovery-kit evidence (TKT-242 owns those).

**Interface boundaries (consumed):** this ticket consumes ADR-017 §0/§6's ratified construction and OPEN list, ADR-025 §§1–2's identity/unlinkability rulings, ADR-026's passkey leg, TKT-242's evidence gates, and TKT-388's non-binding design spec. The half this ticket owns is the new sibling ADR's pinned rules, index row and parent pointer; the half owned by those sources is the underlying decisions — cite, never rewrite them.

## Prerequisites

None. All work and verification are static/offline documentation edits and read-only gates; no cluster, venue, credential or service is involved.

## Implementation details

- Create exactly one ADR file: `docs/adr/ADR-017a-passkey-prf-salt-policy.md`, with `- **Status:** reviewed` at close (never `accepted` by an agent), tags `security, crypto, backend`, a `## Purpose`, `## Audience`, and the spine `## Context`, `## Decision`, `## Alternatives rejected`, `## Consequences`, `## Deferred`, `## References`, `## Review rubric`, `## Review record`, `## Decision log (append-only)`. Omit `## Review rubric and round ledger` unless the 10-round cap is hit.
- Pin load-bearing literals exactly (AC-checked): `PRF-salt capability`, `non-PRF-salt`, `no silent downgrade`, `server-known`, `no re-encryption`, `ADR-017-auth-constructions.md`, `ADR-025-tenant-isolated-identity.md`, `ADR-026-recording-key-hierarchy.md`, `TKT-242`.
- The `## Deferred` section MUST name the three ADR-017 §6 OPEN values (distinct literals: `attestation expectations`, `UV posture values`, `fallback and linking`) with owner, what each blocks, and a revisit trigger (TKT-242 evidence), deciding none.
- The `## Review rubric` rows MUST be **bold** criterion cells — `| **A — Context** | <grade> | <finding> |` for all six criteria — overriding the unbolded example in `docs/adr/TEMPLATE.md:74-83`; the section MUST carry `**Overall: <grade>**` at `B−` or above. (Verified: `gate-adr-review-integrity.mjs` F10 requires bold cells; an unbolded table fails.)
- The `## Review record` MUST contain dated `ACCEPT` rows from **backticked** reviewer cells `` `security` `` and `` `backend-lead` ``, each with a grade in the verdict cell and a leading class token (`DESIGN|REACH|EXPRESS|PROPAGATE|MECHANIC|STALE|NONE` ×N — …) in the disposition cell. The backticked reviewer cell is what `gate-adr-review-integrity.mjs` F11 uses to identify a round, so plain names would silently skip the class-token check. The author `architect` must not be a reviewer; tags `security, crypto, backend` name only the two external reviewers.
- Add one index row in `docs/adr/README.md` for `ADR-017a` with link text `[ADR-017a]` (short form — AC18 matches this literal), status cell `reviewed`, and the same tags. The ADR file's own `- **Tags:**` line MUST be exactly `security, crypto, backend` (AC25); no `architecture` tag, which would summon the author as reviewer.
- Add exactly ONE added line to `docs/adr/ADR-017-auth-constructions.md`: an acceptance pointer naming `ADR-017a`. No other byte of the parent may change (AC20/AC21 use base SHA `bff3ebf974fa27f36502ca31fcdd38b1156ae358`).
- No other file may be modified.

## Plan

1. Author `docs/adr/ADR-017a-passkey-prf-salt-policy.md` per Implementation details, citing ADR-017 §0/§6, ADR-025 §§1–2, ADR-026's passkey leg and TKT-388's spec.
2. Run the ADR review loop: submit to `security` and `backend-lead`, address every REQUEST-CHANGES immediately, resubmit until both ACCEPT (max 10 rounds, class ledger per round). On ACCEPT, record the verdicts and set `Status: reviewed`. **Do not set `accepted`** — the Supervisor prompts the user for that separately.
3. Add the index row and the single parent acceptance-pointer line; run every AC pass bar and paste command + exit into `## Verification`; run both gates read-only (`node scripts/gate-doc-integrity.mjs`, `node scripts/gate-adr-review-integrity.mjs`).
4. QA gate (owner: `backend-lead` docs-class code review + `devops-qa` final gate). **Gate class: documentation-only — no unit suite or coverage applies; verification is the AC bars plus the two read-only gates. A docs-class QA-stage code review by a `-lead` owner with `grade A` is still required by L8 at close (no docs exemption).**
5. Lead close-out (owner: architect): verify 100% ACs ticked, commits landed, review ACCEPTs and gates green, then record the close verdict + SHAs in `## Audit` and flip `Status` in the same commit. Then prompt the user for ADR acceptance (a separate user action; no agent sets `accepted`).

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | **Pin the PRF-salt ruling in a lettered sibling ADR (ADR-017a), not by editing ADR-017 in place.** | `docs/adr/README.md` requires verdict-level amendments to an accepted ADR to take a lettered suffix; the parent stays byte-frozen except one acceptance pointer. ADR-017 §6 already owns passkey policy but has no PRF-salt language, and an in-place edit would rewrite an accepted, byte-frozen decision record. | **New top-level ADR** (rejected: fragments one passkey policy across numbers). **In-place §6 edit** (rejected: byte-frozen accepted ADR). **Leave only in the design spec** (rejected: architecture docs bind nothing without an ADR or ticket). |
| 2026-11-23 | **Leave ADR-017 §6's OPEN values open and name TKT-242 as their gate.** | Those values have a named DRI (frontend-lead), acceptor (security) and evidence (device-matrix + recovery-kit flow review). Pinning them here would preempt that loop and the expired 2026-10-12 review. | **Decide attestation/UV/linking values now** (rejected: no evidence, wrong DRI/acceptor). **Omit the deferrals** (rejected: hides a known blocker from implementers). |
| 2026-11-23 | **Bind the ruling to ADR-017 §0/§6, ADR-025 §§1–2 and ADR-026's passkey leg rather than restating them.** | Those accepted ADRs own the verify/mint/proxy boundary, tenant isolation/unlinkability and the non-PRF passkey leg. Restating them in a sibling ADR creates stale copies (the `STALE` review class). | **Copy the ratified rules into the sibling** (rejected: duplication and drift). **Omit the crossrefs** (rejected: leaves the new ruling unbound). |
| 2026-11-23 | **End the ADR at `reviewed`; user alone sets `accepted`.** | House rule: no agent may set `accepted`; `reviewed` is reached only on ACCEPT verdicts. This ticket's close is the artifact + review record, not the acceptance. | **Set `accepted` on dual ACCEPT** (rejected: user-only). **Close at `draft`** (rejected: review loop required). |
| 2026-11-23 | **PASS-1 pre-flight fix set ADOPTED (technical HOLD 3 / lifecycle findings): gate-accepted bold rubric rows; distinct-reviewer ACCEPT bars with class tokens; session citation of the user's words; tags `security, crypto, backend` throughout.** | All three blockers were re-verified with executed fixtures before adoption: `gate-adr-review-integrity.mjs` F10 requires bold criterion cells (unbolded AC17 bar matched 0, bold 2); F11 only checks backticked reviewer cells, and the old AC16 counted two ACCEPTs from one reviewer; the user-ruling claim had no session section. The leftover ADR-file tag pin was corrected in this pass so the author (`architect`) is not summoned as a reviewer by the `architecture` tag. These are settled ticket-text rulings. | **Keep unbolded template-style rubric rows** (rejected: F10 REGRESSION at close). **Count ACCEPTs without distinct reviewer names** (rejected: false-green). **Leave the user ruling uncited** (rejected: material claim unverifiable). **Keep `architecture` on the ADR file** (rejected: routes the author as reviewer). |
| 2026-11-23 | **PASS-3 pre-flight rulings ADOPTED (technical HOLD 2 / lifecycle ACCEPT): AC17 requires six DISTINCT bold criterion rows with a grade cell; the three `Linked ADRs` paths corrected to `../adr/`; AC26 added as an anchor guard.** This SUPERSEDES the PASS-1 row's claim that AC17's boldness was fully "re-verified" — the earlier bar still counted unbolded rows, which the new bar rejects. | Re-verified with executed fixtures: the old AC17 bar returned 0/exit 0 on six unbolded rows and on six duplicate criteria; the new bar returns FAIL on unbolded and 6 distinct on the bold six-row fixture. `node scripts/check-doc-anchors.mjs` reported NOFILE for all three `../../adr/...` links and resolves them with `../adr/...`. The earlier row's F10 fixture check proved the gate needs bold, but not that AC17's formula enforced it — recorded here rather than rewriting the append-only row. | **Keep `\*{0,2}` line counting** (rejected: false-green demonstrated). **Leave the broken ADR links** (rejected: NOFILE findings on the ticket itself). |
| 2026-11-23 | **PASS-4 promotion pre-flight: ACCEPT on both halves at the same HEAD (technical impl-details grade A−, lifecycle clean); ticket flips `draft → open` with the README index mirror in this same change.** | Four capped review passes were used (HOLD 3 → HOLD 1 → HOLD 2 → ACCEPT). Both final lanes executed all 26 AC bars: every red is solely "deliverable absent at HEAD" (§2a); AC26 anchor gate green, AC22/AC23 corpus gates green. No false tree claim, no internal contradiction, no unmeetable bar, no manual/live check. Per the standing auto-promotion ruling the flip needs no separate dispatch instruction; ACs stay unticked and dispatch of the ADR authoring rests on the user's explicit "yes" to cutting this ticket. | **Promote without the loop** (rejected: standing pre-flight directive). **Promote on one half's ACCEPT** (rejected: dual halves required at one HEAD). **Tick ACs at promotion** (rejected: close gates on the built ADR). |

## Acceptance criteria

- [x] **AC1 — The sibling ADR exists. (R3)**
      Pass bar: `test -f docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC2 — The ADR is at `reviewed`. (R3)**
      Pass bar: `grep -Fq -- '- **Status:** reviewed' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC3 — No agent set `accepted`. (R3)**
      Pass bar: `! grep -qE '^\- \*\*Status:\*\* accepted' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC4 — Purpose and Audience are present. (R7)**
      Pass bar: `test "$(grep -oE '^## (Purpose|Audience)$' docs/adr/ADR-017a-passkey-prf-salt-policy.md | sort -u | wc -l)" -eq 2` → exit 0.
- [x] **AC5 — The ADR spine headings are present. (R7)**
      Pass bar: `test "$(grep -oE '^## (Context|Decision|Alternatives rejected|Consequences|Deferred|References|Review rubric|Review record|Decision log \(append-only\))$' docs/adr/ADR-017a-passkey-prf-salt-policy.md | sort -u | wc -l)" -eq 9` → exit 0.
- [x] **AC6 — PRF-salt capability is pinned. (R1)**
      Pass bar: `grep -Fq 'PRF-salt capability' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC7 — The non-PRF-salt class is named. (R2)**
      Pass bar: `grep -Fq 'non-PRF-salt' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC8 — The fail-closed rule is pinned verbatim. (R2)**
      Pass bar: `grep -Fq 'no silent downgrade' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC9 — Server-known PRF output is forbidden in text. (R2)**
      Pass bar: `grep -Fq 'server-known' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC10 — No re-encryption is pinned. (R2)**
      Pass bar: `grep -Fq 'no re-encryption' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC11 — The parent ADR is referenced. (R3, R6)**
      Pass bar: `grep -Fq 'ADR-017-auth-constructions.md' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC12 — ADR-025 is referenced. (R6)**
      Pass bar: `grep -Fq 'ADR-025-tenant-isolated-identity.md' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC13 — ADR-026 is referenced. (R6)**
      Pass bar: `grep -Fq 'ADR-026-recording-key-hierarchy.md' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC14 — All three OPEN values are named case-insensitively as distinct literals. (R4)**
      Pass bar: `test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/adr/ADR-017a-passkey-prf-salt-policy.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3` → exit 0.
- [x] **AC15 — TKT-242 is the named evidence gate. (R4)**
      Pass bar: `grep -Fq 'TKT-242' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC16 — Both named reviewers returned ACCEPT. (R5)**
      Pass bar: ``test "$(grep -E '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| .(security|backend-lead). \| ACCEPT' docs/adr/ADR-017a-passkey-prf-salt-policy.md | sed -E 's/.*\| .(security|backend-lead). \|.*/\1/' | sort -u | wc -l)" -eq 2`` → exit 0. (Distinct reviewer names; two ACCEPTs from one reviewer cannot pass.)
- [x] **AC17 — Six distinct rubric criteria are graded in gate-accepted bold form. (R5)**
      Pass bar: `test "$(grep -E '^\| \*\*(A — Context|B — Goal|C — Substance|D — Alternatives|E — Deferred|F — Exposure)\*\* \| [A-F][+−-]?' docs/adr/ADR-017a-passkey-prf-salt-policy.md | sed -E 's/^\| \*\*([A-F]) — .*/\1/' | sort -u | wc -l)" -eq 6` → exit 0. (Requires bold criterion cells, a grade cell, and six distinct criteria; unbolded or duplicate rows fail.)
- [x] **AC18 — The ADR index mirrors `reviewed`. (R3)**
      Pass bar: `grep -qE '^\| \[ADR-017a\].*\| reviewed \|' docs/adr/README.md` → exit 0.
- [x] **AC19 — The parent carries the acceptance pointer. (R3)**
      Pass bar: `grep -Fq 'ADR-017a' docs/adr/ADR-017-auth-constructions.md` → exit 0.
- [x] **AC20 — The parent gained exactly one added line. (R3)**
      Pass bar: `test "$(git diff bff3ebf974fa27f36502ca31fcdd38b1156ae358 HEAD -- docs/adr/ADR-017-auth-constructions.md | grep -c '^+[^+]')" -eq 1` → exit 0.
- [x] **AC21 — The parent lost no lines. (R3)**
      Pass bar: `test "$(git diff bff3ebf974fa27f36502ca31fcdd38b1156ae358 HEAD -- docs/adr/ADR-017-auth-constructions.md | grep -c '^-[^-]')" -eq 0` → exit 0.
- [x] **AC22 — The documentation-integrity gate is green. (R7)**
      Pass bar: `node scripts/gate-doc-integrity.mjs >/dev/null` → exit 0.
- [x] **AC23 — The ADR review-integrity gate is green. (R7)**
      Pass bar: `node scripts/gate-adr-review-integrity.mjs >/dev/null` → exit 0.
- [x] **AC24 — Both ACCEPT rows carry a class token. (R5)**
      Pass bar: `test "$(grep -E '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| .(security|backend-lead). \| ACCEPT' docs/adr/ADR-017a-passkey-prf-salt-policy.md | grep -cE '\| (DESIGN|REACH|EXPRESS|PROPAGATE|MECHANIC|STALE|NONE) ×[0-9]+ —')" -eq 2` → exit 0.
- [x] **AC25 — The ADR's tags match the reviewer roster. (R7)**
      Pass bar: `grep -Fq -- '- **Tags:** security, crypto, backend' docs/adr/ADR-017a-passkey-prf-salt-policy.md` → exit 0.
- [x] **AC26 — The ticket's own document links resolve. (R7)**
      Pass bar: `node scripts/check-doc-anchors.mjs docs/tickets/TKT-390-adr017a-passkey-prf-salt-ruling.md` → exit 0.

## AC waivers

(none — leave the table out; no unticked boxes on a done ticket)

## Verification

Author evidence at HEAD `ce43d8194d2621a4cf31a98cbb360952520e7395` (draft landing). Pass bars from the AC section were executed unchanged via a throwaway local verification script (not committed); `<ADR>` below abbreviates `docs/adr/ADR-017a-passkey-prf-salt-policy.md`. ACs are **not** ticked — review/status close bars remain open by dispatch.

```
AC1   test -f <ADR>                                                   → PASS (exit 0)
AC3   ! grep -qE '^\- \*\*Status:\*\* accepted' <ADR>                  → PASS (exit 0)
AC4   grep -oE '^## (Purpose|Audience)$' <ADR> | sort -u | wc -l        → PASS (2)
AC5   nine spine headings matched | sort -u | wc -l                    → PASS (9)
AC6   grep -Fq 'PRF-salt capability' <ADR>                             → PASS (exit 0)
AC7   grep -Fq 'non-PRF-salt' <ADR>                                    → PASS (exit 0)
AC8   grep -Fq 'no silent downgrade' <ADR>                             → PASS (exit 0)
AC9   grep -Fq 'server-known' <ADR>                                    → PASS (exit 0)
AC10  grep -Fq 'no re-encryption' <ADR>                                → PASS (exit 0)
AC11  grep -Fq 'ADR-017-auth-constructions.md' <ADR>                   → PASS (exit 0)
AC12  grep -Fq 'ADR-025-tenant-isolated-identity.md' <ADR>             → PASS (exit 0)
AC13  grep -Fq 'ADR-026-recording-key-hierarchy.md' <ADR>              → PASS (exit 0)
AC14  three OPEN literals | tr lower | sort -u | wc -l                 → PASS (3)
AC15  grep -Fq 'TKT-242' <ADR>                                         → PASS (exit 0)
AC18  grep -qE '^\| \[ADR-017a\].*\| reviewed \|' README.md            → FAIL (expected at draft: index mirrors `draft`; flips with the ADR on dual ACCEPT)
AC19  grep -Fq 'ADR-017a' docs/adr/ADR-017-auth-constructions.md        → PASS (exit 0)
AC22  node scripts/gate-doc-integrity.mjs                              → PASS (exit 0; TOTALS REGRESSION=0, HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1)
AC23  node scripts/gate-adr-review-integrity.mjs                        → PASS (exit 0; TOTALS REGRESSION=0, HISTORICAL-DISCLOSED=31, ADVISORY=0)
AC25  grep -Fq -- '- **Tags:** security, crypto, backend' <ADR>         → PASS (exit 0)
AC26  node scripts/check-doc-anchors.mjs docs/tickets/TKT-390-...md     → PASS (exit 0; all anchors resolve)
AC2 / AC16 / AC17 / AC24 — deliberately not run: close bars gated on the dual-ACCEPT review loop and the `reviewed` status flip.
AC20  git diff bff3ebf… HEAD -- <parent> | grep -c '^+[^+]'             → pre-commit 0 (uncommitted); POST-COMMIT 1 at ce43d8194
AC21  git diff bff3ebf… HEAD -- <parent> | grep -c '^-[^-]'             → pre-commit 0; POST-COMMIT 0 at ce43d8194
```

Gate detail: both gates exit `0` with `REGRESSION=0`; the ADR review-integrity gate's `F8/F10/F11` checks are skipped at `draft` (they bind at `reviewed`), and `F15` confirms the index cell `draft` matches the ADR's `- **Status:** draft`. Parent ADR-017 was byte-identical to base `bff3ebf…` before this slice (0 added / 0 removed) and gained exactly the single acceptance-pointer line (`:10`).

**Review fold (Supervisor, after dual ACCEPT):** AC2 → 0 (status `reviewed`); AC16 → 0 (two distinct backticked ACCEPTs: `security`, `backend-lead`); AC17 → 0 (six distinct bold graded criteria); AC18 → 0 (index cell mirrored to `reviewed`); AC20 → 0 (1 added parent line); AC21 → 0 (0 removed); AC24 → 0 (both rows carry `NONE ×0 —`); AC25 → 0; AC26 → 0. `node scripts/gate-adr-review-integrity.mjs` → exit 0, REGRESSION=0 (F8/F10/F11/F14 now satisfied at `reviewed`); `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION=0. All 26 AC bars are green at this HEAD. ADR overall grade **A−** (security A−, backend-lead A; floor B−). No agent set `accepted`.

**Close-out re-run (architect, at HEAD `aa016fe866e8eb4e9e318fac4af48aeb639cea78`):** all 26 pass bars executed unchanged from the Acceptance criteria section via a throwaway local script (not committed) — AC1–AC26 every exit 0 (TOTAL pass=26 fail=0), including negated AC3, distinct counts AC14=3 / AC16=2 / AC17=6 / AC24=2, byte-frozen parent guards AC20=1 added / AC21=0 removed vs base `bff3ebf974fa27f36502ca31fcdd38b1156ae358`, both corpus gates REGRESSION=0, and `check-doc-anchors.mjs` resolving every ticket anchor. Every AC box is therefore ticked and every evidence bar is recorded above; no AC waiver applies. No cluster or service was contacted (static/offline docs only).

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | security, backend-lead | ADR review loop: dual ACCEPT verdicts (`721c7a00`) | `security` ACCEPT grade A− (security / exposure / crypto half), `backend-lead` ACCEPT grade A (buildability half); both disposition cells carry NONE ×0 class tokens; ADR overall A− (floor B−); author `architect` was not a reviewer; round 1 of a hard 10-round cap. |
| 2026-11-23 | backend-lead | **Code review (QA stage; docs class) — grade A** | A floor met; grade A (not A+, one non-blocking hygiene follow-up). **A Quality** — template spine verified: Purpose/Audience + 9 spine headings (AC4=0, AC5=0), 6 distinct bold rubric rows (AC17=0), backticked distinct reviewers (AC16=0), class tokens (AC24=0), index mirror (AC18=0), parent byte-frozen 1 added / 0 removed (AC20=0, AC21=0), cited anchors spot-checked (`ADR-017:19-25/62-66`, session `:443/447`, spec `:3-10`). **B Pragmatic** — exactly one ADR + one index row + one parent pointer line (commit file lists `ce43d8194`, `721c7a00`), no drive-by. **C Secure** — fail-closed `no silent downgrade` (ADR `:38`), no emulated salt / `server-known` PRF, no `sub` fork / re-encryption, no OPEN value decided, no agent set `accepted` (AC3=0). **D Production-grade** — N/A-by-design: policy ADR, no running modes, no seam/infra; reasoning recorded here per docs-class ruling, not graded down. **E Testability** — 26 deterministic bars all exit 0 incl negated AC3, distinct counts AC14=3 / AC16=2 / AC17=6 / AC24=2, byte-frozen guards AC20/21, both gates REGRESSION=0. **F Goal & scope** — R1–R7 delivered, no stub/drift, status `reviewed` (AC2=0), three OPEN values named but undecided. **G Hygiene & currency** — both gates exit 0 (`REGRESSION=0`), AC26 anchor check exit 0, no deprecated API. **Non-blocking follow-up (owner architect)** — ADR `:83-84` reference links use `../../tickets/` and return NOFILE under `check-doc-anchors.mjs`; it is the only ADR in the corpus with that depth (siblings use `../tickets/`), target files exist at `docs/tickets/`; fix `../../tickets/` → `../tickets/`. Outside the ticket's designated link instrument (AC26 checks the ticket, green) and the IDs remain in text, so not a floor failure — but must be fixed before close. Reviewer independence: `backend-lead`, not the author (`architect`). |
| 2026-11-23 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0; `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1`; VERDICT: PASS — no REGRESSION-class finding, nothing under `docs/` modified. No REGRESSION names TKT-390 or ADR-017a (gate output contains neither literal). L8 pre-filed code-review row (`backend-lead`, `grade A`) satisfies the three conjuncts when the ticket flips `done`. ACs left unticked, `Status` remains `open`, ADR remains `reviewed` (no agent set `accepted`) — close belongs to architect. |
| 2026-11-23 | architect | **Close verdict — TKT-390 `done`; seven landing commits all carry `Refs: TKT-390`** | ACs **26/26 ticked** (all 26 pass bars re-run exit 0 at `aa016fe866e8eb4e9e318fac4af48aeb639cea78`); Status `open → done` with the `docs/tickets/README.md` index cell mirrored in the same commit; ADR-017a stays `reviewed` on dual ACCEPT (`security` A− / `backend-lead` A, overall A−) with no agent setting `accepted`; docs-class QA-stage code review grade A by `backend-lead` (`5fd68485`); final read-only `node scripts/gate-doc-integrity.mjs` PASS exit 0, REGRESSION=0 (`aa016fe86`). Seven commits: `a5d64f48` (four-pass pre-flight ACCEPT / promotion), `ce43d8194` (ADR draft), `9b6ab0ba` (draft verification evidence), `721c7a00` (review fold, dual ACCEPT, `reviewed`), `5fd68485` (docs-class code review grade A), `b608bc98` (ADR reference-link correction), `aa016fe866e8eb4e9e318fac4af48aeb639cea78` (final doc-integrity PASS). ADR index row left `reviewed` — not accepted. Follow-ups: user-only `accepted` prompt; TKT-242 device-matrix / recovery-kit evidence still gates ADR-017 §6's three OPEN values. Static/offline only — no cluster contacted. |

## Files touched (TKT-390)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/adr/ADR-017a-passkey-prf-salt-policy.md | 2026-11-23 | ce43d8194 (draft), 721c7a00 (reviewed + verdict fold), b608bc98 (reference-link correction) |
| docs/adr/README.md | 2026-11-23 | ce43d8194 (index row at draft), 721c7a00 (index cell mirrored to `reviewed`) |
| docs/adr/ADR-017-auth-constructions.md | 2026-11-23 | ce43d8194 (single acceptance-pointer line; parent otherwise byte-frozen) |
| docs/tickets/TKT-390-adr017a-passkey-prf-salt-ruling.md | 2026-11-23 | a5d64f48 (promotion), 9b6ab0ba (evidence), 721c7a00 (review fold), 5fd68485 (code review grade), aa016fe86 (final gate result) |
| docs/sessions/2026-11-23.md | 2026-11-23 | a5d64f48, 9b6ab0ba, 721c7a00, 5fd68485, b608bc98, aa016fe86 (closer's section lands in the close commit) |

## Risks / open questions

- ADR-017 §6's review expiry (2026-10-12) has passed; this sibling does not extend or close it, only pins the PRF-salt branch.
- TKT-242's evidence is still draft; the OPEN values remain blocked on it.
- `accepted` is user-only — the ticket closes with the ADR at `reviewed`, and a separate user prompt is owed.
- The parent ADR is byte-frozen; AC20/AC21 mechanically guard against accidental edits beyond the single pointer line.
