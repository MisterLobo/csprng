# Ticket: Booking config authZ

- **Type:** feature
- **Tags:** backend, security, design
- **Status:** done (supervisor close-out 2026-09-23: 4/4 ACs checked with evidence, commit `67aa0ca`; enforcement tracked in TKT-152)
- **Responsible agent:** backend-auth
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **Depends on:** TKT-142 (availability schema shape)
- **Build:** TKT-152-config-authz-enforcement (enforcement + negative tests)

## Goal

All booking configuration writes (org policies, provider settings, overrides) are gated by an
explicit writer matrix, the override `reason` field has a defined reader set and encoding, and
settings updates are protected against mass assignment — with negative tests proving it.

## Background / context

ADR-007 lets org admins and providers mutate booking config (§2.4 timeouts, §5.3 refund flags,
§8.5 policy JSONB, availability overrides) but defines no authZ: who may write what, who may read
the provider-private `reason` field (§1.3: "not exposed to consumers" — stated, unenforced), and
no guard against clients setting privileged keys through settings JSONB. Related: ADR-004 (roles),
ADR-007 A3 (transition authZ pattern to mirror).

## Scope

- In scope:
  - Writer matrix: org admin vs provider vs platform for each config surface (timeouts, refund flags, policy JSONB, blocks, overrides, settings).
  - `reason` reader set + encoding rule (who may read; stored/returned encoding; never to consumers).
  - Mass-assignment allowlist per settings object (writable keys enumerated; unknown keys rejected) (specified here; enforced in TKT-152).
  - Negative-test requirements: cross-role write, consumer read of `reason`, privileged-key injection (tests in TKT-152).
- Out of scope / non-goals:
  - Policy _values_ (TKT-103) and transition authZ itself (ADR-007 A3, enforced in engine work).

## Plan

1. Enumerate config surfaces from ADR-007 §§1, 2.4, 5.3, 7, 8.5; draft the writer matrix against ADR-004 roles.
2. Define the `reason` reader set + encoding; add response-shape tests proving consumer exclusion.
3. Specify per-object mass-assignment allowlists on settings/policy writes — enforcement in TKT-152.
4. Specify negative tests for all three classes (role, reader, injection) — tests in TKT-152.

## Design — writer matrix, readers, allowlists, negative-test requirements

Normative-shape basis (TKT-142): `availability_blocks` / `availability_overrides` carry NO
`org_id` column — org scope resolves by joining `providers.org_id` (TKT-142 decision (b));
booking knobs live in typed `provider_settings` / `org_booking_policies`, `org_settings` KV is
untyped-overflow only with a forbidden-duplicate rule (TKT-142 decision (c), R6). Policy key
vocabulary may be referenced here; policy VALUES are TKT-103-owned (TKT-142 decision (f)).

Role vocabulary (ADR-004): `platform:admin` (cross-tenant support/debug), `org:admin` (own
tenant org users + settings), `provider` (own bookings/sessions/earnings), `consumer` (own
bookings/preferences/history). Tenant-match rule on every cell: gateway extracts `kid` from
the OIDC token and validates role claims; G sets `search_path = 'tenant_{kid}'` at transaction
start so all reads/writes land inside the tenant schema (schema IS the boundary — no
cross-tenant data possible). Mirrors ADR-007 A3 transition pattern: caller == owning party of
the action + role permits it + tenant scope matches; `provider_id` / `org_id` targets are
server-derived from the authenticated caller (path + membership join), never client-supplied.
Denied writes emit denial audits (emitter matrix owned by TKT-143, signing via TKT-126).

### 1. Writer matrix (rows = config surfaces from ADR-007 §§1, 2.4, 5.3, 7, 8.5)

Legend: ALLOW / DENY. Every cell cites the ADR-004 role + tenant-match rule.
Break-glass: NONE for booking config writes in Phase 0 (ADR-004 defers the break-glass /
dual-control pattern — no procedure exists to cite, so deny-by-default holds even for
`platform:admin` inside tenant schemas; platform support/debug is read-only, audit-logged).

