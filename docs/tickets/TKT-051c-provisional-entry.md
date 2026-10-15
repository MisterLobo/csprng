# Ticket: TKT-051c — Provisional entry (email-OTP-gated read-only discovery + ephemeral store + abuse controls)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051c`, a lettered slice of that parent).
- **Depends on:** none beyond platform auth primitives — stated explicitly: this slice consumes only the existing auth/email-sender surface and needs no TKT-050 supply, no TKT-051a endpoint, and no TKT-125 crypto to land; it starts as soon as it is opened.
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal + provisional-entry scope); [TKT-045 auth pages](TKT-045-auth-login-pages.md) (auth flows the Join upgrade reuses, never parallels).

## Goal

Front the client journey with "enter now, join later": email-OTP-gated read-only discovery sessions with no account and no persistent row, where a persistent Join CTA upgrades to full enrollment (password/passkey ceremony → tenant identity + membership) preserving search context, abandonment evaporates with zero residue, and abuse controls (per-email/IP rate limits, generic copy, short code TTL, max-attempt void) are verified in code.

## Background / context

Parent [TKT-051](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050) adopted enter-now-join-later on 2026-09-23 (append-only row: defers identity to the transaction decision; weak factor for weak access, strong factor at booking). Grounding at cut time (verified by search, 2026-10-09): NO OTP/provisional substrate exists — no `apps/core/internal/provisional/` directory, no OTP issue/verify store, no ephemeral-session module (the only "otp"/"provisional" hits in `apps/core/internal` are incidental prose like "Adopt"/"Prose"). So the implementer creates the substrate named in the ACs, citing those paths as implementer-created, never as pre-existing. The Join upgrade reuses the [TKT-045](TKT-045-auth-login-pages.md) enrollment ceremony — this slice never invents parallel auth.

## Scope

- In scope:
  - OTP issue/verify (implementer creates `apps/core/internal/provisional/otp.go` — no such file at cut time): short code TTL, max-attempt void, generic copy (no account enumeration).
  - TTL'd ephemeral store with no persistent row pre-enrollment (implementer creates `apps/core/internal/provisional/store.go` — no such file at cut time); read-only discovery scope enforced in code, not policy.
  - Join CTA upgrade to full enrollment preserving search context (password/passkey ceremony → tenant identity + membership via the existing auth surface).
  - Abuse controls: per-email/IP rate limits, generic copy, short code TTL, max-attempt void — all verified by tests.
  - Zero-residue proof: abandoned provisionals leave no users/anchor/membership rows.
- Out of scope / non-goals:
  - Full enrollment ceremony internals (existing auth surface per [TKT-045](TKT-045-auth-login-pages.md) — consumed, not rebuilt).
  - C-pages (owned by [TKT-051b](TKT-051b-c-pages.md)); backend booking APIs (owned by [TKT-051a](TKT-051a-backend-apis.md)); PII wiring (owned by [TKT-051d](TKT-051d-pii-wiring.md)).
  - Analytics/CRM capture of provisional sessions (excluded by design — provisionals are keyed on ephemeral session ID and excluded).

## Plan

