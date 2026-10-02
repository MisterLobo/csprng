# MVP → v1 Roadmap

Last updated: 2026-10-02 — rebased from 2026-10-02 verified ticket states (user targets MVP release; "proceed" 2026-10-02). Design-only spec; no status granted, no acceptance gate.

## Definitions

**MVP** — smallest end-to-end working flow: a B2 tenant admin onboards a tenant (first admin via B1 provisioning/sales invite per ADR-025 §1; wizard → provisioned infra), a provider joins via invite, a client signs up and books a live 1-1 session, and the session actually connects. No nice-to-haves. If it can't do that loop, it's not viable.

**v1** — first real release: full auth (OPAQUE + passkeys), complete booking + discovery, live RTC sessions, search pipeline, audit trail, payments settlement, all four crypto layers operational, multi-tenancy fully enforced. What you'd put in front of a paying B2 tenant.

Both apply to the white-labeled multi-tenant B2B2C platform described in [overview.md](./overview.md) — B1 operates the platform, each B2 tenant owns its marketplace instance, C-side providers and consumers transact live 1-1 sessions (per ADR-025 §1).

---

## Current state (as of 2026-10-02 rebase)

### Done and available

| Area                  | What's landed                                                                                                                    | Ticket                                      |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| Infra                 | k3d cluster with Postgres, Temporal, OpenBao, Valkey, NATS, SeaweedFS, pgAdmin; Helm-free Kustomize; setup-local wrapper         | TKT-014, TKT-038, TKT-039                   |
| Core layout           | cmd/core, cmd/migrate, cmd/admin split; Air live-reload; Delve debugger                                                          | TKT-018, TKT-019, TKT-020                   |
| Crypto L2             | Tenant Root Key lifecycle (generate/rotate/destroy), KEK derivation, DEK wrap/unwrap, offboard ceremony, Vault policy per tenant | TKT-124                                     |
| Auth                  | Full OPAQUE layer end-to-end: Core JWT mint/validate/revoke, Signal PAKE server, Gateway proxy, Web WASM client                  | TKT-070                                     |
| Auth UX               | Login/register page mockups, two-phase CTA model                                                                                 | TKT-045, TKT-046                            |
| Onboarding UX         | Tenant/Provider/Client journey mockups, admin/ops onboarding mockups                                                             | TKT-044, TKT-092                            |
| Provisioning          | CLI `provision-slug`: Temporal namespace, Postgres schema, OpenBao path, Valkey prefix, subdomain row                            | TKT-048                                     |
| Architecture          | Hexagonal rollout, graceful shutdown, onion/clean evaluation, design patterns doc                                                | TKT-053, TKT-054, TKT-075, TKT-076          |
| Runtime scaffold      | Signal Loco boilerplate, AI HTTP+gRPC, Ops HTTP+gRPC, shared proto contracts, gateway HTTP+gRPC                                  | TKT-057, TKT-058, TKT-059, TKT-060, TKT-061 |
| Auth design           | OPAQUE-first, passkeys-next, JWT profile, Keycloak migration path (P0/P1/P2)                                                     | TKT-009, ADR-017                            |
| Crypto design         | Four-layer model, non-unwrap rule, key-ID convention, blind-index discipline                                                     | ADR-001, crypto-layers.md                   |
| Email                 | Noop sender behind interface                                                                                                     | TKT-099                                     |
| Front door            | Main entrypoint mockups + plain-language copy                                                                                    | TKT-096, TKT-097                            |
| Core↔OpenBao TLS      | Core dials OpenBao over HTTPS with dev-CA trust; full mount succeeds with token (done 09-14, 5/5 ACs)                           | TKT-089 (`TKT-089-openbao-https.md:5`)       |
| Tenant tables         | Provisioned tenant schemas contain tables; `EnsureTenantSchema` wired (done 09-14, 6/6 ACs)                                       | TKT-090 (`TKT-090-tenant-tables.md:5`)      |
| Rate-limit thresholds | Threshold values ratified and closed (v1 context only, not an MVP leg)                                                          | TKT-205 (`TKT-205-rate-limit-threshold-decision.md:5`) |