| #   | Config surface (source)                                                                                                                                                                                                                                                               | org:admin (own org, same `kid`)                                                                                                                                                                 | provider-own (`provider_id` == caller, same `kid`)                                                                                                                                                  | provider-other (different `provider_id`)                                                                        | consumer                                                                                | platform:admin                                                                                                                                                                                                                                                                                                     |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| S1  | Booking timeouts: `booking_pending_timeout_minutes`, `confirmation_timeout_hours` (ADR-007 §2.4:186-190; typed `provider_settings` §7:628-629; value default OPEN per TKT-142 (d))                                                                                                    | ALLOW — ADR-004 `org:admin` manages own settings; tenant scope = token `kid` schema + `providers.org_id` join                                                                                   | ALLOW-within-org-policy — ADR-004 `provider` manages own bookings; tenant scope = same `kid` + own `provider_id`; VALUE strictness (stricter-not-looser) is TKT-103-enforced, writability only here | DENY (403 + denial audit) — ADR-004 `provider` role permits own bookings only; caller != owning party (A3 rule) | DENY (403 + denial audit) — ADR-004 `consumer` accesses own bookings only, never config | DENY on tenant rows (403 + denial audit) — ADR-004 `platform:admin` cross-tenant is support/debug read-only; no break-glass procedure exists (ADR-004 Deferred). Platform-wide default key (`platform.no_show_grace_minutes`, `public.platform_config`) is the ONLY platform-writable knob, outside tenant schemas |
| S2  | Refund flags: `consumer_cancel_refund_48h`, `consumer_cancel_refund_24h`, `consumer_cancel_no_refund_under_24h` (ADR-007 §5.3:531-536; typed `org_booking_policies` §7:638-640)                                                                                                       | ALLOW (own `org_id`, same `kid`) — ADR-004 `org:admin`; stricter-not-looser VALUE rule is TKT-103-owned, cited not enforced here                                                                | DENY (403 + denial audit) — ADR-004 `provider` has no policy-write grant; refund tiers are org policy, not provider preference                                                                      | DENY (403 + denial audit) — same as provider-own, plus caller != owning party                                   | DENY (403 + denial audit) — ADR-004 `consumer`, never config                            | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |
| S3  | Policy JSONB / extended keys: `no_show_grace_minutes`, `min_booking_notice_minutes`, `max_advance_book_days`, `industry`, `reminder_tiers` (ADR-007 §8.5:742-751; storage home = typed `org_booking_policies` R4; `service_slot_durations` JSONB on `provider_settings` §8.3:715-719) | ALLOW on org keys (own `org_id`, same `kid`) — ADR-004 `org:admin`; VALUES owned by TKT-103, key vocabulary only here                                                                           | ALLOW on OWN `service_slot_durations` only (same `kid` + own `provider_id`) — ADR-004 `provider`; DENY on all org-level keys (403 + denial audit)                                                   | DENY (403 + denial audit) — caller != owning party                                                              | DENY (403 + denial audit) — ADR-004 `consumer`                                          | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |
| S4  | `availability_blocks` weekly pattern (ADR-007 §1.1:30-43; normative §7:593-606; R1; NO `org_id` per TKT-142 (b))                                                                                                                                                                      | ALLOW for any provider in own org — ADR-004 `org:admin`; tenant scope = same `kid` schema; org scope = `providers.org_id` join (target `provider_id` from path, membership-checked, never body) | ALLOW own rows only — ADR-004 `provider`; tenant scope = same `kid`; ownership = `provider_id` == caller (server-derived)                                                                           | DENY (403 + denial audit) — caller != owning party (A3)                                                         | DENY (403 + denial audit) — ADR-004 `consumer`                                          | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |
| S5  | `availability_overrides` ad-hoc incl. `reason` (ADR-007 §1.3:80-93; normative §7:609-620; R2; NO `org_id`; `reason` write allowed here, READ per §2 below)                                                                                                                            | ALLOW for any provider in own org (incl. `reason` write) — ADR-004 `org:admin`; same scoping as S4                                                                                              | ALLOW own rows only (incl. own `reason` write ≤500 chars) — ADR-004 `provider`; same ownership rule as S4                                                                                           | DENY (403 + denial audit) — caller != owning party                                                              | DENY (403 + denial audit) — ADR-004 `consumer`                                          | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |
| S6  | `provider_settings` slot/timezone knobs: `slot_duration_minutes`, `timezone` (+ S1/S3 provider-owned keys) (ADR-007 §7:625-633; §8.2 vocabulary)                                                                                                                                      | ALLOW for providers in own org — ADR-004 `org:admin`; same scoping as S4                                                                                                                        | ALLOW own row only — ADR-004 `provider`; ownership = `provider_id` == caller                                                                                                                        | DENY (403 + denial audit) — caller != owning party                                                              | DENY (403 + denial audit) — ADR-004 `consumer`                                          | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |
| S7  | `org_settings` KV overflow — untyped future keys ONLY (TKT-142 (c)/R6; forbidden-duplicate rule: no key may shadow a typed S1–S3/S6 column)                                                                                                                                           | ALLOW non-shadowing keys (own `org_id`, same `kid`) — ADR-004 `org:admin`                                                                                                                       | DENY (403 + denial audit) — ADR-004 `provider` has no org-KV grant                                                                                                                                  | DENY (403 + denial audit)                                                                                       | DENY (403 + denial audit)                                                               | DENY on tenant rows (same rationale as S1)                                                                                                                                                                                                                                                                         |