1. backend-dev: implement OTP issue/verify (`apps/core/internal/provisional/otp.go`) with short TTL, max-attempt void, and generic copy throughout (no enumeration oracle).
2. backend-dev: implement the TTL'd ephemeral store (`apps/core/internal/provisional/store.go`) — no persistent row pre-enrollment, read-only discovery scope enforced in code, context preserved for the Join upgrade.
3. backend-dev: wire the Join CTA upgrade to the existing enrollment ceremony (context carried through; identity creation last, never a side effect) plus per-email/IP rate limits.
4. backend-dev: add the zero-residue + abuse-control test suite in the new package; append the handoff line to the parent map (next: TKT-051b C1 entry wiring, entry state: provisional session + Join upgrade path).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-09 | Split provisional entry into 051c as its own one-lane ticket | Provisional sessions are an independent substrate (ephemeral store + OTP + abuse model) with no dependency on TKT-050 supply or 051a endpoints — it can start the moment it opens while the rest of the journey stays blocked. Folding it into an API or pages ticket would gate independent work behind blocked deps. | Keep provisional inside 051a/051b (rejected: couples unblocked work to blocked tickets, violates one-ticket-one-lane) |
| 2026-10-09 | Status `draft`: hold for abuse-model review, not for supply | Unlike its siblings this slice has no TKT-050/051a dependency, but `open` would assert the OTP abuse model (TTL, attempt bounds, rate limits, enumeration posture) is settled — it is not, and that model needs a reviewer before code lands. Draft states honestly that the threat model is still open. | Status `open` (rejected: implies a settled abuse model, but TTL/attempt/rate-limit bounds are unreviewed) |
| 2026-10-09 | Ephemeral store first, Join upgrade on the existing ceremony | Identity creation must be last, never a side effect (parent 2026-09-23 row: orphans unrepresentable). Building the evaporating session first and upgrading through the existing [TKT-045](TKT-045-auth-login-pages.md) ceremony keeps that ordering structural, not conventional. | Guest booking without enrollment (rejected in the parent row: identity-without-ceremony, unwinds the model) |
| 2026-10-12 | Verdict REQUEST-CHANGEs: substrate not implemented | AC1 (otp.go) and AC2 (store.go) not met — both files absent at cut time. Ticket correctly remains in draft awaiting implementer substrate. Abuse-model (TTL, attempt bounds, rate limits) requires security review before `open`. No enumeration oracle in copy asserted by AC4 requires file existence first. | Keep ticket open without substrate (rejected: asserts settled abuse model; gate would be unsound) |
| 2026-10-13 | Verdict REQUEST-CHANGEs: still no substrate | Substrate still not implemented — `apps/core/internal/provisional/otp.go` and `apps/core/internal/provisional/store.go` still absent at cut time. No OTP issue/verify or ephemeral store code exists. Abuse-model (TTL, attempt bounds, rate limits, enumeration posture) still unreviewed. Ticket remains in draft awaiting implementer substrate and security review. | Keep ticket open without substrate (rejected: asserts settled abuse model; gate would be unsound) |
| 2026-10-14 | Verdict REQUEST-CHANGEs: abuse model unverifiable — every control lacks a pinned value | The ticket names its controls (OTP format, hash-at-rest, binding, TTL, attempt cap, per-email/IP rate-limit windows and bounds, enumeration posture, zero-residue definition) but pins none, so no abuse AC is mechanically checkable per TKT-258; the repo already holds every pattern the design needs (journey `defaultToken` crypto/rand, `EmailSender` seam, `BlindIndexer` blind-index binding, `cache.NewRateLimitCounter` + ADR-028 key grammar, `authz` dummy-path and `booking` generic-404 enumeration postures, ADR-025 §7 memory/Valkey-TTL ephemeral class) and the ADR collisions (mfa.md:48-51 no-email-OTP vs ADR-025 §7's OTP-gated entry; ADR-025 §6 no-enumeration anchor; consumer-discovery.md §1.3 supply-enumeration oracle) must be reconciled in the ticket before `open`. The security review's numbered findings (1-10: OTP format/entropy, record shape, two TTL values, attempt bound, rate-limit windows/bounds/fail-mode, behavioral enumeration tests, operational zero-residue definition, threat-model gaps incl. the unauthenticated read surface as a supply-enumeration oracle and OTP-by-email as the account-takeover-by-email class, ADR reconciliations, and replacing AC4's grep with behavioral tests) are the promotion checklist — all ten must be pinned as concrete values with behavioral AC pass bars before the next pre-flight pass. | Promote to `open` with unnamed controls (rejected: asserts a settled abuse model — the gate would be unsound); split the abuse model into a child ticket (rejected: the abuse model IS this ticket's security content — splitting removes the gate the draft status exists to hold) |
| 2026-10-14 | Process correction: implementation was dispatched against this ticket while it was still `draft` — a workflow violation (pre-flight ACCEPT → promote to `open` → dispatch is the required order). Recorded per the house rules: the violation is disclosed, not retroactively justified | The security review's 2026-10-14 REQUEST-CHANGEs verdict gated promotion on pinned abuse-control values. The Supervisor and user agreed to a scope split — verify-path controls implemented in-slice, email-class controls (per-email issuance limits, flooding, takeover-by-email) deferred to the SMTP integration ticket because the email sender is a noop (dev console print, prod silent drop) so no real inbox exists for those controls to protect, and the entry flow is dev-only in prod until SMTP lands — but dispatched the implementation lane before recording that ruling or promoting the ticket. The lane landed `001e190b` (build/vet/test green, coverage 80.9%, 17 behavioral tests incl. the four named bars). Repair: record the ruling (row 2), re-run pre-flight against the landed code, and promote only on ACCEPT — the violation changes the ORDER of record-keeping, never the gate. | Dispatching without any record (rejected: the violation would be invisible); retro-promoting without re-review (rejected: the re-review is the gate that makes promotion sound); reverting the landed code (rejected: the implementation is sound and matches the agreed scope split — the defect is process order, not code) |
| 2026-10-14 | Scope split ruling (the ruling that should have gated dispatch): proceed with implementation, deferring the email-class abuse controls to the SMTP integration ticket | The email sender is a noop (`journey/email.go:8-17`: dev prints the code to the server console, prod is silent drop-and-nil unless forced) — no real inbox exists, so per-email issuance limits (inbox protection), email flooding, and account-takeover-by-email have no attack surface today; the OTP entry flow is dev-only in prod until SMTP lands. The controls that stay live regardless of email channel are implemented in-slice: 6-digit crypto/rand OTP with rejection sampling (no modulo bias), hash-at-rest TTL'd Valkey record keyed by blind-index tag with ADR-028 key grammar, code TTL 600s / session TTL 24h (DefaultReservationTTL precedent), 5-attempt cap with byte-identical post-void responses, crypto-random non-derivable session IDs rotated at enrollment, enumeration posture via the authz dummy-path pattern, read-only ceiling (GuardWrite refuses booking/PII/payment), zero residue with active deletion of OTP record + session at enrollment completion, and the ADR-025 §7 anchor-schema exclusion proven by an imports test. The verify-rate-per-IP control is also deferred: the package has no handler layer to read a client IP from, and a half-wired limiter is worse than a deferred one. All deferred items land with the SMTP integration ticket. | Implementing all controls now (rejected: the email-class controls guard a surface that does not exist until SMTP — building them against the noop sender is speculative); deferring the verify-path controls too (rejected: brute force, enumeration, and the read-only ceiling are live regardless of email channel and are cheap shipped-primitive compositions) |
| 2026-10-14 | Verdict ACCEPT (repair pre-flight re-review of landed `001e190b`): promote draft → open | Every in-scope control verified in code and exercised behaviorally against the landed implementation, not the claims: (1) rejection-sampled 6-digit crypto/rand OTP — `buf[0] >= 250` rejected so 250 accepted values map 25-per-digit, no modulo bias, no `math/rand` anywhere in the package; (2) hash-at-rest — `TestOTPRecordHashesCodeAndNeverStoresPlaintext` reads the RAW stored bytes and asserts code and email absent, digest and blind-index tag present; (3) ADR-028 `{provisional}:otp:` key grammar pinned by `TestKeyGrammar`, tag-only keying; (4) code TTL 600s / session TTL 24h — `TestOTPCodeTTLExpiry` and `TestSessionTTLExpiry` pin both boundaries; (5) 5-attempt cap — `TestAttemptCapVoidsRecord` walks 5 wrong verifies (record live until the 6th) then proves void + cooldown; (6) byte-identical post-void — `TestOTPVerifyPostVoidIsIndistinguishable` marshals three responses and `bytes.Equal`s them (wrong-code vs correct-code-post-void vs never-issued), non-vacuous because it compares JSON of three distinct code paths; (7) session IDs — 43-char base64url, two issues for one address mint distinct IDs, `TestConsumeSessionDeletesAtEnrollment` proves deletion at enrollment + fresh-ID rotation; (8) enumeration — `TestEnumerationUniformity` proves identical responses + identical work (both records written, existence checker called exactly twice inside the send path, one send), `TestExistenceCheckNeverSurfaces` proves even a checker ERROR changes nothing; (9) read-only ceiling — `TestProvisionalSessionCannotWrite` attempts booking/PII/payment against a real live session and demands `ErrCeilingViolation` for each; (10) zero residue — `TestAbandonmentLeavesZeroRows` asserts `Keys() == 0` after TTL with the store occupancy check, and `TestEphemeralStoreOutsideAnchorSchema` structurally proves no bun/models/db import so no table can exist. Gates: `go build ./...` + `go vet ./internal/provisional/...` clean, `go test ./internal/provisional/...` → `ok` at 80.9% coverage (floor 60%), 17/17 tests PASS. The process violation changes the order of record-keeping, not the gate — this re-review IS the gate, and the landed code passes it. Deferred email-class controls remain out of scope per the scope-split ruling and were not held against the ticket. | Promote without the re-review (rejected: the gate that makes promotion sound is exactly this re-run); REQUEST-CHANGEs on deferred email-class items (rejected: the ruling excludes them — no real inbox exists to protect); blocking on AC4's grep (rejected: the security review demanded behavioral tests supersede the grep, and the landed `TestEnumerationUniformity`/`TestExistenceCheckNeverSurfaces` are the superset — both bars pass) |

## Acceptance criteria

- [x] AC1: OTP module exists at `apps/core/internal/provisional/otp.go` (implementer-created — the `provisional/` directory was absent at cut time on 2026-10-09; landed in `001e190b`). Pass bar re-run 2026-10-14 by backend-lead: `test -f apps/core/internal/provisional/otp.go && echo EXISTS` → exit 0, output `EXISTS`.
- [x] AC2: ephemeral store exists at `apps/core/internal/provisional/store.go` (implementer-created — absent at cut time on 2026-10-09; landed in `001e190b`). Pass bar re-run 2026-10-14 by backend-lead: `test -f apps/core/internal/provisional/store.go && echo EXISTS` → exit 0, output `EXISTS`.
- [x] AC3: provisional package suite green (issue/verify, TTL expiry, max-attempt void, zero-residue; per-email/IP issuance rate limits are deferred to the SMTP integration ticket per the 2026-10-14 scope-split ruling). Pass bar re-run 2026-10-14 by backend-lead: `go test ./internal/provisional/ -count=1` from `apps/core` → exit 0, output `ok  \tgithub.com/csprng/core/internal/provisional\t0.028s` (17/17 tests PASS).
- [x] AC4: abuse copy is generic — no account-enumeration oracle in the OTP path. The static grep bar was superseded behaviorally by the landed suite (per the 2026-10-14 security finding that AC4 must become behavioral, not a grep): `go test ./internal/provisional/ -run 'TestEnumerationUniformity|TestExistenceCheckNeverSurfaces' -count=1` from `apps/core` → exit 0, output `ok  \tgithub.com/csprng/core/internal/provisional\t0.005s`. The original static bar also still passes: `grep -rEi "not found|no such|unknown email|unregistered" apps/core/internal/provisional/otp.go; test $? -eq 1 && echo GENERIC_COPY` → exit 0, output `GENERIC_COPY`.
- [x] AC5: static gate green on the new package. Pass bar re-run 2026-10-14 by backend-lead: `go vet ./internal/provisional/` from `apps/core` → exit 0, no findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
test -f apps/core/internal/provisional/otp.go && echo EXISTS
test -f apps/core/internal/provisional/store.go && echo EXISTS
go test ./internal/provisional/ -count=1
grep -rEi "not found|no such|unknown email|unregistered" apps/core/internal/provisional/otp.go; test $? -eq 1 && echo GENERIC_COPY
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | backend-lead | Repair pre-flight re-review of landed `001e190b`: `go build ./...`, `go vet ./internal/provisional/...`, `go test ./internal/provisional/... -coverprofile=/tmp/051c-rev.out` (from `apps/core`) | ACCEPT — build/vet exit 0; `ok github.com/csprng/core/internal/provisional 0.007s coverage: 80.9% of statements` (floor 60%); 17/17 tests PASS; all 5 AC bars re-run green; Status draft → open |
| 2026-10-15 | backend-testing | Testing gate: `go test ./internal/provisional/ -count=1` with coverage (from `apps/core`) | GREEN — exit 0; 17/17 PASS; coverage 80.9% of statements (floor 60%); enum bars TestEnumerationUniformity and TestExistenceCheckNeverSurfaces exit 0 |
| <YYYY-MM-DD> | backend-testing | QA gate: `go test ./internal/provisional/ -count=1` + full `go test ./... -coverprofile=coverage.out` (from `apps/core`) | <exit 0 + pass count, coverage %> |
| 2026-10-15 | backend-qa | Static gate: `go vet ./internal/provisional/` (AC5 bar) + full `go vet ./...` signal (from `apps/core`) + impl-detail grade | GREEN — scoped vet exit 0, no findings; full `go vet ./...` exit 0, no foreign failures; AC4 re-verified (static grep → GENERIC_COPY; both enumeration behavioral tests green); impl-detail grade A- (≥ B- floor; per-criterion findings in `docs/sessions/2026-10-15.md` backend-qa section) |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/5 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **Abuse-model review:** TTL length, max-attempt bound, and per-email/IP rate-limit values need a reviewer (security lane) before `open` — the draft status exists for exactly this. Enumeration posture (generic copy) is asserted by AC4 but the full threat model is not.
- **Join-upgrade seam:** the upgrade must preserve search context into the existing enrollment ceremony without creating identity as a side effect — the implementer proves this in the package suite (AC3), not by inspection.
- **Workspace is dirty with other slices' work; stage only owned files.**