### In progress (active blockers)

These are not optional — they block the critical path or are required for security correctness.

| Ticket  | What                                                                                                             | Why it blocks                                                                                   |
| ------- | ---------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| TKT-041 | TLS on all infra services (Postgres, NATS, Valkey, OpenBao) — 0/6 ACs (`TKT-041-tls-infra.md:54-59`)              | Prod-readiness + security boundary; dev infra currently plaintext                               |
| TKT-052 | RBAC + RLS implementation — 4/7 baseline exists (`TKT-052-rbac-rls-implementation.md:89,91,93,95`)                | Tenant journey needs JWT-claims middleware + membership derivation; TKT-049 blocked on the hook |
| TKT-072 | OpenBao init-once — persistent raft + init/unseal ceremony — 0/6, all live-behavioral (`TKT-072-openbao-init-once.md:108-113`) | Dev/prod OpenBao stability (`TKT-072-openbao-init-once.md:5`) |
| TKT-084 | Bun adapter for journey stores — skeleton landed, one-line injection missing (`TKT-084-bun-adapter.md:38-40`)     | Durable store replaces memstore; needed for provider/client journeys that outlive a process     |
| TKT-087 | Temporal namespace-setup stall — 4/5, e2e past namespace pending (`TKT-087-temporal-namespace-stall.md:78-82`)    | Tenant provisioning flow hits this; namespaces not reliably created                             |
| TKT-088 | Journey continuation (fresh credential, same user)                                                               | Required for seamless re-login across sessions                                                  |
| TKT-127 | PII-at-rest data model restructure (Phase 1: architecture)                                                       | L2 envelope schema changes; blocks L1/L2 implementation                                         |
| TKT-129 | RLS enforcement on global tables                                                                                 | Security boundary; blocks trust in multi-tenant isolation                                       |
| TKT-133 | Signal readonly OpenBao access via openbao crate                                                                 | Signal needs Vault reads for assertion-key fetch (TKT-138)                                      |
| TKT-135 | OPAQUE enrollment regression — signup no longer completes — 4/5, one user-run repro pending (`TKT-135-opaque-enrollment-regression.md:48-52`) | Auth flow broken; must be fixed before any journey can register |
| TKT-138 | Core-owned Transit assertion key; Signal fetches on demand                                                       | Held open on live E2E; key_size fix landed, live proof pending                                  |

### Not started / draft (next up)

| Ticket         | What                                                                                                                                 | Priority                                              |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------- |
| TKT-049        | Tenant journey: 4-step wizard + provisioning wiring — status `open`, 0/9 contracts-only (`TKT-049-tenant-journey-impl.md:5,85-93`)     | **MVP #1** — first in Tenant→Provider→Client sequence |
| TKT-050        | Provider journey: invite accept + profile + availability — status `draft` (`TKT-050-provider-journey-impl.md:5`)                       | MVP #2 — blocked by TKT-049 team invites              |
| TKT-188        | Booking CRUD endpoints + Temporal saga: Phase-0 rows-and-flows behind TKT-051's booking ACs — status `draft` (`TKT-188-booking-crud-saga.md:5,18`); gated on TKT-153 in-progress unmerged (`TKT-188-booking-crud-saga.md:8`, `TKT-153-query-hardening-build.md:5`) | MVP #2.5 — sits between TKT-050 and TKT-051 legs |
| TKT-051        | Client journey: signup + discovery + first booking — status `draft` (`TKT-051-client-journey-impl.md:5`); booking ACs depend on TKT-188 Phase-0 (`TKT-188-booking-crud-saga.md:18`) | MVP #3 — blocked by provider supply + TKT-188 |
| TKT-056        | SeaweedFS CrashLoop — data-dir mounts + ownership — status `in-progress`, fix committed (`TKT-056-seaweedfs-volume-permissions.md:5`); remains deferrable to v1 per MVP exclusions | Deferrable to v1 if blocking — see exclusions |
| TKT-071        | Tilt-down data survival — PVCs out of Tilt management                                                                                | Dev DX; PVC loss on tilt down                         |
| TKT-106 series | Full AI search pipeline (client-side filter → semantic retrieval → availability → graph enrichment → rubric ranking → observability) | v1 — large phased body, mostly draft                  |
| TKT-106a       | Client-side pipeline: on-device PII filter + intent parser + embedder (WASM)                                                         | v1 phase 1 of search                                  |
| TKT-125        | L1 Client Root Key + booking PII blinding                                                                                            | v1 crypto — blocked by TKT-127 restructure            |
| TKT-126        | Audit trail implementation                                                                                                           | v1 — blocked by TKT-127                               |
| TKT-093        | Marketplace settlement model — tenant charge + provider compensation                                                                 | v1 payments — open, docs only                         |
| TKT-050/051    | Provider/Client journeys are draft — need backend-lead + frontend-lead (`TKT-050-provider-journey-impl.md:5`, `TKT-051-client-journey-impl.md:5`) | MVP blockers                                |