Cross-tenant rule (all rows): token `kid` != row schema `kid` → DENY (403 + denial audit);
schema isolation makes the row unreachable, the 403 is the API-layer mirror (ADR-004
schema-per-tenant). Unauthenticated → 401, no audit beyond rate-limit log.

### 2. `reason` reader set + stored/returned encoding rule

- Reader set (ALLOW): owning provider (`provider_id` == caller, same `kid` — ADR-004
  `provider`); `org:admin` of the same org (same `kid` + `providers.org_id` join — ADR-004
  `org:admin`); `platform:admin` read-only for support/debug (same `kid` scoping, audit-logged;
  cross-tenant only under a future break-glass procedure — none exists, so same-`kid` only).
- Reader set (DENY): all consumers (ADR-007 §1.3:91 "not exposed to consumers" — ADR-004
  `consumer` reads own bookings only); all provider-other callers (reason is provider-private,
  even inside the same org — sharing is an org-admin-mediated act, not a peer read);
  unauthenticated (401).
- Denied direct read → 403 + denial audit (emitter TKT-143). Denied list/feed read → the key
  is OMITTED per item (not nulled) so consumer payloads never carry the field at any depth.
- Stored encoding: `availability_overrides.reason TEXT NULL` (R2); UTF-8, NFC-normalized;
  control characters except `\n\t` stripped at write; NULL = no reason (absent), never empty-string sentinel.
- Returned encoding: JSON string with standard JSON escaping (round-trips `<script>`,
  quotes, unicode — asserted in NT-D4); privileged shapes return `"reason": string | null`;
  consumer shapes OMIT the `reason` key entirely (absence provable by key scan, not by null check).
- Max-length rule: 500 Unicode scalar values. Exceeding write → 422 + denial audit.
  (Rationale in decision row (c); enforcement in TKT-152.)
- Response-shape fixtures (TKT-152 must carry both, consumer fixture scanned for the
  substring `"reason"` at any depth — zero hits required):
  - `consumer_availability_feed.json` — slot/override-derived entries with NO `reason` key.
  - `privileged_override_read.json` — same override WITH `"reason"` (org-admin / owner read).

### 3. Mass-assignment allowlists (rule recorded here; enforced in TKT-152)

Unknown-key rule: any body key outside the per-object writable list → 422 + denial audit;
the write is rejected atomically (no partial apply). Readonly/server-derived keys supplied in
the body (`id`, `provider_id`, `org_id` phantom, `created_at`, `updated_at`, `kid`/tenant,
role claims, payment/stripe keys, approval/bookable flags) are treated as unknown keys (422),
never silently dropped — silent-drop would hide injection probes. `provider_id` / `org_id`
targets come from auth + path + membership join (A3 server-derived rule), never the body.

