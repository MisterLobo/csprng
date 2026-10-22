<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-103f — Requirement-driven provider intake form (the typed evidence fields; no vertical field)

- **Type:** feature
- **Priority:** P8
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-103 Vertical-keyed entry policy + provider approval workflow](TKT-103-vertical-policy-approval.md) (`open`) — this is `TKT-103f`, a lettered child of that parent.
- **Depends on:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) (the intake contract this form consumes — named handoff, below).
- **Blocked on:** [ADR-038](../adr/ADR-038-vertical-policy-subject.md)'s **`accepted` decision — the USER's alone** (`docs/adr/README.md:13`) — and [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md)'s catalogue. **The ADR is `draft`, not `accepted` — it was demoted when the rubric graded the current text BELOW the `B−` floor — and this ticket implements nothing until the user accepts it** (revision round 13: this line said "Blocked on: NOTHING" while the ADR it implements was unaccepted). The vertical-subject ruling (architect: D1-D6, [ADR-038](../adr/ADR-038-vertical-policy-subject.md)) and the release criterion (product, bound in ADR-038) are LANDED (2026-10-22). **The consequence for this ticket: the form carries NO vertical field at all** — the vertical is the TENANT's declared vertical, and the provider's declared practice is INFORM ONLY, never a requirement-set selector. The requirement-driven rendering, the keyed submit body and the refusal display stand as written.
- **Blocks:** none.

## Goal

Make the solo provider intake page render what the POLICY asks for instead of what a developer hardcoded: the server answers with the effective requirement list, and the form shows exactly those fields — none at all for an unregulated vertical, the typed fields for a regulated one — and submits the evidence keyed by the requirement key, so the same page serves every vertical without a branch in the UI. **The page carries NO vertical field** — that is settled, not pending: the vertical-subject ruling (ADR-038 D1/D3) makes the vertical the TENANT's declared vertical and the provider's declared practice inform-only, so the applicant names no vertical and narrows no requirement set. The requirement-driven rendering, the keyed submit body and the refusal display below are what remains.

## Background / context

