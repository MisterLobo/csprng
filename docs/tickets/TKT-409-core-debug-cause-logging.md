<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-409 — Core DEBUG=1 raw-cause logging (slice 1) and join-ticket tenant carrier (slice 2)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md` (Supervisor owns that section; this ticket-doc cut does not edit it)
- **Depends on:** [TKT-129](TKT-129-rls-enforcement.md) (tenant resolution, still `in-progress`; named handoff for slice 2, see `## Scope` and `## Risks / open questions`)
- **Depended on by:** none yet
- **Consolidation (2026-11-27, by addition):** Per user ruling "one ticket, debug first", the debug cause-logging cut and the join-ticket tenant-carrier cut are ONE ticket. Slice 1 (DEBUG=1 redacted raw-cause logging with production FATAL) lands FIRST; slice 2 (tenant-carrier fix) lands after. The debug slice's original text and AC1–AC14 stay byte-intact; everything for slice 2 is appended by addition. No second ticket was cut, so there is no duplicate to close.

## Goal

**Slice 1 (lands first).** When Core runs with the existing `DEBUG=1` setting in a non-production environment, each of the **seven named refusal branches** of `IssueSessionTicket` pinned in `## Implementation details` (`token_denied`, `issuer_untrusted`, `roles_invalid`, `tenant_absent`, `tenant_mismatch`, `secret_missing`, `mint_failed`) emits one DEBUG-level structured record carrying the raw underlying cause — the underlying `err.Error()` and gRPC status code where an error exists; on the tenant branch, the `tenant_metadata_present` / `tenant_match` booleans in place of an `err`, because that branch has no error value — under a strict allowlist that never includes request material. The four early silent returns at `auth_grpc_join_ticket.go:94-95`, `:103-104`, `:107-108`, and `:110-111` are explicitly OUT of this coverage set (see the dated scope row in `## Decision log`). When `DEBUG=1` in a production environment, Core refuses boot FATALLY with a non-empty reason and starts no listener or relay/consumer.

**Slice 2 (lands second).** The observed 401 in `login → discovery → book+confirm → booking detail → Join → Join → POST /api/rtc/join-ticket` is fixed at its root: the gateway passes a **server-resolved, Core-authoritative tenant UUID** to Core as the mint request's second operand, so the mint succeeds for a legitimate caller, while an absent operand still refuses and a mismatch still denies. The carrier shape is a design decision deferred to the pre-flight/architect ruling under an explicit trust-boundary constraint (R10).

Across both slices, the browser-visible 401 envelope, the BFF's cookie-to-bearer shape, the gateway's opaque bearer forwarding, and [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) stay byte-identical. Slice 1 makes the original 401 diagnosable; slice 2 removes its cause. This ticket does **not** itself implement [TKT-129](TKT-129-rls-enforcement.md)'s tenant resolver — that remains the named dependency and handoff.

**Amendment (2026-11-27, by addition; user ruling "Yes — add redacted WARN").** In addition to the DEBUG-only raw-cause tier, the previously silent tenant absence or mismatch refusal branch at `apps/core/internal/server/auth_grpc_join_ticket.go:146-150` emits exactly one **structured, redacted WARN in all environments, dev AND prod**, immediately before `grpcAuthDenied` is returned. The WARN carries only a stable outcome code (`tenant_absent` or `tenant_mismatch`), `request_id` when present in metadata, and presence booleans (`tenant_metadata_present`, `tenant_match`) — never a bearer, cookie, raw JWT claim, tenant secret, participant id, or full error string. This WARN is the always-on production diagnosability path for the exact 401 that was undiagnosable when the branch carried only an audit row; raw `err.Error()` detail remains exclusively in the DEBUG slice (dev/test only). The existing audit `denied` event and OTel signals remain the other production observability channels, and no full audit record is duplicated into the WARN. The 401 envelope, gateway, BFF, and ADR-022b are unchanged. **The decision that `DEBUG=1` in production is FATAL at boot is unchanged** — R5 and AC8/AC9 stay byte-identical and this amendment adds no exception to it.

**Second amendment (2026-11-27, by addition; user ruling verbatim: "the debug log should print the raw jwt claims for faster diagnosis. Bun debug hook does similar logging raw sql queries").** Under `DEBUG=1` in a non-production environment, the DEBUG helper additionally logs the **DECODED JWT CLAIM MAP VERBATIM** — the claim key/value pairs themselves (e.g. `sub`, `iss`, `aud`, `roles`, `tenant`, `exp`, `iat`, `kid`) — as one structured claim field, so a refusal can be diagnosed from the claims themselves. "Raw claims" means the decoded payload map only: the helper never logs the raw bearer/token string, the serialized JWT, its signature segment, or any secret or credential material. The always-on redacted WARN of the first amendment (R17/R18, AC25–AC27) is **UNCHANGED** in dev AND prod: it still carries only the stable outcome code, `request_id` when present, and the presence booleans — no claim value, no PII — even when a decoded claim map is available to the handler. `DEBUG=1` in production remains FATAL at boot with no listener or relay started (R5, AC8, AC9, byte-identical), so the dev-only claim exposure is bounded by that production gate. Reasoning: the Bun debug hook's habit of logging raw SQL queries is the apt analogy — the diagnostic value here is at the claim level, where a `tenant` or `roles` mismatch is visible directly; the earlier blanket claim prohibition in R3/R18 was over-broad for a dev-only DEBUG tier and is superseded on that side only. This paragraph adds to, and never rewrites, the first amendment; AC1–AC27 stay byte-identical.

**Existing corpus seam (not a new ruling) — by-addition clarification (2026-11-27).** The dev tenant source named in the earlier user clarification ("tenant resolution in dev is via the CSPRNG_DEFAULT_APP_SLUG in core") is an EXISTING CORPUS FACT, not a new requirement or design decision. `CSPRNG_DEFAULT_APP_SLUG` is read at `apps/core/internal/server/enrollment_wiring.go:72` (`enrollmentDefaultSlug`); `NewTenantContextInterceptor` (`apps/core/internal/server/tenant_interceptor.go:24-45`) resolves that slug to a tenant UUID and attaches it with `db.WithTenantContext`, read back through `db.TenantIDFromContext` (`apps/core/internal/db/rls.go:43-47`). A related existing seam, `cfg.DefaultTenantSlug` from `CSPRNG_DEFAULT_TENANT_SLUG` (`apps/core/internal/config/config.go:48-52,149`), is wired into `NewJWTClaimsTenantInterceptor` for the anonymous/dev method set at `apps/core/internal/server/server.go:1351,1362-1364`. The implementation task is to CONSUME those existing seams in `joinTicketTenantFromMetadata` (`auth_grpc_join_ticket.go:74-85`) for the DEV request operand when incoming `x-tenant-id` metadata is absent — not to invent a new seam, env name, config field, or ruling. The DEV fallback touches only the REQUEST operand: the PRINCIPAL operand remains `claims.TenantID` from validated claims, and Core's unchanged two-operand comparison at `auth_grpc_join_ticket.go:152-153` still decides — unresolved tenant refuses, mismatch denies, match mints. In PRODUCTION the strict absent-operand refusal is unchanged: any dev fallback must be gated by `!isProductionEnvironment(cfg.Env)` (or the equivalent existing production discriminator) and MUST be byte-verified by the implementer; `isProductionEnvironment` (`availability_wiring.go:151-157`) treats `prod`, `production`, and `staging` as production, so staging stays strict too. `CSPRNG_DEFAULT_APP_SLUG` is already refused in production at `enrollment_wiring.go:123,134`; no default tenant is synthesized in prod. This clarifies the DEV operand source only: the existing `TRUST-BOUNDARY-RULING-PINNED` row is NOT retracted and remains the PROD/STAGING carrier design and the named handoff to TKT-129/TKT-277f. AC16–AC24 (gateway carrier fixtures) stay byte-identical, unticked, and PROD/STAGING scope; AC15 stays green; this amendment adds no requirement, no decision row, and ticks no box.

## Requirements