- `availability_blocks` writable: `day_of_week`, `start_local`, `end_local`, `timezone`,
  `buffer_minutes`, `is_active`. Readonly: `id`, `provider_id`, `created_at`, `updated_at`.
  Phantom: `org_id` (no column per TKT-142 (b) — any body `org_id` → 422 + audit).
- `availability_overrides` writable: `start_date`, `end_date`, `start_local`, `end_local`,
  `timezone`, `is_blocking`, `reason` (≤500 chars, §2 encoding). Readonly + phantom: same as blocks.
- `provider_settings` writable: `slot_duration_minutes`, `booking_pending_timeout_minutes`,
  `confirmation_timeout_hours`, `timezone`, `service_slot_durations` (object:
  `{"default": int, "<serviceKey>": int}` — keys `default` + alphanumerics/`-`/`_` ≤64 chars,
  values positive ints 5–480; VALUES range owned jointly with TKT-103, shape enforced here).
- `org_booking_policies` writable (keys only — VALUES TKT-103-owned):
  `consumer_cancel_refund_48h`, `consumer_cancel_refund_24h`,
  `consumer_cancel_no_refund_under_24h`, `no_show_grace_minutes`,
  `min_booking_notice_minutes`, `max_advance_book_days`, `industry`, `reminder_tiers`.
- `org_settings` KV writable: any key NOT in the typed vocabulary above (forbidden-duplicate
  rule, TKT-142 R6); value must be valid JSON; shadowing key → 422 + denial audit.
- Never-writable anywhere (privileged-key injection list — each has a TKT-152 case):
  `id`, `provider_id` (body), `org_id` (body), `kid`/`tenant_id`/`tenant_scope`/`schema`,
  `created_at`/`updated_at`, `role`/`roles`/`is_admin`/`permissions`, `stripe_*`/`payment_*`,
  `approval*`/`bookable`/`status` (TKT-103/lifecycle-owned), `password*`/`secret*`/`token*`.

### 4. Negative-test requirements for TKT-152 (precise cases; tests live in TKT-152)

Setup convention per case: two tenants (`kid_A`, `kid_B`), org `org_A` with admin `A_admin`,
providers `P1`, `P2` (both `org_A`), consumer `C1`, `platform:admin` `PLAT`. Each case states
action → expected status + denial-audit expectation. Status codes: 401 unauthenticated,
403 role/ownership denied, 422 allowlist/validation denied (all denials emit a denial audit
per TKT-143 unless noted).

Role × ownership (writer-matrix proof):

- NT-R1 provider-other block write: `P2` PUT `P1`'s `availability_blocks/{id}` → 403 + audit.
- NT-R2 consumer override create: `C1` POST `availability_overrides` (own tenant) → 403 + audit.
- NT-R3 provider policy write: `P1` PUT `org_booking_policies/{org_A}` → 403 + audit.
- NT-R4 platform tenant write: `PLAT` PUT tenant-`kid_A` `provider_settings/{P1}` → 403 + audit
  (proves no break-glass write path).
- NT-R5 cross-tenant write: `A_admin` (kid_A token) PUT kid_B `org_booking_policies` → 403 +
  audit (tenant-match mirror).
- NT-R6 org-B admin write: admin of `org_B` PUT `org_A` policy (same `kid`, different org) →
  403 + audit (join-scoping proof).
- NT-R7 unauthenticated: no token POST `availability_blocks` → 401 (no denial audit; rate-limit log only).
- NT-R8 consumer settings write: `C1` PUT `provider_settings/{P1}` → 403 + audit.

Reader-set (reason exclusion proof):

- NT-D1 consumer feed scan: `C1` GET availability feed covering an override WITH reason →
  200, body scanned for substring `"reason"` at any depth → zero hits required (fail on hit).
- NT-D2 consumer direct override read: `C1` GET `availability_overrides/{id_with_reason}` →
  403 + audit, no reason bytes.