---

## MVP scope

### What MVP is

A single B2 tenant can go from zero to a working session:

1. **Tenant admin signs up** (OPAQUE enrollment) and enters the 4-step org wizard:
   - T1: Org name, industry, timezone, currency, website + slug reservation
   - T2: Team invite (Provider/Admin roles) — issues invite tokens
   - T3: Billing plan selection (Free/Pro/Enterprise, stored choice only, no charge)
   - T4: Complete — triggers async provisioning → Temporal namespace + Postgres schema + OpenBao path + Valkey prefix + subdomain row; polls progress; retry on failure
2. **Provider joins** via invite link: accepts token → membership seeded → sets profile + availability
3. **Client signs up** (OPAQUE enrollment, open signup scoped by Host) and discovers providers
4. **Client books** a slot on a provider's availability
5. **Live session connects** — Rust signal runtime mediates; endpoints hold L1 E2EE keys; media + doc bodies never hit the server plaintext

### What MVP explicitly excludes

- Passkeys (P1, after OPAQUE-first is stable)
- Keycloak migration (P2, measured triggers only)
- Payments capture / PCI (plan selector stored only; Kill Bill integration is v1)
- AI search pipeline (v1)
- L1 client-side E2EE for doc bodies (MVP uses L2 for booking PII only; session media E2EE is L1 Insertable-Streams per ADR-022 D4 — decided, plaintext-relay rejected per `docs/adr/ADR-022-webrtc-sfu-signaling.md:217,310-312`; interim = test vectors + ephemeral per-session keys per `docs/adr/ADR-022-webrtc-sfu-signaling.md:232`; ratchet/KDF final primitives still open as detail, not stance)
- Audit trail (v1)
- Graph/relation enrichment (v1)
- Rubric ranking (v1)
- Multi-tenant subdomain routing with cookie isolation in production (MVP uses workspace-switcher UI approach from TKT-070 Phase 4 decision)
- Object storage / SeaweedFS attachments (if TKT-056 blocks, defer to v1 — deferral kept; TKT-056 is `in-progress` fix-committed per `TKT-056-seaweedfs-volume-permissions.md:5`)
- Admin/ops onboarding UI beyond mockups

### MVP entry criteria

