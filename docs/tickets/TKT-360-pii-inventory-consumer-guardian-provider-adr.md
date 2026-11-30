<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-044 — PII inventory for consumer, guardian and provider paths

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** architect (author/cutter); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A standalone ADR `docs/adr/ADR-044-pii-inventory-consumer-guardian-provider.md` that pins the **closed inventory of personal information collected for consumers, guardians and providers** — what each path may collect, how it is bound at every seam (enrolment, booking, recording, notifications, discovery, payout), what it may never include, and how the boundary expands — with the same honest-at-HEAD posture the corpus demands (nothing is built; this ADR binds the unbuilt).

## Background / context

- User direction 2026-11-13 (conversation): "new ADR for consumer/guardian + provider PIIs" — scoped deliberately **standalone**, not as an ADR-043 letter; ADR-043a (TKT-359) remains the minor/guardian-path **special case** (safeguarding records: `guardian_links`, band attestation, receipts, notices payloads, no-DOB posture as ADR-043 D12 stands) and ADR-044 **cites** it for the minor-bound classes instead of duplicating them.
- Authority lineage: consumer PII discipline lives today in the crypto chain (`TKT-125` → `TKT-128` → `TKT-124` — consumer PII re-encrypted per booking; long-term ciphertext_lt + per-booking ephemeral X25519 DHKE; the server never sees plaintext), the tenant-isolated identity record (ADR-025), the recording boundary (ADR-026 §8 — consent is distribution gating, never decryption), the object posture of credentials/KYC (`provider_evidence_submissions`, `providers.kyc_status`, TKT-103), and ADR-040/ADR-041 (invite-gated partner onboarding). The corpus rules everything but never enumerates the inventory — the gap this ADR closes.
- **Input discipline:** user rulings of 2026-11-13 (this ticket's direction; the notices-only inheritance and optional-gender/preferences classes ruled in the same conversation — those are minor-path rows and belong to ADR-043a; ADR-044 routes them there). `signup-fields.md` is **non-binding input**, not a ruling.
- Current state at HEAD (measured in the sibling ADR-043 build): `consumers = (id, display_name, status)` only; `users`/`ident` carry display name/email; **no `gender`, no preference classes, no DOB anywhere** in the PII surfaces; the booking crypto chain is the only consumer-PII carrier at HEAD.

## Scope

- In scope:
  - Cut this ticket; README index mirror (on promotion); doc-integrity green.
  - Author `docs/adr/ADR-044-pii-inventory-consumer-guardian-provider.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone; tag routing `backend, security` (no `architecture` tag).
  - Pin, as D-blocks:
    - **Closed inventory per person class** — consumer · guardian · provider — field-by-field with: field class, storing surface at HEAD (`public.users`/`tenant_{tid}.*`), owning seam (enrolment/booking/recording/notice/discovery/payout), necessity line (why this exists and nothing else).
    - **Consumer class:** `email`, `display_name`; ordinary preferences (existing consumer-profile preference classes; invent nothing new — not-present at HEAD means named not-present, landed only at an explicitly-cited build); PII in transit/at rest: the TKT-125 chain — never plaintext server-side; audit: IDs-only.
    - **Guardian class (the ordinary adult guardian, not the minor-bound ward records):** their ordinary consumer account fields; the delivery channels used by ADR-043a/ADR-030 notices; the `guardian_links` record (`users.id`-UUIDs, grant scopes, timestamps, policy_version, expiry — ADR-043a/ADR-043 D3); no ward PII ever rendered to the guardian at any unmasked surface; the notices-only inheritance rule verbatim.
    - **Provider class:** `provider_type` (invite-gated shape), invite/attach flow (ADR-040), OIDC-ordinary fields, optional gender/preferences (optional-consumer-profile class as ruled 2026-11-13), `credentials` (short-claims, no frozen vocabulary), `kyc_status` workflow metadata; KYC/evidence artifacts (provider_evidence_submissions, regulated verticals only, never pre-approval); payout/bank instruments (never server-side plaintext — PAN/opaque instrument handles only); ranking inputs (no PII in ranking features at rank-time — ranking layer discipline, cited from `apps/core/internal/ranking/`); masked render at every discovery/search surface.
    - **Negative list per class (binding):** consumer — DOB/age number, exact geolocation; guardian — ward PII outside the notice classes; provider — PAN at server, any document outside evidence lane, any credential beyond short claims.
    - **Entry rule (fail-closed):** a new PII class anywhere enters ONLY by amendment naming its reviewers + trigger (ADR-043 D-11 lane for ladder artifacts; bespoke amendment otherwise); admit-at-amendment, refuse-at-edge otherwise.
    - **Mask-only render at every multi-tenant/discovery seam; audit payloads IDs/versions/hashes only** (reaffirm ADR-043 D12 discipline once, binding everywhere).
    - **Deferred:** full D-2 privacy & retention fold-in (D-2 lane); any household record; verification strength ladder (ADR-043 D-11); values (product/legal); no pricing/inclusion decisions.
  - Session-log append on completion.
- Out of scope / non-goals:
  - Any acceptance of ADR-044/ADR-043/ADR-043a — the user's alone.
  - Editing ADR-043a/ADR-043 rows in this ticket; ADR-044 cites them.
  - Any build or migration; no code.
  - Product values (age-floor, retention window, verification strength, pricing) — product/legal lane.

## Implementation details

- House ADR shape; fresh decision numbers `D1…`; every ruling cited with `file:line` measured at HEAD; `signup-fields.md` input-only; no decision invented.
- Re-measure at HEAD: `consumers`/`users`/`ident` columns; `providers` columns; `provider_evidence_submissions` shape; ranking feature inputs; booking crypto carrier; audit payload shape; notification carrier rows (ADR-030); every "not present at HEAD" named as such (build obligation, never a HEAD fact).
- Record in the Decision log: the user direction 2026-11-13 ("new ADR for consumer/guardian + provider PIIs") verbatim with reasoning; the notices-only/gender/preferences rulings as inherited into the classes above (ownership of those classes stays ADR-043a's).
- Review record: two PENDING rows (security, backend-lead); floor B−; same verdict discipline as ADR-043.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors the amendment; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead` full re-read; both ACCEPT at ≥B−.
4. Supervisor promotes to `reviewed` only on both ACCEPT; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut ADR-044 as a standalone PII inventory for consumer/guardian/provider rather than lettering it against ADR-043 or widening ADR-043a | User ruling 2026-11-13: "new ADR for consumer/guardian + provider PIIs", with structure offered in question form and ruled "standalone" the same hour. ADR-043a remains the minor/guardian special case and this ADR cites it; lettering against the minor path forks a general inventory into a safeguarding file; duplicating the closed classes re-opens drift | Widening ADR-043a in place (rejected: user ruled standalone; minor-path scope is settled); a lettered sibling under ADR-043 (rejected: consumer+provider classes are not safeguarding rows); a full privacy & retention ADR now (rejected: D-2 lane unruled; not this ruling) |

## Acceptance criteria

- [ ] AC1: ADR-044 exists; Status is `proposed`; the closed inventory is enumerated (consumer · guardian · provider), every row field-by-field with the storing surface and necessity line; nothing invents a value
- [ ] AC2: Negative list + entry rule fail closed; audit/mask discipline reaffirmed verbatim for all three classes
- [ ] AC3: security + backend-lead both ACCEPT at ≥B− recorded in the amendment
- [ ] AC4: integrity gates exit 0 at every commit; nothing outside the amendment + session log touched
- [ ] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-044-pii-inventory-consumer-guardian-provider.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-360 created | PASS |
| 2026-11-13 | architect | Draft — commit `09a34bd99` | PASS — gates green; Status stayed `proposed`; acceptance is the user's alone |
| 2026-11-13 | security | Round-1 — REQUEST-CHANGES, grade C+ — commit `ccaf62b81` | FAIL vs floor B− — PROPAGATE (the 2026-11-13 re-ruling not propagated: consumer/guardian named classes DOB/given/family/gender/country/language/contact are absent from D1/D5/D-6); MECHANIC (enrich-graph `Preference` vertex at `graph/schema.go:44-54` contradicts two "no preference class anywhere" claims); provider scope unpinned; minor/ward class verified intact |
| 2026-11-13 | security | Round-2 — ACCEPT, grade A− — commit `d552bc3d` | PASS vs floor B− — PROPAGATE closed (re-ruled classes landed D1(h)–(o), ward posture untouched, D3(j) serves_age_brackets, soft-boost audit-as-class, provider OIDC-ordinary pin); MECHANIC ×2 non-blocking recorded (D1(o) `phone:` literal class; 043a D-5 citation off-by-2); ADR-044 backend-lead re-read owed |
| 2026-11-13 | architect | Round-2 fold — re-rulings + round-1 findings folded — commit `489c88091` | PASS vs floor B− (amendment) — D1(h) provider-matching block (BCP-47+fluency; served-brackets class; soft-boost audit-as-class); re-ruled classes DOB/given/family/gender/country/language/contact-info closed for ordinary classes only; provider scope = OIDC-ordinary (own amendment owed else); MECHANIC-1 graph truth recorded; D-6/D-7 refreshed; serving-age-brackets ruling verbatim; ward posture unchanged |
| 2026-11-13 | backend-lead | Round-1 verdict | <pending> |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | <pending> |
| 2026-11-13 | supervisor | Close verdict | <pending> |

## Risks / open questions

- Overlap management: ADR-044 must cite ADR-043a for the ward/consent classes and never duplicate them; minor-scope rows stay ADR-043a's to pin.
- Boundary with the future platform privacy & retention ADR (D-2 lane) — if that ADR lands later, these inventories merge by amendment naming the D-11/D-2 triggers.
- ADR-043 acceptance remains the user's alone and does not ride on this ADR.