- NT-D3 provider-other override read: `P2` GET `P1`'s override → 403 + audit.
- NT-D4 privileged escaping round-trip: `A_admin`/`P1` GET own override with
  `reason = <script>" + unicode` → 200, `"reason"` present, JSON-parsed value equals stored
  value exactly.
- NT-D5 platform read-only: `PLAT` GET same-`kid` override → 200 WITH reason (audit-logged
  read); `PLAT` cross-`kid` GET → 403 + audit.

Injection (allowlist proof — each → 422 + denial audit, atomic reject):

- NT-M1 unknown settings key: `P1` PATCH own `provider_settings` `{"slot_duration_minutes":60,
"evil":1}` → 422 + audit, stored row unchanged (re-read proves atomicity).
- NT-M2 phantom `org_id`: `A_admin` POST block with `{"org_id":"org_A", ...}` → 422 + audit.
- NT-M3 body `provider_id` hijack: `P2` POST override with `{"provider_id":"P1", ...}` → 422 + audit.
- NT-M4 KV shadow: `A_admin` PUT `org_settings` `{"slot_duration_minutes":30}` → 422 + audit
  (forbidden-duplicate rule).
- NT-M5 overlong reason: `P1` POST override with 501-char reason → 422 + audit.
- NT-M6 role-claim injection: `C1` PATCH any settings with `{"role":"org:admin"}` → 422
  (allowlist) + audit; role unchanged.
- NT-M7 service-durations shape: `P1` PATCH `service_slot_durations` with non-int value /
  illegal key chars → 422 + audit.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                    | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                                                                                                                                                               |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft under backend-auth (not backend-lead)                                                                                                                                                                                                          | This is access-control design with negative-test proof — the auth agent's domain                                                                                                                                                                                                                                                                                                                                                                                                          | Generic backend ownership (rejected: authZ matrices need the auth review lens from the start)                                                                                                                                                                                                 |
| 2026-09-23 | (b) Writer matrix: org:admin ALLOW on own-org config, provider ALLOW own-rows-only, provider-other / consumer / platform:admin DENY on all tenant config writes; break-glass explicitly NONE                                                                | ADR-004 grants are coarse (`org:admin` manages own settings, `provider` manages own bookings, `consumer` own bookings only) so the matrix splits provider into own/other and adds the A3 owning-party + tenant-match rule per cell; TKT-142 (b) removes per-row `org_id`, forcing the `providers.org_id` join for org scoping; platform writes are DENY because ADR-004 defers break-glass with no citable procedure — least-privilege + deny-by-default over an unwritten emergency path | Finer roles (e.g. `org:booking-manager`) now (rejected: ADR-004 refinement is a recorded risk, not a Phase-0 prerequisite — matrix works on existing roles); platform break-glass ALLOW (rejected: no dual-control procedure exists to cite; read-only support/debug preserves debuggability) |
| 2026-09-23 | (c) `reason`: readers = owner provider + same-org admin + same-`kid` platform read-only; stored TEXT NULL, ≤500 chars, NFC, control-strip; privileged shapes carry `"reason": string\|null`, consumer shapes OMIT the key; fixture pair + zero-hit scan     | ADR-007 §1.3 states non-exposure but enforces nothing — omission (not null) makes exclusion provable by key scan instead of trusting clients to ignore nulls; 500 chars bounds audit/log rows while fitting vacation/handover notes; peer-provider denial keeps "provider-private" literal even inside one org                                                                                                                                                                            | Null-to-consumer with client-side hiding (rejected: leaks bytes to every consumer client, unenforceable); unbounded TEXT (rejected: multi-MB reason = log/audit bloat + DoS surface)                                                                                                          |
| 2026-09-23 | (d) Per-object allowlists with atomic 422 + denial audit on unknown keys; body-supplied `id`/`provider_id`/`org_id`-phantom/server-readonly keys treated as unknown (never silent-dropped); `org_settings` KV enforces the TKT-142 forbidden-duplicate rule | Mass assignment through JSONB/settings PATCH is the exact hole named in the ticket background — silent-drop would hide probes and partial-apply would corrupt typed rows; 422 (not 400) distinguishes schema violations from malformed syntax for the TKT-152 negative cases; the forbidden-duplicate rule stops KV shadowing from recreating the dual-write divergence TKT-142 (a) retired                                                                                               | Silent-drop unknown keys (rejected: hides injection probes, breaks NT-M atomicity proof); single global allowlist (rejected: blocks vs overrides vs settings have disjoint writable sets — one list over- or under-grants)                                                                    |

