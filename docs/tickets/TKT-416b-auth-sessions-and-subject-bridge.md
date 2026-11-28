<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416b — Durable `auth_sessions` and the ruled `session.*` bridge (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** database, backend, security
- **Status:** open
- **Responsible agent:** database-lead with backend-lead (two lanes in one ticket: schema + Go bridge; pre-flight first)
- **Agents (lifecycle):** project-manager (author/cutter); database-modeling (implementer, pending); backend-dev (implementer, pending); database-qa (testing, pending); database-lead (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md` (cut); `docs/sessions/2026-11-28.md` (ADR acceptance and specialist rulings)
- **Depends on:** [TKT-416 parent](TKT-416-remembered-session-continuity-implementation.md) (`draft`, coordination only); [ADR-017b](../adr/ADR-017b-remembered-session-continuity.md) `accepted`; the `sid`/`jti` profile of [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md) as data only (416a owns claim validation). No venue provisioning gate: all bars use hermetic fakes.

## Goal

A durable, replicated revocation/refresh-family store lives in `auth_sessions` under `tenant_{id}`, written only by Core, with error-deny and replica-unconfirmed-deny semantics; a `session.*` NATS bridge carries the ruled stream, filter, durable, subject shape and closed event vocabulary, with the two security residuals carried as explicit ACs — a validating `SubjectFor` helper and family revocation as N × per-`sid` `revoked` from committed family state.

## Requirements

- **R1 — Go-first chain.** `AuthSession` is a Bun model registered in `TenantModels()`, rendered DDL is transcribed into paired `.up.sql` / `.down.sql` migrations, model + SQL land in one commit, and `TestTenantModelsParityWithTenantTemplate` passes. The tenant table has no `tenant_id` column. Supersedes: none.
- **R2 — Boot refusal.** Missing store DSN, NATS subject or signing configuration refuses boot rather than inheriting a fail-open default; named carrier `TestSessionStoreConfigRefusesBoot`. Supersedes: none.
- **R3 — Error-deny.** A session-store error denies the affected authorization; a replica that cannot confirm the denylist entry denies rather than admitting the request. Supersedes: none.
- **R4 — Named Core writer.** Only Core's auth/session service on `AuthService` writes revocation state; Gateway-initiated revoke stays forbidden. Supersedes: none.
- **R5 — JetStream contract.** Stream `SESSION`, filter `session.>`, durable `session-revocation-core`, `MaxDeliver: 3`, explicit ack after the handler, malformed or mismatched records ack-dropped with no nack loop, and no DLQ. Supersedes: none.
- **R6 — Ruled subject and security residual R1.** Subject is `session.<tenant-slug>.<event_type>`; a new validating `SubjectFor(tenantID string) (string, error)` helper resolves `<tenant-slug>` only from a validated tenant row keyed by that ID (the call site passes `row.TenantID`, never a caller-supplied string), accepts only `[a-z0-9-]+` slugs, rejects any `.`, wildcard or reserved `platform`, rejects and logs without token or PII, and the consumer pins the segment index it reads. Supersedes: none.
- **R7 — Closed vocabulary and dedup.** `event_type ∈ {revoked, refreshed}` only; dedup keys are `revoked:<sid>` and `refreshed:<jti>`. Supersedes: none.
- **R8 — Security residual R2.** Family revocation emits N separate per-`sid` `revoked` events derived from committed family state, never one aggregate or wildcard message. Supersedes: none.
- **R9 — Hermetic, dev-rule only.** Two-replica behavior is proven with fakes and no duration constant; no Valkey cache key; no non-local deployment (ADR-042 TLS gate). Supersedes: none.
- **R10 — Composed evidence.** This child owns exactly one token, `COMPOSED_416B_OK`, pasted into its `## Verification` at close. Supersedes: none.

## Background / context

[ADR-017b D4](../adr/ADR-017b-remembered-session-continuity.md#decision) requires the durable home `auth_sessions` in `tenant_{id}` per [account-device-continuity.md:146-165](../architecture/account-device-continuity.md#L146), with the Go-first checklist at [account-device-continuity.md:240-255](../architecture/account-device-continuity.md#L240) and [migration-policy.md §1](../architecture/migration-policy.md#L9). The current denylist is per-process and lost on restart, so there is no durable handle for a remembered session. The 2026-11-28 specialist ruling resolved the previously Deferred exact wire contract: stream `SESSION`, filter `session.>`, durable `session-revocation-core`, subject `session.<tenant-slug>.<event_type>`, with `security` ACCEPT B+ carrying residual R1 (slug validation and pinned consumer segment) and residual R2 (per-`sid` fan-out). Both are carried below as ACs, not left to implementer discretion.

## Scope

- In scope:
  - `apps/core/internal/models/auth_session.go` (Bun model), its `TenantModels()` registration, `apps/core/migrations/NNNNNN_auth_sessions.{up,down}.sql`, the schema ERD refresh, the store interface with fake and Postgres adapters, and `apps/core/internal/server/session_bridge.go` with its tests.
  - The NATS consumer, subject validation helper, dedup keys and family fan-out.
- Out of scope / non-goals:
  - Claim profile and `TestRefreshReuseRevokesChain` — [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md).
  - BFF cookies, refresh endpoint and client trigger — [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md) and [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md).
  - Any ADR-023 Valkey cache key, any deployment manifest, any numeric TTL or propagation bound, any ADR edit.
- Boundary with consumed interfaces: `sid` and `jti` arrive as validated data from 416a; this child never re-validates the JWT. The Postgres adapter consumes the sanctioned scratch venue only for manual iteration; tests run on a fake with no DSN. The NATS bridge consumes the existing server config object and open DB handle, wired beside the other server lanes — no new standalone process.

## Implementation details

- Model fields: `session_id` (the `sid`, PK component), tenant-local `sub`, `refresh_family_id`, `created_at`, `last_seen_at`, `expires_at`, `revoked_at`, `revoke_reason`, informational `user_agent` and `last_ip`, and **no `tenant_id` column**. Index `UNIQUE (sub, refresh_family_id)`, plus `(sub, revoked_at)` and `(expires_at)`. SQL is rendered from the registered model and transcribed, never hand-written; every migration carries a `WHY` comment and a `.down.sql`. Go-first provenance is pinned by the ticket-owned hermetic test `TestAuthSessionModelMatchesMigrationSQL` in `apps/core/internal/provision/` (unreachable DSN, no network, like `internal/models/industry_test.go:116-126:269`): it calls `ddlparity.FromBun(db, (*models.AuthSession)(nil))`, applies the transcribed `NNNNNN_auth_sessions.up.sql` through `ddlparity.NewCatalog().Apply`, and compares only the `auth_sessions` columns. The full family test `TestTenantModelsParityWithTenantTemplate` is a DISCLOSED probe, not this child's close gate: its six pre-existing foreign findings are TKT-316o-owned (see the decision log). `core migrate` has no `diff` subcommand at this HEAD (`cmd/migrate/main.go:44-75`), so no bar invents one; the `ddlparity.FromBun` test plus the migration `WHY` grep are the mechanical provenance, per `migration-policy.md §1/§4`.
- Store seam: an interface with an in-memory fake (the suite's default, fail-closed outside dev when the environment is production) and a Postgres adapter used only in prod wiring. Missing DSN, NATS subject or signing config returns a boot error with a generic message.
- JetStream: `AddStream`/`UpdateStream` for `SESSION` with subject filter `session.>`; durable consumer `session-revocation-core`; `MaxDeliver: 3`; explicit `msg.Ack()` only after the handler has applied the event; malformed subject, unknown event type or tenant mismatch is `Ack()`-dropped (no `Nak`, no redelivery loop, no DLQ).
- Subject helper `SubjectFor(tenantID string) (string, error)` builds `session.<slug>.<event_type>`; the `<slug>` is resolved server-side from the validated tenant row keyed by `tenantID` (call sites pass `row.TenantID`), never from a message field, header or caller string. Slug validation regex `^[a-z0-9-]+$` rejects dots, `*`, `>` and the reserved literal `platform`. Rejection logs a generic refusal with no token, credential or PII. The consumer splits on `.` and reads exactly index `1` for the tenant slug and index `2` for the event type, validating both through the same closed vocabulary; the index is pinned as `const subjectTenantSegment = 1` in the bridge file so the contract is byte-checkable.
- Dedup uses `revoked:<sid>` and `refreshed:<jti>`. Family revoke reads committed family state through `authz.RefreshFamilyStore` (`Record`, `Members`, `FamilyOf` from `apps/core/internal/authz/refresh_exchange.go:41-50`) and emits one `revoked` event per `sid`; that interface's in-memory tracker stays 416a's hermetic seam and this child owns the durable adapter plus the bridge consumption, not the JWT claim validation.
- Cross-tenant revoke carrier (AC13): every Postgres revoke write opens a tenant-scoped transaction that issues `SET LOCAL search_path TO <tenant schema>` as the FIRST statement, then verifies `SELECT current_schema()` against the F3-resolved tenant channel and denies before any write on disagreement — the same fail-closed shape as `internal/server/live_session_trigger.go:174-214` and its statement-order proof at `internal/server/live_session_trigger_test.go:756-760`. The hermetic `cross_tenant_revoke_denied` subtest uses a fake tx that records statement order and returns a mismatched `current_schema()`; it never touches port 5432 or 15432.
- Exact ticket-owned test names pinned for the scoped bars: `TestAuthSessionModelMatchesMigrationSQL` (hermetic model≡SQL provenance); `TestSessionStoreConfigRefusesBoot`; `TestSessionStoreFakeRefusesInProduction`; `TestSessionStoreErrorDenies`; `TestReplicaUnconfirmedDenies`; `TestCoreOnlyWriterProven` (subtest `core_only_writer_proven`); `TestMalformedAckDropNoNak` (subtest `malformed_ack_drop_no_nak`); `TestSubjectForUsesValidatedTenantRow`; `TestSubjectForRejectsDotWildcardAndReserved` (subtests `slug_with_dot_rejected`, `wildcard_rejected`, `reserved_platform_rejected`); `TestFamilyFanoutEmitsOnePerSid` (subtest `family_fanout_n_revoked`); `TestReplicaRevocationDeniesOtherReplica` (subtest `revoke_replica_a_denies_replica_b`); `TestCrossTenantRevokeDenied` (subtest `cross_tenant_revoke_denied`). All server tests live beside `session_bridge.go` in `internal/server/`.
- No duration literal appears in EITHER `session_bridge.go` or `session_bridge_test.go`: ordering is asserted with fake barriers, not a made-up propagation window. AC13's negative grep covers both files.

## Plan

1. Cut the Go-first chain: model, `TenantModels()` registration, rendered SQL pair, ERD refresh and parity proof in one commit.
2. Add the fake + Postgres store seam, boot refusal and error-deny paths.
3. Add the JetStream bridge, ruled subject helper, dedup keys and per-`sid` family fan-out with two-replica fakes.
4. Run the scoped suite, static gate and negative greps; paste evidence into `## Verification`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append `COMPOSED_416B_OK` to `tmp/tkt-416b/composed-evidence.txt` and to `## Verification`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Use the ruled `session.<tenant-slug>.<event_type>` contract with stream `SESSION`, filter `session.>`, durable `session-revocation-core` and `MaxDeliver: 3`. | The specialist ruling closed the ADR's Deferred wire-subject row; a contract left to the implementer would drift and break the multi-replica negative. | **Invent a subject** (rejected: the contract is ruled, not open). **Use a wildcard published subject** (rejected: tenant isolation and the validating helper require one exact slug segment). |
| 2026-11-29 | Validate the slug with `[a-z0-9-]+`, reject reserved `platform`, and pin consumer segment index 1. | Security residual R1 requires a carrier that cannot be satisfied by caller discipline; `platform` is reserved so a tenant slug cannot impersonate the platform lane. | **Trust the publisher** (rejected: a malformed or wildcard slug would let one tenant's event land in another's lane). **Parse by regex over the whole subject** (rejected: the segment index must be pinned for the consumer). |
| 2026-11-29 | Family revocation emits N per-`sid` `revoked` events from committed family state. | Security residual R2: one aggregate message cannot be deduplicated per `sid` and would leave replicas with partial family state. | **Single `family_revoked` event** (rejected: not in the closed vocabulary and un-dedupable per session). **Publish from an uncommitted read** (rejected: would fan out phantom sessions). |
| 2026-11-29 | Error-deny and replica-unconfirmed-deny, with an in-memory fake as the suite default. | A revoke that lands on one replica and not another is a false assurance; a store error must not turn into a skipped revocation check. Tests must not require a venue. | **Fail open on store error** (rejected: ADR-017 §7 / ADR-023:105 error-deny). **Point tests at 5432** (rejected: durable cluster and RLS would assert nothing). |
| 2026-11-29 | No Valkey key and no non-local deployment in this child. | ADR-023 promotion needs four conditions plus a lettered amendment; ADR-042's TLS transport auth gate is not a code ticket's to satisfy. | **Add `session:token:{token}` cache** (rejected: Valkey would become a bearer-token store). **Wire prod manifests** (rejected: ADR-042 gate). |
| 2026-11-29 | Unprimed technical pre-flight HOLD C (below the B− floor) fixed by addition: every AC bar now fails closed on absent deliverables, names its exact carrier, and carries a FAIL guard; the pre-existing RED surfaces are disclosed with owners rather than hidden. | Executed at draft HEAD: the old AC1 grepped `./internal/models/` for a test that lives at `internal/provision/tenant_tables_test.go:193`, giving `no tests to run` and count 0; the corrected probe discovers the test (`^=== RUN   TestTenantModelsParityWithTenantTemplate`, count 1) but the full gate is RED with six PRE-EXISTING foreign findings verbatim: `live_session_trigger_job expected="table" actual="<missing>"`, `market_wrapped_api_key expected="table" actual="<missing>"`, `price_changes.currency`, `price_changes.interval`, `price_changes.unit_amount_minor` and `providers.session_price_minor` expected="column" actual="<missing>" (TKT-316o-owned, disclosed at TKT-316o:168; TKT-404c:299 proves the targeted-carrier precedent). AC1 therefore uses a ticket-owned hermetic `ddlparity.FromBun` test as its close gate and keeps the family probe as a DISCLOSED diagnostic, never a close condition — a FAIL-based gate would be vacuous. AC3's old grep could pass with both files absent (grep exit 2 inverted); it now requires the model file and the migration file before the negative grep (verified exit 1 at cut). AC10's awk had no FAIL guard; AC12/AC13's `END{exit a}` was INVERTED (label found produced exit 1) and their post-`cd` paths became `apps/core/apps/core/…` (grep exit 2, then a vacuous `! grep`). All `awk` guards now use `END{exit (f \|\| !a)}` so neither a FAIL nor a missing PASS can satisfy a bar. AC15's section-scoped grep self-satisfied on the literal token in its own owed-evidence table; it now requires the exact close-time line `- Evidence: COMPOSED_416B_OK <7-40 hex>` (verified exit 1 at cut, the same defect parent TKT-416 AC6 fixed at TKT-416:73). Whole-package `go test ./internal/server/ -count=1 -v` bars are pinned to named tests with `--- PASS:` requirements; AC16 drops `./internal/models/` and its coverage sub-bar skips eight named pre-existing foreign server reds (`TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug`, `TestJoinTicketTenantDenialWarnHasNoSecrets`, `TestDebugLogsRawDecodedClaims`, `TestWarnStillRedactedWithClaimsAvailable`, `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestNewJourneyServiceSettleTargetsServiceStore`, `TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest`; full suite exit 1 with those eight, skip run exit 0 with total 69.4 percent). The isolated-HEAD server build failure (`MintClaims` called with two args at `auth_test.go:351/394` and `auth_validate_test.go:106` against the three-arg signature at `claims.go:477`) is foreign working-tree drift, not repaired here. Four uncovered surfaces gained carriers: AC6 requires `core_only_writer_proven` PASS plus `AuthService` and `authz.RefreshFamilyStore` consumption; AC13 requires the `cross_tenant_revoke_denied` PASS subtest with the F3 `SET LOCAL search_path` plus `current_schema()` carrier; AC9 requires `TestSubjectForUsesValidatedTenantRow` PASS so R6's `row.TenantID` wording and the details' `SubjectFor(tenantID string)` signature agree; AC14 requires `TestSessionStoreFakeRefusesInProduction` PASS for R9's dev-fail-closed claim. AC10 is the only tenant-isolation slug bar and is no longer vacuous; AC13 adds the cross-tenancy write bar. `core migrate` exposes no `diff` subcommand at this HEAD (`cmd/migrate/main.go:44-75`), so no bar invents one. | **Keep the wrong-package or presence-only bars** (rejected: count 0 and a comment could satisfy them). **Require the full family parity test green** (rejected: unsatisfiable on TKT-316o's six foreign findings and a FAIL-based gate). **Invent a `migrate diff` command** (rejected: no such subcommand exists; the ddlparity test is the mechanical provenance). **Rewrite prior decision rows** (rejected: decision logs are append-only). |
| 2026-11-29 | Promote TKT-416b from `draft` to `open` on wave-2 dual pre-flight ACCEPT at HEAD `953214e0980251d54f42e377b5385c773a83dfc1` (database-lead technical B+; devops-qa lifecycle A−), under the standing draft-to-open auto-promotion ruling (TKT-258, 2026-11-14 directive). | Both read-only halves ACCEPTed on identical load-bearing blobs (the 416b ticket is byte-identical to fix commit `71b072a08`; concurrent HEAD moves touched only foreign ADR/session rows). All 18 bars executed: every RED is deliverable-absent under §2a with foreign pre-existing failures disclosed by owner; no vacuous green. This flip rides the same commit as its README index row and parent `## Subtickets` status-cell mirror; AC boxes stay unticked because promotion is not close. Implementation dispatch remains a separate user ruling. | Promote on one half only (rejected: dual ACCEPT required at one tree state). Tick ACs at promotion (rejected: AC boxes are close bars). Treat this flip as dispatch (rejected: implementation requires the user’s explicit ruling). |

## Acceptance criteria

- [ ] **AC1 — Go-first `AuthSession` model + registered tenant model + SQL pair + hermetic parity proof. (R1)** Pass bar (both commands): `bash -c 'cd apps/core && go test ./internal/provision/ -run "^TestTenantModelsParityWithTenantTemplate$" -count=1 -v 2>&1 | grep -c "^=== RUN   TestTenantModelsParityWithTenantTemplate"'` → exit 0, stdout `1` (the correctly-pathed family test is DISCOVERED — a diagnostic, not a close condition), AND `bash -c 'cd apps/core && u=$(ls migrations/*_auth_sessions.up.sql 2>/dev/null | head -1) && d=$(ls migrations/*_auth_sessions.down.sql 2>/dev/null | head -1) && test -f internal/models/auth_session.go && test -n "$u" && test -n "$d" && grep -Fq "(*AuthSession)(nil)" internal/models/tenant.go && grep -Fqi "WHY" "$u" && go test ./internal/provision/ -run "^TestAuthSessionModelMatchesMigrationSQL$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS: TestAuthSessionModelMatchesMigrationSQL/{a=1} END{exit (f || !a)}" && echo AUTH_SESSION_PARITY_OK'` → exit 0, stdout `AUTH_SESSION_PARITY_OK`. At cut the discovery probe is exit 0 `1` and the ticket-owned gate is exit 1 on `test -f internal/models/auth_session.go` — honestly RED. The family test's full result is RED with six TKT-316o-owned pre-existing findings (decision log); this child neither repairs nor inherits that gate.
- [ ] **AC2 — Model and SQL land in one atomic commit. (R1)** Pass bar: `bash -c 'a=$(git log -1 --format=%H -- apps/core/internal/models/auth_session.go); b=$(git log -1 --format=%H -- apps/core/migrations/*_auth_sessions.up.sql); test -n "$a" && test "$a" = "$b" && echo SAME_COMMIT'` → exit 0, stdout `SAME_COMMIT`; cut exit 1.
- [ ] **AC3 — Tenant table carries no `tenant_id` column. (R1)** Pass bar: `bash -c 'test -f apps/core/internal/models/auth_session.go && f=$(ls apps/core/migrations/*_auth_sessions.up.sql 2>/dev/null | head -1) && test -n "$f" && ! grep -ni "tenant_id" apps/core/internal/models/auth_session.go "$f" && echo SCHEMA_IS_BOUNDARY'` → exit 0, stdout `SCHEMA_IS_BOUNDARY`; verified exit 1 at cut (both carriers absent, so no vacuous green).
- [ ] **AC4 — Missing DSN, NATS subject or signing config refuses boot. (R2)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -run "^TestSessionStoreConfigRefusesBoot$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS: TestSessionStoreConfigRefusesBoot/{a=1} END{exit (f || !a)}" && echo BOOT_REFUSAL_OK'` → exit 0, stdout `BOOT_REFUSAL_OK`; cut exit 1 (no such test).
- [ ] **AC5 — Store error and unconfirmed replica both deny. (R3)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -run "^(TestSessionStoreErrorDenies|TestReplicaUnconfirmedDenies)$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS: TestSessionStoreErrorDenies/{a=1} /^--- PASS: TestReplicaUnconfirmedDenies/{b=1} END{exit (f || !a || !b)}" && echo DENY_PATHS_OK'` → exit 0, stdout `DENY_PATHS_OK`; cut exit 1.
- [ ] **AC6 — Gateway never initiates revoke; Core's `AuthService` is the sole writer and consumes the 416a family seam. (R4, R8)** Pass bar: `bash -c 'test -f apps/core/internal/server/session_bridge.go && ! grep -rniE "RevokeSession\(|session_revoke" apps/gateway/src --include="*.ts" && grep -Fq "AuthService" apps/core/internal/server/session_bridge.go && grep -Fq "authz.RefreshFamilyStore" apps/core/internal/server/session_bridge.go && cd apps/core && go test ./internal/server/ -run "^TestCoreOnlyWriterProven$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /--- PASS: TestCoreOnlyWriterProven\/core_only_writer_proven/{a=1} END{exit (f || !a)}" && echo GATEWAY_PROXY_ONLY'` → exit 0, stdout `GATEWAY_PROXY_ONLY`; cut exit 1. Presence alone is insufficient: `Record` and `FamilyOf` consumption is proven by the pinned PASS subtest.
- [ ] **AC7 — JetStream stream, filter, durable, `MaxDeliver` and ack semantics. (R5)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; test -f "$f" || exit 1; for s in "SESSION" "session.>" "session-revocation-core" "MaxDeliver: 3" "Ack()"; do grep -Fq "$s" "$f" || exit 1; done; ! grep -q "Nak()" "$f" && ! grep -qi "dlq" "$f" && echo BRIDGE_CONTRACT_OK'` → exit 0, stdout `BRIDGE_CONTRACT_OK`; cut exit 1.
- [ ] **AC8 — Malformed or mismatched events are ack-dropped with no nack loop. (R5)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -run "^TestMalformedAckDropNoNak$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /--- PASS: TestMalformedAckDropNoNak\/malformed_ack_drop_no_nak/{a=1} END{exit (f || !a)}" && echo ACK_DROP_OK'` → exit 0, stdout `ACK_DROP_OK`; cut exit 1.
- [ ] **AC9 — Security residual R1: validating `SubjectFor` helper, pinned consumer segment and validated-row provenance. (R6)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; test -f "$f" || exit 1; grep -Fq "func SubjectFor" "$f" && grep -Fq "[a-z0-9-]+" "$f" && grep -Fq "platform" "$f" && grep -Fq "subjectTenantSegment = 1" "$f" && cd apps/core && go test ./internal/server/ -run "^TestSubjectForUsesValidatedTenantRow$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS: TestSubjectForUsesValidatedTenantRow/{a=1} END{exit (f || !a)}" && echo SUBJECT_HELPER_OK'` → exit 0, stdout `SUBJECT_HELPER_OK`; cut exit 1. The PASS test proves the slug comes from a validated tenant row keyed by `tenantID`, not a caller string.
- [ ] **AC10 — Security residual R1: no dot, wildcard or reserved slug can publish or be consumed. (R6)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -run "^TestSubjectForRejectsDotWildcardAndReserved$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /--- PASS: TestSubjectForRejectsDotWildcardAndReserved\/slug_with_dot_rejected/{a=1} /--- PASS: TestSubjectForRejectsDotWildcardAndReserved\/wildcard_rejected/{b=1} /--- PASS: TestSubjectForRejectsDotWildcardAndReserved\/reserved_platform_rejected/{c=1} END{exit (f || !a || !b || !c)}"'` → exit 0, stdout empty; cut exit 1. Every subtest PASS is required and a single `--- FAIL` fails the bar.
- [ ] **AC11 — Closed event vocabulary and ruled dedup keys. (R7)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; test -f "$f" || exit 1; grep -Fq "revoked" "$f" && grep -Fq "refreshed" "$f" && grep -Fq "revoked:" "$f" && grep -Fq "refreshed:" "$f" && ! grep -qiE "created|updated|deleted" "$f" && echo VOCAB_OK'` → exit 0, stdout `VOCAB_OK`; cut exit 1.
- [ ] **AC12 — Security residual R2: N per-`sid` `revoked` events from committed family state. (R8)** Pass bar: `bash -c 'test -f apps/core/internal/models/auth_session.go && test -f apps/core/internal/server/session_bridge.go && grep -Fq "refresh_family_id" apps/core/internal/models/auth_session.go && grep -Eq "\.Members\(|\.FamilyOf\(" apps/core/internal/server/session_bridge.go && cd apps/core && go test ./internal/server/ -run "^TestFamilyFanoutEmitsOnePerSid$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /--- PASS: TestFamilyFanoutEmitsOnePerSid\/family_fanout_n_revoked/{a=1} END{exit (f || !a)}" && echo FAMILY_FANOUT_OK'` → exit 0, stdout `FAMILY_FANOUT_OK`; cut exit 1. All file guards run BEFORE `cd apps/core`.
- [ ] **AC13 — Multi-replica and cross-tenant negatives with no invented propagation number. (R9)** Pass bar: `bash -c 'for f in apps/core/internal/server/session_bridge.go apps/core/internal/server/session_bridge_test.go; do test -f "$f" || exit 1; done && ! grep -rnE "time\.(Second|Minute|Hour)|[0-9]+ *\* *time\." apps/core/internal/server/session_bridge.go apps/core/internal/server/session_bridge_test.go && cd apps/core && go test ./internal/server/ -run "^(TestReplicaRevocationDeniesOtherReplica|TestCrossTenantRevokeDenied)$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /--- PASS: TestReplicaRevocationDeniesOtherReplica\/revoke_replica_a_denies_replica_b/{a=1} /--- PASS: TestCrossTenantRevokeDenied\/cross_tenant_revoke_denied/{b=1} END{exit (f || !a || !b)}" && echo REPLICA_OK'` → exit 0, stdout `REPLICA_OK`; cut exit 1. Both files must exist, both are scanned for duration literals, and both PASS subtests are required.
- [ ] **AC14 — No Valkey key, no non-local deployment, and the fake refuses production. (R9)** Pass bar: `bash -c '! grep -rni "session:token:" apps/core/ && ! grep -rniE "session-revocation-core|SESSION" infrastructure/kustomize/overlays/ 2>/dev/null && cd apps/core && go test ./internal/server/ -run "^TestSessionStoreFakeRefusesInProduction$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS: TestSessionStoreFakeRefusesInProduction/{a=1} END{exit (f || !a)}" && echo DEV_RULE_ONLY'` → exit 0, stdout `DEV_RULE_ONLY`; cut exit 1 (negative greps pass, the fail-closed fake test is absent).
- [ ] **AC15 — Composed evidence line is pasted at close. (R10)** Pass bar: after AC1–AC14 are green, append exactly one line `- Evidence: COMPOSED_416B_OK <close-commit sha>` to `tmp/tkt-416b/composed-evidence.txt` and to this ticket's `## Verification` (the close-commit SHA convention of parent TKT-416 R6), then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416b-auth-sessions-and-subject-bridge.md | grep -Eq "^- Evidence: COMPOSED_416B_OK [0-9a-f]{7,40}$" && echo TOKEN_416B_PRESENT'` → exit 0, stdout `TOKEN_416B_PRESENT`; verified exit 1 at cut. A bare token in the owed-evidence table cannot satisfy the anchored line.
- [ ] **AC16 — Scoped Go gates are green. (R1, R2, R3)** Pass bar (both commands): `bash -c 'cd apps/core && go vet ./internal/server/ && go test ./internal/server/ -run "^(TestSessionStoreConfigRefusesBoot|TestSessionStoreFakeRefusesInProduction|TestSessionStoreErrorDenies|TestReplicaUnconfirmedDenies|TestCoreOnlyWriterProven|TestMalformedAckDropNoNak|TestSubjectForUsesValidatedTenantRow|TestSubjectForRejectsDotWildcardAndReserved|TestFamilyFanoutEmitsOnePerSid|TestReplicaRevocationDeniesOtherReplica|TestCrossTenantRevokeDenied)$" -count=1 -v 2>&1 | awk "/--- FAIL/{f=1} /^--- PASS:/{a++} END{exit (f || a != 11)}" && echo SCOPED_GATES_OK'` → exit 0, stdout `SCOPED_GATES_OK` (exactly 11 pinned PASS lines, zero `--- FAIL`), AND `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -skip "^(TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug|TestJoinTicketTenantDenialWarnHasNoSecrets|TestDebugLogsRawDecodedClaims|TestWarnStillRedactedWithClaimsAvailable|TestComposedSearchDenialWritesOneDenyPathAuditRecord|TestNewJourneyServiceSettleTargetsServiceStore|TestComposedSearchWritesAuditRow|TestMintReadsResolvedIDMembershipsDigest)$" -coverprofile=tmp/tkt-416b-cover.out >/dev/null && go tool cover -func=tmp/tkt-416b-cover.out | tail -1 | awk "{print; exit (\$3+0 < 60)}"'` → exit 0 with a total line of at least 60 percent. `./internal/models/` is dropped (its suite is RED on foreign findings); the eight skipped server tests are named pre-existing foreign reds with the decision-log reason, and the skip run is 69.4 percent at cut. The first command is exit 1 at cut, so AC16 is honestly RED.

## Verification

Commands run and their evidence. Nothing is green at cut; every row is owed at close.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC14 | database-qa / backend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including parity and boot-test counts |
| AC15 | implementer lane | section-scoped `COMPOSED_416B_OK` grep | exit 0, stdout `TOKEN_416B_PRESENT` |
| AC16 | database-qa / database-lead | `go vet` + coverage run | exit 0, total coverage line ≥60% |
| Static + review | database-lead / backend-lead | `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

Venue note: no AC requires a live database or NATS server. Manual iteration, if any, uses the sanctioned scratch Postgres at `localhost:15432` only; the suite uses the fake. Port 5432 is never touched.

Pre-flight bar exits at draft HEAD `aecaa9d41` (executed verbatim 2026-11-29, compact record — the diagnostic rows are deliberately green and are NOT close conditions):

| Bar | Exit | Observed |
| --- | ---- | -------- |
| AC1 family-discovery probe | 0 | stdout `1` (`=== RUN` line found in `./internal/provision/`); full test RED on six TKT-316o-owned findings |
| AC1 ticket-owned parity gate | 1 | `test -f internal/models/auth_session.go` |
| AC2 | 1 | empty SHA variable |
| AC3 | 1 | both carriers absent |
| AC4 | 1 | no `--- PASS: TestSessionStoreConfigRefusesBoot` |
| AC5 | 1 | no pinned PASS labels |
| AC6 | 1 | `session_bridge.go` absent |
| AC7 | 1 | `session_bridge.go` absent |
| AC8 | 1 | no pinned PASS label |
| AC9 | 1 | `session_bridge.go` absent |
| AC10 | 1 | no pinned PASS subtests |
| AC11 | 1 | `session_bridge.go` absent |
| AC12 | 1 | `auth_session.go` absent |
| AC13 | 1 | both bridge files absent |
| AC14 | 1 | negative greps pass, fake-refuses-prod test absent |
| AC15 | 1 | no anchored `- Evidence:` line (owed table alone) |
| AC16 scoped PASS gate | 1 | no pinned PASS lines |
| AC16 coverage sub-bar | 0 | `total: (statements) 69.4%` with the eight named foreign reds skipped — pre-existing floor, not a deliverable proof |

All 16 AC boxes remain unticked and `Status: draft`; no bar was made green by a `--- FAIL`, an absent file, or a token inside this owed-evidence table.

### Delivery-time bars (2026-11-29)

Executed verbatim from the ticket's pass bars by the `database-modeling` implementer after taking ownership of the stopped misrouted lane's uncommitted work. Recorded before the landing commit, so AC2 is honestly RED here — it flips to `SAME_COMMIT` once model + SQL land together; AC15 stays RED/OWED because close evidence is not fabricated at delivery time. AC7 is GREEN with the exact `MaxDeliver: 3` literal (a blank line and a comment pin isolate the field from gofmt's struct-literal alignment, so the byte form survives `gofmt -l`).

| Bar | Exit | Stdout |
| --- | ---- | ------ |
| AC1a (family discovery probe) | 0 | `1` |
| AC1b (ticket-owned parity gate) | 0 | `AUTH_SESSION_PARITY_OK` |
| AC2 (same-commit model + SQL) | 1 | *(empty — model/SQL still untracked pre-commit; re-run green after landing)* |
| AC3 (no tenant_id column) | 0 | `SCHEMA_IS_BOUNDARY` |
| AC4 (boot refusal) | 0 | `BOOT_REFUSAL_OK` |
| AC5 (error-deny + replica-unconfirmed-deny) | 0 | `DENY_PATHS_OK` |
| AC6 (Core-only writer) | 0 | `GATEWAY_PROXY_ONLY` |
| AC7 (stream/filter/durable/MaxDeliver/ack) | 0 | `BRIDGE_CONTRACT_OK` |
| AC8 (ack-drop, no nack) | 0 | `ACK_DROP_OK` |
| AC9 (validating SubjectFor + pinned segment) | 0 | `SUBJECT_HELPER_OK` |
| AC10 (dot/wildcard/reserved negatives) | 0 | *(empty — all three pinned PASS labels found)* |
| AC11 (closed vocabulary + dedup keys) | 0 | `VOCAB_OK` |
| AC12 (per-sid family fan-out) | 0 | `FAMILY_FANOUT_OK` |
| AC13 (multi-replica + cross-tenant, no duration literal) | 0 | `REPLICA_OK` |
| AC14 (no Valkey key / no deployment / fake refuses prod) | 0 | `DEV_RULE_ONLY` |
| AC15 (composed evidence line at close) | 1 | *(empty — close evidence is owed, not fabricated at delivery)* |
| AC16a (`go vet ./internal/server/` + 11 pinned PASS) | 0 | `SCOPED_GATES_OK` |
| AC16b (coverage, eight named foreign reds skipped) | 0 | `total: (statements) 68.6%` |

Supporting gates at the same delivery state: `go build ./...` exit 0; `go vet ./...` exit 0; `gofmt -l` over all five touched Go files empty; `go tool staticcheck -checks SA1019 ./internal/models/ ./internal/provision/ ./internal/server/` exit 0 (the corpus-wide run's sole `SA1019` is a pre-existing `go/parser.ParseDir` in untouched `internal/provisional/imports_test.go`, recorded as a foreign follow-up, not this ticket's finding); `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`. No AC box ticked, no status flipped, no composed-evidence line pasted.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-416b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416b-auth-sessions-and-subject-bridge.md | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** No access-JWT lifetime, remembered-refresh TTL or denylist sizing is pinned; [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites and a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) ratifies values. Production configuration is forbidden until then; AC13 proves ordering without a number.
- **ADR-023 Valkey promotion.** No `session:token:{token}` key may be written until the four conditions land and an ADR-023 lettered amendment is accepted.
- **Formal SESSION timing pin.** The ruled contract fixes names and ordering, not a propagation duration; the two-replica negative uses fake barriers.
- **TLS transport auth (ADR-042).** Dev-rule only; no production or non-local NATS deployment is in this ticket.
- **Go-first atomicity.** Model, migration and ERD must land together; a split commit fails AC2 and the migration policy.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