- **R1 — Reuse the `DEBUG=1` config seam; add no new env name and no `--debug` CLI flag.** `cfg.Debug` is the single gate, already read at `apps/core/internal/config/config.go:138` as `GetEnv("DEBUG", "") == "1"`. The new helper consumes that field only; it does not add a config field, an env constant, or a command-line flag. Supersedes: none.
- **R2 — DEBUG-level only, nil-safe, and silent when disabled.** The helper emits at `Debug` level exclusively; it is a no-op when `cfg.Debug` is false or the package logger is nil. New refusal branches emit no Warn or Info record, in any environment. Supersedes: none.
- **R3 — Mandatory redaction with a closed allowlist and denylist.** The allowlist is exactly: underlying `err.Error()` cause text, gRPC status code, the closed branch token, `tenant_metadata_present`, `tenant_match`, and `authz.TokenFingerprint` output. The denylist forbids raw bearer or JWT bytes, `Authorization` and `Cookie` header values, any raw JWT claim or claim map, tenant or signing secrets, raw subject/room/peer identifiers, and participant PII. `err.Error()` values passed to the helper must never embed request material. Supersedes: none.
- **R4 — Raw-cause coverage at the seven named `IssueSessionTicket` refusal branches.** The seven named branches in `## Implementation details` each emit one DEBUG record when enabled; the previously silent tenant absence or mismatch branch at `apps/core/internal/server/auth_grpc_join_ticket.go:146-150` carries `tenant_metadata_present` and `tenant_match` booleans and no `err` (it has no error value). The four early silent returns at `:94-95`, `:103-104`, `:107-108`, and `:110-111` are out of scope for this coverage rule (dated scope row in `## Decision log`). No status, envelope, or refusal behavior changes. Supersedes: none.
- **R5 — Fail-closed production boot.** When `cfg.Debug` is true and `isProductionEnvironment(cfg.Env)` is true, Core refuses boot through a FATAL path with a non-empty reason before any HTTP or gRPC listener, relay, or consumer starts. The check is global (not inside the live-session trigger) and mirrors the TKT-408 precedent. Supersedes: none.
- **R6 — Byte-identity of wire and external artifacts.** Three distinct envelopes are pinned, not conflated: (1) the BFF's **own** no-cookie 401 `{code:'unauthenticated', message:'Session expired or invalid. Please sign in again.'}` at `apps/web/src/app/api/rtc/join-ticket/route.ts:69-72`; (2) the gateway's generic `{code:'invalid_or_expired', message:'Authentication failed'}` (`apps/gateway/src/auth/auth.service.ts:128-129`), which the BFF relays **verbatim** on an upstream refusal (`route.ts:177-184`); and (3) Core's `grpcAuthDenied = status.Error(codes.Unauthenticated, "invalid or expired token")` at `apps/core/internal/server/auth_grpc.go:115`. All three, plus ADR-022b, are unchanged; no new wire field, no new status class, no browser header forwarding, no return to direct browser-to-gateway calls. Supersedes: none.
- **R7 — Hermetic proof with negative cases.** Every named fixture runs with no database, service, port-forward, credential, or venue, using the in-package `*zap.Logger` observer seam. Cases include debug-on, debug-off, redaction under adversarial token and claims input, nil logger in dev, raw-cause coverage, production FATAL with no service start, and envelope byte-identity. Supersedes: none.
- **R8 — Toolchain clean and full A-floor code review.** `cd apps/core && go build ./... && go vet ./...` exit 0; the read-only doc-integrity gate reports `REGRESSION=0`; a non-author team lead grades the delivered code on the seven criteria with `A` as the minimum pass bar and files the grade with per-criterion evidence in `## Audit`. Supersedes: none.
- **R9 — No substrate or infra change (slice 1 only).** For **slice 1**: no schema, Bun model, migration, SQL, `.proto`, generated stub, config field, env name, gateway, web, or service restart; no live venue is touched. This rule does **not** forbid the slice-2 deliverable: the gateway tenant-carrier wiring and its hermetic spec are in scope under R10–R15, and the BFF's cookie-to-bearer shape, the gateway's opaque bearer forwarding, and the 401 envelopes pinned in R6 remain byte-identical. Supersedes: none; the earlier corpus-wide reading is superseded by the dated scope row in `## Decision log`.
- **R10 — Trust-boundary decision is a hard pre-flight gate for slice 2.** A browser-supplied `Host` or slug is spoofable unless overwritten by a trusted proxy; the carrier shape (trusted-proxy-overwritten Host, an internal slug header, or another trust-bounded seam) MUST be ruled on by pre-flight/architect and recorded as a dated decision-log row before any slice-2 implementation commit. The chosen carrier may carry only a source from which the **gateway** resolves a tenant via Core; it never carries a tenant UUID chosen by the caller. Supersedes: none.
- **R11 — Gateway never synthesizes, caches, or guesses a tenant.** The request tenant UUID must stay server-resolved by the gateway via Core from a slug ([TKT-207x](TKT-207x-gateway-mint-route.md):38 and :66; [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md):85). `tenantMetadataFor` omits `x-tenant-id` when unresolved (`apps/gateway/src/tenant-context.middleware.ts:78-85`), and an absent operand refuses the mint. Supersedes: none.
- **R12 — Caller-supplied `x-tenant-id` is ignored and overwritten.** A UUID sent by the caller in a tenant header is never forwarded or used as the mint operand ([TKT-331c](TKT-331c-gateway-forced-tenancy-rename.md):70); the resolved value wins and a caller-only value produces no carrier at all. Supersedes: none.
- **R13 — Two independently sourced operands are mandatory.** The credential's tenant comes from validated Core JWT claims and the request's tenant comes from server-side resolution; the request operand is never derived from bearer claims ([ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md):83-87). Absent refuses, mismatch denies, match mints — the comparison at `auth_grpc_join_ticket.go:146-150` stays as-is. Supersedes: none.
- **R14 — No 401 envelope change, no cookie forwarding, no direct browser-to-gateway reversion.** The BFF keeps its cookie-to-bearer shape and relays only status and body; it never forwards browser `Cookie` or `Authorization` and never becomes a direct browser-to-gateway call (which would reintroduce TKT-400's hard-refresh defect). Supersedes: none.
- **R15 — No credential or claim becomes tenant material in logs or metadata.** No bearer, cookie, or JWT claim value is logged, forwarded as a tenant carrier, or persisted by either slice. The separate uncommitted `console.log('token:', token)` at `apps/web/src/app/api/rtc/join-ticket/route.ts:138` is explicitly OUT of scope (see `## Risks / open questions`). Supersedes: none.
- **R16 — Implementation order is load-bearing.** Slice 1 (DEBUG=1 redacted raw-cause logging with production fail-closed) lands FIRST in its own logical commit or commits under `Refs: TKT-409`; slice 2 (tenant-carrier fix) lands only after, in separate logical commit or commits under the same footer. One slice never carries the other's files or reverts the other's bars. Supersedes: none.
- **R17 — Redacted WARN is emitted in all environments at the silent tenant branch.** At `apps/core/internal/server/auth_grpc_join_ticket.go:146-150`, immediately before each `return nil, grpcAuthDenied` on the tenant absence or mismatch path, exactly one structured WARN is emitted in dev AND prod through the existing `authLogWarn` (`handlers.go:268-272`) — no new wrapper, logger, env name, or config field. Its only fields are a stable outcome code (`tenant_absent` or `tenant_mismatch`), `request_id` when present in call metadata, and the presence booleans `tenant_metadata_present` / `tenant_match`. This rule supersedes R2's sentence "New refusal branches emit no Warn or Info record, in any environment" **solely** for this one branch; **Supersedes: R2 (only for the tenant absence or mismatch branch at `auth_grpc_join_ticket.go:146-150`).** The old R2 row is left byte-intact and still governs every other new branch; the dated supersession row in `## Decision log` records this explicitly.
- **R18 — WARN redaction is absolute.** The WARN never contains a bearer or cookie value, a raw JWT claim or claim map, a tenant or signing secret, a participant id or PII, or a full `err.Error()` string. Raw underlying error detail stays exclusively in the DEBUG slice (dev/test only). Supersedes: none.
- **R19 — Production observability posture is otherwise unchanged.** `DEBUG=1` in production remains FATAL at boot with no partial service start (R5, AC8, AC9 — unchanged and not excepted by this amendment). The existing audit `denied` event and OTel signals stay the other production observability channels; no full audit record is duplicated into the WARN. The 401 envelope, gateway, BFF, and ADR-022b are byte-identical. Supersedes: none.
- **R20 — The dev/test DEBUG helper logs the decoded JWT claim map verbatim as a structured field.** When `cfg.Debug` is enabled in a non-production environment, the DEBUG helper emits the DECODED JWT CLAIM MAP VERBATIM — the decoded claim key/value pairs (e.g. `sub`, `iss`, `aud`, `roles`, `tenant`, `exp`, `iat`, `kid`) from the hermetic fixture — as one structured claim field in its DEBUG output, so a refusal can be diagnosed from the claims themselves. This rule supersedes R3's denylist clause `any raw JWT claim or claim map` **solely** for that dev/test DEBUG output; every other R3 denylist item stays in force. R5, AC8, AC9 (production FATAL) and R17, R18, AC25–AC27 (always-on WARN) are unchanged. **Supersedes: R3 (only the `any raw JWT claim or claim map` denylist clause, for dev/test DEBUG output); R18 (only insofar as its `a raw JWT claim or claim map` clause was read to reach DEBUG output — the WARN contract itself is unchanged), via the 2026-11-27 user ruling.**
- **R21 — DEBUG boundary: no serialized token, signature, bearer, secret, or credential.** For this rule "raw claims" means the decoded payload map only; the serialized JWT, its signature segment, the raw bearer/`Authorization` value, cookie/header values, tenant or signing secrets, and credential material are never emitted by the DEBUG helper in any environment. This reaffirms the remainder of R3 and adds no new field to the always-on WARN. **Supersedes: none.**
- **R22 — The always-on redacted WARN contract is unchanged by the DEBUG-claims amendment.** The WARN at R17/R18 and AC25–AC27 still carries only the stable outcome code, `request_id` when present, and the presence booleans — no claim value, no PII, no bearer, no secret, no full error string — in dev AND prod, even when a decoded claim map is available to the handler. **Supersedes: none (reaffirms R17/R18 for the WARN).**

- **R23 — Every DEBUG refusal record carries a structured `stack` field whose top frame is the refusal site (DEBUG-only).** For every DEBUG-level record emitted by `authLogDebug` under `DEBUG=1` in a non-production environment, the record carries a structured field named `stack` produced by zap's `zap.Stack`, with a caller-skip so the top stack frame is the actual refusal site at `auth_grpc_join_ticket.go` rather than the `authLogDebug` helper. The `stack` field is DEBUG-only: the always-on redacted WARN at R17/R18 and AC25–AC27 NEVER carries a `stack` field in dev OR prod, and because `DEBUG=1` in production is FATAL at boot (R5, AC8, AC9) no DEBUG record — and therefore no `stack` field — exists in production. Reasoning: call-path diagnosis is the point of the DEBUG tier — the branch token and cause say what failed, the stack says which call path produced it; a stack frame is a code path (function name and file:line), not a secret or PII, so it does not breach R3/R21's redaction boundary; and the exposure is bounded by the unchanged production FATAL gate. **Supersedes: none (adds a DEBUG-side field).** The closedness wording in R3 ("The allowlist is exactly: ...") and the Implementation-details sentence "No other field name is emitted by the new helper" are SUPERSEDED on the DEBUG side only, for the added `claims` field (pinned by R20) and the new `stack` field, by the dated row in `## Decision log`; R3 and that sentence stay byte-identical and keep governing every other field.

- **R24 — The `x-tenant-slug` read is mint-route + allowlisted-Origin scoped, shares the Origin allowlist, still requires the verified bearer, and carries a binding deployment prerequisite.** The gateway reads the internal `x-tenant-slug` slug lookup key ONLY on `POST /api/v1/auth/join-ticket` and only when the request `Origin` exactly matches `mintAllowedOrigins()` (`auth.controller.ts:58-63`), and it reads it BEFORE `TenantContextMiddleware` folds it into `req.tenantSlug` — a controller-level overwrite is too late. The single `mintAllowedOrigins()` parser is the source of truth (no duplicated allowlist); `CORS_ORIGIN` may be `*` in existing venues, and Origin is CSRF-grade only — the verified bearer plus Core's independent two-operand comparison remain the real authorization. **Deployment prerequisite (C1):** an edge reverse proxy in front of `apps/web` must UNCONDITIONALLY strip and set `x-forwarded-host` on every inbound request; without that edge the dev/absent-header path fails closed and a browser-supplied `x-forwarded-host` is never tenant material. This row is added by the AC15 trust-boundary ruling and is the citation for AC33/AC34. **Supersedes: none.**

## Background / context

All line citations below were read-only verified at cut HEAD `ea1158fb4e75db49d8d34b45f9272f523a44ca74`.

**Cut-HEAD refresh (2026-11-27, by addition).** The `ea1158f…` citations above were verified at the original cut HEAD `ea1158fb4e75db49d8d34b45f9272f523a44ca74`. The fix pass runs at current HEAD `c08504ac85147466083f4ae375441adc105c1b06` (commit `docs(tickets): add redacted always-on WARN amendment to TKT-409`), whose only ticket change is the WARN amendment. Every historical "RED-at-HEAD" record below was verified at the cut HEAD and is retained byte-identically; pre-flight must re-verify all `file:line` pins at the review HEAD before relying on them. This note adds to, and does not rewrite, that evidence.

**The investigation gap (slice 1 motivation).** In the flow `login → discovery → book+confirm → booking detail → Join → Join → POST /api/rtc/join-ticket`, the browser BFF at `apps/web/src/app/api/rtc/join-ticket/route.ts:137,157-165` converts the HttpOnly cookie to a bearer and forwards only `Authorization`, `Content-Type`, and `Origin`; it has no tenant carrier and relays the upstream error envelope verbatim at `:177-184` (dropping any upstream `request_id`). Two 401 sources are byte-indistinguishable to the browser: the gateway `AuthMiddleware` generic denial (`apps/gateway/src/auth/auth.service.ts:128-129`, `invalid_or_expired` / "Authentication failed") and Core's tenant-denial branch. The silent branch at `apps/core/internal/server/auth_grpc_join_ticket.go:146-150` calls only `a.joinTicketAudit(ctx, "denied", ...)` at `:148` and returns `grpcAuthDenied` at `:149` — no warn log. Core's generic denial is `status.Error(codes.Unauthenticated, "invalid or expired token")` at `apps/core/internal/server/auth_grpc.go:115`. The roles branch at `:135-138` is also silent.

**The root cause (slice 2 motivation).** Gateway subdomain extraction reads ONLY `req.headers.host` (`apps/gateway/src/subdomain.middleware.ts:19`); there is no `x-tenant-id` or `x-tenant-slug` fallback anywhere in gateway source. `tenantMetadataFor` returns `{}` when the tenant UUID is unresolved (`apps/gateway/src/tenant-context.middleware.ts:78-85`). Core refuses the mint when the request tenant operand is absent or mismatched (`auth_grpc_join_ticket.go:146-150`), the gateway maps that to HTTP 401, and the BFF relays it verbatim (`route.ts:183`). Login, discovery, book, confirm, and booking detail succeed because they have no **second** tenant operand — Core resolves the tenant from JWT claims on those paths. [TKT-207x](TKT-207x-gateway-mint-route.md):176 records "Absent `x-tenant-id` fails every mint until [TKT-129](TKT-129-rls-enforcement.md) lands"; [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md):87 names the resolution as a build dependency; TKT-129 is **still `in-progress` with unchecked ACs**. `TenantContextMiddleware` is imported at `apps/gateway/src/main.ts:10` and constructed at `:96` with a resolver, but `apps/gateway/src/tenant-context.middleware.ts` is **untracked** at HEAD — a clean HEAD gateway build would fail on that import. Any slice-2 gateway work must coordinate file ownership with the lane that created it; never adopt or stage that foreign file.

**Existing seams reused, not reinvented.** `cfg.Debug` at `config.go:138`; dev `.env` has `DEBUG=1` (`apps/core/.env:8`) and the example has `DEBUG=0` (`apps/core/env.example:8`). Logger initialization reads `DEBUG` directly in `initLogger` (`server.go:450-461`, gate at `:452`) and again in `RunWithDeps` (`:963-971`). `log.Debug` is used once today (`server.go:2304`). There is `authLogWarn` at `handlers.go:268-272` but no `authLogDebug`. The production discriminator is `isProductionEnvironment` at `availability_wiring.go:151-157`. On the mint path, `metadataFor` (`apps/gateway/src/auth/backends.ts`) forwards the bearer opaquely and `tenantMetadataFor` (`tenant-context.middleware.ts:78-85`) is the only tenant-carrier builder, first used on the mint call per TKT-207x:67.

**User rulings (2026-11-27, verbatim and binding).**

1. **"Reuse DEBUG=1 env"** — do NOT add a new `--debug` CLI flag; consume the existing `cfg.Debug` seam only.
2. **"Fail closed if enabled in prod"** — `DEBUG=1` in production must be FATAL at boot (refuse to serve), matching the [TKT-408](TKT-408-dev-live-session-relay-venue.md) dev-flag precedent.
3. **"One ticket, debug first"** — the two cuts are ONE ticket, with the DEBUG=1 cause-logging slice landing before the tenant-carrier fix.

4. **(By addition, 2026-11-27, verbatim and binding)** "the debug log should print the raw jwt claims for faster diagnosis. Bun debug hook does similar logging raw sql queries". This **supersedes the earlier redaction prohibition on raw claims in the DEBUG slice only**: the decoded payload map is now logged under `DEBUG=1` in dev/test, while the serialized JWT, its signature, the bearer string, and all secret/credential material remain forbidden (R21), and the always-on WARN stays redacted in dev AND prod (R17/R18, R22, AC25–AC27). The Bun debug hook's raw-SQL logging is the analogy the user chose for claim-level diagnosis; the blanket claim ban in R3/R18 was over-broad once the exposure is confined to a dev-only DEBUG tier behind the unchanged production FATAL gate (R5, AC8, AC9).

**Scope boundary with neighboring tickets.** [TKT-401](TKT-401-core-path-logging.md) defined the reason-code/cause-class vocabulary for Core's critical paths; this ticket adds a debug-only raw-cause tier for the join-ticket surface and does not edit that ticket's files. TKT-207x owns the gateway mint route and its backend method; this ticket changes only the tenant operand source feeding `tenantMetadataFor`, not the route body, Origin allowlist, or opaque bearer forwarding. [TKT-129](TKT-129-rls-enforcement.md) owns tenant resolution; this ticket consumes the seam and records the handoff, never invents a resolver. [migration-policy §0](../architecture/migration-policy.md#0-scope) is out of scope: no schema, model, migration, seed, or stored-shape change is made, so the Go-first chain does not bind.

## Scope

- In scope:
  - Slice 1: new `apps/core/internal/server/debug_logging.go` (nil-safe DEBUG-gated `authLogDebug`, closed field allowlist/denylist, `authz.TokenFingerprint` identity rule, pure `debugBootRefusalReason`, injectable fatal seam); DEBUG records at the seven named branches of `auth_grpc_join_ticket.go`; the global boot gate in `RunWithDeps` after logger init before its first production gate; new `debug_logging_test.go` with the nine named hermetic fixtures (AC2–AC9, AC11).
  - Slice 2: the tenant-carrier wiring that supplies a server-resolved tenant UUID to the mint call, under the trust-boundary carrier shape ruled in pre-flight; named hermetic gateway fixtures for the six behaviors in AC16–AC21; the unchanged two-operand comparison is pinned by AC24.
  - This ticket file and the single `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - TKT-129's resolver implementation and any new config key for forced tenancy; the gateway resolver file is a foreign untracked artifact, not this ticket's to adopt or stage.
  - A new env name, config field, `--debug` CLI flag, warn/info logging from the new branches, or production DEBUG logging.
  - **By addition (2026-11-27) — scope correction:** the phrase "warn/info logging from the new branches" in the bullet above is LANDED HISTORY and is SUPERSEDED **only** for the single redacted WARN at `auth_grpc_join_ticket.go:146-150` authorized by R17–R19. Every other new branch stays silent at Warn and Info, and production DEBUG logging stays forbidden. No part of R5, AC8, or AC9 is superseded by this correction.
   - **By addition (2026-11-27) — DEBUG raw-claims scope correction:** the denylist phrase `any raw JWT claim value or claim map` in the Slice 1 **Implementation details** bullet above is LANDED HISTORY and is SUPERSEDED **only** for the DEBUG helper's decoded claim-map field under `DEBUG=1` in a non-production environment (R20, AC28–AC30). R21's boundary still forbids the serialized JWT, its signature, the raw bearer/token string, headers, secrets, and PII in DEBUG output in every environment; the always-on WARN contract (R17/R18, R22, AC25–AC27) is unchanged in dev AND prod; and R5, AC8, AC9 keep `DEBUG=1` in production FATAL. No other out-of-scope bullet is changed.
  - The 401 response envelope, Core's `grpcAuthDenied`, the BFF's cookie-to-bearer shape, the browser-to-gateway transport, and ADR-022b — all byte-identical.
  - Caller-supplied tenant material as an operand, bearer-derived request tenancy, cookie forwarding upstream, and any synthesized or cached tenant.
  - The uncommitted `console.log('token:', token)` at `apps/web/src/app/api/rtc/join-ticket/route.ts:138` — a separate bearer-log leak, disclosed in `## Risks / open questions`, owned by a different narrow fix and not changed here.
  - TKT-401's reason-code/cause-class table and files, `booking_failure_log.go`, and the live-session trigger's boot gates.
  - Schema, Bun models, migrations, `.proto`, generated stubs, identities, secrets custody, service restarts, and live venues.
- Interface boundaries (what this ticket owns vs. what its dependencies own):
  - `cfg.Debug` (`config.go:138`) — **read-only consumed** by slice 1; the config loader and env names are untouched.
  - `log *zap.Logger` (`server.go:72`), `authLogWarn` (`handlers.go:268-272`) — **read-only consumed**: slice 1 adds a sibling `authLogDebug` in a new file and never edits `handlers.go`.
  - `authz.TokenFingerprint` and `grpcAuthDenied` (`auth_grpc.go:115`) — **read-only consumed**; only fingerprint output is logged; the generic denial value is unchanged.
  - `isProductionEnvironment` (`availability_wiring.go:151-157`) — **read-only consumed** for the global gate; no other production discriminator is invented.
  - Composition root (`Run` at `server.go:411`, `RunWithDeps` at `:952`) — **this ticket's half is the new gate only**; registration order and existing production gates are untouched.
  - `tenantMetadataFor` (`apps/gateway/src/tenant-context.middleware.ts:78-85`) — **read-only consumed** by slice 2: this ticket supplies the resolved request that makes it return a UUID; its UUID guard and owner lane are unchanged, and the untracked file is never staged here.
  - Gateway mint route and `CoreAuthGrpcBackend` (TKT-207x) — **read-only consumed**: route shape, Origin allowlist, opaque `metadataFor` bearer forwarding, and request/response bodies are unchanged; slice 2 touches only the tenant operand source.
  - Core two-operand comparison (`auth_grpc_join_ticket.go:146-150`) — **read-only consumed**: slice 2 makes the request operand resolvable; it does not weaken absent-refuse or mismatch-deny.
  - BFF relay (`route.ts:137,157-165,177-184`) — **read-only consumed**: cookie-to-bearer shape and generic envelope stay byte-identical; no browser header is forwarded.
  - TKT-129 resolver / `TENANT_RESOLVER` — **named dependency and handoff**: owned by the in-progress TKT-129; this ticket records the dependency and stops if the seam is unavailable rather than synthesizing a tenant.

## Implementation details

### Slice 1 — DEBUG=1 redacted raw-cause logging (lands first)

- **Helper seam (new file `apps/core/internal/server/debug_logging.go`).** Define `authLogDebug(msg string, fields ...zap.Field)` beside the existing warn helper's pattern: it is a no-op unless the DEBUG gate is enabled and `log != nil`, then calls `log.Debug(msg, fields...)`. Define one package-level `debugLoggingEnabled bool` set exactly once at boot from `cfg.Debug` through `configureDebugLogging(cfg)`, before any listener or relay starts; never mutate it afterwards. Tests mutate it only through a `debug_logging_test.go`-local setter. Define `debugBootRefusalReason(cfg *config.Config) string` returning a distinct non-empty reason when `cfg.Debug && isProductionEnvironment(cfg.Env)`, and empty otherwise. Define `var debugBootFatal = func(msg string, fields ...zap.Field) { log.Fatal(msg, fields...) }` as the fatal seam; production uses the default, tests replace it with a recorder.
- **Exact allowlist (field names pinned).** `branch` (one closed token: `token_denied`, `issuer_untrusted`, `roles_invalid`, `tenant_absent`, `tenant_mismatch`, `secret_missing`, `mint_failed`), `cause` (the underlying `err.Error()` string, only where an error exists), `grpc_code` (gRPC code string where an error exists), `tenant_metadata_present` (bool), `tenant_match` (bool), and `fingerprint` (only `authz.TokenFingerprint(raw)` output). No other field name is emitted by the new helper.
- **Exact denylist (asserted by the redaction fixture).** Raw bearer or JWT bytes; `Authorization`, `Cookie`, or `Origin` header values; any raw JWT claim value or claim map; `CSPRNG_JOIN_TICKET_SECRET`, `CSPRNG_JWT_SECRET`, or any secret value; raw `claims.Subject`; raw room or peer IDs; email, display name, UUID, or other participant PII. The `cause` value must be the underlying error only — the implementer must not format request material into an error that reaches this helper.
- **Branch pins (`apps/core/internal/server/auth_grpc_join_ticket.go`).** `token_denied` at `:113-118`; `issuer_untrusted` at `:119-122`; `roles_invalid` at `:135-138`; **`tenant_absent` / `tenant_mismatch` at `:146-150`** (carry `tenant_metadata_present` and `tenant_match` computed from `joinTicketTenantFromMetadata(ctx)` and `claims.TenantID`); `secret_missing` at `:153-158`; `mint_failed` at `:171-175`. Each emits exactly one DEBUG record. Existing `authLogWarn` calls stay byte-identical.
- **Boot gate seam (pin at cut; exact insertion line to be re-verified in pre-flight).** In `RunWithDeps` (`server.go:952`), wire `configureDebugLogging(cfg)` and the `debugBootRefusalReason` gate immediately after `:972` (`defer log.Sync()`) and **before** the first existing production gate `validateAvailabilityCursorForBoot` at `:984-988`: if the reason is non-empty, call `debugBootFatal("server: refusing production boot with DEBUG=1", zap.String("reason", reason))` so no listener, relay, or consumer starts. `Run` (`:411-437`) delegates at `:437`, so it is covered. **Disclosure:** `initLogger` (`:450-461`) and `RunWithDeps` (`:963-971`) read `DEBUG` via `os.Getenv` directly rather than `cfg.Debug`; pre-flight must verify that no production path reaches serving with a production `cfg.Env` and `cfg.Debug == true` without the new gate, and confirm the insertion line at review HEAD (line numbers are cut-time pins, not immutable).
- **Hermetic named fixtures (`apps/core/internal/server/debug_logging_test.go`).** Use `observer.New(zap.DebugLevel)` + `log = zap.New(core)` (pattern at `booking_log_identity_test.go:70-72`). Top-level tests, no `t.Run`, exact names: `TestAuthLogDebugEmitsWhenEnabled` (AC2), `TestAuthLogDebugSilentWhenDisabled` (AC3), `TestAuthLogDebugNilLoggerIsNoopInDev` (AC4), `TestJoinTicketTenantBranchLogsRawCauseInDebug` (AC5), `TestJoinTicketDebugLogsRedactSecretsAndPII` (AC6), `TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug` (AC7), `TestDebugBootRefusalReasonProdDebugFailsClosed` (AC8), `TestDebugBootGateRefusesBeforeServiceStart` (AC9), `TestJoinTicketDenialEnvelopeUnchanged` (AC11). The redaction fixture emits a `t.Log` line naming the allowlist fields it scanned.
- **Redacted always-on WARN seam (by addition, 2026-11-27).** At `auth_grpc_join_ticket.go:146-150`, on both the `requestTenant == ""` / `claims.TenantID == ""` absence path and the `requestTenant != claims.TenantID` mismatch path, emit exactly one WARN immediately before `return nil, grpcAuthDenied`, using the existing nil-safe `authLogWarn` (`handlers.go:268-272`). No new helper, wrapper, logger, env name, config field, or fatal-path change is introduced. The existing `authLogWarn` calls at `:115`, `:120`, `:155`, and `:173` stay byte-identical, and the `joinTicketAudit(ctx, "denied", ...)` row at `:148` stays byte-identical; the WARN is an additional one-line structured signal, not a duplicated audit record.
- **WARN field contract (pinned, closed).** Allowed fields are exactly: `outcome` (the stable token `tenant_absent` or `tenant_mismatch`), `request_id` (only when present in call metadata, otherwise omitted), `tenant_metadata_present` (bool), and `tenant_match` (bool). No `cause`, no `err.Error()`, no `grpc_code` prose, no `fingerprint`, no subject, no room or peer id, no header value, no claim value, and no secret appears in the WARN. The WARN is emitted regardless of `cfg.Debug`; the DEBUG record at the same branch remains gated and is the only carrier of raw error detail.
- **Three additional named hermetic WARN fixtures (by addition).** In `debug_logging_test.go`, add top-level tests with no `t.Run`: `TestJoinTicketTenantDenialLogsRedactedWarn` (AC25 — one WARN, `outcome=tenant_absent` or `tenant_mismatch` plus both booleans, captured and emitted via `t.Log`), `TestJoinTicketTenantDenialWarnHasNoSecrets` (AC26 — adversarial bearer, claim map, and participant id sentinels drive the same branch; assert none appears in the captured WARN), and `TestJoinTicketTenantDenialWarnInProductionMode` (AC27 — production discriminator on, WARN still emitted, while the unchanged DEBUG=1 production gate still fails closed at boot). Each fixture emits a distinctive completion marker (`WARN_CONTRACT_OK`, `WARN_REDACTION_OK`, `WARN_PROD_OK`) via `t.Log` so verbose output is diagnosable; each AC bar's **single decisive positive guard remains the `--- PASS:` line** for that fixture. These three bars are ADDITIONAL: they supersede no existing AC, and AC1–AC24 stay byte-identical.
- **DEBUG decoded-claim-map contract (by addition, 2026-11-27).** The Slice 1 `authLogDebug` helper emits, in addition to the closed allowlist fields, exactly one structured claim field named `claims` carrying the **DECODED JWT CLAIM MAP VERBATIM** from the hermetic fixture — its claim key/value pairs are printed as-is (the fixture includes at least `sub`, `roles`, `tenant`, and `exp`; `iss`, `aud`, `iat`, and `kid` may also be present). "Raw claims" means the decoded payload map only, never the serialized JWT. The field is emitted only when `cfg.Debug` is enabled in a non-production environment; the production FATAL gate (R5, AC8, AC9) is untouched. The boundary in R21 is absolute: no serialized token, no signature segment, no bearer or `Authorization` value, no header value, no secret, no credential, and no participant PII is ever emitted by this helper in any environment. The earlier implementation-details denylist phrase `any raw JWT claim value or claim map` is LANDED HISTORY superseded only for this `claims` field (see the dated scope and decision rows).
- **Always-on WARN unchanged with claims available (by addition).** The WARN at `auth_grpc_join_ticket.go:146-150` keeps the closed field contract at R17/R18 and AC25–AC27 — `outcome`, `request_id`, presence booleans only — in dev AND prod, and it emits **no** claim value even when the decoded claim map has been computed and is available to the handler. No WARN field is added and no WARN AC (AC25–AC27) is rewritten.
- **Three additional named hermetic DEBUG-claim fixtures (by addition).** In `apps/core/internal/server/debug_logging_test.go`, add top-level tests with no `t.Run`: `TestDebugLogsRawDecodedClaims` (AC28 — the captured DEBUG output contains the exact decoded claim key/value pairs from a hermetic fixture, at least `sub`, `roles`, `tenant`, `exp`, printed as the structured `claims` field), `TestDebugNeverLogsTokenOrSignature` (AC29 — with an adversarial fixture the same output contains NONE of the bearer string, the serialized JWT, or its signature segment), and `TestWarnStillRedactedWithClaimsAvailable` (AC30 — with a decoded claim map available to the handler the always-on WARN still contains no claim value). Each fixture is hermetic (observer logger, no DB/service/port/credential) and its single decisive positive guard is the `--- PASS:` line for that one test, per the shared capture-then-grep shell rule. These three bars are ADDITIONAL: they supersede only the DEBUG-side claim prohibition and do not change AC25–AC27 or any other existing AC.

### Slice 2 — tenant-carrier fix (lands second)

- **Carrier decision first.** Pre-flight/architect records **one NEW dated decision-log row** (added after this cut) whose Decision cell carries the distinctive inline marker `TRUST-BOUNDARY-RULING-PINNED` and whose **Reasoning cell names BOTH the chosen carrier shape AND the trusted-proxy overwrite constraint** (how a trusted proxy overwrites any browser-supplied `Host` or slug, and the seam that makes the value non-spoofable). The marker is intentionally absent from every decision row at cut, so AC15 fails closed; no slice-2 code is written before that row exists (AC15). The carrier may carry only a source for server-side resolution; it never carries a caller-chosen tenant UUID.
- **Tenant operand seam.** The gateway resolves the slug to a tenant UUID via Core (TKT-129's resolver seam, consumed as-is) and passes the resolved request state to `tenantMetadataFor` (`tenant-context.middleware.ts:78-85`), which is the only place `x-tenant-id` is built. The mint backend merges `metadataFor(ctx)` with `tenantMetadataFor(req)` exactly as pinned at TKT-207x:67; no second metadata source is added. A missing resolver yields `{}`, therefore no carrier, therefore Core's absent-operand refusal — never a default, cached, or guessed UUID.
- **Caller value handling.** Any caller-supplied `x-tenant-id` is dropped before metadata assembly and overwritten only by the resolved value; a caller-only value produces no carrier at all ([TKT-331c](TKT-331c-gateway-forced-tenancy-rename.md):70). The bearer is forwarded opaquely through `metadataFor` and is never parsed into the request tenant.
- **Comparison stays fail-closed.** `auth_grpc_join_ticket.go:146-150` keeps the two-operand comparison unchanged: match mints, mismatch denies, absent refuses. No claim-derived fallback, no room-derived tenant, no empty-string match.
- **Hermetic named gateway fixtures.** New spec `apps/gateway/src/auth/join-ticket-tenant.spec.ts` with exactly six named cases, driven by an injected fake resolver and a fake Core mint backend (no HTTP server, no gRPC channel, no DB, no Env). **All six are TOP-LEVEL `it(...)` calls with no enclosing `describe`**, so Jest's verbose reporter prints `✓ <case name>` at top level and the pass bars can grep that literal (nx's own `--testNamePattern` echo contains the case name but never the `✓ ` prefix). The cases are: `resolvable tenant slug yields Core resolved x tenant id on the mint call` (AC16), `absent tenant carrier fails closed with no x tenant id and no mint` (AC17), `caller supplied x tenant id is overwritten and never forwarded` (AC18), `slug resolving to a different tenant than the bearer claim is denied` (AC19), `no bearer or cookie is logged or forwarded as tenant material` (AC20), and `browser visible 401 envelope is unchanged` (AC21). Every case uses the existing generic gateway error envelope; no new status or field.
- **No substrate change.** No new env name, config key, proto field, generated stub, cookie attribute, or browser-visible field; the BFF's `Authorization` attach and status-plus-body relay stay byte-identical.

- **Existing corpus seam (not a new ruling) — DEV operand implementation task (by addition, 2026-11-27).** `joinTicketTenantFromMetadata` (`auth_grpc_join_ticket.go:74-85`) currently returns `""` when incoming `x-tenant-id` metadata is absent. In a NON-PRODUCTION Core process only, the implementer CONSUMES the already-landed dev tenant seams to supply that request operand: the slug read by `enrollmentDefaultSlug` (`enrollment_wiring.go:72`), resolved and attached by `NewTenantContextInterceptor` (`tenant_interceptor.go:24-45`), and read back with `db.TenantIDFromContext` (`db/rls.go:43-47`); the related `cfg.DefaultTenantSlug` from `CSPRNG_DEFAULT_TENANT_SLUG` is already wired into `NewJWTClaimsTenantInterceptor` at `server.go:1351,1362-1364` for the anonymous/dev method set. No new seam, env name, config field, metadata key, wire field, or ruling is introduced. The resolved value feeds the same request-operand variable at `auth_grpc_join_ticket.go:152` and the same comparison at `:153`; the claims operand (`claims.TenantID`, validated at `:113`) is never used to fill the request operand and is never overwritten. Any fallback MUST be behind `!isProductionEnvironment(cfg.Env)` (`availability_wiring.go:151-157`, true for `prod`, `production`, `staging`) or an equivalent existing production discriminator, byte-verified by the implementer; when the slug is unset, unresolvable, or the process is production/staging, behavior stays absent-operand refuse with no synthesized or cached tenant. The gateway carrier fixtures AC16–AC24 remain PROD/STAGING scope and are not touched here; the named Core fixtures are AC35/AC36.

### Shared execution rules (both slices)

- **AC shell form (binds every test AC).** No bare `go test | grep -q` or bare `nx test | grep -q` under `pipefail`; each bar captures output before grepping:
  ```
  out=$(go test ./internal/server -run '^NAME$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: NAME' && echo OK
  ```
  For gateway Jest bars, capture with `--verbose` and use the **greenable** guard: `Test Suites: 1 passed, 1 total` (literal), a `Tests:.*1 passed` regex (because `-t` over a six-case describe emits `Tests: 5 skipped, 1 passed, 6 total`, never `Tests: 1 passed, 1 total`), `grep -cF -- '✓ <case>'` equal to exactly `1`, and zero uppercase `FAIL` lines. `grep -Fq` is an unanchored substring match, so Go's `(0.00s)` suffix cannot make a bar red by construction; grepping the `✓ ` prefix prevents nx's own pattern-echo line from satisfying the case-name needle. A missing, renamed, or skipped fixture yields no positive needle and fails closed.
- **Commit order (R16).** Slice 1 lands first with a commit subject containing `debug-logging`; slice 2 lands after with a commit subject containing `tenant-carrier`; both carry `Refs: TKT-409` in the body. No slice sweeps the other's files.

## Prerequisites

No live infrastructure is required or authorized. Cut-time baseline: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` is PASS with 0 duplicates; `GetEnv("DEBUG"` occurs exactly once in `config.go`; the prescribed capture-then-grep shell pattern exits 0 on a synthesized `--- PASS:` line; `apps/gateway/src/tenant-context.middleware.ts` is untracked and imported at `apps/gateway/src/main.ts:10`. **Stop lines:** (1) if pre-flight finds the boot-gate seam at `server.go:972-984` cannot carry the global check without touching a foreign production gate, record the conflict and stop; (2) if the `TRUST-BOUNDARY-RULING-PINNED` ruling has not landed in a NEW dated decision row whose Reasoning names the carrier shape and the trusted-proxy overwrite constraint, slice 2 does not start; (3) if the untracked tenant-context file's owner cannot be identified, record the missing seam and stop — never stage a foreign file, never point at a shared venue, never synthesize a tenant.

## Plan

1. Implementer (after explicit dispatch, and after AC15's trust-boundary pin): land **slice 1** first — `debug_logging.go`, the global gate in `RunWithDeps`, the seven DEBUG records, and the nine hermetic fixtures — in one or more logical commits with `debug-logging` in the subject and `Refs: TKT-409` in the body.
2. Implementer: land **slice 2** after slice 1 — the tenant-carrier wiring and the six named gateway fixtures — in separate logical commits with `tenant-carrier` in the subject and the same footer. Consume TKT-129's resolver seam as a named handoff; do not stage the untracked middleware file.
3. Implementer: run AC1–AC12 and AC15–AC24 locally, paste outputs into `## Verification`. Testing agent: run the scoped Core and gateway suites with coverage and paste outputs. QA agent: run `go build ./...` and `go vet ./...` for Core and the scoped TS gates for gateway.
4. QA gate (owner: testing + QA agents + team lead): with both suites green and static clean, have `backend-lead` perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. Full review is mandatory: the change touches auth, secrets-adjacent code, a production boot gate, and tenant isolation. `devops-qa` then runs the read-only `node scripts/gate-doc-integrity.mjs` as the FINAL gate.
5. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked with pasted evidence, all commits landed under `Refs: TKT-409` in slice order, QA and the `A`/`A+` code-review row cited from `## Audit`; record the close verdict and full commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut a standalone `feature` ticket at `draft`, P2, tags `backend, security, dx`, with one lane and mechanically executable AC bars for the DEBUG cause-logging work. | The deliverable is new capability (a DEBUG-gated raw-cause helper plus a production fail-closed gate), not a defect fix: no product path returned a wrong answer and no data was at risk at that cut. P2 placed it with the TKT-401 observability work; priority orders selection only and never overrides an AC or gate. This row is LANDED HISTORY for the debug slice and is SUPERSEDED on scope and priority by the consolidation row below, not rewritten. | `bugfix` (would invite the ≤5-line review exemption on an auth-adjacent production boot change); `research` (the research content is seam verification in pre-flight, not the deliverable); an ADR (no architecture decision is made — DEBUG reuse and prod FATAL are user rulings, and ADR-022b stays byte-identical). |
| 2026-11-27 | Record the user's verbatim rulings: "Reuse DEBUG=1 env" and "Fail closed if enabled in prod". | `cfg.Debug` already exists at `config.go:138` and `initLogger` / `RunWithDeps` already branch on `DEBUG=1` at `server.go:452` and `:963`; adding a second env name or a `--debug` flag would duplicate one setting and create a second production footgun. TKT-408 established that an explicit dev opt-in must be FATAL in production, never warn-and-skip, so DEBUG=1 in prod must refuse boot before any service starts. | New `--debug` CLI flag (rejected: second control surface, user ruled it out); a new env name such as `CSPRNG_DEBUG_CAUSE_LOGS` (rejected: duplicate configuration and a new prod misconfiguration path); DEBUG allowed in prod (rejected: raw causes would reach production logs and violate R3); warn-and-skip in prod (rejected: TKT-408 precedent, silent fail-open). |
| 2026-11-27 | Log a closed allowlist of cause, gRPC code, branch token, presence booleans, and `authz.TokenFingerprint` output; never raw bearer, header, claim, secret, identifier, or PII. | The motivation is to discriminate a Core tenant denial from a gateway AuthMiddleware denial, which needs only the failing predicate and its underlying error — not request material. TKT-401's R3 and the house rule against secrets in logs forbid raw credential and PII fields; the BFF's byte-identical relay means the diagnostic value must come from Core's side. | Log `err.Error()` plus the full token or claims (rejected: bearer and claim leakage); log `claims.Subject` as identity (rejected: participant PII; fingerprint is the established primitive); log at Warn/Info in prod (rejected: R2 and the user's DEBUG-only framing); put the raw cause in the 401 body (rejected: R6 wire byte-identity and an existence oracle). |
| 2026-11-27 | Leave the tenant operand, gateway, BFF, and ADR-022b untouched while scoping slice 1. | The silent branch makes the cause undiagnosable, but the cause itself is the absent `x-tenant-id` recorded at `auth_grpc_join_ticket.go:11-13` and TKT-207x:176; slice 1 only makes it visible. Cross-cutting a tenant fix into a logging slice would mix owners and turn a diagnosability change into an authz change. | Fix tenant resolution in slice 1 (rejected: TKT-129 owns it and is still in-progress; slice 2 owns the carrier); change the 401 envelope to carry a cause (rejected: R6 and no-surprise); revert to direct browser-to-gateway calls (rejected: reintroduces TKT-400's hard-refresh defect). |
| 2026-11-27 | This slice is ticket docs only: no code, no AC ticks, no status flip beyond `draft`, no session-log edit, no dispatch, no push. | The brief scopes the slice to the new ticket and its README row; session-log coverage is the Supervisor's call per the standing coverage ruling. Staging is by explicit pathspec because many other lanes have uncommitted work in this shared tree. | Appending a session section here (rejected: outside the ticket-docs slice; flagged as a coverage follow-up for the Supervisor); `git add -A` or `git add .` (rejected: sweeps other lanes' work); `git push` (rejected: unconditional hard rule). |
| 2026-11-27 | **Consolidation per user ruling "one ticket, debug first":** the debug cause-logging cut and the tenant-carrier cut are ONE ticket, TKT-409. All AC1–AC14 debug bars stay byte-identical; slice 2 is appended by addition. Priority moves P2 to P1 because the combined ticket now owns a live-path correctness defect (the Join 401). Status stays `draft`. | The user explicitly chose one ticket over two, with the debug slice landing first so the 401 becomes diagnosable before its cause is changed. Keeping the first ID avoids a second file and a second README row; by-addition preserves already-cut evidence. P1 matches the README band "live-path correctness defect" for a caller-visible 401 on a real journey, while P2 described the observability-only original cut. No second ticket was ever cut, so no duplicate exists to close. | Two independent tickets (rejected by the user's consolidation ruling: split ownership of one flow and force an artificial ordering across lanes); implement the root-cause fix first (rejected by "debug first" — diagnosability must land before the behavior change); create and then close a second TKT-410 duplicate (rejected: no such ticket was cut, and fabricating one would add a false closure record); silently drop any debug bar (rejected: "do not silently drop any bar"). |
| 2026-11-27 | Record the trust-boundary constraint for slice 2 and defer the carrier shape to a pre-flight/architect ruling gated by AC15. | `apps/gateway/src/subdomain.middleware.ts:19` derives the slug from the client's `Host`; ADR-022b:85 concedes the slug is client-chosen and the UUID is server-resolved. A browser-supplied Host or slug is spoofable unless a trusted proxy overwrites it, so picking a wire carrier at cut would invent a security decision. The distinctive `TRUST-BOUNDARY-PIN` marker in a dated decision row is absent at cut and cannot be matched by the AC prose, so the gate is fail-closed and non-vacuous. | Pin a specific header or overwrite rule now (rejected: architecture decision belongs to pre-flight/architect and would be invented); accept the browser Host as authoritative (rejected: spoofable trust boundary); carry a caller-supplied tenant UUID (rejected: TKT-207x:38/:66 and TKT-331c:70 forbid synthesis and caller values). |
| 2026-11-27 | Derive the request tenant ONLY from server-side resolution; never from bearer claims, and keep the absent-operand refusal byte-identical. | ADR-022b:83-87 requires two independently sourced operands — verified claims and a server-resolved request tenant — because a claim-derived request operand would make the comparison a tautology. TKT-207x:66 pins resolved-or-empty, never synthesized; Core's `auth_grpc_join_ticket.go:146-150` already refuses absent and mismatched operands, so slice 2 only makes the operand resolvable. | Read the tenant from `claims.TenantID` on the request side (rejected: tautology, violates ADR-022b:83-87); default to a platform tenant when unresolved (rejected: fail-open and cross-tenant risk); change Core's comparison to accept absent (rejected: destroys the fail-closed invariant). |
| 2026-11-27 | Record TKT-129 as a dependency and named handoff; do not adopt or stage the untracked `tenant-context.middleware.ts`. | TKT-129 is still `in-progress` with unchecked ACs and owns the `TENANT_RESOLVER` wiring; ADR-022b:87 names it as the build dependency. `main.ts:10` imports the middleware and `:96` constructs it, but the file is untracked, so a clean HEAD build fails. Adopting a foreign untracked file in this slice would violate commit ownership and stage another lane's work. | Implement a resolver locally (rejected: TKT-129 owns it and a local guess would be server-synthesis); stage the untracked file (rejected: foreign scope and a shared-tree interleave); leave the dependency unrecorded (rejected: no-surprise principle). |
| 2026-11-27 | Keep the bearer-log leak at `route.ts:138` OUT of scope. | The uncommitted `console.log('token:', token)` writes the raw session bearer to server logs but does not cause the 401. Folding it into this ticket would widen a narrow security fix into two unrelated slices and mix owners; it is recorded as a disclosed residual for a separate fix. | Fix it here (rejected: out of scope by R14/R15 and the slice boundary); ignore it silently (rejected: no-surprise principle); let it block slice 2 (rejected: it is not on the causal path). |
| 2026-11-27 | By addition, user ruling "Yes — add redacted WARN": add an always-on structured redacted WARN at the tenant absence or mismatch branch, in dev AND prod, while every DEBUG=1 production FATAL decision stays byte-identical. | The exact 401 in the live flow was undiagnosable in production because `auth_grpc_join_ticket.go:146-150` carried only an audit `denied` row and no log; audit is a record, not an on-path diagnostic. A structured WARN with a stable outcome code, `request_id` when present, and presence booleans is the safe always-on channel: it discriminates a Core tenant denial from a gateway AuthMiddleware denial without exposing a bearer, cookie, claim, secret, participant id, or raw error prose. Raw `err.Error()` detail stays dev-only because it can embed request material, and R5 plus AC8/AC9 keep `DEBUG=1` in production FATAL. The existing audit event and OTel signals remain the other prod observability channels; no full audit record is copied into the WARN. The three new named tests are additional bars and supersede nothing. | Enable DEBUG in prod for diagnosability (rejected: R5 and AC8/AC9 are unchanged and raw causes must never reach prod logs); log raw `err.Error()` at WARN (rejected: R18 — full error strings can embed tokens or claims); rely on the audit row alone (rejected: it was the original blind spot and is not an on-path diagnostic); change the 401 envelope to carry a cause (rejected: R6/R19 byte-identity and an existence oracle); add a new env or wrapper for the WARN (rejected: R17 reuses `authLogWarn` and adds no config surface); fold the WARN into an existing AC (rejected: by-addition rule and 100% single-outcome bars). |
| 2026-11-27 | PASS-1 fix set for both pre-flight HOLD lanes: retarget the trust-boundary gate to a NEW distinctive ruling marker with a substantive NEW-row requirement; make AC16-AC21 Jest guards greenable and top-level-pinned; scope R9 to slice 1; correct R6's three-envelope pin and AC21's asserted envelope; narrow Goal and R4 to the seven named branches; drop the false single-outcome claim and reduce flagged compound bars to one decisive guard; add `set -e` to static bars; declare R17's supersession of R2; refresh cut-HEAD prose by addition. | Both lanes returned HOLD on the same underlying defects. The old deferral row claimed its marker was absent at cut while the literal sat in that very row, so the gate was vacuous: a NEW marker literal, absent from every decision row at cut, plus a Reasoning-cell requirement for carrier shape and trusted-proxy overwrite, is fail-closed; the false claim is corrected by this addition, not by rewriting the append-only row, and the literal is deliberately omitted from this row so this row cannot itself satisfy AC15. Jest with -t over a six-case describe prints `Tests: 5 skipped, 1 passed, 6 total`, never `Tests: 1 passed, 1 total`, so AC16-AC21 could never go green; a `Test Suites: 1 passed, 1 total` literal, a `Tests:.*1 passed` regex, a `grep -c` of exactly one `✓ <case>` line, and zero uppercase FAIL lines are greenable, and grepping the check prefix prevents nx's pattern echo from satisfying the case needle; top-level `it` calls with no `describe` wrapper make that prefix deterministic. R9's corpus-wide wording forbade the slice-2 gateway and web deliverable itself, so it is scoped to slice 1 with R10-R15 governing slice 2. R6 conflated three distinct byte-exact envelopes: the BFF's own 401, the gateway envelope relayed verbatim, and Core's `codes.Unauthenticated` status; these are now pinned separately and AC21 names which one it asserts. Goal and R4 said every refusal branch but only seven were pinned; the smallest coherent fix narrows the claim to those seven, excludes the four early silent returns and notes that the tenant branch has no `err`, rather than adding four branch tokens and fixtures to a seven-branch slice. The single-outcome claim was false for roughly fifteen bars; reducing the flagged bars to one decisive guard and moving supporting assertions into the named fixtures preserves all coverage with no renumbering and no ticked boxes. Static bars without `set -e` could echo PASS after a failed guard, so every static bar now fails closed. R17 declares its R2 supersession explicitly while R2 stays byte-intact. Historic `ea1158f` citations and RED-at-HEAD records remain byte-identical with an added provenance note at current HEAD `c08504ac8`. | Rejected: rewriting the append-only deferral row (immutability rule); keeping the old marker and merely tightening prose (still vacuous); putting the new marker literal in this row (would re-satisfy AC15); splitting the WARN markers into AC28+ single-outcome bars (renumbering churn with no coverage gain); adding four branch fixtures (scope growth against the seven-branch slice); leaving R9 corpus-wide (forbids the deliverable); editing R2 in place (L3 requires it byte-intact); rewriting RED-at-HEAD records (historical evidence); changing Status, ticking a box, touching code, ADR, sessions or the index, dispatching, or pushing (all outside the cutter brief). |
| 2026-11-27 | Scope R3's closed allowlist to the DEBUG helper only; the always-on WARN's field contract (`outcome`, `request_id`, presence booleans) is governed exclusively by R17/R18. Pin AC21's assertion mechanism to a static cross-file byte guard reading the exact BFF/Core paths from disk alongside its gateway-envelope Jest case. | R3 was written for the new DEBUG helper's field names and closed allowlist/denylist; the WARN amendment later added a separate, narrower closed contract at R17/R18. Reading R3 as governing both would create two contradictory allowlists for one emission and let a WARN field drift past review, so this by-addition row fixes the reading while R2 and R3 stay byte-intact. For AC21, the gateway unit fixture has no BFF or Core code in its scope and cannot assert their bytes; the bar now reads `apps/web/src/app/api/rtc/join-ticket/route.ts` and `apps/core/internal/server/auth_grpc.go` directly with byte needles and keeps the Jest case for the gateway envelope it relays, so R6's three-envelope byte identity is asserted in one fail-closed bar with no renumbering. | Leave R3 ambiguous (rejected: two allowlists for one emission and an unreviewable WARN field contract); edit R2 or R3 in place (rejected: append-only decision rows and byte-intact requirements); narrow the gateway case alone and defer BFF/Core identity to AC11/AC22 (rejected as the smaller-looking option: AC22 pins BFF route shape — bearer attach, no header spread, no quoted cookie — not the BFF 401 envelope bytes, and AC11 pins only Core, so R6's BFF byte identity would go unasserted); add a new AC number (rejected: renumbering churn and a split outcome token). |
| 2026-11-27 | PASS-2 fix set: prefix all six AC16–AC21 capture commands with `FORCE_COLOR=0`, prove both needles GREEN at cut against an existing single-case gateway spec, and add the R3-scope and AC21-mechanism rows by addition. | Both pre-flight lanes held on one blocking defect: Nx forces ANSI color into captured output, and `NO_COLOR=1`, `TERM=dumb`, and forwarded `--colors=false` do not remove it, so the literal `Test Suites: 1 passed, 1 total` and the `✓ <case>` needle can never match and all six bars were red by construction rather than by absence. `FORCE_COLOR=0` removes the escapes; the control bar recorded in `## Verification` ran verbatim at cut, exited 0 with `OK`, matched both needles and saw zero uppercase `FAIL` lines, while all six AC bars re-ran RED only on `No tests found` for the absent named spec, so the fail-closed anchor is unchanged. | Strip ANSI with a perl transform in the bar (rejected: extra escaping layer that can mask real output differences); strip escapes inside the greps (rejected: needles would depend on escape placement and the literal needle would no longer be literal); disable color via Nx flags, `NO_COLOR=1`, or `TERM=dumb` (rejected: both lanes proved each ineffective against this Nx/Jest capture); relax or drop the needles (rejected: would make the bars vacuous); change Status, tick boxes, touch code, ADR, sessions or the index, dispatch, or push (rejected: outside the PM-cutter brief). |
| 2026-11-27 | By addition, user ruling verbatim "the debug log should print the raw jwt claims for faster diagnosis. Bun debug hook does similar logging raw sql queries": add R20–R22 and AC28–AC30, superseding R3's `any raw JWT claim or claim map` denylist clause for dev/test DEBUG output only, and R18's `a raw JWT claim or claim map` clause only insofar as it was read to reach DEBUG output; the always-on WARN contract (R17/R18, R22, AC25–AC27), R5, AC8 and AC9 stay byte-identical. | The earlier blanket claim prohibition in R3/R18 was written for an always-on surface where a claim value is participant PII and a bearer is a credential. This ruling confines the new exposure to the `DEBUG=1` dev/test tier, which is bounded by the unchanged production FATAL gate (R5, AC8, AC9): production never serves with DEBUG on, so no decoded claim can reach production logs. At the claim level a `tenant`, `roles`, or `exp` mismatch is directly diagnosable — the Bun debug hook's raw-SQL logging is the user's analogy for exactly this kind of on-path evidence — while the serialized JWT, signature, bearer string, and secret/credential material stay forbidden under R21. R18 is a WARN rule; it is superseded only where a reader might have extended its claim clause into DEBUG, and is reaffirmed unchanged for the WARN itself (R22). The landed rows stay byte-identical and the three new bars are RED-at-HEAD by absence, so the pre-flight loop still has real checks to run. | Enable raw claims in the always-on WARN (rejected: R17/R18/R22 and AC25–AC27 keep the WARN to code, request_id and presence booleans in dev AND prod; a claim value is participant PII and the WARN reaches production); log the bearer/token string or signature segment (rejected: R21 boundary — a bearer is a credential and the serialized JWT is not the decoded payload map); allow `DEBUG=1` in production (rejected: R5, AC8, AC9 are byte-identical and raw causes or claims must never reach production logs); keep the blanket prohibition (rejected: the user's ruling supersedes it on the DEBUG side only, and claim-level detail is the diagnostic value the Bun analogy asks for); rewrite R3/R18 or edit AC25–AC27 in place (rejected: append-only and byte-identity of the WARN contract); add a new env or wrapper (rejected: R1/R17 reuse the existing `cfg.Debug` and `authLogWarn` seams). |
| 2026-11-27 | Promote TKT-409 from `draft` to `open` on dual pass-4 pre-flight ACCEPT; record both verdicts, the pass count, the HEADs, and the pass-3 contract invalidation. | At HEADs `0bd0da9e8` and `37fb4a147b` (ticket bytes identical) the technical lane (`backend-lead`) returned ACCEPT with implementation-detail grade **B** — all 30 bars executed, 20 RED solely by deliverable absence, WARN boundary clean and prod FATAL intact — and the lifecycle lane (`backend-qa`) returned ACCEPT grade **A−** — structure, append-only 15 rows, AC28–AC30 RED-by-absence and gates PASS. Pass count **4 of 10**: passes 1–2 HOLD; pass 3 ACCEPT at `c962fe493`/`14c9909f7`; the user's raw-claims ruling then landed R20–R22 and AC28–AC30 by addition, changing the contract and invalidating pass 3, so both read-only lanes re-flight at pass 4 and ACCEPT. Status flips to `open` with ACs unticked; dispatch remains the user's explicit ruling; this flip does not implement or close anything. | Non-blocking advisories only: R3's surviving PII/subject clauses vs R20's verbatim `sub` exposure; stale RED-at-HEAD provenance prose retained as disclosed landed history; scope-clarity `--staged` scanned 0 files (disclosure only). Rejected: promote on pass 3 (contract changed after it); tick ACs, dispatch implementation, or close (outside the cutter brief); rewrite landed rows or prior verdicts (append-only). |
| 2026-11-27 | By addition, supersede the closed-allowlist wording on the DEBUG side only, for the two DEBUG-side fields `claims` (pinned by R20) and `stack` (new R23). Named as SUPERSEDED: R3's clause "The allowlist is exactly: ..." (its closed-allowlist claim) and the Implementation-details "Exact allowlist (field names pinned)" sentence "No other field name is emitted by the new helper" — each superseded only insofar as it reads as forbidding those two fields on the DEBUG side. R3 and that Implementation-details sentence stay byte-identical and keep governing every other field; the always-on WARN contract (R17/R18, R22, AC25–AC27) and the production FATAL gate (R5, AC8, AC9) are untouched. This closes the pass-4 technical lane's non-blocking advisory. | R20 already added the `claims` field to the DEBUG output but superseded only R3's denylist clause and R18's claim clause, leaving R3's "exactly" closedness and the "No other field name is emitted" sentence literally contradicted; R23 now adds a second DEBUG-side field (`stack`), so leaving both wordings unsuperseded would make the ticket self-contradictory and block review. Confining the supersession to the DEBUG side keeps the redacted WARN and the prod FATAL gate unchanged, so no new field can reach production. | Rewrite R3 or the Implementation-details sentence in place (rejected: append-only, byte-identical landed rows); leave the wording unsuperseded and treat the two fields as review-prose exceptions (rejected: unrecorded exception is contract drift a reviewer cannot pin); supersede the WARN's closed contract too (rejected: R17/R18/R22 and AC25–AC27 keep the WARN to outcome, request_id and presence booleans in dev AND prod). |
| 2026-11-27 | By addition, user ruling verbatim "the debug logger should also print stack trace dont you think" — answered YES with boundaries: add R23 so every DEBUG refusal record emitted by `authLogDebug` under `DEBUG=1` (dev/test only) carries a structured `stack` field produced by zap's `zap.Stack` with a caller-skip, the top frame being the actual refusal site rather than the helper; the always-on WARN never carries `stack` and production stays FATAL at boot. | Call-path diagnosis is the point of the DEBUG tier: the branch token and cause say what failed, the stack says which call path produced it — exactly the diagnosis the user asked for. A stack frame is a code path (function name and file:line), not a secret or PII, so it does not breach R3/R21's redaction boundary; the exposure is bounded by the unchanged production FATAL gate (R5, AC8, AC9), under which no DEBUG record exists in production. The two new named bars are RED-at-HEAD by absence and supersede no existing AC. | Put `stack` on the always-on WARN (rejected: R17/R18/R22 and AC25–AC27 pin the WARN to outcome, request_id and presence booleans in dev AND prod, and a call-path dump there would reach production); emit an unconditional stack at all levels (rejected: would leak into production logs and breach R2's DEBUG-only tier); dump a raw panic or unstructured stack string (rejected: unstructured, unbounded, and not the structured `zap.Stack` field the bar asserts); allow `DEBUG=1` in production (rejected: R5, AC8, AC9 are byte-identical and production must refuse boot before any listener starts). |
| 2026-11-27 | **TRUST-BOUNDARY-RULING-PINNED** — pin the internal, server-to-server-only `x-tenant-slug` **slug lookup key** carrier (never a tenant UUID), written by the BFF's own fresh outbound header object at `apps/web/src/app/api/rtc/join-ticket/route.ts:159-163`, accepted ONLY on the allowlisted-Origin `POST /api/v1/auth/join-ticket` (`apps/gateway/src/auth/auth.controller.ts:487-505`), read from `x-tenant-slug` at `apps/gateway/src/subdomain.middleware.ts:19-34` and folded into `req.tenantSlug`, then resolved via Core through TKT-129's resolver into `x-tenant-id` (`tenant-context.middleware.ts:78-85` → `backends.ts:942-946` → Core two-operand comparison `auth_grpc_join_ticket.go:152-153`). This row SUPERSEDES the earlier deferral row by addition (carrier shape was deliberately unpinned there). | Carrier shape = `x-tenant-slug` validated by `isValidTenantSlug` (`tenant-context.middleware.ts:62-64`), slug-only on the wire, UUID minted solely server-side. Trusted-proxy overwrite constraint = a trusted reverse proxy in front of `apps/web` must UNCONDITIONALLY strip and set `x-forwarded-host` (Next.js otherwise does `??=` from client `host`, `node_modules/next/dist/server/base-server.js:554`); the BFF must read ONLY that proxy-written value and construct a fresh header object so caller-supplied slug/host never survive; the gateway must read the header only on the mint route and before `TenantContextMiddleware` resolution (global reading would inject tenant into anonymous provider routes at `provider-join-evidence.controller.ts:65,100` and `provider-redemption.controller.ts:64`, violating their pinned "caller-supplied slug never read" invariant). Origin is CSRF-grade only (`mintAllowedOrigins` exact match at `auth.controller.ts:58-63`; `CORS_ORIGIN` can be `*` in existing venues); real authz is the global bearer verification plus Core's independent comparison. Absent/malformed/unresolved ⇒ `tenantId` undefined ⇒ `tenantMetadataFor` `{}` ⇒ no `x-tenant-id` ⇒ unchanged generic 401, no synthesis/cache/default. TKT-129 owns the resolver (`in-progress`); its untracked middleware file must not be staged. No cross-tenant mint: Core compares request tenant to claim tenant, so a malicious slug causes self-denial, not escalation. No new log/secret surface. | Browser `Host` as authoritative (rejected: spoofable — the proxy must overwrite `x-forwarded-host` and the BFF must build a fresh header object); a caller-supplied tenant UUID carrier (rejected: TKT-207x:38/:66 and TKT-331c:70 forbid synthesis and caller values); global `x-tenant-slug` reading (rejected: injects tenant into anonymous provider routes, violating their pinned invariant); Origin-only authorization (rejected: CSRF-grade only — `CORS_ORIGIN` may be `*`; bearer verification plus Core comparison is the real authz); synthesizing, caching or defaulting a tenant on unresolved slug (rejected: fail-open and cross-tenant risk). |
| 2026-11-27 | **Close-out scope reduction (by addition):** reduce the close-out scope to what is delivered — slice 1 (Core DEBUG=1 raw-cause tier, verbatim decoded claims, structured `stack`, always-on redacted WARN, and production FATAL boot gate) and slice 2 (the DEV default-slug request operand on the EXISTING corpus seam, landed in `fea114a48`). DEFER the PROD/STAGING gateway `x-tenant-slug` carrier and its nine fixture bars (AC16–AC22, AC33, AC34) to named handoffs, recorded as the waiver entries in `## AC waivers`. **AC15 stays DELIVERED as the trust-boundary design ruling** — its pinned decision row is green and byte-intact — never as carrier code. | The user ruled that the dev operand is the EXISTING seam (`CSPRNG_DEFAULT_APP_SLUG` read by `enrollmentDefaultSlug`, resolved by `NewTenantContextInterceptor`, read back with `db.TenantIDFromContext`), so the delivered dev diagnosis and fix need no new carrier. The slice-1 bars (AC1–AC14, AC25–AC32) and the dev-operand bars (AC23, AC24, AC35, AC36) are green with executed evidence; the nine waived bars all require a PROD/STAGING carrier that depends on TKT-129's resolver and TKT-277f's trusted-edge wiring. Recording the reduction with a named owner and a void condition is honest where silently leaving unticked bars or fabricating pass ticks is not. QA must still run every gate on the delivered code; no Status change, no close, no push is made here. | Implement an untrusted browser-supplied carrier now (rejected: R10/C1 trust boundary — a client Host or slug is spoofable without a trusted proxy, and R24 plus C2a–C2c negatives would be unverifiable); waive silently without a named owner (rejected: no-surprise principle and the reason/approver/date accountability the waiver gate requires); close with unticked-and-unwaived bars (rejected: hard rule 3 and finding F1); tick the nine boxes as passes (rejected: a waiver is not a pass claim and by-addition forbids rewriting landed AC lines). |

## Security conditions (binding; class PROPAGATE)

Recorded from the architect + security read-only review of the AC15 trust-boundary ruling (2026-11-27). These conditions are **binding** on the slice-2 implementer and on the QA/code-review stage; class **PROPAGATE** — each must be carried into the delivered code and its fixtures, not left as review prose.

- **C1 — Deployment prerequisite (trusted edge proxy).** An edge reverse proxy in front of `apps/web` must UNCONDITIONALLY strip and set `x-forwarded-host` on every inbound request: Next.js otherwise does `??=` from the client `host` (`node_modules/next/dist/server/base-server.js:554`), so without that edge a browser-supplied `x-forwarded-host` is not a trustworthy tenant source. The dev/absent-header path fails closed (no `x-tenant-id`, unchanged generic 401, no synthesis/cache/default). Add a negative fixture proving a browser-supplied `x-forwarded-host` never becomes tenant material without that edge — AC33 (`TestBrowserForwardedHostNeverBecomesTenant`).
- **C2a — Mint-only scoped read, before resolution.** The gateway reads `x-tenant-slug` ONLY for the mint path AND an allowlisted Origin, BEFORE `TenantContextMiddleware` resolution; a controller-level overwrite is too late. Global reading would inject tenant into anonymous provider routes at `provider-join-evidence.controller.ts:65,100` and `provider-redemption.controller.ts:64`, violating their pinned "caller-supplied slug never read" invariant.
- **C2b — Shared Origin allowlist, bearer still required.** Reuse the same `mintAllowedOrigins()` parse as the single source of truth (no duplicated list) and still require the verified bearer. Origin is CSRF-grade only (`mintAllowedOrigins` exact match at `auth.controller.ts:58-63`; `CORS_ORIGIN` may be `*` in existing venues); the real authorization is the global bearer verification plus Core's independent two-operand comparison.
- **C2c — Negative fixture on public routes.** Add a negative fixture sending `x-tenant-slug` to `/api/v1/providers/join/evidence` (and one other public path) asserting it never reaches `req.tenantSlug`, `tenantId`, or gRPC metadata — AC34 (`TestSlugIgnoredOnPublicRoutes`). Keep provider-journey specs byte-identical.
- **Related work (not touched here).** TKT-277f (open) covers the analogous admin trusted-edge wiring; this ruling does not change it.

## Acceptance criteria

AC1–AC14 are the debug slice; AC15–AC24 are the tenant-carrier slice; AC25–AC27 are the by-addition WARN bars. **Corrected (2026-11-27 fix pass):** the earlier claim that each bar is "single-outcome" was false — several bars asserted more than one condition. The authoritative rule is now that every bar is a **single fail-closed shell command** exiting 0 only when all of its guards pass and emitting exactly one decisive positive token (`OK` or one summary line). The lanes' flagged compound bars (AC5, AC6, AC7, AC8, AC12, AC14, AC20, AC22, AC25, AC27) have been reduced to **one decisive positive guard each** — a `--- PASS:` needle for named-test bars, or one `set -e`-chained summary for static bars; supporting assertions belong to the named fixture or to the pinned byte needles, not to extra shell greps. No AC is split or waived. Static shell blocks start with `set -e`. All blocks capture output before grepping — no bare `go test | grep -q` or `nx test | grep -q` under pipefail.

- [x] **AC1 — The DEBUG=1 config seam is reused by the new helper (R1).** Pass bar:
  ```
  set -e
  grep -qF 'GetEnv("DEBUG"' apps/core/internal/config/config.go
  test -f apps/core/internal/server/debug_logging.go
  grep -qF 'cfg.Debug' apps/core/internal/server/debug_logging.go
  grep -qF 'authLogDebug' apps/core/internal/server/debug_logging.go
  n=$(grep -cF 'GetEnv("DEBUG"' apps/core/internal/config/config.go || true); test "$n" -eq 1
  echo "AC1: DEBUG seam present; GetEnv(DEBUG) occurrences=$n"
  ```
  A missing helper file, a helper that does not reference `cfg.Debug`, or a second `DEBUG` env read fails closed.

- [x] **AC2 — Debug log is emitted when DEBUG is enabled (R2, R7).** Named test `TestAuthLogDebugEmitsWhenEnabled` in `apps/core/internal/server/debug_logging_test.go`: with the gate on and an observer logger installed, `authLogDebug` emits one record at `Debug` level. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestAuthLogDebugEmitsWhenEnabled$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestAuthLogDebugEmitsWhenEnabled' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

- [x] **AC3 — Debug log is silent when DEBUG is disabled (R2, R7).** Named test `TestAuthLogDebugSilentWhenDisabled`: gate off, observer captures zero records. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestAuthLogDebugSilentWhenDisabled$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestAuthLogDebugSilentWhenDisabled' && echo OK
  SH
  ```

- [x] **AC4 — Nil logger in dev is a no-op (R2, R7).** Named test `TestAuthLogDebugNilLoggerIsNoopInDev`: gate on but `log == nil`, no panic and no output. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestAuthLogDebugNilLoggerIsNoopInDev$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestAuthLogDebugNilLoggerIsNoopInDev' && echo OK
  SH
  ```

- [x] **AC5 — The silent tenant branch emits its raw cause in debug (R3, R4, R7).** Named test `TestJoinTicketTenantBranchLogsRawCauseInDebug` owns the per-case DEBUG-field and unchanged-denial assertions pinned in `## Implementation details`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketTenantBranchLogsRawCauseInDebug$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantBranchLogsRawCauseInDebug' && echo OK
  SH
  ```

- [x] **AC6 — Adversarial token and claims are redacted (R3, R7).** Named test `TestJoinTicketDebugLogsRedactSecretsAndPII` owns the sentinel and allowlist-scan assertions pinned in `## Implementation details`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketDebugLogsRedactSecretsAndPII$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketDebugLogsRedactSecretsAndPII' && echo OK
  SH
  ```

- [x] **AC7 — The other named refusal branches emit their raw cause in debug (R4, R7).** Named test `TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug` owns the five named branch assertions pinned in `## Implementation details`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug' && echo OK
  SH
  ```

- [x] **AC8 — Production plus DEBUG yields a non-empty refusal reason (R5, R7).** Named test `TestDebugBootRefusalReasonProdDebugFailsClosed` owns the `cfg.Debug` × `cfg.Env` reason matrix pinned in `## Implementation details`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDebugBootRefusalReasonProdDebugFailsClosed$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugBootRefusalReasonProdDebugFailsClosed' && echo OK
  SH
  ```

- [x] **AC9 — The production gate is FATAL with no service start (R5, R7).** Named test `TestDebugBootGateRefusesBeforeServiceStart`: `cfg.Env="prod"`, `Debug=true`, injected `debugBootFatal` recorder captures one call with a non-empty reason and no listener, relay, or consumer start recorded. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDebugBootGateRefusesBeforeServiceStart$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugBootGateRefusesBeforeServiceStart' && echo OK
  SH
  ```

- [x] **AC10 — The global gate is wired before the first production gate (R5).** Byte-and-order check on `server.go`: both needles exist, the DEBUG gate's `debugBootRefusalReason` call precedes `validateAvailabilityCursorForBoot`, and no gate call appears in `live_session_trigger.go`. Pass bar:
  ```
  set -e
  S=apps/core/internal/server/server.go
  g=$(grep -nF 'debugBootRefusalReason' "$S" | head -1 | cut -d: -f1); test -n "$g"
  v=$(grep -nF 'validateAvailabilityCursorForBoot' "$S" | head -1 | cut -d: -f1); test -n "$v"
  test "$g" -lt "$v"
  z=$(grep -cF 'debugBootRefusalReason' apps/core/internal/server/live_session_trigger.go || true); test "$z" -eq 0
  echo "AC10: debug gate line=$g first prod gate line=$v trigger refs=$z"
  ```

- [x] **AC11 — The 401 denial envelope is unchanged (R6, R7).** Named test `TestJoinTicketDenialEnvelopeUnchanged`: `IssueSessionTicket` still returns `codes.Unauthenticated` with the byte-identical `grpcAuthDenied` message and no new field. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketDenialEnvelopeUnchanged$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketDenialEnvelopeUnchanged' && echo OK
  SH
  ```

- [x] **AC12 — No out-of-scope or substrate path is landed (R6, R9).** With `set -e`, the fixture's single decisive positive outcome is the one `AC12:` summary line, emitted only when the footer-derived path set is non-empty and contains no foreign app tree, proto, model, migration, ADR, or config env path. Pass bar:
  ```
  set -e
  paths=$(git log --format='%H' --grep='Refs: TKT-409' | while read s; do git show --pretty=format: --name-only "$s"; done | sed '/^$/d' | sort -u)
  test -n "$paths"
  bad=$(printf '%s\n' "$paths" | grep -cE '(^|/)apps/(web-e2e|admin|ops|signal|ai|parser)/|\.proto$|^apps/core/internal/models/|^apps/core/migrations/|^docs/adr/|apps/core/env.example|apps/core/\.env$' || true); test "$bad" -eq 0
  echo "AC12: paths=$(printf '%s\n' "$paths" | wc -l); forbidden=$bad"
  ```
  Paths come only from commit messages carrying `Refs: TKT-409`, never from AC prose, so foreign lanes cannot change the verdict.

- [x] **AC13 — Build and static analysis are clean (R8).** Pass bar:
  ```
  set -e
  (cd apps/core && go build ./... && go vet ./...)
  echo "AC13: go build and go vet exit 0"
  ```

- [x] **AC14 — Documentation and structure gates are green (R8).** With `set -e`, the fixture's single decisive positive outcome is the one `AC14:` summary line, emitted only when `REGRESSION=0` and every chained structure and stamp gate exits 0. Pass bar:
  ```
  set -e
  dri=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1); printf '%s\n' "$dri" | grep -Fq -- 'REGRESSION=0'
  node scripts/gate-ticket-required-sections.mjs
  node scripts/gate-ticket-uniqueness.mjs
  node scripts/gate-ticket-index-order.mjs
  node scripts/gate-ticket-scope-clarity.mjs --staged --quiet
  node scripts/gate-session-stamp-order.mjs
  node scripts/gate-session-stamp-future.mjs
  echo "AC14: doc integrity REGRESSION=0; structure and stamp gates PASS"
  ```

- [x] **AC15 — The trust-boundary carrier decision is pinned before implementation (R10).** One **NEW dated decision-log row** (added by pre-flight/architect after this cut) carries the marker `TRUST-BOUNDARY-RULING-PINNED` in its Decision cell, and its Reasoning cell names **both** the chosen carrier shape **and** the trusted-proxy overwrite constraint. No decision row carries the marker at cut, so the bar fails closed. Pass bar:
  ```
  set -e
  T=docs/tickets/TKT-409-core-debug-cause-logging.md
  rows=$(awk '/^\| 2026-/{print}' "$T")
  m=$(printf '%s\n' "$rows" | grep -cF -- 'TRUST-BOUNDARY-RULING-PINNED' || true); test "$m" -eq 1
  printf '%s\n' "$rows" | grep -F -- 'TRUST-BOUNDARY-RULING-PINNED' | grep -Fq -- 'carrier'
  printf '%s\n' "$rows" | grep -F -- 'TRUST-BOUNDARY-RULING-PINNED' | grep -Eiq -- 'trusted[- ]proxy'
  echo OK
  ```
  `awk` scopes the grep to decision rows only, so this bar's own literal and the explanatory prose cannot satisfy it; the Reasoning-cell needles make the row substantive rather than a marker-only stub. At cut no such row exists, so the bar fails closed.

- [ ] **AC16 — A resolvable tenant slug yields the Core-resolved tenant UUID on the mint call (R11, R13).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `resolvable tenant slug yields Core resolved x tenant id on the mint call` (no `describe` wrapper): injected fake resolver returns `11111111-1111-4111-8111-000000000409`, fake Core mint backend records metadata, and the fixture asserts `x-tenant-id` equals the resolved UUID with a successful mint; its single decisive positive guard is the greenable Jest guard below. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^resolvable tenant slug yields Core resolved x tenant id on the mint call$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ resolvable tenant slug yields Core resolved x tenant id on the mint call' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC17 — An absent tenant carrier fails closed with no mint (R11).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `absent tenant carrier fails closed with no x tenant id and no mint` (no `describe` wrapper): fake resolver returns no tenant and the fixture asserts no `x-tenant-id` on mint metadata and no ticket produced; its single decisive positive guard is the greenable Jest guard below. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^absent tenant carrier fails closed with no x tenant id and no mint$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ absent tenant carrier fails closed with no x tenant id and no mint' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC18 — A caller-supplied tenant UUID is never forwarded (R12).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `caller supplied x tenant id is overwritten and never forwarded` (no `describe` wrapper): caller injects `22222222-2222-4222-8222-000000000409` and the fixture asserts it never appears in recorded mint metadata, which carries only the resolved value; its single decisive positive guard is the greenable Jest guard below. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^caller supplied x tenant id is overwritten and never forwarded$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ caller supplied x tenant id is overwritten and never forwarded' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC19 — A slug resolving to a different tenant than the bearer claim is denied (R13).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `slug resolving to a different tenant than the bearer claim is denied` (no `describe` wrapper): resolver returns tenant A, bearer claims carry tenant B, and the fixture asserts mint denial, no ticket, and no fallback to the claim value; its single decisive positive guard is the greenable Jest guard below. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^slug resolving to a different tenant than the bearer claim is denied$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ slug resolving to a different tenant than the bearer claim is denied' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC20 — No bearer, cookie, or claim is logged or forwarded as tenant material (R15).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `no bearer or cookie is logged or forwarded as tenant material` (no `describe` wrapper): the fixture drives sentinel bearer and claim values and owns the no-leak assertions pinned in `## Implementation details`; its single decisive positive guard is the greenable Jest guard below. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^no bearer or cookie is logged or forwarded as tenant material$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ no bearer or cookie is logged or forwarded as tenant material' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC21 — The browser-visible 401 envelope is unchanged (R14, R6).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `browser visible 401 envelope is unchanged` (no `describe` wrapper) asserts **exactly** the gateway envelope it relays, `{code:'invalid_or_expired', message:'Authentication failed'}` (`apps/gateway/src/auth/auth.service.ts:128-129`), with no new field. A gateway unit fixture cannot see BFF or Core source, so the same bar chains a static cross-file byte guard after the Jest guard: it reads the exact BFF path (`apps/web/src/app/api/rtc/join-ticket/route.ts:69-72`) and Core path (`apps/core/internal/server/auth_grpc.go:115`) from disk and fails closed unless the BFF's own no-cookie 401 code/message and Core's `status.Error(codes.Unauthenticated, "invalid or expired token")` are byte-present. This mechanism is pinned by the dated row in `## Decision log`. Its single decisive positive guard remains the greenable Jest guard below; the byte guard is a chained `|| exit 1` assertion, not a second outcome token. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^browser visible 401 envelope is unchanged$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ browser visible 401 envelope is unchanged' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  B=apps/web/src/app/api/rtc/join-ticket/route.ts
  C=apps/core/internal/server/auth_grpc.go
  grep -Fq -- "code: 'unauthenticated'" "$B" || exit 1
  grep -Fq -- "message: 'Session expired or invalid. Please sign in again.'" "$B" || exit 1
  grep -Fq -- 'status.Error(codes.Unauthenticated, "invalid or expired token")' "$C" || exit 1
  echo OK
  ```

- [ ] **AC22 — No cookie header is forwarded and the BFF stays a BFF (R14).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Static byte guard on the BFF route: exactly one upstream bearer attach, no browser header spread, and no quoted cookie header literal. Pass bar:
  ```
  set -e
  R=apps/web/src/app/api/rtc/join-ticket/route.ts
  test -f "$R"
  b=$(grep -cF 'Authorization:' "$R" || true); test "$b" -eq 1
  s=$(grep -cF '...request.headers' "$R" || true); test "$s" -eq 0
  k=$(grep -cF "'cookie'" "$R" || true); test "$k" -eq 0
  q=$(grep -cF '"cookie"' "$R" || true); test "$q" -eq 0
  echo "AC22: bearer attaches=$b header spreads=$s quoted cookie=$k/$q"
  ```

- [x] **AC23 — Slice 1 commits precede slice 2 commits (R16).** Pass bar:
  ```
  set -e
  subs=$(git log --format='%s' --grep='Refs: TKT-409' --reverse)
  d=$(printf '%s\n' "$subs" | grep -nF 'debug-logging' | head -1 | cut -d: -f1); test -n "$d"
  t=$(printf '%s\n' "$subs" | grep -nF 'tenant-carrier' | head -1 | cut -d: -f1); test -n "$t"
  test "$d" -lt "$t"
  echo "AC23: first debug-logging subject=$d first tenant-carrier subject=$t"
  ```

- [x] **AC24 — Core's two-operand comparison stays byte-identical (R13).** Pass bar:
  ```
  set -e
  C=apps/core/internal/server/auth_grpc_join_ticket.go
  grep -qF 'joinTicketTenantFromMetadata(ctx)' "$C"
  grep -qF 'requestTenant != claims.TenantID' "$C"
  echo "AC24: request operand and two-operand comparison present"
  ```

**Additional bars (2026-11-27, by addition; user ruling "Yes — add redacted WARN").** AC25–AC27 are ADDITIONAL and supersede no existing AC; AC1–AC24 stay byte-identical.

- [x] **AC25 — The tenant denial emits exactly one redacted WARN with the allowed fields (R17, R19).** Named test `TestJoinTicketTenantDenialLogsRedactedWarn` in `apps/core/internal/server/debug_logging_test.go` owns the one-WARN-per-case field assertions pinned in `## Implementation details` and emits `WARN_CONTRACT_OK` via `t.Log`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketTenantDenialLogsRedactedWarn$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialLogsRedactedWarn' && echo OK
  SH
  ```

- [x] **AC26 — The tenant denial WARN contains no secrets or PII (R18).** Named test `TestJoinTicketTenantDenialWarnHasNoSecrets`: drives an adversarial bearer sentinel, a raw claim-map sentinel, a signing-secret sentinel, and a participant-id sentinel through the same branch and asserts none appears in the captured WARN, then emits `WARN_REDACTION_OK` via `t.Log`. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketTenantDenialWarnHasNoSecrets$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialWarnHasNoSecrets' && echo OK
  SH
  ```

- [x] **AC27 — The redacted WARN is emitted in production mode while DEBUG=1 stays FATAL (R17, R19).** Named test `TestJoinTicketTenantDenialWarnInProductionMode` owns the production-mode WARN plus unchanged `debugBootRefusalReason` FATAL assertions pinned in `## Implementation details` and emits `WARN_PROD_OK` via `t.Log`; the AC's **single decisive positive guard** is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestJoinTicketTenantDenialWarnInProductionMode$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialWarnInProductionMode' && echo OK
  SH
  ```

**Additional bars (2026-11-27, by addition; user ruling verbatim: "the debug log should print the raw jwt claims for faster diagnosis. Bun debug hook does similar logging raw sql queries").** AC28–AC30 are ADDITIONAL named-test bars that supersede **only** the DEBUG-side claim prohibition of R3/R18; they do **not** supersede the always-on WARN contract (R17/R18, R22, AC25–AC27), which stays byte-identical in dev and prod. AC1–AC27 stay byte-identical. Each bar is one fail-closed capture-then-grep shell command whose single decisive positive guard is the `--- PASS:` line for that one Go test, so a missing, renamed, or skipped fixture fails closed; the fixture itself owns the positive claim-pair assertion, the negative bearer/token/signature assertion, and the WARN-no-claim assertion respectively.

- [x] **AC28 — The DEBUG output prints the decoded claim map verbatim as a structured field (R20, R7).** Named test `TestDebugLogsRawDecodedClaims` in `apps/core/internal/server/debug_logging_test.go`: with the gate on and an observer logger installed, a hermetic fixture supplies decoded claims including `sub`, `roles`, `tenant`, and `exp`, and the fixture asserts the captured DEBUG output contains each exact key/value pair printed as the structured `claims` field. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDebugLogsRawDecodedClaims$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugLogsRawDecodedClaims' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

- [x] **AC29 — The DEBUG output never contains the bearer, serialized JWT, or signature (R21, R3, R7).** Named test `TestDebugNeverLogsTokenOrSignature`: an adversarial fixture drives a sentinel bearer string, its serialized JWT, and its signature segment through the same DEBUG-enabled branch, and the fixture asserts none of those three values appears in the captured output. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDebugNeverLogsTokenOrSignature$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugNeverLogsTokenOrSignature' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

- [x] **AC30 — The always-on WARN stays redacted when a claim map is available (R22, R17, R18, R7).** Named test `TestWarnStillRedactedWithClaimsAvailable`: a decoded claim map is computed and available to the handler, the tenant denial still emits exactly one redacted WARN in dev and prod, and the fixture asserts no claim value from that map appears in the captured WARN. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestWarnStillRedactedWithClaimsAvailable$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestWarnStillRedactedWithClaimsAvailable' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

**Additional bars (2026-11-27, by addition; user ruling "the debug logger should also print stack trace dont you think" — answered YES with boundaries).** AC31–AC32 are ADDITIONAL named-test bars that supersede no existing AC; AC1–AC30 stay byte-identical. Each bar is one fail-closed capture-then-grep shell command whose single decisive positive guard is the `--- PASS:` line for that one Go test, so a missing, renamed, or skipped fixture fails closed; the fixture itself owns the positive and negative assertions described on its AC line. AC31 is cited to (R23, R7); AC32 is cited to (R23, R17, R18).

- [x] **AC31 — Every DEBUG refusal record carries a non-empty structured `stack` field whose top frame is the refusal site (R23, R7).** Named test `TestDebugIncludesStackAtRefusalSite` in `apps/core/internal/server/debug_logging_test.go`: with the gate on and an observer logger installed, a hermetic fixture drives a refusal and the fixture asserts the captured DEBUG entry has a field named `stack`, that the field is non-empty, and that it contains the refusal-site function name (not only `authLogDebug`). Pass bar (capture-then-grep with `-v`):
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDebugIncludesStackAtRefusalSite$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugIncludesStackAtRefusalSite' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

- [x] **AC32 — The always-on tenant-denial WARN never carries a `stack` field even when DEBUG is enabled (R23, R17, R18).** Named test `TestWarnNeverIncludesStack` in `apps/core/internal/server/debug_logging_test.go`: with `DEBUG=1` enabled in dev and the tenant-denial branch driven, the fixture asserts the captured WARN entry has NO field named `stack` (the DEBUG `stack` field never leaks into the always-on WARN). Pass bar (capture-then-grep with `-v`):
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestWarnNeverIncludesStack$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestWarnNeverIncludesStack' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

**Additional bars (2026-11-27, by addition; AC15 trust-boundary ruling).** AC33–AC34 are **ADDITIONAL** and **supersede nothing**; AC1–AC32 and the 22 ticked boxes stay byte-identical. Both bars are single-outcome, cited to (R24), and use the greenable Jest guard shape of AC16–AC21: top-level `it(...)` cases (no `describe` wrapper) in `apps/gateway/src/auth/join-ticket-tenant.spec.ts`, with exactly one decisive positive `OK` token. Each is RED-at-HEAD by absence of its named case; the executed evidence is recorded in `## Verification`.

- [ ] **AC33 — A browser-supplied `x-forwarded-host` never becomes tenant material without the edge (R24, C1).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `TestBrowserForwardedHostNeverBecomesTenant` (no `describe` wrapper): with no trusted edge configured, a browser-supplied `x-forwarded-host` header is never consumed as tenant material — the mint path produces no `x-tenant-id`, emits the unchanged generic 401, and synthesizes/caches/defaults nothing. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^TestBrowserForwardedHostNeverBecomesTenant$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ TestBrowserForwardedHostNeverBecomesTenant' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

- [ ] **AC34 — `x-tenant-slug` on public provider routes never reaches tenant state (R24, C2a, C2c).** WAIVED (owner/handoff TKT-129/TKT-277f; prod/staging carrier deferred). Top-level Jest case `TestSlugIgnoredOnPublicRoutes` (no `describe` wrapper): a caller-supplied `x-tenant-slug` sent to `/api/v1/providers/join/evidence` (and one other public route) never reaches `req.tenantSlug`, `tenantId`, or gRPC metadata; provider-journey specs stay byte-identical. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^TestSlugIgnoredOnPublicRoutes$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
  printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
  n=$(printf '%s\n' "$out" | grep -cF -- '✓ TestSlugIgnoredOnPublicRoutes' || true); test "$n" -eq 1 || exit 1
  f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
  echo OK
  ```

**Additional bars (2026-11-27, by addition; existing corpus seam, not a new ruling).** AC35–AC36 are ADDITIONAL, single-outcome, cited to the existing corpus seam (`enrollment_wiring.go:72`, `tenant_interceptor.go:24-45`, `db/rls.go:43-47`, `server.go:1351,1362-1364`), and supersede no requirement or AC; AC1–AC34 stay byte-identical. AC16–AC24 (gateway carrier fixtures) remain PROD/STAGING scope and untouched; AC15 stays green. Each bar is one fail-closed capture-then-grep shell command running the named Go test with `-v`, whose single decisive positive guard is the literal `--- PASS:` line for that one test; the fixture itself owns all positive and negative assertions.

- [x] **AC35 — DEV default-slug tenant supplies the join-ticket request operand; PROD still refuses (existing corpus seam).** Named Core test `TestDevDefaultSlugSuppliesJoinTicketRequestOperand` in `apps/core/internal/server/debug_logging_test.go`: with a NON-PRODUCTION Core process, no incoming `x-tenant-id` gRPC metadata, and the existing dev default slug set to a resolvable value, the mint succeeds with the tenant resolved from that slug as the REQUEST operand; with PRODUCTION mode and the same absent-metadata/default-slug conditions, the mint is still refused with no synthesized tenant. The fixture also asserts negatively that `claims.TenantID` is NEVER used to fill the request operand and that the unchanged two-operand comparison at `auth_grpc_join_ticket.go:152-153` still decides. Its single decisive positive guard is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDevDefaultSlugSuppliesJoinTicketRequestOperand$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDevDefaultSlugSuppliesJoinTicketRequestOperand' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

- [x] **AC36 — The dev fallback is never active in production (existing corpus seam).** Named Core test `TestDevFallbackNeverActiveInProd` in `apps/core/internal/server/debug_logging_test.go`: with production mode active, no incoming `x-tenant-id` metadata, and a dev default slug set and resolvable, the production discriminator keeps the dev seam OFF — Core never consults the dev default slug for the request operand, no ticket is minted, no tenant is synthesized, and the unchanged generic refusal and two-operand comparison hold. Its single decisive positive guard is the `--- PASS:` line for that one fixture. Pass bar:
  ```
  cd apps/core && bash -o pipefail <<'SH'
  out=$(go test ./internal/server -run '^TestDevFallbackNeverActiveInProd$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDevFallbackNeverActiveInProd' && echo OK
  SH
  ```
  → exit 0 with `OK`; a missing, renamed, or skipped test yields no `--- PASS:` line.

No AC is waived; every box is ticked at close only after its bar ran green.

## AC waivers

No waivers.

**By addition (2026-11-27, close-out scope ruling; by-addition only).** The landed `No waivers.` line above stays byte-intact as history; the nine entries below are ADDED waiver records, not rewrites and not pass claims — every waived box stays unticked (`- [ ]`). The prod/staging `x-tenant-slug` carrier was DEFERRED by the user's ruling that the delivered dev operand is the EXISTING corpus seam (`CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); none of these nine bars is required for the delivered dev diagnosis and fix. Named owner/handoff for all nine: TKT-129 resolver and TKT-277f trusted edge. **Void condition (all nine):** void if the prod join-ticket is expected to work without TKT-129 and TKT-277f; on that ruling the bar returns to scope and must run green before close. AC15's pinned trust-boundary ruling row stays green and byte-intact as the prod/staging design record; only the carrier code is deferred, not the design.

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
| AC16 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC17 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC18 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC19 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC20 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC21 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC22 | Prod/staging `x-tenant-slug` carrier deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC33 | Prod/staging `x-tenant-slug` carrier and its trusted-edge negative deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |
| AC34 | Prod/staging `x-tenant-slug` carrier and its public-route negative deferred by the user's dev-seam ruling (existing `CSPRNG_DEFAULT_APP_SLUG` to global interceptor to `db.TenantIDFromContext`, landed in `fea114a48`); not required for the delivered dev diagnosis/fix. Void if prod join-ticket is expected to work without TKT-129 resolver and TKT-277f trusted edge. | User ruling 2026-11-27; owner/handoff TKT-129 resolver + TKT-277f trusted edge | 2026-11-27 |

## Verification

Commands run and their evidence (implementer pastes outputs at close, slice by slice in order):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

**Amendment verification ledger (2026-11-27, by addition).** The three new WARN fixtures are RED-at-HEAD by absence: at HEAD `ea1158fb4e75db49d8d34b45f9272f523a44ca74` no `TestJoinTicketTenantDenialLogsRedactedWarn`, `TestJoinTicketTenantDenialWarnHasNoSecrets`, or `TestJoinTicketTenantDenialWarnInProductionMode` exists, and `auth_grpc_join_ticket.go:146-150` has no WARN call. A `go test -run '^NAME$' -count=1 -v` probe therefore yields no `--- PASS: NAME` line and no `*_OK` marker, so each bar below fails closed until the fixture and the WARN land. These bars are ADDITIONAL and supersede nothing; AC1–AC24 stay byte-identical and the DEBUG=1 production FATAL decision (R5, AC8, AC9) is unchanged.

**Provenance of the RED-at-HEAD records (2026-11-27, by addition).** The RED-at-HEAD evidence above was captured at the original cut HEAD `ea1158fb4e75db49d8d34b45f9272f523a44ca74`; it is historical, retained byte-identically, and not re-asserted at the fix-pass HEAD `c08504ac85147466083f4ae375441adc105c1b06`. The absence conditions it records are unchanged by the WARN-amendment commit, but pre-flight re-runs each probe at the review HEAD rather than trusting the historical text.

```
out=$(cd apps/core && go test ./internal/server -run '^TestJoinTicketTenantDenialLogsRedactedWarn$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialLogsRedactedWarn' || echo 'RED-at-HEAD: absent (AC25)'
out=$(cd apps/core && go test ./internal/server -run '^TestJoinTicketTenantDenialWarnHasNoSecrets$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialWarnHasNoSecrets' || echo 'RED-at-HEAD: absent (AC26)'
out=$(cd apps/core && go test ./internal/server -run '^TestJoinTicketTenantDenialWarnInProductionMode$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestJoinTicketTenantDenialWarnInProductionMode' || echo 'RED-at-HEAD: absent (AC27)'
```

**Raw-claims RED-at-HEAD ledger (2026-11-27, by addition).** The three new named tests are RED-at-HEAD by absence at current HEAD `14c9909f7e3dad7649e56745c33d5de3b766bcbf`: neither `apps/core/internal/server/debug_logging.go` nor `apps/core/internal/server/debug_logging_test.go` exists, so `go test ./internal/server -run '^NAME$' -count=1 -v` prints `testing: warning: no tests to run`, `PASS`, `ok ... [no tests to run]` and exits **0**, but emits no `--- PASS: NAME` line. Each bar below therefore fails closed until its fixture lands. These bars are ADDITIONAL and supersede only the DEBUG-side claim prohibition; AC1–AC27 and the always-on WARN contract (R17/R18, R22, AC25–AC27) are unchanged, and Status stays `draft` with every box unticked.

```
out=$(cd apps/core && go test ./internal/server -run '^TestDebugLogsRawDecodedClaims$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugLogsRawDecodedClaims' || echo 'RED-at-HEAD: absent (AC28)'
out=$(cd apps/core && go test ./internal/server -run '^TestDebugNeverLogsTokenOrSignature$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugNeverLogsTokenOrSignature' || echo 'RED-at-HEAD: absent (AC29)'
out=$(cd apps/core && go test ./internal/server -run '^TestWarnStillRedactedWithClaimsAvailable$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestWarnStillRedactedWithClaimsAvailable' || echo 'RED-at-HEAD: absent (AC30)'
```

Observed verbatim for each of the three probes at that HEAD: `testing: warning: no tests to run`, `PASS`, `ok  github.com/csprng/core/internal/server  0.01s [no tests to run]`, `exit=0`, no `--- PASS: NAME` line → `RED-at-HEAD: absent (AC28)`, `(AC29)`, `(AC30)`.

**PASS-2 ANSI fix verification (2026-11-27, by addition).** Both pre-flight lanes held because Nx forces ANSI color into captured output; prefixing the capture with `FORCE_COLOR=0` removes it. The green half was re-verified at cut with a control bar against the existing single-case gateway spec `apps/gateway/src/booking/booking.controller.read.spec.ts` (its one case is nested under a `describe`, so the control pattern is deliberately unanchored; the six AC cases are top-level and keep their `^...$` patterns):

```
out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='booking/booking.controller.read.spec.ts' --testNamePattern='projects the body$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' || exit 1
printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' || exit 1
n=$(printf '%s\n' "$out" | grep -cF -- '✓ calls getBooking with the booking id and projects the body' || true); test "$n" -eq 1 || exit 1
f=$(printf '%s\n' "$out" | grep -cF -- 'FAIL' || true); test "$f" -eq 0 || exit 1
echo OK
```
→ exit **0** + `OK`. The matched needles, captured in a diagnostic run of the same command, were:
```
Test Suites: 1 passed, 1 total
Tests:       1 passed, 1 total
    ✓ calls getBooking with the booking id and projects the body (17 ms)
```
`check_count=1`, `FAIL_count=0`. The lanes' negative control (no `FORCE_COLOR=0`) missed both needles on escaped output; this cut proves the green half with the prefix in place.

**Six-bar RED re-run at cut (2026-11-27, by addition).** AC16–AC21 were executed verbatim from this ticket after the in-place `FORCE_COLOR=0` prefix edit. Each exited **1** with the single diagnostic line `No tests found, exiting with code 1` and no positive needle, because the named spec `apps/gateway/src/auth/join-ticket-tenant.spec.ts` does not exist at cut HEAD. RED is therefore due only to the absent named spec/cases — not to ANSI escapes and not to a needle that cannot match; the control above demonstrates that both needles and the `✓ <case>` guard match when a case exists.

**Stack-field RED-at-HEAD ledger (2026-11-27, by addition).** The two new named tests are RED-at-HEAD by absence at HEAD `ab3e14658959adeb9b94fe21a957908ffdbf638f`: neither `TestDebugIncludesStackAtRefusalSite` nor `TestWarnNeverIncludesStack` exists in `apps/core/internal/server` (confirmed by read-only grep and by executing the probes below), so `go test ./internal/server -run '^NAME$' -count=1 -v` prints `testing: warning: no tests to run`, `PASS`, `ok ... [no tests to run]`, exits **0**, but emits no `--- PASS: NAME` line. Each bar therefore fails closed until its fixture lands. These bars are ADDITIONAL and supersede no AC; AC1–AC30 stay byte-identical.

```
out=$(cd apps/core && go test ./internal/server -run '^TestDebugIncludesStackAtRefusalSite$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDebugIncludesStackAtRefusalSite' || echo 'RED-at-HEAD: absent (AC31)'
out=$(cd apps/core && go test ./internal/server -run '^TestWarnNeverIncludesStack$' -count=1 -v 2>&1); printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestWarnNeverIncludesStack' || echo 'RED-at-HEAD: absent (AC32)'
```

Executed verbatim on 2026-11-27 at HEAD `ab3e14658959adeb9b94fe21a957908ffdbf638f`. Observed for AC31: `testing: warning: no tests to run`, `PASS`, `ok  github.com/csprng/core/internal/server  0.014s [no tests to run]`, `exit=0`, no `--- PASS:` line → `RED-at-HEAD: absent (AC31)`. Observed for AC32: `testing: warning: no tests to run`, `PASS`, `ok  github.com/csprng/core/internal/server  0.018s [no tests to run]`, `exit=0`, no `--- PASS:` line → `RED-at-HEAD: absent (AC32)`.

**AC33/AC34 RED-at-HEAD ledger (2026-11-27, by addition).** Both new bars were executed verbatim at current HEAD `47a309dbd6250520fd444162e9325e3758dd4e46`. The named spec `apps/gateway/src/auth/join-ticket-tenant.spec.ts` does not exist and neither `TestBrowserForwardedHostNeverBecomesTenant` nor `TestSlugIgnoredOnPublicRoutes` exists anywhere in the tree (read-only grep), so each bar exits **1** with `No tests found, exiting with code 1` and emits no `✓ Test...` line and no `OK`. RED is due only to the absent named spec/cases — the green half of this exact guard shape was demonstrated by the PASS-2 control above. These two bars are ADDITIONAL and supersede nothing; AC1–AC32 stay byte-identical and both new boxes stay unticked.

```
out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^TestBrowserForwardedHostNeverBecomesTenant$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
out=$(FORCE_COLOR=0 bunx nx test gateway --testPathPatterns='auth/join-ticket-tenant.spec.ts' --testNamePattern='^TestSlugIgnoredOnPublicRoutes$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
```
Observed for AC33: `Pattern: auth/join-ticket-tenant.spec.ts - 0 matches`, `No tests found, exiting with code 1`, `exit=1`, `OK_present=0`, `check_present=0` for `✓ TestBrowserForwardedHostNeverBecomesTenant` → `RED-at-HEAD: absent (AC33)`. Observed for AC34: the same `0 matches` / `exit=1`, `check_present=0` for `✓ TestSlugIgnoredOnPublicRoutes` → `RED-at-HEAD: absent (AC34)`.

**No code was edited by this amendment (2026-11-27, by addition).** This is a PM cutter-only, by-addition ticket change: no code path, test file, ADR, session log, index row, status, AC box, dispatch, promotion, QA, close, or push was touched. A backend-dev slice-1 implementation lane is active in this shared tree and owns all `apps/core/internal/server` files; this amendment's only touched file was `docs/tickets/TKT-409-core-debug-cause-logging.md`.

### Slice-1 implementer verification (2026-11-27, by addition)

This block appends **executed evidence for slice 1 only**. Status stays `open`. **AC15–AC22 (slice-2 tenant-carrier), AC23 (requires a slice-2 `tenant-carrier` commit subject) and AC24 (Core two-operand comparison byte-identical *through* slice 2) are deliberately LEFT UNTICKED — no green is claimed for slice 2 here.** The 22 ticked boxes are AC1–AC14 and AC25–AC32.

**Slice-1 landing commits** (executed `git log -1`/`git show --stat`), both with `debug-logging` in the subject and `Refs: TKT-409` in the body:

- `9388af08f` — `feat(core): add debug-logging raw-cause tier and prod boot gate` — 4 Core files: `apps/core/internal/server/auth_grpc_join_ticket.go`, `debug_logging.go`, `debug_logging_test.go`, `server.go` (817 insertions).
- `ffd5213b49` — `feat(core): add debug-logging stack field at the refusal site` — 2 debug_logging files: `apps/core/internal/server/debug_logging.go`, `debug_logging_test.go` (83 insertions, 7 deletions).

**17 named fixtures green.** One capture-then-grep run (`go test ./internal/server -run '<17-name alternation>' -count=1 -v`) exited **0** with **17** `--- PASS:` lines and **0** `--- FAIL:` lines (each AC bar's own capture-then-grep form was verified to emit `OK`):

```
--- PASS: TestAuthLogDebugEmitsWhenEnabled (0.00s)
--- PASS: TestAuthLogDebugSilentWhenDisabled (0.00s)
--- PASS: TestAuthLogDebugNilLoggerIsNoopInDev (0.00s)
--- PASS: TestJoinTicketTenantBranchLogsRawCauseInDebug (0.00s)
--- PASS: TestJoinTicketDebugLogsRedactSecretsAndPII (0.00s)
--- PASS: TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug (0.00s)
--- PASS: TestDebugBootRefusalReasonProdDebugFailsClosed (0.00s)
--- PASS: TestDebugBootGateRefusesBeforeServiceStart (0.00s)
--- PASS: TestJoinTicketDenialEnvelopeUnchanged (0.00s)
--- PASS: TestJoinTicketTenantDenialLogsRedactedWarn (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnHasNoSecrets (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnInProductionMode (0.00s)
--- PASS: TestDebugLogsRawDecodedClaims (0.00s)
--- PASS: TestDebugNeverLogsTokenOrSignature (0.00s)
--- PASS: TestWarnStillRedactedWithClaimsAvailable (0.00s)
--- PASS: TestDebugIncludesStackAtRefusalSite (0.00s)
--- PASS: TestWarnNeverIncludesStack (0.00s)
exit=0; PASS count=17; FAIL count=0
```

AC31 distinctive stack evidence (executed `-v` capture): `debug_logging_test.go:620: STACK_TOP_FRAME_OK github.com/csprng/core/internal/server.(*AuthGRPCServer).IssueSessionTicket`. AC32 distinctive evidence: `debug_logging_test.go:648: WARN_NO_STACK_OK tenant-denial WARN has no stack field with DEBUG=1`.

**Static / byte / structure bars (all exit 0):**

```
gofmt -l (4 touched Core files) -> '' (GOFMT_CLEAN)
AC1: DEBUG seam present; GetEnv(DEBUG) occurrences=1
AC10: debug gate line=982 first prod gate line=998 trigger refs=0
AC12: paths=7; forbidden=0        (implementer capture at HEAD 9388af08f)
AC13: go build and go vet exit 0
go tool staticcheck -checks SA1019 ./internal/server/... -> exit 0 (STATICCHECK_CLEAN)
AC14: doc integrity REGRESSION=0; structure and stamp gates PASS
```

AC12 re-run at current HEAD `ffd5213b4` yields `paths=8; forbidden=0`: the 8th path is `docs/tickets/TKT-404c-credential-capability-metadata-model.md`, swept by the disclosed `d2e3e09c3` interleave below. The decisive guard (`forbidden=0`) is unchanged; no foreign app tree, proto, model, migration, ADR, or config-env path is present. AC14 chained gates observed: `gate-doc-integrity.mjs --quiet` `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0` / `VERDICT: PASS`; `gate-ticket-required-sections.mjs` PASS; `gate-ticket-uniqueness.mjs` `694 ticket files, 400 unique numeric IDs, 0 duplicates`; `gate-ticket-index-order.mjs` PASS (`VIOLATIONS=0`); `gate-ticket-scope-clarity.mjs --staged --quiet` PASS (0 files scanned); `gate-session-stamp-order.mjs` and `gate-session-stamp-future.mjs` PASS (`AHEAD=0`).

**Claims-field implementation (verified by source read, not asserted from prose).** `debugDecodedClaims` at `debug_logging.go:146` uses `jwt.NewParser().ParseUnverified(raw, jwt.MapClaims{})` **only** to read the decoded payload map for diagnosis; signature/decision verification is still `authz.ValidateClaims(raw, a.Svc.Validate)` at `auth_grpc_join_ticket.go:113`. An unparseable or empty token returns `nil` (`debug_logging.go:141-155`), and `debugClaimFields` emits no `claims` field when the map is empty (`:175-181`) — no serialized JWT, signature segment, bearer, header, secret, or credential is emitted (R21). Every DEBUG refusal record gains exactly one structured `stack` field from `zap.StackSkip("stack", 1)` at `:110`, skipping the helper frame so the top frame is the calling refusal site (AC31 marker above). The always-on WARN at `auth_grpc_join_ticket.go:163-179` emits only `outcome`, `tenant_metadata_present`, `tenant_match`, and `request_id` when present — no `claims`, no `stack`, no error prose — and is byte-unchanged by the stack commit, which touched only `debug_logging.go` and `debug_logging_test.go` (AC32 marker above).

**Disclosure — four foreign/unrelated full-server suite failures.** `go test ./internal/server -count=1` exits 1 with exactly four failures, all outside slice 1's hermetic fixtures: `TestComposedSearchDenialWritesOneDenyPathAuditRecord` and `TestComposedSearchWritesAuditRow` both report `CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run ...` (no scratch venue wired here); `TestNewJourneyServiceSettleTargetsServiceStore` reports `status = "provisioning", want active` (another lane's in-progress journey-settle work); `TestMintReadsResolvedIDMembershipsDigest` reports `rpc error: code = Unauthenticated desc = invalid or expired token` (other lanes' in-progress authz call-site fixes, still uncommitted in the shared tree). **No clean full-suite baseline exists** because those foreign authz call-site fixes are uncommitted; the 17 named slice-1 fixtures are hermetic (observer logger, no DB/service/port/credential) and green independently of them.

**Disclosure — shared-index interleave.** Amendment commit `d2e3e09c3` (`Refs: TKT-409`) swept two foreign paths into its index: `docs/sessions/2026-11-27.md` and `docs/tickets/TKT-404c-credential-capability-metadata-model.md`. Their owner re-landed the record under its own footer in `dc4e5f5e3` (`Refs: TKT-404c`), whose message discloses the sweep (`Pass-3 hunks were swept into concurrent commit d2e3e09c (Refs: TKT-409)`); no history was rewritten. This ticket does not adopt or re-stage those foreign paths.

**Disclosure — AC23 RED by design.** Executed `git log --format='%s' --grep='Refs: TKT-409' --reverse`: first `debug-logging` subject at line 10; no `tenant-carrier` subject exists yet. AC23 stays unticked and fails closed until slice 2 lands.

### Testing-gate verification (2026-11-27, by addition)

Executor: `backend-testing`. Scope: slice 1 only (AC1–AC14, AC25–AC32). This block appends executed evidence; it rewrites no prior row, adds no code-review grade, changes no `Status`, and claims no slice-2 delivery. AC15–AC24 were **not executed** — their ten boxes were verified unticked (`- [ ]`) by read-only grep at lines 309, 321, 331, 341, 351, 361, 371, 386, 398 and 408.

**Coverage — narrow `-run`, whole-package % non-representative (TKT-408 precedent):**

```
cd apps/core && go test ./internal/server -count=1 -coverprofile=tmp/tkt409.cover -run '^TestAuthLogDebug|^TestJoinTicket|^TestDebug|^TestWarn'
ok  	github.com/csprng/core/internal/server	0.041s	coverage: 2.4% of statements
exit=0

go tool cover -func=tmp/tkt409.cover
debug_logging.go:84:                        configureDebugLogging          100.0%
debug_logging.go:93:                        authLogDebug                    88.9%
debug_logging.go:117:                       debugBootRefusalReason         100.0%
debug_logging.go:141:                       debugDecodedClaims              70.0%
debug_logging.go:162:                       debugRefusalFields             100.0%
debug_logging.go:175:                       debugClaimFields                75.0%
debug_logging.go:187:                       debugCauseFields                83.3%
auth_grpc_join_ticket.go:74:               joinTicketTenantFromMetadata   85.7%
auth_grpc_join_ticket.go:93:               IssueSessionTicket             65.1%
auth_grpc_join_ticket.go:224:              joinTicketAudit                40.0%
availability_wiring.go:151:                isProductionEnvironment       100.0%
handlers.go:268:                           authLogWarn                    100.0%
server.go:952:                             RunWithDeps                      3.4%
total:                                     (statements)                   2.4%
exit=0
```

The 60% `internal/` floor is a whole-package figure; under `-run` limited to the 17 named fixtures the 2.4% whole-package number is not the floor measurement (TKT-408 precedent). Each touched DEBUG helper function is 70–100%; the two low functions are the broad `IssueSessionTicket` dispatch (65.1%) and the whole-boot-path `RunWithDeps` (3.4%), neither a new debug helper. A clean full-suite floor measurement is unavailable because the full suite is red on four foreign tests (disclosed below).

**Seventeen named tests, each run individually with `-count=1 -v`; literal `--- PASS:` asserted 17/17, each exit 0:**

```
--- PASS: TestAuthLogDebugEmitsWhenEnabled (0.00s)
--- PASS: TestAuthLogDebugSilentWhenDisabled (0.00s)
--- PASS: TestAuthLogDebugNilLoggerIsNoopInDev (0.00s)
--- PASS: TestJoinTicketTenantBranchLogsRawCauseInDebug (0.00s)
--- PASS: TestJoinTicketDebugLogsRedactSecretsAndPII (0.00s)
--- PASS: TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug (0.00s)
--- PASS: TestDebugBootRefusalReasonProdDebugFailsClosed (0.00s)
--- PASS: TestDebugBootGateRefusesBeforeServiceStart (0.00s)
--- PASS: TestJoinTicketDenialEnvelopeUnchanged (0.00s)
--- PASS: TestJoinTicketTenantDenialLogsRedactedWarn (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnHasNoSecrets (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnInProductionMode (0.00s)
--- PASS: TestDebugLogsRawDecodedClaims (0.00s)
--- PASS: TestDebugNeverLogsTokenOrSignature (0.00s)
--- PASS: TestWarnStillRedactedWithClaimsAvailable (0.00s)
--- PASS: TestDebugIncludesStackAtRefusalSite (0.00s)
--- PASS: TestWarnNeverIncludesStack (0.00s)
SUMMARY: tests=17 LITERAL_PASS_OK=17 FAIL=0
```

Distinctive fixture markers seen in the `-v` captures: `WARN_CONTRACT_OK outcome=tenant_absent request_id=req-409-warn booleans=false/false`; `WARN_REDACTION_OK adversarial bearer/claims/secret/participant sentinels absent from WARN`; `WARN_PROD_OK WARN emitted in production mode; DEBUG=1 prod still FATAL`; `STACK_TOP_FRAME_OK github.com/csprng/core/internal/server.(*AuthGRPCServer).IssueSessionTicket`; `WARN_NO_STACK_OK tenant-denial WARN has no stack field with DEBUG=1`.

**AC bars executed verbatim from this ticket — all exit 0 (22 of 22 in scope):**

```
AC1:  DEBUG seam present; GetEnv(DEBUG) occurrences=1                         exit=0
AC2:  OK        AC3:  OK        AC4:  OK        AC5:  OK        AC6:  OK
AC7:  OK        AC8:  OK        AC9:  OK        AC11: OK
AC10: debug gate line=982 first prod gate line=998 trigger refs=0            exit=0
AC12: paths=8; forbidden=0                                                    exit=0
AC13: go build and go vet exit 0                                             exit=0
AC14: doc integrity REGRESSION=0; structure and stamp gates PASS            exit=0
AC25: OK        AC26: OK        AC27: OK        AC28: OK        AC29: OK
AC30: OK        AC31: OK        AC32: OK
```
(the `OK` bars are the ticket's capture-then-grep form, each asserting a literal `--- PASS: NAME` line.)

**Named gates — all exit 0:**

```
node scripts/gate-doc-integrity.mjs --quiet
  TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1
  VERDICT: PASS — no REGRESSION-class finding                                exit=0
node scripts/gate-done-ac-ticked.mjs
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 ; VERDICT: PASS                 exit=0
node scripts/gate-audit-placeholder.mjs
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 ; VERDICT: PASS                 exit=0
node scripts/gate-ticket-uniqueness.mjs
  PASS — 694 ticket files, 400 unique numeric IDs, 0 duplicates              exit=0
node scripts/gate-ticket-index-order.mjs
  TOTALS SCANNED=694 SKIPPED=62 VIOLATIONS=0 ; VERDICT: PASS                  exit=0
```

**Disclosure — four unrelated full-server failures (unchanged, not fixed).** `cd apps/core && go test ./internal/server -count=1` exits 1 (`FAIL github.com/csprng/core/internal/server 33.343s`) with exactly four failures, all outside slice 1's hermetic fixtures:

```
--- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord (0.00s)
    deny_path_telemetry_test.go:71: CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run the deny-path record test
--- FAIL: TestComposedSearchWritesAuditRow (0.00s)
    pipeline_wiring_observability_test.go:124: CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run audit row test
--- FAIL: TestNewJourneyServiceSettleTargetsServiceStore (0.00s)
    journey_grpc_settle_test.go:108: status = "provisioning", want active: settle hook must target the service store
--- FAIL: TestMintReadsResolvedIDMembershipsDigest (0.00s)
    tenant_identity_email_shafirst_test.go:147:
        Error: rpc error: code = Unauthenticated desc = invalid or expired token
```
Two need the un-wired scratch RLS venue; the other two belong to other lanes' in-progress journey-settle and authz call-site work. No clean full-suite baseline exists in this shared tree.

**Disclosure — shared-index interleave (unchanged, not fixed).** Amendment commit `d2e3e09c3` (`Refs: TKT-409`) swept two foreign paths into its index: `docs/sessions/2026-11-27.md` and `docs/tickets/TKT-404c-credential-capability-metadata-model.md`. Their owner re-landed the record under its own footer `dc4e5f5e3` (`Refs: TKT-404c`), which discloses the sweep; no history was rewritten. This gate does not adopt, re-stage, or repair those paths.

**Verdict:** GREEN for slice 1 scope — 22/22 in-scope AC bars exit 0, 17/17 named fixtures carry a literal `--- PASS:`, and all five gates report `REGRESSION=0` / PASS. The 60% package coverage floor is not asserted from the narrow run. No code-review grade is issued (the lead owns the A-floor review); `Status` stays `open`; AC15–AC24 stay unticked and slice 2 was not run; no push.

**Existing-corpus-seam verification ledger (2026-11-27, by addition; no new ruling, no new requirement).** Both new named bars were executed verbatim at pre-amendment HEAD `f7b3fa2d25ad9fe31d8fcf17ea9698634b4c2282` (shared tree, other lanes committing concurrently). Neither `TestDevDefaultSlugSuppliesJoinTicketRequestOperand` nor `TestDevFallbackNeverActiveInProd` exists in `apps/core/internal/server`, so each `go test -run '^NAME$' -count=1 -v` probe prints `testing: warning: no tests to run`, `PASS`, and `ok ... [no tests to run]`, exits **0**, but emits no `--- PASS: NAME` line. Each bar therefore fails closed on its literal `--- PASS:` guard until its fixture lands; the green half of this exact shape is already demonstrated by the 17 slice-1 `--- PASS:` lines above. Pre-flight must re-run both probes at the review HEAD.

```
cd apps/core && go test ./internal/server -run '^TestDevDefaultSlugSuppliesJoinTicketRequestOperand$' -count=1 -v
  → testing: warning: no tests to run / PASS / ok github.com/csprng/core/internal/server 0.015s [no tests to run]; exit=0; --- PASS: line absent → RED-at-HEAD: absent (AC35)
cd apps/core && go test ./internal/server -run '^TestDevFallbackNeverActiveInProd$' -count=1 -v
  → testing: warning: no tests to run / PASS / ok github.com/csprng/core/internal/server 0.014s [no tests to run]; exit=0; --- PASS: line absent → RED-at-HEAD: absent (AC36)
```

**Byte evidence for the existing seams (read-only at the same HEAD, by addition).** These are existing corpus facts to consume, not a new ruling; the implementer must byte-verify them again in the delivered code, including the production gate:

```
grep -nF 'config.GetEnv("CSPRNG_DEFAULT_APP_SLUG", "")' apps/core/internal/server/tenant_interceptor.go apps/core/internal/server/enrollment_wiring.go
  → tenant_interceptor.go:26; enrollment_wiring.go:72 (enrollmentDefaultSlug)
grep -nF 'errAppSlugNotAllowedInProduction = errors.New' apps/core/internal/server/enrollment_wiring.go
  → :134; production refusal string at :123 ("CSPRNG_DEFAULT_APP_SLUG=%q is set in production")
sed -n '24,45p' apps/core/internal/server/tenant_interceptor.go
  → NewTenantContextInterceptor resolves the slug; db.WithTenantContext attached at :46; getter db.TenantIDFromContext at apps/core/internal/db/rls.go:43-47
grep -nF 'DefaultTenantSlug: cfg.DefaultTenantSlug' apps/core/internal/server/server.go
  → :1364 inside NewJWTClaimsTenantInterceptor at :1351 (anonymous/dev method set); cfg.DefaultTenantSlug read from CSPRNG_DEFAULT_TENANT_SLUG at config.go:48-52,149
grep -nF 'requestTenant == "" || claims.TenantID == "" || requestTenant != claims.TenantID' apps/core/internal/server/auth_grpc_join_ticket.go
  → :153 with request operand read at :152; grep -nF 'CSPRNG_DEFAULT_APP_SLUG' that file → ABSENT (the dev consume-step is not landed yet)
grep -nF 'func isProductionEnvironment' apps/core/internal/server/availability_wiring.go
  → :151; :151-157 returns true for "prod", "production", "staging"
```

No code, requirement row, decision row, status, AC box, ADR, session log, index row, dispatch, QA, close, or push was touched by this amendment; the pinned `TRUST-BOUNDARY-RULING-PINNED` row stays byte-identical and in force for PROD/STAGING.

### Slice-2 dev tenant-operand fallback verification (2026-11-27, by addition)

This block APPENDS executed evidence for the DEV fallback slice. It rewrites no prior row, adds no code-review grade, changes no `Status`, and claims no PROD/STAGING gateway-carrier delivery. **AC16–AC22 remain deliberately UNTICKED** (verified `- [ ]` by read-only grep); together with AC33/AC34 they are the named PROD/STAGING handoff — TKT-129 owns the resolver and TKT-277f owns the trusted-edge wiring — and are not delivered by this slice. The four newly ticked boxes are AC23, AC24, AC35, AC36 only.

**Slice-2 landing commit `fea114a48` (executed `git show --stat` / `--name-only`):**

```
fea114a480043f01f5875ac1271d587e2af0213c
feat(core): tenant-carrier dev fallback for join ticket request operand
Refs: TKT-409

 apps/core/internal/server/auth_grpc_join_ticket.go                 | 48 +++++++--
 apps/core/internal/server/auth_grpc_join_ticket_dev_tenant_test.go | 117 ++++++++++++++
 2 files changed, 158 insertions(+), 7 deletions(-)
```

Exact file list (only two paths): `apps/core/internal/server/auth_grpc_join_ticket.go`, `apps/core/internal/server/auth_grpc_join_ticket_dev_tenant_test.go` (new). The subject contains `tenant-carrier`; the body footer is `Refs: TKT-409`; no gateway, web, ADR, schema, migration, or config path is in the commit.

**AC23 (order) — executed pass bar verbatim.** `git log --format='%s' --grep='Refs: TKT-409' --reverse`: first `debug-logging` subject at line 10 (`9388af08f` — `feat(core): add debug-logging raw-cause tier and prod boot gate`), second at line 16 (`ffd5213b4` — `feat(core): add debug-logging stack field at the refusal site`); first `tenant-carrier` subject at line 21 (`fea114a48`). `10 < 21` → `AC23: first debug-logging subject=10 first tenant-carrier subject=21` (exit 0).

**AC24 (byte identity) — exact needle and hash.** Needle: `if requestTenant == "" || claims.TenantID == "" || requestTenant != claims.TenantID {`. Extracted from HEAD `fea114a48`, the pre-slice parent `ac1b59706`, and the slice-1 commit `9388af08f`; all three SHA-256 hashes are identical:

```
ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624  cmp-head.txt   (fea114a48)
ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624  cmp-pre.txt    (ac1b59706, pre-slice)
ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624  cmp-slice1.txt (9388af08f)
```

`cmp` of HEAD vs pre-slice is byte-identical (exit 0); the line moved from `:153` to `:187` only because the helper above it grew. `git show fea114a48 -- apps/core/internal/server/auth_grpc_join_ticket.go` touches only the imports, `joinTicketDevFallbackAllowed`, and `joinTicketTenantFromMetadata`; the comparison and the `joinTicketTenantFromMetadata(ctx)` request-operand read are unchanged. AC24 pass bar verbatim → `AC24: request operand and two-operand comparison present` (exit 0).

**AC35 / AC36 pass bars verbatim — exact `-v` output:**

```
--- PASS: TestDevDefaultSlugSuppliesJoinTicketRequestOperand (0.00s)
    auth_grpc_join_ticket_dev_tenant_test.go:70: DEV_FALLBACK_MINT_OK signed ticket tenant=3f2a1b4c-1111-4a2b-8c3d-000000000001
    auth_grpc_join_ticket_dev_tenant_test.go:79: DEV_FALLBACK_NOT_CLAIMS_DERIVED mismatched claims tenant denied
OK
--- PASS: TestDevFallbackNeverActiveInProd (0.00s)
    auth_grpc_join_ticket_dev_tenant_test.go:116: PROD_FALLBACK_INACTIVE absent-operand refusal byte-identical; no synthesized tenant
OK
```

The fixtures live in the new `auth_grpc_join_ticket_dev_tenant_test.go`, not `debug_logging_test.go`; the AC prose's file name is landed text and is not rewritten here. Each pass bar used the ticket's capture-then-grep form (`out=$(go test ./internal/server -run '^NAME$' -count=1 -v 2>&1) || { ... }` then `grep -Fq -- '--- PASS: NAME' && echo OK`) and exited 0.

**Existing-seam citations (read-only byte pins — no new surface).** `tenant_interceptor.go:24-45` — `NewTenantContextInterceptor` reads `config.GetEnv("CSPRNG_DEFAULT_APP_SLUG", "")` at `:26`, resolves via `tenantDir.ResolveTenant`, and attaches `ctx = db.WithTenantContext(ctx, row.ID, false)` at `:46`; the value is read back by `db.TenantIDFromContext` at `apps/core/internal/db/rls.go:43-47` (function at `:47`, `uuid.Nil`/`false` on absence). `enrollment_wiring.go:72,123,134` — `enrollmentDefaultSlug` reads the same slug at `:72`, production refuses it with `CSPRNG_DEFAULT_APP_SLUG=%q is set in production` at `:123`, and `errAppSlugNotAllowedInProduction` is declared at `:134`. `jwt_tenant_interceptor.go:477-478` — `if _, enforced := cfg.Enforced[method]; !enforced { return handler(ctx, req) }` is the existing pass-through for non-enforced methods. No new env name, config field, metadata key, wire field, resolver, or ruling is added: `git show fea114a48` adds no `CSPRNG_*` constant and no new `GetEnv` name. `joinTicketDevFallbackAllowed` (`auth_grpc_join_ticket.go:80-86`) calls only the existing `isProductionEnv()` (`enrollment_wiring.go:81-87`, `CSPRNG_ENV`-then-`ENV`) and `isProductionEnvironment(config.GetEnv("ENV", "development"))` (`availability_wiring.go:151-157`, true for `prod`, `production`, `staging`). The fallback supplies only the REQUEST operand; the principal operand stays `claims.TenantID`.

**Gates — all exit 0 (executed at current HEAD `fea114a48`).**

```
gofmt -l (touched Core files)                           -> '' (GOFMT_CLEAN)
go build ./...                                          -> exit 0
go vet ./...                                            -> exit 0
go tool staticcheck -checks SA1019 ./internal/server/... -> exit 0 (STATICCHECK_CLEAN)
17 slice-1 named fixtures: exit=0 PASS=17 FAIL=0
9 join-ticket named fixtures: exit=0 PASS=9 FAIL=0
node scripts/gate-doc-integrity.mjs --quiet  -> TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 / VERDICT: PASS, exit 0
```

The 9 join-ticket fixtures are the 7 slice-1 join-ticket cases plus the 2 new dev-tenant cases; the `DEV_FALLBACK_*` and `PROD_FALLBACK_INACTIVE` markers were present in the `-v` capture.

**Disclosure — four foreign full-server failures (already recorded above, unchanged, not fixed).** `go test ./internal/server -count=1` remains red on exactly the four tests disclosed in the slice-1 blocks: `TestComposedSearchDenialWritesOneDenyPathAuditRecord` and `TestComposedSearchWritesAuditRow` (`CSPRNG_RLS_TEST_DATABASE_URL is not set`), `TestNewJourneyServiceSettleTargetsServiceStore` (`status = "provisioning", want active`), and `TestMintReadsResolvedIDMembershipsDigest` (`code = Unauthenticated desc = invalid or expired token`). No clean full-suite baseline exists in this shared tree; the named fixtures above are hermetic and green independently of those four.

**Disclosure — d2e3e09c3 shared-index interleave (already recorded above, not fixed).** Amendment commit `d2e3e09c3` (`Refs: TKT-409`) swept `docs/sessions/2026-11-27.md` and `docs/tickets/TKT-404c-credential-capability-metadata-model.md`; their owner re-landed the record under `dc4e5f5e3` (`Refs: TKT-404c`), which discloses the sweep. No history was rewritten; this slice does not adopt, re-stage, or repair those paths.

**Scope statement.** AC16–AC22 stay `- [ ]` and are NOT delivered here: they are the named PROD/STAGING gateway-carrier handoff (TKT-129 resolver + TKT-277f trusted edge). AC15 stays green as landed; AC33/AC34 stay unticked. No code-review grade is issued (the lead owns that gate), `Status` stays `open`, no prior row or decision row was rewritten, and no push was made.

**Close-out scope waiver note (2026-11-27, by addition).** **26 ticked / 9 waived / 0 unticked-unwaived** in the reduced close-out scope: 26 ticked bars (AC1–AC14, AC23–AC32, AC35, AC36) carry executed evidence above; 9 bars (AC16–AC22, AC33, AC34) are waived by the `## AC waivers` entries above and stay unticked — a waiver is not a pass claim. AC15 is DELIVERED as the design ruling: its pre-flight bar ran green and its trust-boundary decision row stays green and byte-intact as the PROD/STAGING design record; only carrier code is deferred. **QA must still run all gates on the delivered code** — the named fixtures with coverage, `go build ./...` and `go vet ./...`, staticcheck, the A-floor code review by a non-author team lead, and the read-only doc-integrity gate as the final gate — before any close verdict. `Status` stays `open`; this note reduces scope, not verification.

### Testing-gate verification — DEV fallback slice (2026-11-27, by addition)

Executor: `backend-testing`. Scope: the DEV fallback slice delivered in `fea114a48` (dev request-tenant operand on the existing `CSPRNG_DEFAULT_APP_SLUG` seam) plus the already-landed slice-1 fixtures. This block APPENDS executed evidence; it rewrites no prior row, adds no code-review grade, changes no `Status`, and claims no PROD/STAGING carrier delivery. AC16–AC22 and AC33–AC34 were **NOT executed** (waived; named carrier spec absent) and remain `- [ ]`; their `## AC waivers` entries were left byte-intact. AC15 was not executed here — it is the landed trust-boundary design ruling, not carrier code.

**Run context:** HEAD `71b54d580a9bd41dba1f4a3b246ff1dc817530c8` (waiver commit); local date `2026-11-27`; shared tree, foreign paths untouched.

**Coverage — narrow `-run`; whole-package % non-representative (TKT-408 precedent):**

```
cd apps/core && go test ./internal/server -count=1 -coverprofile=tmp/tkt409-dev.cover -run '^TestDev|^TestJoinTicket|^TestAuthLogDebug|^TestWarn|^TestDebug'
ok  	github.com/csprng/core/internal/server	0.037s	coverage: 3.1% of statements
exit=0

go tool cover -func=tmp/tkt409-dev.cover   (touched / non-zero functions, verbatim)
auth_grpc_join_ticket.go:82:		joinTicketDevFallbackAllowed			100.0%
auth_grpc_join_ticket.go:103:		joinTicketTenantFromMetadata			100.0%
auth_grpc_join_ticket.go:127:		IssueSessionTicket				77.8%
auth_grpc_join_ticket.go:258:		joinTicketAudit					40.0%
debug_logging.go:84:			configureDebugLogging				100.0%
debug_logging.go:93:			authLogDebug					88.9%
debug_logging.go:117:			debugBootRefusalReason				100.0%
debug_logging.go:141:			debugDecodedClaims				70.0%
debug_logging.go:162:			debugRefusalFields				100.0%
debug_logging.go:175:			debugClaimFields				75.0%
debug_logging.go:187:			debugCauseFields				83.3%
availability_wiring.go:151:		isProductionEnvironment				100.0%
handlers.go:268:				authLogWarn					100.0%
server.go:952:				RunWithDeps					3.4%
total:									(statements)					3.1%
exit=0
```

The 60 percent `internal/` floor is a whole-package figure; under a `-run` narrowed to the named fixtures the 3.1 percent whole-package number is **not** the floor measurement (TKT-408 precedent) and the floor is not asserted from this run. Every touched helper is covered: the **two functions added by the DEV fallback slice are both 100.0 percent** (auth_grpc_join_ticket.go:82 `joinTicketDevFallbackAllowed`, :103 `joinTicketTenantFromMetadata`); the seven DEBUG helpers are 70–100 percent; the two low functions `IssueSessionTicket` (77.8 percent) and `RunWithDeps` (3.4 percent) are a broad dispatch path and the whole boot path, not new helpers. A clean full-suite floor measurement remains unavailable because the full suite is red on four foreign tests (disclosed below). Non-zero lines for `dev_deposit_expectation.go` and `server.go:2256 shouldRunDevTenantBackfill` came from unrelated `^TestDev`-prefixed tests co-selected by the broad pattern, not from this slice.

**Nineteen named fixtures — each run individually with `-count=1 -v`; literal `--- PASS:` asserted 19/19, each exit 0:**

```
--- PASS: TestAuthLogDebugEmitsWhenEnabled (0.00s)
--- PASS: TestAuthLogDebugSilentWhenDisabled (0.00s)
--- PASS: TestAuthLogDebugNilLoggerIsNoopInDev (0.00s)
--- PASS: TestJoinTicketTenantBranchLogsRawCauseInDebug (0.00s)
--- PASS: TestJoinTicketDebugLogsRedactSecretsAndPII (0.00s)
--- PASS: TestJoinTicketOtherRefusalBranchesLogRawCauseInDebug (0.00s)
--- PASS: TestDebugBootRefusalReasonProdDebugFailsClosed (0.00s)
--- PASS: TestDebugBootGateRefusesBeforeServiceStart (0.00s)
--- PASS: TestJoinTicketDenialEnvelopeUnchanged (0.00s)
--- PASS: TestJoinTicketTenantDenialLogsRedactedWarn (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnHasNoSecrets (0.00s)
--- PASS: TestJoinTicketTenantDenialWarnInProductionMode (0.00s)
--- PASS: TestDebugLogsRawDecodedClaims (0.00s)
--- PASS: TestDebugNeverLogsTokenOrSignature (0.00s)
--- PASS: TestWarnStillRedactedWithClaimsAvailable (0.00s)
--- PASS: TestDebugIncludesStackAtRefusalSite (0.00s)
--- PASS: TestWarnNeverIncludesStack (0.00s)
--- PASS: TestDevDefaultSlugSuppliesJoinTicketRequestOperand (0.00s)
--- PASS: TestDevFallbackNeverActiveInProd (0.00s)
SUMMARY: fixtures=19 LITERAL_PASS_OK=19 FAIL=0
```

The last two are the DEV-fallback fixtures in `auth_grpc_join_ticket_dev_tenant_test.go`; their distinctive markers were already recorded above (`DEV_FALLBACK_MINT_OK`, `DEV_FALLBACK_NOT_CLAIMS_DERIVED`, `PROD_FALLBACK_INACTIVE`) and this gate re-confirmed their literal `--- PASS:` lines.

**AC bars executed verbatim — 28 of 28 in scope exit 0:**

```
AC23 (verbatim):  AC23: first debug-logging subject=10 first tenant-carrier subject=21   exit=0
AC24 (verbatim):  AC24: request operand and two-operand comparison present              exit=0
AC35 (capture-then-grep): OK   exit=0   (--- PASS: TestDevDefaultSlugSuppliesJoinTicketRequestOperand)
AC36 (capture-then-grep): OK   exit=0   (--- PASS: TestDevFallbackNeverActiveInProd)
AC1:  DEBUG seam present; GetEnv(DEBUG) occurrences=1                       exit=0
AC2: OK   AC3: OK   AC4: OK   AC5: OK   AC6: OK   AC7: OK   AC8: OK   AC9: OK
AC10: debug gate line=982 first prod gate line=998 trigger refs=0            exit=0
AC11: OK
AC12: paths=9; forbidden=0                                                   exit=0
AC13: go build and go vet exit 0                                            exit=0
AC14: doc integrity REGRESSION=0; structure and stamp gates PASS            exit=0
AC25: OK   AC26: OK   AC27: OK   AC28: OK   AC29: OK   AC30: OK   AC31: OK   AC32: OK
SUMMARY: in-scope AC bars=28 GREEN=28 (AC1-AC14, AC23, AC24, AC25-AC36)
```
The `OK` bars are the ticket's capture-then-grep form, each asserting the literal `--- PASS: NAME` line. AC12 at this HEAD reports `paths=9; forbidden=0` (one more path than the implementer's `paths=8` at `fea114a48`, because the waiver commit added the ticket file itself); the decisive guard `forbidden=0` is unchanged. AC16–AC22, AC33, AC34 were not run (waived); AC15 was not run (design ruling, not carrier code).

**Named gates — all exit 0 (verbatim summary lines):**

```
node scripts/gate-doc-integrity.mjs --quiet
  TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1
  VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
  exit=0
node scripts/gate-done-ac-ticked.mjs
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 ; VERDICT: PASS
  exit=0
node scripts/gate-audit-placeholder.mjs
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 ; VERDICT: PASS
  exit=0
node scripts/gate-ticket-uniqueness.mjs
  PASS — 694 ticket files, 400 unique numeric IDs, 0 duplicates ; VERDICT: PASS
  exit=0
node scripts/gate-ticket-index-order.mjs
  TOTALS SCANNED=694 SKIPPED=62 VIOLATIONS=0 ; VERDICT: PASS
  exit=0
```

**Disclosure — four foreign full-server failures (already recorded above; unchanged, not fixed).** `go test ./internal/server -count=1` was previously recorded red on exactly four tests outside the named fixtures: `TestComposedSearchDenialWritesOneDenyPathAuditRecord` and `TestComposedSearchWritesAuditRow` (`CSPRNG_RLS_TEST_DATABASE_URL is not set`), `TestNewJourneyServiceSettleTargetsServiceStore` (`status = "provisioning", want active`), and `TestMintReadsResolvedIDMembershipsDigest` (`code = Unauthenticated desc = invalid or expired token`). This gate did not re-run the full suite and did not fix any of them; the 19 named fixtures are hermetic and green independently.

**Disclosure — d2e3e09c3 shared-index interleave (already recorded above; unchanged, not fixed).** Amendment commit `d2e3e09c3` (`Refs: TKT-409`) swept `docs/sessions/2026-11-27.md` and `docs/tickets/TKT-404c-credential-capability-metadata-model.md`; their owner re-landed the record under `dc4e5f5e3` (`Refs: TKT-404c`), which discloses the sweep. No history was rewritten; this gate does not adopt, re-stage, or repair those paths.

**Verdict:** GREEN for the DEV fallback scope — 19/19 named fixtures carry a literal `--- PASS:`, 28/28 in-scope AC bars exit 0, and all five gates report `REGRESSION=0` / PASS. The DEV-fallback functions `joinTicketDevFallbackAllowed` and `joinTicketTenantFromMetadata` are each at 100.0 percent coverage; the 60 percent package floor is not asserted from the narrow run. No code-review grade is issued (the lead owns the A-floor review); `Status` stays `open`; AC16–AC22 and AC33–AC34 remain waived and unticked, PROD/STAGING carrier delivery is not claimed, no waived box or prior row was rewritten, and no push was made.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | backend-dev | Slice 1 implementation — Core DEBUG tier and prod boot gate | 9388af08f + ffd5213b49 (both `Refs: TKT-409`, `debug-logging` subject); 17 named fixtures `--- PASS:`; gofmt/build/vet/staticcheck exit 0; AC10 `982<998`, AC12 `forbidden=0`, AC14 `REGRESSION=0`. Implementer evidence only — no grade; lead owns the code-review grade. |
| 2026-11-27 | backend-testing | Testing gate — slice 1 suites, coverage and AC bars | Slice 1 scope GREEN: 17 of 17 named fixtures with literal `--- PASS:` (each exit 0); AC1–AC14 and AC25–AC32 all exit 0; coverage narrow-run whole-package 2.4 percent non-representative with touched DEBUG helpers 70–100 percent (60 percent floor not asserted from narrow run); doc-integrity REGRESSION=0, done-ac-ticked PASS, audit-placeholder PASS, uniqueness 0 duplicates, index-order VIOLATIONS=0; four disclosed foreign full-server failures and the d2e3e09c3 shared-index interleave left unchanged; AC15–AC24 left unticked and slice 2 not run. No grade, no Status change, no push. |
| 2026-11-27 | backend-qa | Static gate — Go toolchain, added-line audit (slice 1) | gofmt -l on the 4 touched Core files empty (GOFMT_CLEAN); go build ./... exit 0; go vet ./... exit 0; go tool staticcheck -checks SA1019 ./internal/server/... exit 0. Added-line audit of 9388af08f + ffd5213b49: existing cfg.Debug seam reused, GetEnv(DEBUG) occurrences=1, no new env name, flag or config field; authLogDebug nil-safe and DEBUG-gated; closed DEBUG allowlist includes branch, cause, grpc_code, tenant_metadata_present, tenant_match, fingerprint, claims, stack with zap.StackSkip("stack",1) top frame at the refusal site; decoded claim map via jwt.ParseUnverified for diagnosis only while signature verification stays authz.ValidateClaims and unparseable tokens yield no claims; no raw bearer, serialized JWT, signature segment, header or secret logged; prod+DEBUG=1 FATAL via injected debugBootFatal at server.go:982-983 before validateAvailabilityCursorForBoot:998; always-on WARN fields exactly outcome, request_id when present and presence booleans with no claims, stack or PII in dev and prod; grpcAuthDenied byte-identical at auth_grpc.go:115 and 401 envelope unchanged; no gateway, web, ADR, schema or migration path touched (commits touch only 4 Core server files). All 22 in-scope AC bars re-executed verbatim and green (AC1–AC14, AC25–AC32); AC15–AC24 verified unticked by read-only grep and not run; staged index empty and ticket file clean. Gates: doc-integrity REGRESSION=0 (exit 0), done-ac-ticked PASS, audit-placeholder PASS, uniqueness 0 duplicates, index-order VIOLATIONS=0. Four foreign full-server failures (two missing CSPRNG_RLS_TEST_DATABASE_URL, one journey-settle, one authz call-site) and the d2e3e09c3 shared-index interleave disclosed and left unchanged; AC12 paths=8 forbidden=0. No grade, no Status change, no prior row or AC rewritten, no push. |
| 2026-11-27 | backend-lead | **Code review (QA stage, interim slice 1) — grade A** — commits `9388af08f` + `ffd5213b49` (both `Refs: TKT-409`) | Verdict **PASS (interim)**; A floor met; NOT a close (slice 2 AC15–AC24 unticked, no `tenant-carrier` commit). Preconditions held: ticket/code paths clean under `git status --short`; both impl commits carry `Refs: TKT-409` and touch only 4 Core server files; reviewer independently re-ran gofmt (clean), `go build ./...`=0, `go vet ./...`=0, `go tool staticcheck -checks SA1019 ./internal/server/...`=0, and 17/17 named fixtures `--- PASS:` with markers `STACK_TOP_FRAME_OK`, `WARN_NO_STACK_OK`, `WARN_CONTRACT_OK`, `WARN_REDACTION_OK`, `WARN_PROD_OK`. **A Quality** — follows sibling `authLogWarn`/observer patterns; closed allowlist `debug_logging.go:46-55` (branch, cause, grpc_code, tenant_metadata_present, tenant_match, fingerprint, claims, stack) filters call-site fields at `:101` and generates its own stack at `:110`; nil-safe `:94`; no dead code; gofmt/build/vet/staticcheck clean. **B Pragmatic** — smallest change meeting Goal: one helper file + 7 branch call sites + one boot gate + fixtures; two scoped impl commits (4 files, then 2 `debug_logging` files); no drive-by and no gateway/web/ADR/schema/proto/migration touched. **C Secure** — fail-closed defaults (nil cfg/logger, unparseable token → no claims `debug_logging.go:141-155`, prod DEBUG FATAL `server.go:982-983`); `ParseUnverified` is diagnosis-only while the decision stays `authz.ValidateClaims` (`auth_grpc_join_ticket.go:113`); bearer/JWT/signature/header/secret never logged (AC29, `debug_logging.go:98-104`, `:175-181`); always-on WARN at `auth_grpc_join_ticket.go:171-179` carries only outcome/request_id/presence booleans — no claim/PII/stack/error prose (AC25–AC27, AC30, AC32); `grpcAuthDenied` byte-identical (`auth_grpc.go:115`), BFF/gateway 401 envelopes unchanged; two-operand comparison `auth_grpc_join_ticket.go:152-153` untouched (no runtime tenant-isolation change). **D Production-grade** — two modes both exercised hermetically: dev/test DEBUG with raw decoded claims + stack under the observer logger (AC28/AC31), and prod FATAL-before-listen via injected `debugBootFatal` recorder plus `return` (`server.go:982-985`) ahead of `validateAvailabilityCursorForBoot` (`:998`), no partial start (AC8/AC9/AC27); dev mode fail-closed against prod; single `cfg.Debug` env seam (`GetEnv("DEBUG"` occurs once), no hardcoded env values, deployable as committed; no real-infra prod serving path exists by design because prod refuses boot before opening any dependency — reasoning stated. **E Testability** — seams (`debugLoggingEnabled` test setter, `debugBootFatal` recorder, observer logger, fake service), 17 deterministic top-level fixtures, negative paths (debug-off, nil logger, adversarial sentinels, token/signature leak, WARN-no-stack) and 70–100% coverage on touched DEBUG helpers. **F Goal & Scope** — every slice-1 in-scope item delivered and verified; no stub, no contract drift; slice 2 explicitly not delivered (22 ticked = AC1–14 + AC25–32; AC15–AC24 unticked; no `tenant-carrier` subject). **G Hygiene** — gofmt/build/vet/staticcheck SA1019 clean on touched packages; no deprecated API; no lint errors; no exception needed. Amendment note: the by-addition claims (`54dfc427f`) and stack (`d2e3e09c3`) contract changes were ticket-only, superseded by dated Decision-log rows (2026-11-27 R20/R23 rows), introducing no hygiene or contract issue; delivered code matches the amended contract; the stack commit touched only 2 `debug_logging` files, so the WARN is byte-unchanged. Disclosed, not implementer code defects: `d2e3e09c3` swept foreign paths re-landed by their owner at `dc4e5f5e3` (`Refs: TKT-404c`) — no implementation commit carries foreign code; four foreign full-server failures and the un-wired `CSPRNG_RLS_TEST_DATABASE_URL` are unrelated; scope-clarity `--staged` 0-file vacuity is a known advisory. No Status or AC change, no push. |
| 2026-11-27 | backend-dev | Slice 2 dev tenant-operand fallback implementation | Commit fea114a48 (full fea114a480043f01f5875ac1271d587e2af0213c; subject contains tenant-carrier; footer Refs: TKT-409; only apps/core/internal/server/auth_grpc_join_ticket.go plus new auth_grpc_join_ticket_dev_tenant_test.go). AC23 order: debug-logging commits 9388af08f and ffd5213b4 at lines 10 and 16 precede tenant-carrier fea114a48 at line 21 (10 < 21). AC24 two-operand comparison needle SHA-256 ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624 byte-identical at HEAD, pre-slice ac1b59706 and slice-1 9388af08f (cmp exit 0). AC35 PASS TestDevDefaultSlugSuppliesJoinTicketRequestOperand with DEV_FALLBACK_MINT_OK signed ticket tenant=3f2a1b4c-1111-4a2b-8c3d-000000000001 and DEV_FALLBACK_NOT_CLAIMS_DERIVED mismatched claims tenant denied; AC36 PASS TestDevFallbackNeverActiveInProd with PROD_FALLBACK_INACTIVE absent-operand refusal byte-identical; no synthesized tenant. Seams only: tenant_interceptor.go:24-45 to db.WithTenantContext to db/rls.go:43-47; enrollment_wiring.go:72,123,134; jwt_tenant_interceptor.go:477-478 pass-through; no new env/config/ruling; joinTicketDevFallbackAllowed uses existing isProductionEnv and isProductionEnvironment discriminators. Gates: gofmt clean, go build ./... exit 0, go vet ./... exit 0, staticcheck SA1019 exit 0; 17 slice-1 and 9 join-ticket fixtures green; doc-integrity --quiet REGRESSION=0. Four foreign full-server failures and the d2e3e09c3 interleave were already recorded, disclosed and not fixed. AC16-AC22 remain unticked: named PROD/STAGING handoff (TKT-129 resolver plus TKT-277f trusted edge), not delivered by this slice. No code-review grade issued; no Status change; no push. |
| 2026-11-27 | backend-testing | Testing gate — dev fallback suites, coverage and AC bars | HEAD `71b54d58`; narrow `go test ./internal/server` with the DEV/JoinTicket/AuthLogDebug/Warn/Debug `-run` alternation and `-coverprofile=tmp/tkt409-dev.cover` exit 0, whole-package 3.1 percent (non-representative under `-run`; 60 percent floor not asserted). Touched-function coverage verbatim: `joinTicketDevFallbackAllowed` 100.0 percent and `joinTicketTenantFromMetadata` 100.0 percent (the two functions added by the DEV fallback slice), DEBUG helpers 70-100 percent, `IssueSessionTicket` 77.8 percent, `RunWithDeps` 3.4 percent. 19 of 19 named fixtures each exit 0 with literal `--- PASS:` (17 slice-1 plus `TestDevDefaultSlugSuppliesJoinTicketRequestOperand` and `TestDevFallbackNeverActiveInProd`). AC23 `10<21`, AC24, AC35, AC36 verbatim bars exit 0; AC1-AC14 and AC25-AC32 spot-check all exit 0 (AC12 `paths=9; forbidden=0` at this HEAD); 28 of 28 in-scope AC bars green. Gates: doc-integrity --quiet REGRESSION=0 (HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1) PASS; done-ac-ticked REGRESSION=0 PASS; audit-placeholder REGRESSION=0 PASS; uniqueness 0 duplicates PASS; index-order VIOLATIONS=0 PASS. Four foreign full-server failures and the d2e3e09c3 interleave remain disclosed and unfixed. AC16-AC22 and AC33-AC34 waived (spec absent), not run; AC15 design ruling not run here. No grade, no Status change, no waived box or prior row rewritten, no push. |
| 2026-11-27 | backend-qa | Static gate — dev fallback toolchain and added-line audit | gofmt -l on the 5 touched Core files (auth_grpc_join_ticket.go, auth_grpc_join_ticket_dev_tenant_test.go, debug_logging.go, debug_logging_test.go, server.go) empty (GOFMT_CLEAN); cd apps/core and go build ./... exit 0; go vet ./... exit 0; go tool staticcheck -checks SA1019 ./internal/server/... exit 0. Added-line audit of fea114a48 (only apps/core/internal/server/auth_grpc_join_ticket.go plus new auth_grpc_join_ticket_dev_tenant_test.go): consumes ONLY the existing CSPRNG_DEFAULT_APP_SLUG global interceptor seam (tenant_interceptor.go:24-45 resolves and calls db.WithTenantContext, read back by db.TenantIDFromContext at db/rls.go:43-47) and existing production discriminators (isProductionEnv at enrollment_wiring.go:81-87, isProductionEnvironment at availability_wiring.go:151-157 true for prod, production, staging); no new env name, config field, metadata key, wire field, resolver, log or secret surface (the only GetEnv name added is the pre-existing ENV, already used pre-slice at enrollment_wiring.go:84 and server.go:735); prod still refuses CSPRNG_DEFAULT_APP_SLUG at enrollment_wiring.go:123 and errAppSlugNotAllowedInProduction at :134; grpcAuthDenied byte-identical at auth_grpc.go:115 at HEAD and fea114a48; two-operand comparison needle SHA-256 ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624 identical at fea114a48, pre-slice ac1b59706 and slice-1 9388af08f; no claim-derived request operand (negative fixture DEV_FALLBACK_NOT_CLAIMS_DERIVED mismatched claims tenant denied, alongside DEV_FALLBACK_MINT_OK and PROD_FALLBACK_INACTIVE); fea114a48 touches no auth_grpc.go or debug_logging.go path, so slice-1 DEBUG and WARN behavior is unchanged. AC23 verbatim 10 less than 21 exit 0; AC24 verbatim exit 0; AC35 and AC36 capture-then-grep bars OK exit 0 with literal --- PASS lines; spot-check AC1 through AC14 and AC25 through AC32 all green (AC1 GetEnv(DEBUG) occurrences=1; AC10 982 less than 998 trigger refs=0; AC12 paths=9 forbidden=0; AC13 build and vet exit 0; AC14 REGRESSION=0 and structure and stamp gates PASS; 17 of 17 named slice-1 fixtures OK). Gates: doc-integrity --quiet REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 VERDICT PASS exit 0; done-ac-ticked REGRESSION=0 PASS; audit-placeholder REGRESSION=0 PASS; uniqueness 694 files, 0 duplicates PASS; index-order VIOLATIONS=0 PASS. Four foreign full-server failures (two missing CSPRNG_RLS_TEST_DATABASE_URL, one journey-settle, one authz call-site) and the d2e3e09c3 shared-index interleave remain disclosed and were not fixed. No grade, no Status change, no prior row or AC rewritten, no waived bar run, no push. |
| 2026-11-27 | backend-lead | **Code review (QA stage, FINAL both slices) — grade A** — commits `9388af08f` + `ffd5213b49` + `fea114a48` (all `Refs: TKT-409`) | Verdict **PASS (FINAL, both slices)**; A floor met; NOT a close (Status stays `open`, ACs untouched, waivers intact, no push). This is the final review covering slice 1 (`9388af08f`+`ffd5213b49`) and slice 2 (`fea114a48`); it supersedes the interim slice-1 grade-A row `e195b0eb8` only in scope, not by rewriting it. Preconditions held: ticket path and all 5 code paths clean under `git status --short`; all 3 impl commits carry `Refs: TKT-409` and touch only Core `internal/server` paths; reviewer independently re-ran gofmt (clean), `go build ./...`=0, `go vet ./...`=0, `go tool staticcheck -checks SA1019 ./internal/server/...`=0, 19/19 named fixtures with literal `--- PASS:` and markers `STACK_TOP_FRAME_OK`, `WARN_NO_STACK_OK`, `WARN_PROD_OK`, `DEV_FALLBACK_MINT_OK`, `DEV_FALLBACK_NOT_CLAIMS_DERIVED`, `PROD_FALLBACK_INACTIVE`, and doc-integrity `REGRESSION=0` (exit 0); AC15 ruling bar re-run GREEN (1 `TRUST-BOUNDARY-RULING-PINNED` marker plus `carrier` and `trusted-proxy` needles). **A Quality** — `authLogDebug` mirrors the `authLogWarn` pattern, nil-safe (`debug_logging.go:94`), closed allowlist `:46-55` drops call-site keys `:101` and generates its own `stack` via `zap.StackSkip("stack",1)` `:110`; `debugDecodedClaims` nil-safe on parse failure `:141-155`; slice-2 helpers `joinTicketDevFallbackAllowed` (`auth_grpc_join_ticket.go:82-87`) and `joinTicketTenantFromMetadata` (`:103-119`) follow the existing seam; no dead code; toolchain clean. **B Pragmatic** — smallest change: one helper file plus seven branch call sites plus one boot gate (slice 1), one helper plus one function plus one test file (slice 2); consumes the existing `CSPRNG_DEFAULT_APP_SLUG` → `NewTenantContextInterceptor` → `db.TenantIDFromContext` seam, adding no env, config, wire field, resolver or ruling; impl commits touch no gateway, web, ADR, schema, proto or migration path; no drive-by. **C Secure** — fail-closed defaults (nil cfg/logger, unparseable token yields no claims); prod plus `DEBUG=1` FATAL at `server.go:982-985` before `validateAvailabilityCursorForBoot:998`, so no listener, relay or consumer starts; dev fallback gated by BOTH existing discriminators (`auth_grpc_join_ticket.go:83-86`), prod/staging refuse the default slug (`enrollment_wiring.go:123,134`); two-operand comparison SHA-256 `ced3888c3c002981e074b002af01a359d065b45e39b279b399fef560713a8624` byte-identical at fea114a48, ac1b59706 and 9388af08f; negative fixture `DEV_FALLBACK_NOT_CLAIMS_DERIVED` (`auth_grpc_join_ticket_dev_tenant_test.go:79`) proves no claim-derived request operand; always-on WARN (`auth_grpc_join_ticket.go:205-213`) carries only outcome, request_id and presence booleans in dev AND prod — no claim, PII, stack or error prose; `ParseUnverified` is diagnosis-only while the decision stays `authz.ValidateClaims:147`; `grpcAuthDenied` byte-identical at `auth_grpc.go:115`; verbatim dev claims are a recorded user ruling (R20) bounded by the unchanged production FATAL gate. **D Production-grade** — two modes exercised hermetically: no-infra dev/test (observer logger, 19 fixtures, no DB/service/port/credential) and production behavior (FATAL gate via injected `debugBootFatal` AC9, strict absent-refuse AC36, WARN in prod AC27). Reasoning for not booting real-infra prod: this is a dev-logging feature whose only production behavior is fail-closed refusal, fully exercised through seams, and no slice behavior needs a live venue; hardening/deployment is out of scope. Disclosed advisories: four foreign full-server failures plus un-wired RLS DSN, and narrow `-run` coverage non-representativeness. **E Testability** — seams exist (observer logger, injected fatal recorder, `debugSetGate`, `db.WithTenantContext` fake); deterministic named fixtures with negative paths (AC26, AC29, AC32, AC36, `DEV_FALLBACK_NOT_CLAIMS_DERIVED`) and behavior assertions; the two functions added by slice 2 are at 100 percent coverage and DEBUG helpers at 70–100 percent; the 60 percent package floor is not asserted from the narrow run (disclosed). **F Goal & Scope** — all in-scope items delivered: slice 1 DEBUG tier plus verbatim decoded claims plus structured stack plus always-on redacted WARN plus prod FATAL gate, and slice 2 dev operand fallback; no stub and no contract drift; slice-1 contracts unchanged by slice 2 (`fea114a48` touches only `auth_grpc_join_ticket.go` and the new test file, with no DEBUG/WARN/comparison runtime line changed); 26 ticked plus 9 waived (AC16–AC22, AC33, AC34) with named owners TKT-129 resolver plus TKT-277f trusted edge, a void condition, and AC15 design ruling green and byte-intact — the prod carrier is explicitly deferred, not silently dropped; AC12 forbidden=0; the `d2e3e09c3` interleave swept foreign docs paths that the owner re-landed under `dc4e5f5e3` (disclosed, not an implementer code defect). Advisory: AC15 box is unticked though its design-ruling bar ran green, disclosed in the ticket as delivered-as-ruling rather than a waiver. **G Hygiene** — no deprecated API in touched paths; gofmt, build, vet and staticcheck SA1019 all exit 0 on the touched packages, independently re-run; no unattended warnings. |
| 2026-11-27 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` and `--quiet`** | exit 0 for both invocations (verbose and `--quiet`); TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding, none attributed to any file; REGRESSION=0 required and met. AC boxes (26 ticked / 10 unticked), AC waivers, decision rows and Status `open` untouched; this gate adds no code-review grade and makes no push. |
| 2026-11-27 | backend-lead | Close verdict + commits: full SHAs cited in Result cell | **PASS — grade A** (FINAL review `8222b770fa870c1e73501d7edc6f31923e444c41`, interim `e195b0eb84a13d10f9d470745936866fff61d9a6`); testing `7981788382f4d488de44bc7db7f762e5a401cf87` (slice 1) + `2a2b85d7016aa3e1a1d71c91665c4faab56fb90b` (dev fallback); static `53e62b4313e093a5f5c66b51e95eff6a5203b2c2` (slice 1) + `a6960f1f06d6ecc1f60291219d7511f02a0918a2` (dev fallback); final doc-integrity `50bd66439e6ba3fac180fda8031cc6dbd925c74c` exit 0 REGRESSION=0; implementation `9388af08f7fda5300a04cc317a1d8c8f933471df` + `ffd5213b49d53cf9aa8cbe731bc72dea31d145ac` + `fea114a480043f01f5875ac1271d587e2af0213c`; ticket evidence/waivers `08e4a47744b2d680f5f99f55045aa93a2c2669d1`, `ac1b597069d92eca0b488ad21e7bfd1d774495e5`, `16c1f440ac28354b3b8f88da74f361511aff4003`, `045d40f15a2c62f47be149cfb6e7d0118b2debfe`, `71b54d580a9bd41dba1f4a3b246ff1dc817530c8`; cut/amendments/promotion `c08504ac85147466083f4ae375441adc105c1b06`, `24d6a92c830763241911d7d5e86a778a57240231`, `7b9ed72290feb6aed0168ac0d0ca217bae9041f8`, `54dfc427f45462d437372c7ce33da6f10901ba3f`, `0c6e8a8141caaf385f8d80dfb076bd012d751303`, `d2e3e09c3ec1252b46dcedb2c2326eb172cf4d17`; session records `121d9e24570740deccb6de1e0f4b9ac69934fea7`, `c962fe4939fa1fdfc74840b502b53ed519be76e0`, `0bd0da9e852bcbe8812e61c8abef297ac8df4975`, `29241010ce1b3fbaffaef97aff9182f6d12c5202`, `499adb327e89e9eaac07ea323295a59278f6b5e7`. Gates: 19/19 named fixtures `--- PASS:`, 28/28 in-scope AC bars exit 0, go build/vet/staticcheck clean, doc-integrity REGRESSION=0. Outcome: Core DEBUG tier with raw decoded claims plus structured stack plus always-on redacted WARN plus prod FATAL boot gate; dev request-tenant operand via the existing `CSPRNG_DEFAULT_APP_SLUG` interceptor seam; prod strict absent-refuse byte-identical. Close-gate edits recorded here: AC15 box ticked because its trust-boundary ruling bar ran GREEN (marker count 1) and the FINAL review confirms it delivered as a design ruling; inline `WAIVED` token plus named owner `TKT-129/TKT-277f` added to each of AC16–AC22, AC33, AC34 without ticking them, so `gate-done-ac-ticked.mjs` exits 0 REGRESSION=0 after the edits. Residuals: 9 waived prod/staging carrier ACs handed off to TKT-129 resolver and TKT-277f trusted edge with a void condition (void if prod join-ticket is expected to work without them); four foreign full-server failures with un-wired `CSPRNG_RLS_TEST_DATABASE_URL` plus journey-settle and authz call-site tests; narrow `-run` whole-package coverage non-representative (2.4 percent and 3.1 percent, 60 percent floor not asserted); scope-clarity `--staged` scanned 0 files (vacuous); `d2e3e09c3` shared-index interleave re-landed by its owner under `dc4e5f5e3e42b6a3657b4af82269f512df206fdd`; R6/R8-style limitations from adjacent tickets not in this scope. Status to done; README row mirrored; no push. The five unfilled TEMPLATE placeholder rows in `## Audit` were removed at close to satisfy the fail-closed TKT-264 `gate-audit-placeholder.mjs`; every real audit row stayed byte-intact. |

## Files touched (TKT-409)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/core/internal/server/debug_logging.go | 2026-11-27 | `9388af08f` (new DEBUG tier), `ffd5213b49` (stack field) |
| apps/core/internal/server/debug_logging_test.go | 2026-11-27 | `9388af08f` (15 fixtures), `ffd5213b49` (stack + WARN fixtures) |
| apps/core/internal/server/auth_grpc_join_ticket.go | 2026-11-27 | `9388af08f` (DEBUG records + redacted WARN), `fea114a48` (dev tenant operand fallback) |
| apps/core/internal/server/server.go | 2026-11-27 | `9388af08f` (prod FATAL boot gate) |
| apps/core/internal/server/auth_grpc_join_ticket_dev_tenant_test.go | 2026-11-27 | `fea114a48` (new dev fallback fixtures) |
| docs/tickets/TKT-409-core-debug-cause-logging.md | 2026-11-27 | `f5a8f9d8f` (audit table repair), `92e11605e` (Files touched SHAs); `c8589bb5c` (close); earlier cut/amendment/testing/static/review SHAs cited in the Audit rows above |
| docs/tickets/README.md | 2026-11-27 | `c8589bb5c` (close mirror `open → done`); `0c6e8a814` (promotion mirror `draft → open`) |

## Risks / open questions

- **Boot-gate seam is a cut-time pin.** `initLogger` (`server.go:450-461`) and `RunWithDeps` (`:963-971`) read `DEBUG` through `os.Getenv` directly, not `cfg.Debug`. Pre-flight must verify by bytes that no production path reaches serving with `cfg.Debug == true` without the new gate, and confirm the insertion point between `:972` and `:984` at review HEAD. If the seam cannot be used without touching a foreign production gate, stop and record the conflict (see `## Prerequisites`).
- **Carrier trust boundary is unresolved at cut.** AC15 is a hard pre-flight gate; the architect must rule which carrier overwrites the browser-supplied slug and how, before slice 2 starts. No carrier shape is chosen in this ticket.
- **TKT-129 dependency.** TKT-129 is still `in-progress` with unchecked ACs and owns the resolver; slice 2 records a handoff, not a fix. If its seam is unavailable, the lane stops and records the missing path (no synthesized tenant).
- **Foreign untracked file.** `apps/gateway/src/tenant-context.middleware.ts` is untracked while `main.ts:10` imports it and `:96` constructs it; a clean HEAD gateway build fails. Its owner lane must land it before slice 2; this ticket never stages it.
- **Disclosed residual, out of scope:** `apps/web/src/app/api/rtc/join-ticket/route.ts:138` contains an uncommitted `console.log('token:', token)` that writes the raw session bearer to server logs. It does not cause the 401 and is owned by a different narrow security fix; this ticket does not edit the BFF.
- **Test roster.** No implementer, testing, QA, or closer has run yet; all are `(pending)` in the lifecycle field and every AC box is unticked at cut.
- **Risk (by addition, 2026-11-27; AC15 ruling) — edge-proxy deployment prerequisite (C1).** The pinned `x-tenant-slug` carrier depends on a trusted reverse proxy in front of `apps/web` that UNCONDITIONALLY strips and sets `x-forwarded-host`; Next.js otherwise does `??=` from the caller's `host` (`node_modules/next/dist/server/base-server.js:554`). If an environment serves `apps/web` without that edge, a browser-supplied host is spoofable, so the mint path must fail closed (no `x-tenant-id`, unchanged generic 401, no synthesis/cache/default). This is a deployment prerequisite, not a code defect: the C1 negative fixture (AC33) proves the dev/absent-edge path never turns a browser-supplied `x-forwarded-host` into tenant material. By addition, this supersedes the earlier "Carrier trust boundary is unresolved at cut" risk above — that row stays byte-identical and is resolved by the dated ruling row in `## Decision log`; the deployment prerequisite it did not name remains binding here (C1–C2c in `## Security conditions`). No new log or secret surface; TKT-129 still owns the resolver, and its untracked middleware file is never staged here.