## Acceptance criteria

- [x] Writer matrix covers every config surface; each cell cites the ADR-004 role. (Evidence: §1 matrix rows S1–S7 — timeouts, refund flags, policy JSONB/extended keys, blocks, overrides, settings, KV overflow; each cell cites an ADR-004 role + the token-`kid` tenant-match / `providers.org_id` join rule; break-glass NONE recorded.)
- [x] `reason` reader set defined; consumer-facing fixtures never contain it. (Evidence: §2 reader ALLOW/DENY sets + OMIT-key (never null) encoding rule + 500-char rule; fixture pair `consumer_availability_feed.json` (no `reason` key) vs `privileged_override_read.json` (with `reason`); executable zero-hit scan is NT-D1, tracked to TKT-152.)
- [x] Mass-assignment allowlist specified; unknown-key write → 4xx + denial audit (rule recorded here). (Evidence: §3 per-object writable lists + atomic-422-on-unknown rule incl. readonly/phantom keys as unknown + forbidden-duplicate KV rule + never-writable injection list; enforcement + NT-M1–M7 proof tracked to TKT-152.)
- [x] Enforcement + negative tests (role × reader × injection) tracked in TKT-152 (no authZ code diff here). (Evidence: §4 cases NT-R1–R8 × NT-D1–D5 × NT-M1–M7 mapped to TKT-152 scope lines 21–27; design-only proof: the commit stages this ticket file ONLY — see Verification V6.)

## Verification

- V1 ADR-007 re-read: §1.1 blocks `docs/adr/ADR-007-booking-scheduling-engine.md:30-43`, §1.3 overrides + `reason` `:80-93` (`:91` non-exposure), §2.4 timeouts `:184-191`, §5.3 refund flags `:527-536`, §7 normative DDL `:587-645` (blocks `:593-606`, overrides `:609-622`, provider_settings `:625-633`, org_booking_policies `:636-644`), §8.3 service durations `:713-719`, §8.5 policy JSONB `:738-752`, A3 transition authZ `:788-793`, A5 normativity `:801-806`.
- V2 ADR-004 re-read: roles `docs/adr/ADR-004-rbac-rls.md:17-22` (`platform:admin` `:19`, `org:admin` `:20`, `provider` `:21`, `consumer` `:22`), schema-per-tenant `:24-28`, enforcement flow (`kid` extraction → `search_path`) `:82-88`, break-glass deferred `:101`.
- V3 TKT-142 re-read: decisions (b) no-`org_id` + join scoping, (c) typed-tables + KV forbidden-duplicate, (f) values→TKT-103, R1–R6 migration requirements, `docs/tickets/TKT-142-availability-schema-reconciliation.md:72-105`.
- V4 TKT-103 scope re-read: `docs/tickets/TKT-103-vertical-policy-approval.md:26-36` — policy engine/values in scope there, referenced as key vocabulary only here (no values seeded).
- V5 TKT-152 scope match: `docs/tickets/TKT-152-config-authz-enforcement.md:19-27` covers matrix + reader + allowlist enforcement with negative tests (role × reader × injection) — §4 cases map 1:1; no design duplication, handoff clean.
- V6 No authZ code diff here: the commit stages `docs/tickets/TKT-145-booking-config-authz.md`
  ONLY (`git diff --cached --name-only` must list exactly that one path). The working tree
  contains other slices' uncommitted work (left untouched, never staged); no model, migration,
  handler, ADR, other-ticket, index, or session-file change is staged in this commit.

## Risks / open questions

- ADR-004 role granularity may be coarser than the matrix needs; may push a role refinement back to ADR-004.
- Policy JSONB (§8.5) allowlist must stay in sync with TKT-103 value work — shared schema file recommended.
