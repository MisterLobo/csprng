<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416b — Durable `auth_sessions` and the ruled `session.*` bridge (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** database, backend, security
- **Status:** draft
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
- **R6 — Ruled subject and security residual R1.** Subject is `session.<tenant-slug>.<event_type>`; a new validating `SubjectFor(row.TenantID)`-style helper accepts only `[a-z0-9-]+` slugs, rejects any `.`, wildcard or reserved `platform`, rejects and logs without token or PII, and the consumer pins the segment index it reads. Supersedes: none.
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

- Model fields: `session_id` (the `sid`, PK component), tenant-local `sub`, `refresh_family_id`, `created_at`, `last_seen_at`, `expires_at`, `revoked_at`, `revoke_reason`, informational `user_agent` and `last_ip`, and **no `tenant_id` column**. Index `UNIQUE (sub, refresh_family_id)`, plus `(sub, revoked_at)` and `(expires_at)`. SQL is rendered from the registered model and transcribed, never hand-written; every migration carries a `WHY` comment and a `.down.sql`.
- Store seam: an interface with an in-memory fake (the suite's default, fail-closed outside dev when the environment is production) and a Postgres adapter used only in prod wiring. Missing DSN, NATS subject or signing config returns a boot error with a generic message.
- JetStream: `AddStream`/`UpdateStream` for `SESSION` with subject filter `session.>`; durable consumer `session-revocation-core`; `MaxDeliver: 3`; explicit `msg.Ack()` only after the handler has applied the event; malformed subject, unknown event type or tenant mismatch is `Ack()`-dropped (no `Nak`, no redelivery loop, no DLQ).
- Subject helper `SubjectFor(tenantID string) (string, error)` builds `session.<slug>.<event_type>`; slug validation regex `^[a-z0-9-]+$` rejects dots, `*`, `>` and the reserved literal `platform`. Rejection logs a generic refusal with no token, credential or PII. The consumer splits on `.` and reads exactly index `1` for the tenant slug and index `2` for the event type, validating both through the same closed vocabulary; the index is pinned as `const subjectTenantSegment = 1` in the bridge file so the contract is byte-checkable.
- Dedup uses `revoked:<sid>` and `refreshed:<jti>`. Family revoke reads committed family state and emits one `revoked` event per `sid`; the pinned subtest labels are `family_fanout_n_revoked`, `revoke_replica_a_denies_replica_b`, `replica_unconfirmed_denies` and `malformed_ack_drop_no_nak`.
- No duration literal appears in the bridge or its tests: ordering is asserted with fake barriers, not a made-up propagation window.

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

## Acceptance criteria

- [ ] **AC1 — Go-first `AuthSession` model + registered tenant model + SQL pair + parity proof. (R1)** Pass bar: `bash -c 'grep -Fq "AuthSession" apps/core/internal/models/tenant.go && test -f apps/core/internal/models/auth_session.go && ls apps/core/migrations/*_auth_sessions.up.sql apps/core/migrations/*_auth_sessions.down.sql >/dev/null && cd apps/core && go test ./internal/models/ -run "^TestTenantModelsParityWithTenantTemplate$" -count=1 -v 2>&1 | grep -c "^--- PASS: TestTenantModelsParityWithTenantTemplate"' ` → exit 0 with stdout `1`.
- [ ] **AC2 — Model and SQL land in one atomic commit. (R1)** Pass bar: `bash -c 'a=$(git log -1 --format=%H -- apps/core/internal/models/auth_session.go); b=$(git log -1 --format=%H -- apps/core/migrations/*_auth_sessions.up.sql); test -n "$a" && test "$a" = "$b" && echo SAME_COMMIT'` → exit 0, stdout `SAME_COMMIT`.
- [ ] **AC3 — Tenant table carries no `tenant_id` column. (R1)** Pass bar: `bash -c '! grep -ni "tenant_id" apps/core/internal/models/auth_session.go apps/core/migrations/*_auth_sessions.up.sql && echo SCHEMA_IS_BOUNDARY'` → exit 0, stdout `SCHEMA_IS_BOUNDARY`.
- [ ] **AC4 — Missing DSN, NATS subject or signing config refuses boot. (R2)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -run "^TestSessionStoreConfigRefusesBoot$" -count=1 -v 2>&1 | grep -c "^--- PASS: TestSessionStoreConfigRefusesBoot"' ` → exit 0 with stdout `1`.
- [ ] **AC5 — Store error and unconfirmed replica both deny. (R3)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -v 2>&1 | awk "/store_error_denies/{a=1} /replica_unconfirmed_denies/{b=1} /--- FAIL/{exit 1} END{exit !(a&&b)}"'` → exit 0 with stdout empty.
- [ ] **AC6 — Gateway never initiates revoke; Core's `AuthService` is the sole writer. (R4)** Pass bar: `bash -c '! grep -rniE "RevokeSession\(|session_revoke" apps/gateway/src --include="*.ts" && grep -Fq "AuthService" apps/core/internal/server/session_bridge.go && echo GATEWAY_PROXY_ONLY'` → exit 0, stdout `GATEWAY_PROXY_ONLY`.
- [ ] **AC7 — JetStream stream, filter, durable, `MaxDeliver` and ack semantics. (R5)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; for s in "SESSION" "session.>" "session-revocation-core" "MaxDeliver: 3" "Ack()"; do grep -Fq "$s" "$f" || exit 1; done; ! grep -q "Nak()" "$f" && ! grep -qi "dlq" "$f" && echo BRIDGE_CONTRACT_OK'` → exit 0, stdout `BRIDGE_CONTRACT_OK`.
- [ ] **AC8 — Malformed or mismatched events are ack-dropped with no nack loop. (R5)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -v 2>&1 | grep -c -- "--- PASS: .*malformed_ack_drop_no_nak"' ` → exit 0 with stdout at least `1`.
- [ ] **AC9 — Security residual R1: validating `SubjectFor` helper and pinned consumer segment. (R6)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; grep -Fq "func SubjectFor" "$f" && grep -Fq "[a-z0-9-]+" "$f" && grep -Fq "platform" "$f" && grep -Fq "subjectTenantSegment = 1" "$f" && echo SUBJECT_HELPER_OK'` → exit 0, stdout `SUBJECT_HELPER_OK`.
- [ ] **AC10 — Security residual R1: no dot, wildcard or reserved slug can publish or be consumed. (R6)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -v 2>&1 | awk "/slug_with_dot_rejected/{a=1} /wildcard_rejected/{b=1} /reserved_platform_rejected/{c=1} END{exit !(a&&b&&c)}"'` → exit 0 with stdout empty.
- [ ] **AC11 — Closed event vocabulary and ruled dedup keys. (R7)** Pass bar: `bash -c 'f=apps/core/internal/server/session_bridge.go; grep -Fq "revoked" "$f" && grep -Fq "refreshed" "$f" && grep -Fq "revoked:" "$f" && grep -Fq "refreshed:" "$f" && ! grep -qiE "created|updated|deleted" "$f" && echo VOCAB_OK'` → exit 0, stdout `VOCAB_OK`.
- [ ] **AC12 — Security residual R2: N per-`sid` `revoked` events from committed family state. (R8)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -v 2>&1 | awk "/family_fanout_n_revoked/{a=1} /--- FAIL/{exit 1} END{exit a}" && grep -Fq "refresh_family_id" apps/core/internal/models/auth_session.go'` → exit 0 with stdout empty.
- [ ] **AC13 — Multi-replica negative with no invented propagation number. (R9)** Pass bar: `bash -c 'cd apps/core && go test ./internal/server/ -count=1 -v 2>&1 | awk "/revoke_replica_a_denies_replica_b/{a=1} /--- FAIL/{exit 1} END{exit a}" && ! grep -rnE "time\.(Second|Minute|Hour)|[0-9]+ *\* *time\." apps/core/internal/server/session_bridge_test.go && echo REPLICA_OK'` → exit 0, stdout `REPLICA_OK`.
- [ ] **AC14 — No Valkey key and no non-local deployment. (R9)** Pass bar: `bash -c '! grep -rni "session:token:" apps/core/ && ! grep -rniE "session-revocation-core|SESSION" infrastructure/kustomize/overlays/ 2>/dev/null && echo DEV_RULE_ONLY'` → exit 0, stdout `DEV_RULE_ONLY`.
- [ ] **AC15 — Composed evidence token is pasted at close. (R10)** Pass bar: after AC1–AC14 are green, append the literal `COMPOSED_416B_OK` to `tmp/tkt-416b/composed-evidence.txt` and to this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416b-auth-sessions-and-subject-bridge.md | grep -Fq COMPOSED_416B_OK && echo TOKEN_416B_PRESENT'` → exit 0, stdout `TOKEN_416B_PRESENT`. At cut the token is absent — RED by design.
- [ ] **AC16 — Scoped Go gates are green. (R1, R2, R3)** Pass bar: `bash -c 'cd apps/core && go vet ./internal/models/ ./internal/server/ && go test ./internal/models/ ./internal/server/ -count=1 -coverprofile=coverage.out >/dev/null && go tool cover -func=coverage.out | tail -1'` → exit 0 with a total line showing ≥60% statement coverage.

## Verification

Commands run and their evidence. Nothing is green at cut; every row is owed at close.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC14 | database-qa / backend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including parity and boot-test counts |
| AC15 | implementer lane | section-scoped `COMPOSED_416B_OK` grep | exit 0, stdout `TOKEN_416B_PRESENT` |
| AC16 | database-qa / database-lead | `go vet` + coverage run | exit 0, total coverage line ≥60% |
| Static + review | database-lead / backend-lead | `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

Venue note: no AC requires a live database or NATS server. Manual iteration, if any, uses the sanctioned scratch Postgres at `localhost:15432` only; the suite uses the fake. Port 5432 is never touched.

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