- TKT-070 auth layer reads `done` (`TKT-070-OPAUTH-full-layer.md:5`) BUT register round-trip never verified live — contradiction recorded, not resolved (TKT-135 still open per `TKT-135-opaque-enrollment-regression.md:5`)
- TKT-135 OPAQUE enrollment regression fixed — 4/5, needs one user-run repro (`TKT-135-opaque-enrollment-regression.md:48-52`)
- TKT-052 RBAC+RLS baseline: JWT-claims middleware + membership derivation working — 4/7 baseline exists (`TKT-052-rbac-rls-implementation.md:89,91,93,95`) but test evidence expires under ADR-025; rewrite slated TKT-141 S6 (`TKT-141-tenant-isolated-identity.md:5`)
- TKT-041 TLS on dev infra (or documented plaintext dev exception with prod TLS path) — 0/6 (`TKT-041-tls-infra.md:54-59`); STOP: own closure proof + Tilt load pending
- TKT-089 Core↔OpenBao over TLS — SATISFIED, done 09-14 5/5 (`TKT-089-openbao-https.md:5,64-68`)
- TKT-090 tenant tables created on provisioning — SATISFIED, done 09-14 6/6 (`TKT-090-tenant-tables.md:5`)
- TKT-087 Temporal namespaces created reliably — 4/5, e2e past namespace pending (`TKT-087-temporal-namespace-stall.md:78-82`); STOP
- TKT-072 OpenBao init-once stable — 0/6, all live-behavioral (`TKT-072-openbao-init-once.md:108-113`); STOP
- TKT-049 tenant wizard complete end-to-end (T1→T4, real infra artifacts) — 0/9 contracts-only (`TKT-049-tenant-journey-impl.md:85-93`); needs bootstrap micro-slice + TKT-084 injection
- TKT-084 Bun adapter injected — skeleton landed, one-line injection missing (`TKT-084-bun-adapter.md:38-40`); restart loses rows — blocks 049 T4
- TKT-050 provider journey: invite accept + profile + availability — `draft` (`TKT-050-provider-journey-impl.md:5`), blocked downstream of TKT-049
- TKT-188 booking CRUD + saga (Phase-0 rows-and-flows behind TKT-051's booking ACs) — `draft` (`TKT-188-booking-crud-saga.md:5,18`); gated on TKT-153 in-progress unmerged (`TKT-188-booking-crud-saga.md:8`)
- TKT-051 client journey: signup + discovery + first booking — `draft` (`TKT-051-client-journey-impl.md:5`), blocked downstream of TKT-050 + TKT-188
- Live session connects (signal runtime + RTC plane) — NO implementation ticket exists (cut needed): ADR-022 `accepted` 09-25 (`docs/adr/ADR-022-webrtc-sfu-signaling.md:3`) is sufficient to build against; `proto/csprng/rtc/v1/rtc.proto` landed-but-unreconciled; `group.proto:85` import break recorded in `proto/csprng/rtc/v1/group.proto:5-11` (breaks codegen for every runtime at once); TKT-171 mirror contradiction open (`TKT-171-platform-doc-l1-reconciliation.md:5`); owner-lane backend-lead (Rust) + devops-deploy + security
- Cert-regen ⇒ pod-staleness skew watch after any `generate-certs.sh` rerun — rolling restart of TLS-serving workloads, NO cert regen (`TKT-094-valkey-health-tls.md:76-82`); idempotency fix TKT-095 done (`TKT-095-certgen-idempotent.md:5`)

---

## v1 scope

### What v1 adds on top of MVP

**Auth hardening**

- Passkeys (P1 per auth.md) — dual-credential OPAQUE + FIDO2 side by side
- Email verification + password reset flows
- Step-up auth for consent/payment actions (fresh OPAQUE or passkey assertion)
- JWT profile ratification (ADR-017 final values: lifetimes, audience, rotation windows)

**Crypto completion**

- L1 client-side E2EE for doc bodies + session artifacts (ADR-001 constructions: AEAD, ratchet, blind indexes)
- L1 Client Root Key infrastructure (TKT-125) — booking PII blinding at client level
- L2 envelope migration for all stored PII (TKT-127 Phase 2 + TKT-128)
- L3 platform key rotation cadence operationalized (SOPS/age ~90-day)
- L4 TDE: Percona pg_tde + LUKS/ZFS volumes (compliance coverage)
- Audit trail (TKT-126) — envelope operations logged with kid + scope only

**Booking + discovery**

- Full availability search engine (TKT-106c) — server-side slot matching
- Server-side semantic retrieval (TKT-106b) — pgvector ANN over provider profiles
- Client-side pipeline (TKT-106a) — on-device PII filter + intent parser + embedder (WASM)
- Graph/relation enrichment (TKT-106d) — tenant-scoped Apache AGE
- Rubric ranking composition (TKT-106e) — pure Go engine
- Observability + audit + encrypted result delivery (TKT-106f)
- E2E integration + live proof (TKT-106g)
- Search DB schema (TKT-106h) — pgvector + availability + refs

**Payments**

- Marketplace settlement model (TKT-093) — tenant charge + provider compensation
- Kill Bill integration for actual charge capture (blocked by TKT-093 design)

**Platform operations**

- Admin/ops onboarding UI (beyond mockups)
- Subdomain routing + cookie isolation in production (TKT-047/ADR-011 full implementation)
- OpenBao init-once + production deployment (TKT-072, TKT-073)
- SeaweedFS object storage for attachments/docs (TKT-056 stable)
- Tilt-down data survival (TKT-071)
- CI/CD pipeline with Nx Cloud remote caching + task distribution

**Compliance**

- Regulatory compliance research findings operationalized (TKT-0132)
- Per-vertical retention + disclosure tables feeding explicit-consent flow

---

## Critical path (ordered)

These must land in roughly this order. Items marked (existing) are already tickets; items marked (new) need a ticket created.

### MVP critical path

1. **TKT-135** (OPAQUE enrollment regression) — fixed first; nothing registers without it. 4/5, one user-run repro pending (`TKT-135-opaque-enrollment-regression.md:48-52`)
2. **TKT-052** (RBAC+RLS) — JWT-claims middleware + membership derivation; TKT-049 needs the hook. 4/7 baseline exists; evidence expires under ADR-025, rewrite slated TKT-141 S6 (`TKT-052-rbac-rls-implementation.md:89,91,93,95`, `TKT-141-tenant-isolated-identity.md:5`)
3. **TKT-089** (Core↔OpenBao TLS) + **TKT-041** (infra TLS) — crypto L2 path must work. TKT-089 SATISFIED done (`TKT-089-openbao-https.md:5`); TKT-041 remains 0/6 (`TKT-041-tls-infra.md:54-59`)
4. **TKT-090** (tenant tables on provisioning) — SATISFIED done (`TKT-090-tenant-tables.md:5`); was: `EnsureTenantSchema` wired; no tables = no bookings
5. **TKT-087** (Temporal namespace reliability) — provisioning flow depends on it. 4/5, e2e past namespace pending (`TKT-087-temporal-namespace-stall.md:78-82`)
6. **TKT-049** (tenant wizard) — first in sequence; unblocks TKT-050. 0/9 contracts-only; needs bootstrap micro-slice + TKT-084 injection (`TKT-049-tenant-journey-impl.md:85-93`, `TKT-084-bun-adapter.md:38-40`)
7. **TKT-050** (provider journey) — invite accept + profile + availability; unblocks TKT-188/TKT-051. Draft (`TKT-050-provider-journey-impl.md:5`)
8. **TKT-188** (booking CRUD + saga, Phase-0 rows-and-flows) — NEW leg between TKT-050 and TKT-051; owns the rows-and-flows behind TKT-051's booking ACs. Draft (`TKT-188-booking-crud-saga.md:5,18`); gated on TKT-153 in-progress unmerged (`TKT-188-booking-crud-saga.md:8`)
9. **TKT-051** (client journey) — signup + discovery + first booking. Draft (`TKT-051-client-journey-impl.md:5`)
10. **Live session connect** (new ticket to cut) — mediasoup SFU + coturn + WS signaling. Architecture accepted in ADR-022 (`docs/adr/ADR-022-webrtc-sfu-signaling.md:3`); proto landed in `proto/csprng/rtc/v1/rtc.proto` but unreconciled (`proto/csprng/rtc/v1/group.proto:5-11`, TKT-171 open per `TKT-171-platform-doc-l1-reconciliation.md:5`). Owner-lane: backend-lead (Rust) + devops-deploy + security. Contents: SFU worker/Router/`WebRtcTransport` lifecycle, socket.io signaling transport, coturn credential mint, interim test-vector + ephemeral-key enforcement, `buf` CI gate + proto reconciliation.
11. **TKT-084** (Bun adapter) — durable journey stores; may parallelize with above. Skeleton landed, one-line injection missing (`TKT-084-bun-adapter.md:38-40`)

### v1 critical path (after MVP green)

1. **TKT-127 + TKT-128** (PII-at-rest restructure) — blocks L1/L2/L3 completion
2. **TKT-125** (L1 CRK + booking PII blinding) — after TKT-127
3. **TKT-126** (audit trail) — after TKT-127
4. **TKT-106a** (client-side pipeline WASM) — v1 search phase 1
5. **TKT-106b** (server semantic retrieval pgvector) — v1 search phase 2
6. **TKT-106c** (availability search engine) — v1 search phase 3
7. **TKT-093** (settlement model) — blocks payments
8. **Passkeys + email verification + step-up** — auth.md P1 items
9. **ADR-001 constructions** — AEAD, ratchet, blind-index final picks (needed for L1 E2EE)

---

## Open decisions that affect scope

These are undecided and need resolution before the relevant phase can close. Record each decision in the ticket that owns it.

| Decision                                                                                      | Owner                              | Why it matters                                                                                                                   |
| --------------------------------------------------------------------------------------------- | ---------------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| ADR-001: AEAD + group-ratchet constructions for L1 E2EE                                       | architect (ADR review)             | Locks L1 doc-body + session-media crypto; blocks TKT-125                                                                         |
| ADR-001: blind-index construction (deterministic tokens vs keyed hashes)                      | architect (ADR review)             | Blocks TKT-125 booking PII blinding + search blind indexes                                                                       |
| ADR-017: final JWT profile values (lifetimes, audience, rotation windows) — review expiry 2026-10-12 (`docs/adr/ADR-017-auth-constructions.md:7-8`) | ADR-017 review | Interim 1h TTL is a spike-interim test vector; ratifies the auth backbone — verify values before expiry, flag past-due after |
| ADR-017: OPAQUE envelope format + KDF/AEAD params                                             | ADR-017 review                     | Locks Signal PAKE server params; currently spike-interim                                                                         |
| TKT-049: completion-trigger mechanism (Temporal workflow vs service call)                     | backend-lead                       | Already decided (Temporal `TenantProvisioning` workflow) — recorded in TKT-049 decision log; needs implementation                |
| TKT-049: first-tenant bootstrap authorization (registration-session token)                    | backend-lead                       | Already picked (limited registration-session token) — recorded in TKT-070 decision log at 2026-09-12; needs implementation slice |
| TKT-051: open consumer signup abuse controls (rate limits, email verification, booking holds) | backend-lead + backend-qa          | Product policy, not security proof; fraud controls needed before open signup is safe                                             |
| TKT-093: settlement model shape (tenant charge + provider compensation)                       | backend-lead + research            | Blocks payments; currently open docs-only                                                                                        |
| ADR-022: SFU + signaling architecture (mediasoup-rust + coturn + socket.io)                   | — (resolved)                       | RESOLVED — accepted 2026-09-25 (`docs/adr/ADR-022-webrtc-sfu-signaling.md:3`); implementation may start on acceptance. Remaining downstream: proto reconciliation + `buf` CI gate (`proto/csprng/rtc/v1/group.proto:5-11`) and TKT-171 mirror consistency (`TKT-171-platform-doc-l1-reconciliation.md:5`) |
| TKT-106i: benchmark spike results (embedding similarity intent accuracy + 5s threshold)       | research                           | Gates search pipeline acceptance; currently open                                                                                 |
| SeaweedFS: CrashLoop fix (TKT-056) — data-dir mounts + ownership                              | devops-deploy                      | Fix committed, `in-progress` (`TKT-056-seaweedfs-volume-permissions.md:5`); deferrable to v1 per exclusions                       |
| OpenBao: init-once ceremony (TKT-072) — persistent raft                                       | devops-deploy                      | Dev/prod OpenBao stability; `in-progress`, 0/6 all live-behavioral (`TKT-072-openbao-init-once.md:5,108-113`)                     |
| HUMAN Q: bookings posture — plaintext Phase-0 (TKT-188 title, `TKT-188-booking-crud-saga.md:1`) vs L2-only (MVP exclusions) | user + security | Do NOT downgrade L2-only without explicit user + security acceptance |
| HUMAN Q: venues / TLS-exception acceptances (documented plaintext dev exception with prod TLS path) | user | Entry-criteria exception path needs a named acceptance or it stays a STOP |
| HUMAN Q: gate-(iv) carve acceptance                                                           | user                               | Flagged 2026-10-02; needs explicit acceptance before the carve is relied on                                                     |

---

## What's ready to start now

### Immediate (next agent slot)

- **TKT-049** — tenant journey implementation. Backend-lead owns; frontend-lead builds T1–T4 pages. Contract frozen in decision log (2026-09-12). `.proto` source landed; Go + TS stubs pending codegen. Dependencies: TKT-052 hook (`TKT-052-rbac-rls-implementation.md:5`) + TKT-087 Temporal (`TKT-087-temporal-namespace-stall.md:5`); TKT-089 TLS + TKT-090 tables SATISFIED done (`TKT-089-openbao-https.md:5`, `TKT-090-tenant-tables.md:5`). Still needs bootstrap micro-slice + TKT-084 injection (`TKT-084-bun-adapter.md:38-40`).
- **TKT-135** — OPAQUE enrollment regression. Backend + frontend; investigate why signup no longer completes. Depends on TKT-070 Phase 2 Signal OPAQUE server. 4/5 — needs one user-run repro (`TKT-135-opaque-enrollment-regression.md:48-52`).

### Short queue (after TKT-049 starts)

- **TKT-050** — provider journey. Backend-lead + frontend-lead. Consumes TKT-049 invite tokens. Draft (`TKT-050-provider-journey-impl.md:5`).
- **TKT-188** — booking CRUD + saga (Phase-0 rows-and-flows). Draft (`TKT-188-booking-crud-saga.md:5`); gated on TKT-153 in-progress unmerged (`TKT-188-booking-crud-saga.md:8`). Sits between TKT-050 and TKT-051.
- **TKT-051** — client journey. Backend-lead + frontend-lead. Consumes TKT-050 provider supply + TKT-188 Phase-0. Draft (`TKT-051-client-journey-impl.md:5`).
- **Session-connect implementation ticket** (to cut) — owner-lane backend-lead (Rust) + devops-deploy + security. Buildable against accepted ADR-022 (`docs/adr/ADR-022-webrtc-sfu-signaling.md:3`); carries proto reconciliation (`proto/csprng/rtc/v1/group.proto:5-11`) + TKT-171 mirror (`TKT-171-platform-doc-l1-reconciliation.md:5`).
- **TKT-056** — SeaweedFS CrashLoop fix. Devops-deploy. `in-progress` fix-committed (`TKT-056-seaweedfs-volume-permissions.md:5`); deferrable to v1.
- **TKT-084** — Bun adapter for journey stores. Backend-dev. Can parallelize with journeys. One-line injection missing (`TKT-084-bun-adapter.md:38-40`).

### Medium queue (v1 prep)

- **TKT-127** — PII-at-rest restructure Phase 1 (architecture). Backend-lead + security. Blocks TKT-128, TKT-125, TKT-126.
- **TKT-106 series** — search pipeline. Phased; start with TKT-106h (DB schema) + TKT-106b (server semantic retrieval) as earliest v1 items.
- **TKT-093** — settlement model. Research-doc + backend-lead. Docs first, then implementation.

---

## Gate checks per repo rules

For every code-change ticket before marking `done`:

1. **Testing agent** runs `go test ./... -coverprofile=coverage.out` (backend) or equivalent per runtime
2. **QA agent** runs `go vet ./...` (backend) or equivalent per runtime
3. **Coverage gate:** ≥60% for `internal/` packages; cmd packages exempt (require integration tests)
4. No QA = not done. Status flow: `draft → open → in-progress → qa → done/closed`

---

## Session log convention

When a work session ends, write to `docs/sessions/YYYY-MM-DD.md`. All sessions within the same day append to the same file. Include: tickets touched, decisions made (with reasoning), verification evidence, open follow-ups. Use exact file write timestamp from `stat`, not estimate.
