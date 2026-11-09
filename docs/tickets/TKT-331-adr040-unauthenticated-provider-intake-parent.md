<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-040 unauthenticated provider intake (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Implement [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) end-to-end: anonymous `SubmitEvidence` with gateway-forced tenancy, a pending submission record instead of a membership row, approval as sole row producer, and the D7 journey to bookable — via the six lettered children below, each independently landable and gateable.

## Background / context

[ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) is **accepted** (Status `accepted`, 2026-11-08). It rules D1–D7: anonymous intake (D1), gateway `x-tenant-id` tenancy (D2), pending record `ProviderEvidenceSubmission` (D3), release deferred (D4), `SubmitEvidence`-only scoping (D5), no-oracle + duplicate (D6), and the ordered ledger Steps 1–8 (D7). Ticket consequences name TKT-293j superseded whole, TKT-293d contract reversal + rename ripple, TKT-293g exemption removal, and mint removal. The landed chain (TKT-293d/293g/293j, all `done`) authenticates a hop that is intended anonymous; this parent tracks the full replacement. ADR-038 D4/D5/D6d/D6g (release model) are cited, never rewritten.

## Scope

- In scope:
  - Sequencing and cross-child handoffs for TKT-331a–TKT-331f; the parent's own end-to-end proof (AC1).
  - ADR-040 Deferred rows still open at close: release-transaction carrier (blocked on ADR-038 Deferred item 2), abuse controls, config key name, 293j delete-vs-keep ruling — each owned by its child, summarized here.
- Out of scope / non-goals:
  - No code in this parent: children carry all implementation.
  - No TTL on pending records (D7 Part 2: deferred, owner `security`).
  - No amendment to ADR-040 (byte-frozen accepted record).

### Scope boundary (interfaces consumed)

| Interface consumed | This (parent) owns | Owning child owns |
|---|---|---|
| End-to-end journey proof | AC1 composed run | Children own their slice proof; parent only composes them |
| Child sequencing | Order a→f, parallel wave rule | Each child closes on its own ACs alone; no child gates another's close |

## Implementation details

- Decomposition (committed, provisional pending PM promotion pre-flight): **parent + six lettered children** — TKT-331a pending-record schema (D3), TKT-331b Core anonymous intake (D1, D2b–d, D5, D6), TKT-331c gateway forced tenancy + rename ripple (D2a, consequence 2), TKT-331d 293j/293g removal + web rename (consequences 1, 4, 5 + 293f), TKT-331e redemption-token store (D7 Step 1 store), TKT-331f approval-send + redemption + link page (D7 Steps 1–2, URL posture). Rationale: one ticket = one lane, one close bar; a separate top-level set would lose the parent's composed proof and make revert ordering implicit.
- Release promotion (D4) is **not** a child: its carrier is deferred in ADR-040 (owner architect with backend-lead; trigger ADR-038 Deferred item 2 landing). The parent closes only when the D4 row is resolved or explicitly carried as a named follow-up — recorded at close, never assumed.

## Plan

1. Cut this parent + TKT-331a–331f as draft (this commit); promotion pre-flight runs next session.
2. Wave 1 (parallel, max 2 running): TKT-331a (schema) + TKT-331b (Core intake, needs 331a's row shape as a read contract only). Wave 2: TKT-331c + TKT-331e. Wave 3: TKT-331d + TKT-331f. Letters encode order; each closes on its own ACs.
3. Each child close appends a handoff line to the subticket map below in the same commit.
4. QA gate (owner: testing + QA agents + team lead): scoped per runtime, never corpus-wide — Go: `go test ./apps/core/internal/providerjourney/ ./apps/core/internal/models/ ./apps/core/internal/provision/ ./apps/core/internal/journey/ ./apps/core/internal/authz/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/models/ ./apps/core/internal/provision/ ./apps/core/internal/journey/ ./apps/core/internal/authz/`; TS: `npx tsc --noEmit` (apps/gateway) + `npx jest src/provider-journey` (apps/gateway) + `npx tsc --noEmit` (apps/web touched paths) + `npx eslint apps/gateway/src/provider-journey`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Parent + six lettered children (331a–331f), not seven top-level tickets | The template mandates lettered children for a multi-slice feature: the parent keeps goal + map + the composed end-to-end proof, and `gate-ticket-uniqueness` treats lettered children as sharing the numeric ID by design. Top-level tickets would each need their own AC1-equivalent composition proof, duplicating the journey run six times. | Seven top-level tickets — rejected: no single owner of the composed journey; revert order implicit. One monolithic ticket — rejected: mixes database, Core, gateway, and web lanes, violating one-lane-one-close-bar. |
| 2026-11-09 | D4 release transaction is not a child; carried as the parent's closing condition | ADR-040 explicitly defers the carrier (no handler exists; `VerificationWriter` touches only the membership row) with owner architect + backend-lead and a trigger (ADR-038 Deferred item 2 lands). Cutting a build ticket for a deferred carrier would invent the contract the ADR refuses to invent. | A 331g release child now — rejected: invents a carrier ADR-040 defers. Silently closing the parent without it — rejected: leaves the sole-producer rule unproven. |
| 2026-11-09 | Priority P3 for parent and all children | README bands: P3 = enabling work on an accepted decision, nothing currently broken. Matches the TKT-293d/293g/293j precedent (all P3). Not P0/P1: no live breach or wrong answer to a real caller today. | P1 — rejected: no live-path defect. P5 — rejected: this is product behavior change, not enablement. |
| 2026-11-09 | Pass-2 fix (technical + lifecycle): AC1 split into AC1, AC2, AC3 each with its own exact command; Verification placeholder replaced by the composed run; Plan QA gate pinned to scoped suites per runtime | A compound AC with a placeholder Verification section is a HOLD ground under the draft-promotion loop: one box carrying three outcomes cannot be ticked independently, and a Verification block that says the implementer pastes the run later has no executable bar. Splitting gives each outcome its own pass bar and the composed run names its commands now. Corpus-wide go test cannot be this slice close bar because it sweeps unrelated packages. | Keeping one compound AC1 — rejected: not mechanically checkable per outcome. Deferring Verification to close — rejected: placeholder bar, vacuous at review time. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-09 | Files-touched Commit backfill: every 'this commit' cell in the Files-touched table replaced with the full 40-char SHA de3b2cd0055e400e6deeb9e7579fd5e025a57cfb | A placeholder is not traceability, so the landed commit identity is recorded in the Commit column itself; Parent Files-touched rows name the cut act only and take the cut SHA de3b2cd0055e400e6deeb9e7579fd5e025a57cfb, verified by git show --stat as the nine-file cut commit; the promotion act e3dcb35b45664ffaa99dbfc5b0e66dbf1a2fb78d is recorded here because no Files-touched row names it, and the 331d placeholder stays because its planned files were not landed by siblings (server.go, provider-journey.module.ts and web provider-journey files absent from all five implementation commits) | Leaving the placeholder — rejected: a reader cannot resolve which commit landed the file. Rewriting prior decision rows — rejected: decision logs are append-only, so this row is a new dated addition and only the Commit column cell text changes. |
| 2026-11-09 | POST empty-list refusal fix landed as a TKT-331k follow-up slice (recorded here in the parent, not as an Audit row on 331k): SubmitEvidence resolves the tenant vertical via ResolveVerticalForTenancy instead of DefaultVertical, empty tutoring set skips evidence validation and seals email, unknown tenancy keeps the generic deny | Verified root cause at evidence.go:140-144: DefaultVertical resolution + len==0 refusal 400s every tutoring submission before seal, while GET (TKT-331k) already resolves tenancy-vertical and returns the empty list verbatim. Mirroring the landed GET pattern aligns POST with GET, keeps OpenTenant/duplicate/seal unchanged, and production already wires TenantIndustry in server.go pjDeps | Adding an Audit row to 331k (rejected: 331k is the GET slice and its AC8 pinned POST-unchanged; this follow-up supersedes that pin) • New top-level ticket (rejected: permission-family microfix belongs in the 331 family decision log) |
| 2026-11-09 | Empty-set automatic release landed inline in SubmitEvidence (user ruling; no new carrier, no review queue, no backfill): empty set → approval-send hook → single-transaction release (membership verified + provider active + pending hard-deleted); non-empty set keeps pending_review exactly as before | `policy.ReleaseDecision(Attached:true, set)` is the designed empty-list trigger (ADR-040 D4/D6, `policy/release.go`); the release mirrors the landed enrollment writer's SQL shape (authz `tenant_identity_bun.go`) via a new `AutoReleaseWriter` seam + `BunAutoReleaseWriter` in `providerjourney/auto_release.go`, following the `BunVerificationWriter` pattern — no new tables, no invented importer. Send runs BEFORE the release (ADR-040 D7 Step 2 pinned order: the send reads the pending_review row the release deletes); a send failure fails closed with pending intact and no grant. Tenant-local user id derives deterministically from (tenant, email_lookup) so duplicate-key re-submission converges with no double membership. Anchor binding is the email_lookup on the approval-send token row (ADR-040 D7 Step 1), NOT a minted anchor: mailbox possession is proven only at click (D7 Step 3), tenant tables carry no anchor join by unlinkability design, and minting identity from an unverified anonymous email is pre-hijacking. Nil AutoRelease fails the empty path UNAVAILABLE before the pending insert. SendApprovalLink stays nil in prod (no production Bun adapter for journey approval-send stores exists) — release-without-notification, recorded here, not hidden. | Human-review queue for empty sets (rejected: user ruling — the empty list is the designed automatic-release trigger, review adds nothing when no evidence exists) • Minting an anchor row at submission (rejected: identity without mailbox proof; violates the no-anchor-join unlinkability pin) • Running the send inside the release tx (rejected: its store reads committed pending rows and SMTP is an external side effect — ADR pins send-before-release as a distinct unit) • Backfilling existing pending_review tutoring rows (rejected: no backfill per ruling; existing rows stay reviewable) |
| 2026-11-09 | Minted redemption token returned in the SubmitEvidence response on the auto-release path (user ruling, recorded here not as a 331k Audit row): proto `SubmitEvidenceResponse.redemption_token = 2` (field 1 `submission_id` unchanged, field 2 verified free), generated Go stub regenerated (`provider.pb.go` tracked, committed; TS stub gitignored, regenerated locally), `journey.SendApprovalLink` seam extended from `error` to `(string, error)` returning the bare token, `providerjourney` carries it in the SAME response, gateway forwards `redemption_token` (omitted when empty), web `/provider/join` routes to the link page `?token=` when present | Mint verified first: no mint exists in `auto_release.go` — the only mint is TKT-331f's approval-send (`journey/approval_send.go`, 32B crypto/rand, SHA-256 hash committed, plaintext previously discarded after the email). Extending that seam is the smallest change that reaches the minted token. Deviation recorded: the send-before-release order (send reads the pending_review row the release deletes) means the plaintext is carried only in `SubmitEvidence`'s call scope between send and response construction — never persisted (hash only, TKT-331e), never logged. Prod `SendApprovalLink` is still nil (no production Bun adapter for the approval-send stores), so the field is empty in prod until that adapter lands — release-without-notification unchanged, not hidden. General path response unchanged: field omitted at the gateway, empty at Core. | Minting a second token in the release transaction (rejected: two valid tokens per submission, breaks the one-fresh-row rotation invariant) • Returning the token only via email (rejected: user ruling — same response) |
| 2026-11-09 | Production SendApprovalLink adapter wired (this commit, Refs: TKT-331k): tenant-scoped Bun stores for the journey approval-send seams (`journey/approval_send_bun.go`: pending read + single-transaction rotation/insert + list, explicit columns, hash-only) and the per-call hook `providerjourney.NewProductionSendApprovalLink` (tenant from the call's TenantContext, same `tenantDBOpener` opener, nil decrypt/mailer select the journey production defaults), wired in server.go pjDeps so the tutoring POST returns a non-empty `redemption_token` in prod | Verified root cause at server.go pjDeps: `SendApprovalLink` was nil in prod (no Bun adapter for the approval-send stores), so evidence.go skipped the send and the field was empty. The hook signature carries only submission_key, so tenancy must come from ctx — the interceptor-attached TenantContext SubmitEvidence itself receives — via the same directory-resolved opener as the pending write (never a derived schema). Reusing the landed `journey.SendApprovalLink` mint (32B crypto/rand, SHA-256 hash-at-rest, submission_key/email_lookup copies only per 331f) keeps one mint and the rotation invariant; no migration (TKT-331e table exists). | Second mint in the release tx (rejected: two valid tokens) • Cross-tenant search by submission_key (rejected: permission-family dedup keys are caller-supplied and collide across tenants; schema is the isolation) • Changing the hook signature to carry the handle (rejected: ctx already carries the tenancy SubmitEvidence enforces; smaller seam change) |
| 2026-11-09 | Redemption token accepted as the credential at the accept endpoint (user ruling; Core half, Refs: TKT-331i): new ProviderJourneyService RPC `AcceptRedemption` (proto `AcceptRedemptionRequest{redemption_token, record}` / `AcceptRedemptionResponse{accepted}`; Go stubs regenerated via `make proto`) consuming `provider_redemption_tokens` by SHA-256 hash-at-rest, single-use (guarded `consumed_at IS NULL` consume), tenant-matched structurally (lookup on the attached tenant's schema-scoped handle) | The redemption token is the claim proof on this journey, not a Bearer JWT (user ruling): a token-bearing accept must not 401. The RPC joins the anonymous tenancy branch in `jwt_tenant_interceptor.go` (SubmitEvidence/GetIntakeRequirements pattern) and is deliberately NOT in the JWT enforced set — every other endpoint's JWT rule is unchanged (enforced-set test pins AcceptRedemption OUT and Search IN). Token check runs before any identity work: hash → validate (unconsumed, unexpired, email_lookup present) → consume atomically → bind `email_lookup` from the token row (never a caller-supplied email; a row with no email_lookup refuses generically — the auto_release deviation note's binding source). The OPAQUE ceremony already ran client-side (wizard: enrollFinish → acceptInvite); the accept validates the record (present, ≤ MaxOpaqueRecordBytes) so it proceeds through the ceremony layering, and a record-less accept refuses without consuming. Every refusal — missing/invalid/consumed/expired/unbindable — is the one generic NotFound shape. New seam variant `authz.RedeemProviderSubmissionRecord` (store-explicit, returns the row; `RedeemProviderSubmission` delegates). Gateway/proxy transport for this RPC is TKT-331i AC5/AC6/AC8's lane (untouched here); the web `acceptInvite` body shape (AC4 `{record}`) likewise stays with 331i. | Weakening the JWT interceptor for other methods (rejected: scope is the accept path only) • Running `AcceptInvite` server-side on this RPC (rejected: its tenant-bound branch demands an invitations-table token; the redemption token row is the invitation, and the ceremony already minted the anchor — the token check's job is claim proof + binding) • Gateway route in this slice (rejected: TKT-331i's transport lane owns it; this slice is the Core credential endpoint it will call) |
| 2026-11-09 | Coverage audit cut TKT-331l/m/n/o (D4 general release, abuse controls + TTL, Step-6 obligation, config-key landing); D9 corrected as non-existent (ADR-040 carries D1–D7 only); wave-2 transport (331j) and Step-3 ceremony (331i Core half `1e0801e4` + transport half) merged explicitly, not duplicated | Atomic ruling-by-ruling audit (table in this ticket) found four unowned/partial rulings: the general D4 promotion (empty-set half landed via 331k slices, non-empty never promotes — `auto_release.go:8`), Deferred row 1 + the round-10 TTL deferral (no family owner), Step 6's undecided obligation (surfaces built, ruling absent), and Deferred row 2's unlanded config key (331c proposal only). Each gets one draft child with its own close bar; owned/existing rulings (Steps 4/7/8, Consequence 3, D2 guardrail 2) are recorded as no-build, not cut. | Duplicating 331j/331i scope for wave-2/Step-3 — rejected: both already own those halves explicitly. Cutting a D9 ticket — rejected: D9 does not exist in ADR-040. |
| 2026-11-09 | Same-token idempotent accept, different-token refused (user ruling; Refs: TKT-331i): `AcceptRedemption` now recalls the already-accepted shape when the SAME bare token is presented again after its row was consumed, without consuming again and without creating a second identity; a different token re-entering the accept path keeps the generic NotFound refusal | A retry of the accept leg after a lost response must not fail or double-create: the bearer re-asserting is the same holder, so recall is safe, and the recall only reads the consumed row (unexpired + bindable) — the guarded consume still runs exactly once, which also makes a concurrent double-submit converge. The recall lives in the handler on top of the seam, so `RedeemProviderSubmissionRecord` stays strict single-use for its other callers and TKT-331f AC5 stands unchanged. `SubmitEvidence` keyed dedup is already idempotent and untouched. | Making the authz seam itself idempotent (rejected: breaks the seam's single-use contract and its other callers) • Refusing every repeat including same-token (rejected: the user ruling — a retry would surface as invite-not-found after a successful enroll) • Recalling across different tokens (rejected: a different bearer gets the generic refusal, never another token's outcome) |

## Acceptance criteria

- [ ] AC1 — Anonymous composed submit: with children a–f landed on the sanctioned scratch venue (`pgtest`, port 15432; record and stop if unreachable, never improvise), `curl -s -X POST http://localhost:3000/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{}}'` (no `Authorization` header) → exit 0 and the response body contains `"submission_id"` with a non-empty UUID value.
- [ ] AC2 — Pending row persisted: on the same venue, `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT status FROM tenant_template.provider_evidence_submissions ORDER BY created_at DESC LIMIT 1;"` → exit 0 and the single row value is exactly `pending_review`.
- [ ] AC3 — Caller-supplied tenant refused: same venue, `curl -s -X POST http://localhost:3000/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{},"tenant_id":"00000000-0000-0000-0000-000000000000"}'` → exit 0 and the response body contains `INVALID_ARGUMENT`.

## Verification

```
AC1  curl POST /api/v1/providers/join/evidence (no bearer, Host-derived slug)  → exit 0, body contains "submission_id" with non-empty UUID
AC2  psql SELECT status FROM tenant_template.provider_evidence_submissions  → exit 0, single row = pending_review
AC3  curl POST same path with tenant_id body member  → exit 0, body contains INVALID_ARGUMENT
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md` + TKT-331a–331f + index rows | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-09 | backend-dev | Empty-set automatic release slice (this commit, Refs: TKT-331k): gofmt clean on touched files, `go vet ./internal/providerjourney/ ./internal/server/` exit 0, `go test ./internal/providerjourney/` ok (incl. 7 new/updated auto-release tests), server wiring test ok, staticcheck SA1019 clean on providerjourney; full `internal/server` package FAILs on 4 foreign tests (TestStoreWrappedKeys*LiveVenue, TestComposedSearch*) in other lanes' dirty files — reported, not fixed, foreign untouched; gateway/web untouched | Tutoring POST auto-releases (membership verified + provider active + pending absent + send once); general POST stays pending_review with zero release/send; duplicate keyed POST converges (one membership, one provider); nil writer fails closed pre-insert; send failure leaves pending_review with no grant. Prod SendApprovalLink hook stays nil (no production Bun adapter for journey approval-send stores) — disclosed in Decision log. |
| 2026-11-09 | backend-dev | Minted redemption token in SubmitEvidence response (this commit, Refs: TKT-331k): `go vet ./internal/providerjourney/ ./internal/journey/` exit 0, gofmt clean, `go test ./internal/providerjourney/` ok -count=1, `go test ./internal/journey/ -skip TestBunAdapterIntegration` ok (that venue integration test FAILs on missing `invitations` relation on the scratch venue — pre-existing environmental, unrelated files, foreign untouched), gateway `npx jest src/provider-journey` 3 suites/24 tests pass, web jest join+provider-journey 3 suites/22 tests pass, gateway+web `npx tsc --noEmit` exit 0, eslint touched TS clean; TS stubs regenerated locally (gitignored), Go `provider.pb.go` regenerated via `make proto` and staged | Tutoring POST response carries the minted token, valid exactly once at the accept seam (first redeem ok, second refused); journey approval tests assert the seam returns the bare token + no token on failure; gateway adapter forwards `redemption_token` iff non-empty; web routes to `/auth/provider-invite-accept?token=` iff present; general path response unchanged (no token). Prod hook still nil so the field is empty in prod until the approval-send Bun adapter lands — decision row records this. |
| 2026-11-09 | backend-dev | Production SendApprovalLink adapter (this commit, Refs: TKT-331k): gofmt clean on touched files, `go vet ./internal/journey/ ./internal/providerjourney/ ./internal/server/` exit 0, `go test ./internal/providerjourney/` ok (incl. 2 new prod-wiring tests), `go test ./internal/journey/ -skip TestBunAdapterIntegration` ok (incl. new Bun-store mint/rotation test), server wiring test ok (pinned SendApprovalLink provider); full `internal/server` package FAILs on the same 4 foreign tests (TestStoreWrappedKeys*LiveVenue, TestComposedSearch*) in other lanes' dirty files — reported, not fixed, foreign untouched | Tutoring POST on the prod-wiring path returns a non-empty redemption_token; the stored row is hash-only copying submission_key/email_lookup and the token redeems once; duplicate keyed POST returns the same submission_id with an empty token and no second row (duplicate path unchanged); hook without a tenant context fails closed with no opener call. Prod `redemption_token` is now non-empty in prod (decrypt/mailer production defaults). |

| 2026-11-09 | project-manager | Coverage audit: cut TKT-331l/m/n/o as draft (this commit, Refs: TKT-331); parent map + README mirrored; gates stamp-order, stamp-future, doc-integrity --quiet, uniqueness run before commit | No code, no ACs ticked, no promotion/implementation in this lane; new tickets stay draft |

## Risks / open questions

- Children b/c/f touch auth-adjacent anonymous surfaces; any scope creep re-adding a service-identity requirement on `SubmitEvidence` requires a new ADR (ADR-040 Ticket consequences §5).
- D4 carrier deferral may stall the composed AC1's approval half; the parent records whether AC1's approval leg is the release transaction or a test-only stub at close.

## Subticket map (landing SHAs)

| Child | Slice | Status | Landing commit |
| ----- | ----- | ------ | -------------- |
| TKT-331a | Pending-record schema (D3) | done | — |
| TKT-331b | Core anonymous intake (D1, D2b–d, D5, D6) | done | — |
| TKT-331c | Gateway forced tenancy + rename (D2a) | done | — |
| TKT-331d | 293j/293g removal + web rename | open | — |
| TKT-331e | Redemption-token store (D7 Step 1) | done | — |
| TKT-331f | Approval-send + redemption + link page (D7 Steps 1–2) | done | — |
| TKT-331g | Async post-activation embeddings+graph sync — ProviderActivated outbox worker (reparented from TKT-332; rides the D4 release transaction inside the family) | open | — |
| TKT-331h | Collect + seal email at anonymous intake (proto + gateway + Core) — fills ADR-040 D3 r9 `email_lookup`/`encrypted_email` on `ProviderEvidenceSubmission` | in-progress | — |
| TKT-331i | Provider redemption transport — OPAQUE ceremony layering under `acceptInvite` + gateway redemption route consuming `provider_redemption_tokens` via `RedeemProviderSubmission` (D7 Step 1/3, unbuilt Part 3) | draft | — |
| TKT-331j | Wave-2 invitations + provider profile transport — 5 `NOT_YET_SERVED` removals (invitations ×3 + profile ×2) through proxy/gateway/Core existing handlers | draft | — |
| TKT-331k | Tenant-vertical GetIntakeRequirements (mirror POST tenant resolution) — reparented from TKT-333 | in-progress | — |
| TKT-331l | General (non-empty) D4 release transaction carrier (cut by the 2026-11-09 coverage audit — D4 was half-owned: empty-set auto-release landed, general promotion unowned) | draft | — |
| TKT-331m | Anonymous-intake abuse controls + pending-record TTL decision (cut by the coverage audit — ADR-040 Deferred row 1 + round-10 TTL deferral, owner security, previously unowned) | draft | — |
| TKT-331n | D7 Step 6 profile/availability pre-booking obligation — product decision + proof (cut by the coverage audit — Step 6 was partial: surfaces built by 331j/i, obligation undecided) | draft | — |
| TKT-331o | Forced-tenant config key name + CLI/config surface — ADR-040 Deferred row 2 landing (cut by the coverage audit — 331c proposal unlanded) | draft | — |

## Coverage audit (ADR-040 ruling → owning ticket, 2026-11-09)

Atomic audit of every ADR-040 ruling against the TKT-331 family (read in full, 2026-11-09). **D9 does not exist:** ADR-040's Decision carries exactly D1–D7 (verified by execution — `grep -o '^\*\*D[0-9] —'` returns D1–D7 only); any prior-analysis citation to a D9 is erroneous and is corrected here — no ticket is cut for it.

| Ruling | Owning ticket(s) | Status |
| ------ | ---------------- | ------ |
| D1 anonymous end-to-end | TKT-331b | owned, done |
| D2(a) gateway `x-tenant-id` metadata | TKT-331c | owned, done |
| D2(b) Core attach point | TKT-331b | owned, done |
| D2(c) constructed `TenantContext` | TKT-331b | owned, done |
| D2(d) handler role-gate deletion | TKT-331b | owned, done |
| D2 guardrail 1 (spoof → `INVALID_ARGUMENT`) | TKT-331b (AC5) | owned, done |
| D2 guardrail 2 (mesh channel unchanged) | no-op — posture explicitly unchanged (D5); boundary of TKT-331b/d, no build owed | owned as no-op |
| D3 pending record + Go-first chain (r5 schema pin) | TKT-331a | owned, done |
| D3 r9 email columns (seal at intake) | TKT-331h (in-progress); schema half in TKT-331a | owned, partial (in progress) |
| D3 r9 decrypt loci (i) approval-send / (ii) admin view | TKT-331f | owned, done |
| D4 release promotion — empty-set half | landed inline (parent slices, Refs: TKT-331k; `auto_release.go`) | owned, landed |
| D4 release promotion — general (non-empty) half | **unowned → TKT-331l (cut)** | unowned at audit |
| D5 scoping (SubmitEvidence only; mint stays as pattern) | TKT-331b (exemption) + TKT-331d (removal) | owned (331d open) |
| D6 no-oracle + duplicate rule | TKT-331b | owned, done |
| D7 Part 1 restatement (intake) | TKT-331a/b/h | owned |
| D7 Part 2 restatement (approval/release) | empty half landed; general half via TKT-331l | partial → 331l |
| D7 Part 2 TTL deferral (round 10) | **unowned → TKT-331m (cut)** | unowned at audit |
| D7 Step 1 token store (r13 H1) | TKT-331e | owned, done |
| D7 Step 1 redemption carrier + URL posture (r13 H3) | TKT-331f (seam/page) + TKT-331i (transport) | owned (331i draft) |
| D7 Step 2 approval-send (r13 H2) | TKT-331f | owned, done |
| D7 Step 3 ceremony → anchor (OPAQUE layering) | TKT-331i — Core half committed `1e0801e4f2a0bd15c6eff66f0db6ea13bf365b02` (`AcceptRedemption`), transport half to build; anchor via landed `GetOrCreateUser` | owned, split explicitly in 331i — no duplicate cut |
| D7 Step 4 unified login | existing `/auth/login` (no provider login surface) — no build owed | owned as existing |
| D7 Step 5 rows usable / `active` write | release half via TKT-331l; membership-active-at-creation existing | partial → 331l |
| D7 Step 6 profile/availability obligation | **partial → TKT-331n (cut)** (surfaces: 331j transport, 331i wizard; obligation undecided) | partial at audit |
| D7 Step 7 bookable gate | existing (`bun_store.go:455`, `saga.go:986`) — no build owed | owned as existing |
| D7 Step 8 earliest `CreateBooking` | existing + parent AC1 composed proof | owned as existing |
| Deferred row 1 abuse controls | **unowned → TKT-331m (cut)** | unowned at audit |
| Deferred row 2 config key name | **partial → TKT-331o (cut)** (331c proposal only) | partial at audit |
| Deferred row 3 293j delete-vs-keep | TKT-331d | owned, open |
| Deferred row 4 release carrier | empty half landed; general half via TKT-331l | partial → 331l |
| Deferred row 5 redemption store + carrier | TKT-331e (store) + TKT-331f/i (carrier) | owned |
| Deferred row 6 approval-send carrier | TKT-331f | owned, done |
| Consequence 1 (293j superseded whole) | TKT-331d | owned, open |
| Consequence 2 (rename ripple) | TKT-331c + TKT-331d | owned (c done, d open) |
| Consequence 3 (103e columns stay) | cited, no build owed | owned as cited |
| Consequence 4 (pjDeps re-key) | TKT-331b | owned, done |
| Consequence 5 (mint removal mechanical) | TKT-331d | owned, open |
| Wave-2 transport (5 `NOT_YET_SERVED`) | TKT-331j (existing draft — scope merged explicitly, not duplicated) | owned, draft |

## Files touched (TKT-331)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md | New parent ticket (this file) | de3b2cd0055e400e6deeb9e7579fd5e025a57cfb |
| docs/tickets/TKT-331a-*.md through TKT-331f-*.md | Six child tickets | de3b2cd0055e400e6deeb9e7579fd5e025a57cfb |
| docs/tickets/README.md | Index rows for TKT-331 + children | de3b2cd0055e400e6deeb9e7579fd5e025a57cfb |
| docs/sessions/2026-11-09.md | Session section for the cut | de3b2cd0055e400e6deeb9e7579fd5e025a57cfb |
| docs/tickets/TKT-331l-general-release-transaction.md | New child: D4 general release carrier | — |
| docs/tickets/TKT-331m-anonymous-intake-abuse-controls-ttl.md | New child: abuse controls + TTL | — |
| docs/tickets/TKT-331n-step6-profile-availability-obligation.md | New child: Step-6 obligation decision | — |
| docs/tickets/TKT-331o-forced-tenant-config-key-landing.md | New child: config-key landing | — |