- **The shipped form is the regulated form for everyone.** `apps/web/src/app/provider/join/page.tsx` (landed by [TKT-050a](TKT-050a-solo-provider-self-join-intake.md), `done`) renders three hardcoded inputs — license number, certification body, expiry date — and its submit handler posts exactly those three fields. Measured 2026-10-22: the provider journey contains **no** `vertical`/`industry` selector anywhere (grep over `apps/web/src/app/provider/`, `apps/web/src/app/auth/provider-invite-accept/`, `apps/web/src/lib/provider-journey/` → zero hits), so the platform cannot learn which vertical the applicant is in.
- **The requirement vocabulary that should drive it already exists.** `apps/core/internal/policy/vertical.go:40-52` holds the typed per-vertical requirement lists — `license_number`, `certification_body`, `license_expiry` for the regulated verticals, and an EMPTY list for the unregulated one — each with a human `Label` and an `Expires` flag. Measured 2026-10-22: `Requirements`, `IsRegulated` and `ParseVertical` have **zero non-test callers**; the vocabulary is inert, and this ticket's form is one of the two consumers that will make it live (the other is [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)'s server-side validation).
- **The current client call is the wrong shape and points at a route that does not exist.** `apps/web/src/lib/provider-journey/api.ts:378-387` — `submitEvidence({licenseNumber, certificationBody, expiryDate})` → `POST /api/v1/providers/join/evidence`. That path is called nowhere else in the repo and is served by nothing: no gateway controller serves `/api/v1/providers/join/evidence` (the gateway's controllers are auth `v1/auth/*`, discovery `v1/discovery/*`, audit `v1/audit/*`, tenant-journey `v1/tenants/*`, health, root — `apps/gateway/src/app/app.module.ts:11-21`), and the core HTTP surface registers only read-only `/api/v1/availability*`. **This ticket fixes the CLIENT CONTRACT, not the route** — the provider-journey transport is an uncut follow-up named in Risks.
- **A precedent for the trap this ticket must avoid.** TKT-050a's frontend bars were jest-level against a mocked client (`apps/web/src/app/provider/join/page.spec.tsx:11` mocks `@/lib/provider-journey/api`), so they proved the page renders and calls the client — not that a route exists. The same ticket's AC1 (`TKT-050a:51`) never asked for a vertical, which is why a regulated-only form closed green. The contract bar here is therefore stated explicitly as a CONTRACT (the request shape), with the route named as somebody else's slice.
- **The uniform-onboarding ruling governs the UX.** [TKT-103:54](TKT-103-vertical-policy-approval.md): *"Every provider joins by the same path; the vertical decides only WHAT PROOF is required, never WHETHER one may join."* One page, one submit — the difference is data, not a branch the UI takes.

## Scope

- In scope:
  - **NO vertical field on this form** — the vertical-subject ruling is in (ADR-038 D1/D3): the vertical is the TENANT's declared vertical and the provider's declared practice is inform-only, so the applicant names no vertical and narrows no requirement set. (The decision log rows that proposed a conditional field are superseded — see the 2026-10-22 superseding row.)
  - The **requirement-list rendering**: one labelled input per effective requirement, keyed by the requirement key, with the requirement's own label, and an expiry field where the requirement says it expires.
  - The **zero-requirement case**: an unregulated vertical renders NO evidence inputs and shows self-attestation copy instead.
  - The **submit body**: `{ evidence: Record<string, string> }` — keyed by requirement key, and nothing else. The shape is fixed by [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) §2.
  - The **client function** that carries that body, replacing `submitEvidence`'s fixed three-field shape.
  - The **validation display** for the server's refusal: the missing/surplus key list is rendered in the page's error region.
- Out of scope / non-goals:
  - **The HTTP route and the server that serves it** — the provider-journey transport ticket (uncut; named in Risks). This ticket fixes the request shape and the client function; the URL it calls is the transport ticket's to pin, and this ticket keeps the URL in ONE place (the client module) so the swap is one line.
  - **The server-side validation, the vertical resolution, the release decision** — [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md).
  - **The verification columns** — [TKT-103e](TKT-103e-verification-columns.md).
  - **The org-member invite-accept page** (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) and the org path generally — TKT-050's slice, unchanged.
  - **Document upload, file capture, drag-and-drop evidence** — no storage path exists ([TKT-103:104](TKT-103-vertical-policy-approval.md)); this form collects typed values, not files.
  - **The T2 join-policy review** — [TKT-103c](TKT-103c-t2-join-policy-review.md) owns showing a policy to a joiner beside invites.
  - **The tenant-admin inbox** — [TKT-103b](TKT-103b-console-inbox.md).

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | -------------------------- |
| The intake request/response contract (`{evidence}` ⇄ `{vertical, requirements, missing, attached}`) | consumes it as fixed by TKT-103d | [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the contract; this ticket must not re-derive it |
| `policy.EvidenceRequirement` (`key`, `label`, `expires`) | renders the key/label/expires it is given | TKT-103a owns the vocabulary; the page never hardcodes a field name |
| The intake HTTP route | keeps the URL in ONE place in the client module | the uncut provider-journey transport ticket owns the route and the URL |
| `apps/web/src/lib/provider-journey/api.ts` | changes the request shape and the client function | TKT-050a owns the existing client's other calls (invite accept, profile, availability) — this ticket touches only the intake call |

## Implementation details

The details this ticket COMMITS TO.

### 1. There is NO vertical field on this form

- The page carries **no vertical input, no industry input, and no requirement key of its own**. The vertical is the marketplace tenancy's declared vertical ([ADR-038](../adr/ADR-038-vertical-policy-subject.md) D1/D3); the provider's own declared practice is an inform-only profile attribute (`authz.ProviderProfile.ServiceTypes`) and never selects a requirement set.
- The requirement list is fetched from the server on load and rendered as returned. The page does not pre-render a generic set of fields and does not filter a static list locally.
- **The tenancy binding (ADR-038 consequence 11, revision round 1):** the list is fetched in the **tenant-channel context of the marketplace the joiner is applying to**. The page carries **no tenancy field** and no vertical field — the server resolves the tenancy from the channel the joiner arrives through, never from a request value.
- The page never shows the applicant a regulated-or-unregulated verdict, and never implies the provider chose anything about the policy.

### 2. The requirement-list rendering

- The page renders one input per entry in the response's `requirements` array:
  - the input's **`name` and form key are the requirement's `key`** (`license_number`, `certification_body`, `license_expiry`) — never a positional or display-derived key;
  - the visible **label is the requirement's `label`** from the server (`Professional license number`, …) — the page carries no copy of its own for these fields;
  - when `expires` is true the input is a **date input** (`type="date"`); otherwise a text input;
  - each input has an associated `<label htmlFor>` (the accessible name is the requirement label) and the inputs are rendered inside a labelled `<fieldset>`/legend so the group is announced.
- **Zero requirements → zero evidence inputs, and the page distinguishes the TWO reasons.** (i) The provider holds a provider identity row in a tenancy whose resolved list is EMPTY → the self-attestation copy ("no documents are required"), and the submission is `evidence: {}`. (ii) The provider holds NO provider identity row in any tenancy (`attached: false`) → a different copy saying the marketplace's requirements are asked once the provider joins a marketplace; the page submits `evidence: {}` and asserts no marketplace-specific attestation, because there is no marketplace to attest to. **The re-collection expectation is part of this copy: the marketplace's requirements are asked AT ATTACH, not now** — the empty list here is a deferral, never a permanent exemption (ADR-038 consequence 11).
- The requirement list is fetched from the server and rendered as returned: the page does not pre-render a generic set of fields and does not filter a static list locally. (The tenant-subject ruling is in: the list is fetched on load, in the tenant-channel context of the marketplace being applied to.)
- If the server answers with a refusal (missing keys, surplus keys), the page renders the returned key list in its existing error region (`role="alert"`), naming each key.

### 3. The submit body and the client function

- The submit body is exactly `evidence`, keyed by requirement key — and nothing else:
  ```json
  { "evidence": { "<requirement key>": "<value>", ... } }
  ```
  `evidence` contains ONLY the keys the server's requirement list demanded. No key is added, renamed or dropped client-side, and **no vertical or industry key is ever sent**.
- The client module (`apps/web/src/lib/provider-journey/api.ts`) exposes ONE intake function with this shape, replacing the fixed-three-field `submitEvidence`:
  ```ts
  export interface IntakeRequirements { key: string; label: string; expires: boolean }
  export interface IntakeResponse {
    vertical: string;
    requirements: IntakeRequirements[];
    missing: string[];
    attached: boolean;
  }
  export interface IntakeRequest {
    evidence: Record<string, string>;
  }
  ```
  and two functions: one that returns the effective requirement list, one that submits the bundle. Both call the same endpoint path, which stays defined **once** in the module so the transport ticket's URL swap is a one-line change.
- **The route is not pinned by this ticket.** The URL currently used (`/api/v1/providers/join/evidence`) is served by nothing; the transport ticket will pin the real one. This ticket keeps the existing URL in the module so nothing else has to change when it does, and the Risks name the dependency.

## Prerequisites

- **No live infrastructure is required.** The bars are jest-level (`npx jest --config jest.config.cts`) plus a static grep — the same shape TKT-050a and TKT-050 used for the frontend slice.
- **The endpoint does not exist yet**, so the page's runtime behaviour against a real backend is unproven by this ticket's bars. That is stated in Risks, not hidden.

## Plan

1. **frontend-dev:** add the requirement-list rendering to `apps/web/src/app/provider/join/page.tsx`, driven by the server's response (Implementation details §2), including both zero-requirement cases (the unregulated tenancy, and the unattached provider) and the re-collection expectation.
2. **frontend-dev:** change the client module's intake function to the contract shape in §3 (request `{evidence}`; response `{vertical, requirements, missing, attached}`), keeping the URL defined once in that module.
3. **frontend-dev:** add the page specs (AC1, AC2, AC3) and the client-shape spec; no mock data outside `*.spec.*` files.
4. **frontend-qa / frontend-testing:** run the scoped gates below; record the implementation-detail grade and the results in `## Audit`.
5. **devops-qa:** the doc-integrity gate — the FINAL gate, read-only.
6. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as `TKT-103f`, a separate child of TKT-103, rather than folding the form into TKT-103d | TKT-103d is the backend/policy lane (vertical resolution, the release decision, the audit); the form is the frontend lane with its own jest suite and its own close bar. One ticket = one lane. Folding the page into the policy ticket would gate a green policy slice on a page, and would repeat the mistake TKT-050a recorded when it scoped the solo intake out of TKT-050. | Fold the form into TKT-103d (rejected: two lanes, one close bar; the AC bar would become the least-checkable part of the ticket); extend TKT-050a's closed bar (rejected: it is `done`, and its bar never asked for a vertical) |
| 2026-10-22 | The vertical claim is a FREE-TEXT input, not a select | The vocabulary is greenfield — `general`, `healthcare`, `legal` (`policy/vertical.go:14-22`) — and the server maps free text with a fail-closed fallback for anything unrecognised (`ParseVertical`, `vertical.go:88-98`). A select would freeze the vocabulary in the UI at three values, leak which verticals are regulated to every applicant, and make the fail-closed path unreachable: an applicant in an industry not on the list could not apply at all. Free text keeps the mapping server-side and keeps the fail-closed path reachable. | A select of the three verticals (rejected: freezes a greenfield vocabulary, leaks the regulated/unregulated split to every applicant, and removes the fail-closed path); a free-text field with a client-side validation that rejects unknown values (rejected: the client cannot know the vocabulary without freezing it, and a client-side rejection is a client-side policy) |
| 2026-10-22 | The evidence fields are rendered FROM the server's requirement list, never from a static list in the page | The requirement set is the policy's output (TKT-103a), and a tenant may relax it (`policy.Engine.SetOverride`, `precedence.go:82-95`). A page with its own field list would show a regulated form to an unregulated applicant and would not follow a tenant's override — exactly the "vertical difference as data the engine reads" the ruling requires. Rendering from the list makes the page a pure function of the policy's answer. | Keep the three hardcoded fields and add a conditional (rejected: that is a branch the UI takes on the vertical — precisely what TKT-103:54 forbids, and it duplicates the policy table in the UI); render all fields and let the server ignore the extras (rejected: the server REFUSES surplus keys, so the form would break; and it hides the vertical mismatch) |
| 2026-10-22 | The route/URL is NOT pinned by this ticket; the client module keeps it defined once | Measured 2026-10-22: no gateway controller and no core route serves the intake endpoint, and the provider-journey transport is an uncut, wider slice. Pinning a URL here would freeze a route that the transport ticket owns and would have to be unpinned when it lands. Keeping the URL in ONE place in the client module means the transport swap is a one-line change, and the form's contract (the request and response shape) — the part that actually matters — is pinned and testable. | Pin the URL here (rejected: it is the transport ticket's decision, and freezing it creates a second, competing contract); route the page through a Next.js API proxy here (rejected: that IS the transport ticket's work, and doing a slice of it here would split the transport ownership across two tickets) |
| 2026-10-22 | **SUPERSEDES the 2026-10-22 rows "The vertical claim is a FREE-TEXT input, not a select" and the conditional-field rewrite: the vertical field is DELETED, not conditional.** The form carries no vertical input; the vertical is the marketplace tenancy's declared vertical and the provider's declared practice is inform-only. The requirement-driven rendering, the keyed submit body, the two zero-requirement cases and the refusal display are unchanged. | The architect's ruling (ADR-038 D1/D3) settles the subject: the requirement set is selected by the TENANCY and the provider's own practice never selects one. A field that asks the applicant to name their vertical is a field that lets the party being policed choose its own proof bar — the self-assertion this family rejects for bookability, visibility and eligibility — so the field does not survive in any form, conditional or not. The "free text, not a select" rule died with the field it governed; the requirement keys still come from the server and are still rendered by key, so no field name is hardcoded either way. | Keep a vertical field, conditional on the ruling (rejected: the ruling is in, and the field's whole purpose was to let the applicant influence the requirement set); render the vertical read-only as an applicant attribute (rejected: it would show the applicant a regulated-or-unregulated verdict, which implies a legal determination the platform does not make); keep the claim but ignore it server-side (rejected: a field that does nothing is a lie to the applicant and a trap for the next reader) |
| 2026-10-22 | The ACs are jest-level against a mocked client, and the ticket says so on its face | The endpoint does not exist (measured 2026-10-22), so no frontend bar can prove the round trip. TKT-050a's green frontend bars proved exactly this much — the page renders and calls the client. Rather than pretend otherwise, the bars assert the CONTRACT (request shape, keyed evidence, requirement-driven rendering) and the Risks name the transport dependency explicitly, so a reader of the green bars cannot mistake them for a working end-to-end intake. | Write the ACs as "the endpoint exists" (rejected: unfalsifiable by this ticket — it would be satisfiable only by opening another ticket, which the AC standard forbids); skip the frontend slice until the transport lands (rejected: the contract shape is worth fixing now, and the transport may take longer than the policy work) |
| 2026-10-22 | **SUPERSEDES the 2026-10-22 rows "The vertical claim is a FREE-TEXT input, not a select" and "The evidence fields are rendered FROM the server's requirement list, never from a static list in the page": the applicant-declared vertical field is now CONDITIONAL on the vertical-subject ruling, and the free-text-not-a-select rule survives only if a field survives.** The requirement-driven rendering, the keyed submit body and the refusal display are unchanged. | The claim field was pinned because [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) pinned the applicant-claim model — and that model does not survive the corpus's own architecture: the precedence engine's only actor is the tenant admin (`policy.Engine.SetOverride`, actor `"b2:<tenant-id>"`, `precedence.go:82-95`), the approver is the tenant's B2 admin of the scope the provider joins (`TKT-103:21`), the read-path predicate is per-tenancy (`policy/predicate.go:15-19`), the provider row is tenant-schema-scoped (`tenant_template.providers`), and the tenant already declares an industry at onboarding (`tenants.industry`). A form that asks the applicant to name their own vertical is a form that lets the applicant pick their own proof bar — the self-assertion this family rejects everywhere else. And the sharp edge the claim model hid: a solo independent's tenancy IS their own `ind_` scope, so "the tenant sets the policy" degenerates into self-approval, which is why the ruling must settle the subject rather than the form guessing it. | Keep the vertical field pinned (rejected: it is the surface of a question the corpus does not answer, and a pinned field would be implemented before the answer lands); remove the field outright (rejected: equally a decision — under the applicant-subject ruling the field is needed and the narrowing rule matters); freeze a select (rejected: freezes the greenfield vocabulary and makes the fail-closed path unreachable) |
| 2026-10-22 | **SUPERSEDES the row above: the applicant-declared vertical field is DELETED, not conditional.** The vertical-subject ruling is in (ADR-038 D1/D3): the vertical is the TENANT's declared vertical and the provider's declared practice is inform-only, so this form carries no vertical field and AC1 asserts its absence. The row above, which ruled the field CONDITIONAL on the ruling, is withdrawn; **this ticket's last word is the deletion.** | The rule is settled, so a ticket may not keep a branch for it. A field that asked the applicant to name their vertical would let the party being policed choose their own proof bar — the self-assertion this family rejects for bookability, visibility and eligibility (TKT-103:55,57). | Keeping a conditional field (rejected: the condition is resolved; a ticket that keeps both branches instructs an implementer to choose); naming a vertical in a client field (rejected: the same self-assertion) |

## Acceptance criteria

- [ ] **AC1 — the form carries NO vertical field, and the submitted body carries nothing but `evidence`.** Pass bar: `cd apps/web && npx jest --config jest.config.cts "provider/join" --reporter=line` → exit 0; *(new)* spec asserting the page renders **no** input whose `name` or form key is `vertical`, `industry` or any vertical key, and that the captured request body has exactly one key — `evidence` — with no other key present.
- [ ] **AC2 — the evidence fields are rendered from the server's requirement list.** Pass bar: same jest command → exit 0; *(new)* spec asserting the requirement list `[{key: "license_number", label: "Professional license number", expires: true}]` renders exactly one input named `license_number` with the accessible name "Professional license number"; *(new)* spec asserting a requirement with `expires: true` renders `type="date"`.
- [ ] **AC3 — the two zero-requirement cases render no evidence input and are distinguishable.** Pass bar: same jest command → exit 0; *(new)* spec asserting an empty `requirements` array with `attached: true` renders **no** input whose name is in the evidence set and submits `evidence: {}`; *(new)* spec asserting an empty `requirements` array with `attached: false` renders no evidence input AND renders the unattached copy (a different text node from the self-attestation copy) — the two cases must not be indistinguishable to the applicant.
- [ ] **AC4 — the submit body is keyed by requirement key.** Pass bar: same jest command → exit 0; *(new)* spec asserting the captured request body's `evidence` is `{ "<requirement key>": "<value>" }` — the key is the requirement's key, and no key outside the requirement list is present.
- [ ] **AC5 — the server's refusal is rendered.** Pass bar: same jest command → exit 0; *(new)* spec asserting a response carrying `missing: ["license_expiry"]` renders that key inside the page's `role="alert"` error region.
- [ ] **AC6 — no mock data outside spec files, and no hardcoded evidence field names.** (The catalogue's keys are the eight verticals' lists, not the three the shipped table carried.) Pass bar: `grep -rniE "mock|fixture|stub|placeholder" --include="*.tsx" --include="*.ts" --exclude="*.spec.tsx" --exclude="*.spec.ts" apps/web/src/app/provider/join` → exit 1, zero matches. Pass bar: `grep -rniE "license_number|certification_body|license_expiry|business_registration|registering_authority|registered_practitioner_name|credential_type|credential_number|credential_body" apps/web/src/app/provider/join/page.tsx` → exit 1, zero matches (the field names live in the policy package, not in the page). The Verification block's grep must carry ALL NINE keys, not three.
- [ ] **AC7 — the scoped frontend gate.** Pass bar: `cd apps/web && npx jest --config jest.config.cts "provider/join" --reporter=line` → exit 0 with every test PASS; the existing `provider/profile` and `provider/availability` suites are unaffected (`npx jest --config jest.config.cts "provider" --reporter=line` → exit 0).
- [ ] **AC8 — static analysis and the doc-integrity gate.** Pass bar: `cd apps/web && npx tsc --noEmit` → exit 0, no errors. Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 for this ticket's own findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/web && npx jest --config jest.config.cts "provider/join" --reporter=line
cd apps/web && npx jest --config jest.config.cts "provider" --reporter=line
cd apps/web && npx tsc --noEmit
grep -rniE "mock|fixture|stub|placeholder" --include="*.tsx" --include="*.ts" --exclude="*.spec.tsx" --exclude="*.spec.ts" apps/web/src/app/provider/join ; test $? -eq 1 && echo NO_MOCK_DATA
grep -rniE "license_number|certification_body|license_expiry|business_registration|registering_authority|registered_practitioner_name|credential_type|credential_number|credential_body" apps/web/src/app/provider/join/page.tsx ; test $? -eq 1 && echo NO_HARDCODED_FIELDS
node scripts/gate-doc-integrity.mjs
```

## Files touched (TKT-103f)

| File | Change | Commit |
| ---- | ------ | ------ |
| (filled at close, with the 40-char SHAs) | | |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (QA rows in gate order: test → static → doc integrity → close) | | | |

## Risks / open questions

- **The vertical-subject ruling landed 2026-10-22 and this form carries no vertical field.** The rules that governed the old §1 (the free-text-not-a-select rule, the claim semantics) died with the field they governed. The requirement-driven rendering (AC2), the two zero-requirement cases (AC3), the keyed submit body (AC4), the refusal display (AC5), the no-mock-data and no-hardcoded-field bars (AC6) and the scoped gates (AC7, AC8) are unchanged.
- **The unattached-provider copy is this ticket's copy** and must be written from the product ruling — it says the marketplace's requirements are asked once the provider joins a marketplace. The tenant-facing consequence copy (which states whether an administrator of that tenancy reviews providers) belongs to the tenant onboarding surface, not to this page.
- **The vertical-subject ruling is IN (ADR-038 D1/D3) and this ticket is no longer blocked on it.** The TENANT is the subject of the vertical — the architecture's own model (the precedence engine's only actor is the tenant admin; the approver is the tenant's B2 admin; the predicate is per-tenancy; the provider row is tenant-schema-scoped) — so this form carries **no vertical field at all** and AC1 asserts its absence. The decision-log row that ruled the field CONDITIONAL is superseded by the later row, and the ticket's last word is the deletion. The requirement-driven rendering (AC2), the zero-requirement case (AC3), the keyed submit body (AC4), the refusal display (AC5), the no-mock-data and no-hardcoded-field bars (AC6) and the scoped gates (AC7, AC8) are unaffected and stand as written.
- **The endpoint does not exist, so these bars prove the CONTRACT, not the round trip.** Measured 2026-10-22: no gateway controller and no core route serves the intake endpoint, and the provider-journey transport slice is **uncut and unowned**. Until it lands, a green TKT-103f does NOT mean a provider can join. The Supervisor should cut the transport slice (gateway provider-journey controller + core handlers for invite-accept/decline, profile, availability writes and the intake route + the `x-enroll-audience` plumb-through), and name the owner here when it is cut.
- **The "regulated vs unregulated" verdict is deliberately invisible to the applicant.** The page renders the requirement list the server returns and does not label the vertical as regulated. If product wants the applicant to SEE why they were asked for a licence (or to see that they were not), that is a copy decision and belongs to the doc lane ([TKT-103c](TKT-103c-t2-join-policy-review.md)'s plain-language rule). This ticket ships the neutral behaviour.
- **Copy ownership.** The field labels come from the server (the policy package's `Label`), so this ticket writes no copy for them. The surrounding explanatory copy on the page is this ticket's, and must stay plain-language.
- **No file upload.** Evidence is typed values only; document capture is blocked on the storage path ([TKT-103:104](TKT-103-vertical-policy-approval.md)).
- **The workspace is dirty with other lanes' work; stage only owned files** (path-scoped `git add`, never a swept index).
