<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Collect + seal email at anonymous intake (proto + gateway + Core)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer) (pending); backend-testing (pending); backend-qa (pending); backend-lead (closer) (pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Anonymous intake accepts a caller-supplied email address end-to-end (proto field → gateway DTO/controller → web form/API), Core seals it server-side — blind HMAC tag into `email_lookup` plus tenant-KEK ciphertext into `encrypted_email` via OpenBao Transit, plaintext discarded and never logged or stored — so `ProviderEvidenceSubmission` rows are born with both columns populated non-NULL and the landed approval-send decrypt locus (TKT-331f, journey locus (i)) and admin-view locus (ii) can function on real rows.

## Background / context

- [ADR-040 D3](../adr/ADR-040-unauthenticated-provider-intake.md) pins `email_lookup` (blind HMAC) + `encrypted_email` (tenant-KEK) on `ProviderEvidenceSubmission`, and the [Email-lookup pins](../adr/ADR-040-unauthenticated-provider-intake.md#L69) require decryption server-locally only at (i) approval-send (decrypt → compose link → discard) and (ii) admin view. The landed consumer proves the columns are load-bearing: [approval-send `SendApprovalLink` (`apps/core/internal/journey/approval_send.go:116`)](../adr/ADR-040-unauthenticated-provider-intake.md) reads `pending.EncryptedEmail` and fails closed (`journey: approval-send missing encrypted_email`) when it is empty.
- The landed producer never sets either column (user-observed, verified at cut): `SubmitEvidenceRequest` (`proto/csprng/provider/v1/provider.proto:245`) carries only the `evidence` map (field 1), and the writer at [`insertPendingSubmission` (`apps/core/internal/providerjourney/evidence.go:182`)](../adr/ADR-040-unauthenticated-provider-intake.md) inserts only `id, submission_key, requirement_set_key, status` — so `email_lookup`/`encrypted_email` are always NULL on new rows and approval-send can never send.
- The schema already exists (TKT-331a, `done`): [`ProviderEvidenceSubmission` (`apps/core/internal/models/provider_evidence_submission.go:34-35`)](../adr/ADR-040-unauthenticated-provider-intake.md) declares `EmailLookup *string` (no `UNIQUE`) and `EncryptedEmail []byte`; this ticket adds no columns and no migration.
- TKT-331b (`done`) landed the anonymous `SubmitEvidence` handler this ticket extends; TKT-331f (`done`) landed the approval-send + admin-view consumers this ticket feeds. This is TKT-331 family letter h (next free after 331g).

## Scope

- In scope:
  - Proto: `string email = 2;` on `SubmitEvidenceRequest` (+ `make proto` regen for Go/TS stubs).
  - Gateway: `email` on the REST DTO (`dto.ts`), controller pass-through (`provider-join-evidence.controller.ts`), service forward (`provider-journey.service.ts`), adapter forward (`backends.ts` → proto field).
  - Web: `email` on `IntakeRequest` (`apps/web/src/lib/provider-journey/api.ts`) + email input on the join page (`apps/web/src/app/provider/join/page.tsx`) + `submitIntakeEvidence` caller update.
  - Core: `SubmitEvidence` handler seals server-side — normalize + validate the email, compute the blind HMAC tag and tenant-KEK ciphertext via Transit, insert both columns; plaintext discarded, never persisted or logged.
  - `insertPendingSubmission` column list gains `email_lookup`, `encrypted_email`.
  - Hermetic tests at all three layers (Core handler, gateway service/adapter, web API client).
- Out of scope / non-goals:
  - Any new column, migration, or `TenantModels()` change — 331a's schema is complete.
  - Approval-send, admin-view, redemption, or link-page changes — TKT-331f owns those consumers; this ticket only feeds them.
  - A `UNIQUE` constraint on `email_lookup` — dedup stays `submission_key` (ADR-040 D6).
  - Backfilling pre-331h rows — legacy NULL rows keep their fail-closed approval-send behavior.
  - PII retention/TTL policy — ADR-040 defers it; this ticket inherits the deferral.

### Per-interface boundary table

| Interface | This ticket owns | Owning ticket / lane owns |
| --- | --- | --- |
| `SubmitEvidenceRequest` proto message | Adding `string email = 2` + regen | Proto source of truth (`proto/csprng/provider/v1/provider.proto`) |
| Gateway REST DTO + controller + service + adapter | `email` field + pass-through on the landed wiring (331b/331c shape) | TKT-331c owns the landed forced-tenancy wiring; this ticket only threads `email` through it |
| `IntakeRequest` / `submitIntakeEvidence` / join page | `email` field, input, caller update | TKT-331d owns the web rename surface; this ticket only adds `email` beside `evidence` |
| `providerjourney.Deps` seal seam + `server.go` `pjDeps` wiring | New seam field + production `pjDeps` literal wiring | TKT-331b owns the landed `Deps` shape; the seal seam is an additive field |
| `email_lookup` / `encrypted_email` columns | Populating both on insert (writer change) | TKT-331a owns the schema; no change |
| `SendApprovalLink` / `ViewSubmissionEmail` decrypt loci | Nothing — consume as-is | TKT-331f |
| `TransitClient.EncryptEmail` / `BlindIndexEmailLookup` | Calling them via the new seam | OpenBao Transit seam owners (`openbao/email_encrypt.go`, `openbao/blind_index.go`) |

## Implementation details

Committed verdicts (each carries `file:function` — no invented contracts):

- **Wire shape (committed):** proto field named `email`, number 2, type `string` on `SubmitEvidenceRequest` (`proto/csprng/provider/v1/provider.proto`, beside `map<string, string> evidence = 1`). Proto3 scalar default (`""`) is the absent case — no `optional` keyword, no presence tracking. Gateway REST JSON key is `email` (`SubmitEvidenceRequest` in `apps/gateway/src/provider-journey/dto.ts:163` gains `email: string`); ts-proto output maps it to `email` (lowercase, no case conversion for one-word names — verify at regen, pin `ProtoSubmitEvidenceRequest` construction in `backends.ts:585` as `email: body.email`). Web `IntakeRequest` (`apps/web/src/lib/provider-journey/api.ts:422`) gains `email: string` beside `evidence`. The `evidence` map never carries the email — an `email` key inside `evidence` is an unknown requirement key and fails `validateEvidence` as today; the field is top-level only.
- **Regen (committed):** `make proto` (apps/core, `apps/core/buf.gen.yaml`) for Go stubs under `apps/core/internal/grpc/pb/`; `npm run proto:generate` (apps/gateway, `apps/gateway/buf.gen.yaml`) for TS stubs under `apps/gateway/src/proto/`. Generated stubs are gitignored and never committed (`proto/README.md`) — the committed artifact is the `.proto` source only.
- **Seal seam (committed):** new `Deps` field on `providerjourney.Deps` (`apps/core/internal/providerjourney/service.go`, beside the landed `DecryptEmail` field at `service.go:60-70`): `SealEmail func(ctx context.Context, email string) (emailLookup string, encryptedEmail string, error)` — one seam, both artifacts, so a seal failure aborts before either column is written (no half-sealed row). Production wiring in the `pjDeps` literal (`apps/core/internal/server/server.go:1474-1513`): `SealEmail` closes over the Transit client, calling `EncryptEmail` (`openbao/email_encrypt.go:59`, tenant-KEK AES-GCM, `vault:vN:...` ciphertext string stored into the `[]byte` column as its bytes) and `BlindIndexEmailLookup` (`openbao/blind_index.go:168`, HMAC-SHA256 tag stored into `email_lookup`). A nil `SealEmail` fails `SubmitEvidence` closed (`UNAVAILABLE`, the nil-`Engine`/nil-`OpenTenant` precedent, `evidence.go` nil-dep mapping). Tests inject a fake seal (records input, returns deterministic tag + ciphertext) — the handler never touches OpenBao directly.
- **Normalize-then-validate-then-seal order (committed):** in `SubmitEvidence` (`apps/core/internal/providerjourney/evidence.go`), after the existing tenancy + spoof + `validateEvidence` steps and before `OpenTenant`: (1) `normalized := authz.NormalizeEmail(req.GetEmail())` (`apps/core/internal/authz/subject.go:74` — trim + lowercase, the corpus fold every `email_lookup` agrees under); (2) `journey.ValidateEmail(normalized)` (`apps/core/internal/journey/model.go:142` — reuse, never a second validator); (3) `(tag, ciphertext, err) := s.deps.SealEmail(ctx, normalized)`; seal error → `UNAVAILABLE` (downstream store down, same mapping as the down-store branch). Sealing happens before the D6 duplicate early-return is consulted on the insert path — a duplicate keyed re-submission still returns the existing row without re-sealing (the fake-seal call count is asserted zero there).
- **NULL-email ruling — FAIL-CLOSED at intake (committed).** Empty-after-normalize email → `INVALID_ARGUMENT` `"email is required"`; `ValidateEmail` failure → `INVALID_ARGUMENT` `"email is invalid"`; no row is inserted in either case. Rationale: approval-send locus (i) is the only consumer of the sealed email, and a NULL row is structurally unapprovable (`SendApprovalLink` aborts on empty `EncryptedEmail`) — persisting it would create a reviewable-but-never-approvable zombie row that pollutes the inbox with no recovery path. The nullable schema (331a) is retained for legacy/backfill rows; the intake contract is "both columns always non-NULL for new rows". Rejected alternative — allowed-NULL (rely on approval-send's fail-closed): it makes the ticket's own Goal ("columns populated non-NULL") vacuous and defers the failure to the approval edge where it surfaces as a silent non-send.
- **Insert (committed):** `record` gains `EmailLookup: &tag`, `EncryptedEmail: []byte(ciphertext)`; `insertPendingSubmission` column list gains `"email_lookup", "encrypted_email"`. The D6 duplicate path (early return + race-resolve) is byte-unchanged: same-key re-submission returns the existing id without writing.
- **Gateway ban (committed):** the gateway forwards `email` opaquely — it never computes a tag or ciphertext, never logs the value, and the `email` field is never echoed in any response or error body (the `mapError` envelope carries codes only; the `TestEvidenceStatusMapping` pattern asserts the message contains no caller value). `email` never appears inside `evidence`, never in a header or metadata key.
- **No-plaintext discipline (committed):** the handler never writes the plaintext to any column, never includes it in any error message or log field, and holds it only in a local `normalized` variable scoped to the seal call. The seal seam receives the normalized value; the fake seal in tests asserts it received the normalized (not raw) form.
- **Web (committed):** the join page adds one labelled `type="email"` input (`id="evidence-email"`, beside the requirement inputs at `page.tsx:93-98`), carried in the same `submitIntakeEvidence({ evidence, email })` call; a missing/invalid email from the server surfaces via the existing `setErrors` path. `submitIntakeEvidence`'s signature gains the `email` member; `api.spec.ts`'s exact-keys assertion becomes `['email', 'evidence']`.

## Plan

1. Add `string email = 2;` to `SubmitEvidenceRequest` in `proto/csprng/provider/v1/provider.proto`; regenerate Go stubs (`make proto` from `apps/core`) and TS stubs (`npm run proto:generate` from `apps/gateway`) — verify `email` surfaces in both generated `SubmitEvidenceRequest` types.
2. Thread `email` through the gateway: `dto.ts` interface, `provider-join-evidence.controller.ts` pass-through, `provider-journey.service.ts` forward, `backends.ts` proto construction; update the service spec's `submitEvidence` calls.
3. Add `email` to web `IntakeRequest` + `submitIntakeEvidence`, add the join-page email input, update `api.spec.ts` exact-keys assertion.
4. Add the `Deps.SealEmail` seam (`service.go`) and seal step in `SubmitEvidence` (`evidence.go`: normalize `authz.NormalizeEmail` → validate `journey.ValidateEmail` → seal → insert with both columns); wire production `SealEmail` in the `pjDeps` literal (`server.go`) over `openbao/email_encrypt.go:59` + `openbao/blind_index.go:168`.
5. Hermetic tests, Core: happy-path seal (fake seal records normalized input; row carries tag + ciphertext; plaintext never in the row), blank email → `INVALID_ARGUMENT` + zero inserts, malformed email → `INVALID_ARGUMENT` + zero inserts, seal failure → `UNAVAILABLE` + zero inserts, nil `SealEmail` → `UNAVAILABLE`, duplicate keyed re-submission → same id + zero additional seal calls. Gateway: service spec forwards `email`; adapter spec asserts the proto request carries `email`. Web: `api.spec` exact-keys + join-page email input posts `email` beside `evidence`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage (Go: `go test ./internal/providerjourney/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`; TS: `npx jest src/provider-journey` (apps/gateway) + `npx jest src/lib/provider-journey` (apps/web)), run static analysis (`go vet ./internal/providerjourney/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-09 | Cut as TKT-331h, lettered child of parent TKT-331 (next free letter after 331g) | `ls docs/tickets` at cut shows 331g as the highest lettered child; lettered children share numeric 331 by design (uniqueness gate excludes them) and the work extends the 331b/331f chain inside the family | Top-level TKT-NNN — rejected: loses family sequencing and the parent's composed close bar, and the 331 parent + 331g already establish the lettered pattern |
| 2026-11-09 | Proto field `string email = 2` on `SubmitEvidenceRequest` (top-level, not inside the `evidence` map) | The map is validated against the requirement catalogue and discarded (D3 obligation 3); stuffing email there would make it an unknown-key rejection or, worse, store it under evidence semantics. A top-level field keeps the two lifetimes distinct: email is identity, evidence is proof | `email` inside `evidence` — rejected: collides with `validateEvidence`'s unknown-key rule and the discard rule. `optional string` presence tracking — rejected: proto3 `""` empty already encodes absent, and intake now requires it, so the zero value is the fail-closed case either way |
| 2026-11-09 | Fail-closed at intake: blank/malformed email → `INVALID_ARGUMENT`, no row inserted | Approval-send locus (i) is the only consumer; a NULL `encrypted_email` row is structurally unapprovable (`SendApprovalLink` aborts on empty `EncryptedEmail`, `approval_send.go:116-123`) — a zombie row with no recovery. Intake is the earliest point where the contract can be enforced, and the nullable schema stays for legacy rows | Allowed-NULL relying on approval-send fail-closed — rejected: makes "columns populated non-NULL" vacuous, defers the failure to a silent non-send at the approval edge |
| 2026-11-09 | One `Deps.SealEmail` seam returning `(emailLookup, encryptedEmail, error)` | A single seal call makes half-sealed rows impossible (both artifacts or none), and one seam matches the landed `Deps.DecryptEmail` injection pattern (test fake, production `server.go` wiring). Splitting into two seams (`EncryptEmail` + `BlindIndexEmailLookup` as separate `Deps` fields) would let them fail independently with a row carrying one column only | Two separate seams — rejected: independent failure modes produce half-sealed rows. Handler calling `TransitClient` + `BlindIndexService` directly — rejected: handler would hard-depend on OpenBao and hermetic tests would need infra |
| 2026-11-09 | Reuse `authz.NormalizeEmail` + `journey.ValidateEmail`, in that order, before sealing | Normalization is the corpus fold every `email_lookup` agrees under (`subject.go:74`, consumed identically at `provisional/service.go:391`, `tenant_identity_email.go:100`); `ValidateEmail` is the landed minimal shape check (`journey/model.go:142`). Validating the raw input and sealing the normalized form would seal a value whose tag disagrees with the anchor's tag for the same person | A new inline email validator — rejected: a second validator drifts from the corpus shape check. Validate-raw-then-normalize — rejected: tag/anchor fork for mixed-case input |
| 2026-11-09 | Gateway is a dumb forwarder: no sealing, no logging, no echo of `email` | The seal is Core's job (ADR-040 loci are server-side only); the gateway already treats the `evidence` map opaquely. Computing a tag at the edge would put a lookup-handle contract in two runtimes and invite logging of PII at the hop the ADR keeps out of logs | Gateway-side normalization or validation — rejected: gateway policy would fork from Core's `ValidateEmail` + `NormalizeEmail` pair and accept rows Core then rejects (or worse, normalize differently and fork the tag) |
| 2026-11-09 | Seal happens before the D6 duplicate early-return is reached on the insert path; duplicates return without re-sealing | Dedup is `submission_key`-only and the duplicate response is byte-identical (D6) — the second submission's email value is never read, never sealed, never compared. Re-sealing a duplicate would write nothing (early return precedes the insert) and only burn a Transit call; asserting zero seal calls pins the no-op | Seal-then-dedup with overwrite — rejected: breaks the D6 idempotent-return rule (the first row's sealed email must survive) |

## Acceptance criteria

- [ ] **AC1** — The proto field exists. Pass bar: `rg -n 'string email = 2;' proto/csprng/provider/v1/provider.proto` → exit 0 with exactly 1 match (cwd repo root).
- [ ] **AC2** — Go stubs regenerated with the field. Pass bar: `rg -n 'GetEmail|Email ' apps/core/internal/grpc/pb/csprng/provider/v1/provider.pb.go` → exit 0 with ≥ 1 match, run after `make proto` from `apps/core` (cwd repo root).
- [ ] **AC3** — TS stubs regenerated with the field. Pass bar: `rg -n 'email' apps/gateway/src/proto/csprng/provider/v1/provider.ts` → exit 0 with ≥ 1 match, run after `npm run proto:generate` from `apps/gateway` (cwd repo root).
- [ ] **AC4** — Core happy path seals and populates both columns. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceSealsEmail$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line (cwd `apps/core`); the test asserts the fake seal received the normalized email, the row carries the fake tag + ciphertext, and the plaintext appears nowhere in the stored row.
- [ ] **AC5** — Blank email fails closed. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceRejectsBlankEmail$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line; the test asserts `INVALID_ARGUMENT` and zero inserts.
- [ ] **AC6** — Malformed email fails closed. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceRejectsMalformedEmail$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line; the test asserts `INVALID_ARGUMENT` and zero inserts.
- [ ] **AC7** — Seal failure fails closed. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceSealFailureFailsClosed$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line; the test asserts `UNAVAILABLE` and zero inserts.
- [ ] **AC8** — Nil seal seam fails closed. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceNilSealFailsClosed$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line; the test asserts `UNAVAILABLE` and zero inserts.
- [ ] **AC9** — Duplicate keyed re-submission does not re-seal. Pass bar: `go test ./internal/providerjourney/ -run '^TestSubmitEvidenceDuplicateDoesNotReseal$' -v -count=1` → exit 0 with exactly 1 `--- PASS` line; the test asserts the same submission id on re-submit and exactly 1 total seal call.
- [ ] **AC10** — Insert column list covers both email columns; no `UNIQUE` added. Pass bar: `rg -n 'email_lookup' apps/core/internal/providerjourney/evidence.go` → exit 0 with ≥ 1 match (the insert column list), AND `rg -c 'unique' apps/core/internal/models/provider_evidence_submission.go` → exit 0 with output exactly `2` (the `submission_key` unique only — `EmailLookup` carries none) (cwd repo root).
- [ ] **AC11** — Gateway forwards `email` end-to-end. Pass bar: `rg -n 'email' apps/gateway/src/provider-journey/dto.ts apps/gateway/src/provider-journey/provider-join-evidence.controller.ts apps/gateway/src/provider-journey/provider-journey.service.ts apps/gateway/src/provider-journey/backends.ts` → exit 0 with ≥ 1 match per file (4 files, split so one file cannot mask another's miss).
- [ ] **AC12** — Gateway spec forwards the field. Pass bar: `npx jest src/provider-journey/provider-journey.service.spec.ts -t 'SubmitEvidence'` → exit 0 (cwd `apps/gateway`) with ≥ 1 `✓` line, the spec asserting the backend receives `{ evidence, email }`.
- [ ] **AC13** — Web client sends `email` beside `evidence`. Pass bar: `rg -n 'email' apps/web/src/lib/provider-journey/api.ts` → exit 0 with ≥ 1 match, AND `npx jest src/lib/provider-journey/api.spec.ts` → exit 0 (cwd `apps/web`) with the exact-keys assertion now `['email', 'evidence']`.
- [ ] **AC14** — Join page collects the email. Pass bar: `rg -n 'evidence-email' apps/web/src/app/provider/join/page.tsx` → exit 0 with exactly 1 match (the labelled input), AND `rg -n 'submitIntakeEvidence' apps/web/src/app/provider/join/page.tsx` → exit 0 with ≥ 1 match (the caller now passes `email`).
- [ ] **AC15** — No plaintext column anywhere near the row. Pass bar: `rg -ni 'email' apps/core/internal/models/provider_evidence_submission.go` → exit 0 with matches only on `EmailLookup`/`EncryptedEmail` field lines (no bare `email` column), confirming plaintext email lives on no tenant table.
- [ ] **AC16** — Static gate is clean. Pass bar: `go vet ./internal/providerjourney/` → exit 0 (cwd `apps/core`).
- [ ] **AC17** — TS gate is clean. Pass bar: `npx tsc --noEmit` → exit 0 (cwd `apps/gateway`), AND `npx tsc --noEmit` → exit 0 (cwd `apps/web`).

## Verification

```
go test ./internal/providerjourney/ -v -count=1  → <exit 0, PASS count per AC>
npx jest src/provider-journey  → <exit 0, password-service predecessor 2 suites/21 tests at cut>
npx jest src/lib/provider-journey  → <exit 0>
go vet ./internal/providerjourney/  → <exit 0>
npx tsc --noEmit  → <exit 0, both apps>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut (draft, no code) | Next free letter h verified by `ls docs/tickets`; anchors verified by grep; no AC ticked, no promotion |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-331h)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-331h-collect-seal-email-at-intake.md` | New draft ticket (this file) | pending (draft cut commit) |
| `docs/tickets/README.md` | Index row mirrored (draft, P3) | pending (draft cut commit) |
| `docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md` | Subticket map gains the 331h row | pending (draft cut commit) |
| `docs/sessions/2026-11-09.md` | Cut section appended | pending (draft cut commit) |
| `proto/csprng/provider/v1/provider.proto` | `string email = 2` on `SubmitEvidenceRequest` (planned) | pending |
| `apps/core/internal/providerjourney/service.go` | `Deps.SealEmail` seam field (planned) | pending |
| `apps/core/internal/providerjourney/evidence.go` | Normalize → validate → seal; insert gains both columns (planned) | pending |
| `apps/core/internal/providerjourney/evidence_test.go` | Hermetic seal tests (planned — AC4–AC9) | pending |
| `apps/core/internal/server/server.go` | Production `pjDeps.SealEmail` wiring over Transit (planned) | pending |
| `apps/gateway/src/provider-journey/dto.ts` | `email: string` on `SubmitEvidenceRequest` (planned) | pending |
| `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` | Controller pass-through (planned) | pending |
| `apps/gateway/src/provider-journey/provider-journey.service.ts` | Service forward (planned) | pending |
| `apps/gateway/src/provider-journey/backends.ts` | Adapter → proto field (planned) | pending |
| `apps/gateway/src/provider-journey/provider-journey.service.spec.ts` | Spec forwards `email` (planned) | pending |
| `apps/web/src/lib/provider-journey/api.ts` | `email: string` on `IntakeRequest` (planned) | pending |
| `apps/web/src/lib/provider-journey/api.spec.ts` | Exact-keys assertion `['email', 'evidence']` (planned) | pending |
| `apps/web/src/app/provider/join/page.tsx` | Email input + caller update (planned) | pending |

## Risks / open questions

- **PII in transit, not at rest.** Plaintext email crosses web → gateway → Core over the existing insecure mesh-internal channel (ADR-040 D2 guardrail 2, unchanged). The guarantee this ticket gives is at-rest (never stored, never logged, only tag + ciphertext persist); the in-transit exposure is inherited, not worsened — the field is a one-word addition to an existing TLS-edge → gateway hop.
- **Deterministic-tag oracle, bounded.** `email_lookup` is a deterministic HMAC tag; the residual is cross-tenant correlation (the `tenant_identity.go:43` warning), not a compare-on-lookup oracle — no lookup-by-tag surface exists and none is added. The caller does not hold the Transit key, so the tag is not computable by callers.
- **Enumeration via error shape.** Blank vs malformed vs seal-failure return distinct codes/messages; none echo the email value, and the duplicate rule stays byte-identical, so the error taxonomy leaks nothing about existing rows.
- **Prefetch / history.** The email travels in a POST body (never a URL), so the ADR-040 `?token=` URL-exposure posture does not apply here; browser history records the path only.
- **Legacy NULL rows.** Pre-331h rows keep NULL email columns and approval-send keeps failing closed on them — no silent send, no plaintext fallback. Backfill is explicitly out of scope and would need its own ticket + ruling.
- **Seat check on the seam.** `server.go` is a high-churn file (331d-era lanes); the one-line `pjDeps` wiring addition must land via explicit pathspec, never by sweeping another lane's hunks.
