# Readiness gap register — four framework lanes (2026-11-14)

> **Internal review only. Not outside counsel's position — this project does not afford outside counsel; global legal risk is owned by the user.** Every finding in this register is a recommendation under the standing waiver (`docs/architecture/waivers/2026-11-14.md`), never a certification, never an endorsement by any third party, never a claim of conformance or attestation. The register carries the waiver disclaimer at every margin: **internal-review under standing waiver; not outside counsel's position; global legal risk is owned by the user**. The five wholesale refusals stand visible and named (no "permanent/irreversible/erased/destroyed" claim before post-escrow verified dual-control destruction; the notice bar as legally sufficient; the refund sentence's T+90 clause; any covering market-claim of consumer law (D-3 jurisdiction matrix unowned); the credit/wallet non-rights disclaimer as drafted; any uncertified "waived-under-any-terms" scope). This register certifies none of them. No row flips any ADR/ticket lifecycle. Nothing here is a gate to progress any ADR/ticket/doc (user ruling 2026-11-14).

**Legend.** State ∈ {`met` (shape/design exists and is recorded — never a certification), `partial` (something exists; material control incomplete), `absent` (no artifact at HEAD), `unknown` (not measured / not measurable from the tree), `waive-risk-owned-by-user` (risk explicitly owned by the user under the standing waiver; permanently unowned by this lane)}. Closure route ∈ {`ruled at dispatch` (requires a user dispatch ruling and, where applicable, product/legal values), `permanently-unowned` (no owner at this waiver; only the user or outside counsel can open it)}. `verify` = unconfirmed/not independently measured; never upgraded silently. Every row carries an owner; permanently-unowned stays permanently unowned. Citations are repo-relative file:line at HEAD 2026-11-14.

**Provenance.** Landed 2026-11-14 on the user's ruling ("park after readiness checklist is done"). Cut by the
Supervisor; the audit pass was performed by the `legal` agent at the user's dispatch last 2026-11-14 (token
`ses_e25d55f14ffe7ADdQJtQqB7HFY`); nothing in this file dispatches, ships, or certifies; row-level owners close
their rows with evidence at named stages; the register never self-promotes a row.

**Measurement corrections / absent surfaces (repo-relative; recorded, never glossed)**

- **M1** `apps/core/migrations/000004_rls_force_owner_tenant.up.sql` — **absent**. RLS at HEAD lives in `apps/core/migrations/000011_rls_enforcement.up.sql` (135 lines) and `apps/core/migrations/000012_rls_force_rls.up.sql` (62 lines). `verify`
- **M2** `ADR-207` — **does not exist** (`docs/adr/` carries ADR-001…ADR-047). Nearest carriers: ADR-014 (resilience layer, accepted) and ADR-047 (accepted 2026-11-14) pinning the Stripe breaker stack over `stripe_resilience.go`. Dispatch token unresolvable — `verify`
- **M3** `TKT-136` — openbao-PVC shrink bugfix (done), not migration discipline; discipline lives at `docs/architecture/migration-policy.md` §1. `verify`
- **M4** `docs/contracts/` — **absent**. No API PII-handling clause file exists anywhere to measure.
- **M5** `docs/regulatory/` — **absent**. Residency posture is prose-only (`docs/architecture/tenancy-data.md`, `docs/architecture/single-tenant-deployment.md:261`).
- **M6** `docs/research/compliance-readiness.md` is the project's only framework map (123 lines, as-of 2026-09-19, TKT-132 `done`); measured in full. `verify` field passes-honored.
- **M7** D-A-R discipline — **not found** (`grep -ri "D-A-R" docs/` → zero hits). `unknown`, `verify`
- **M8** `ADR-043a` / `ADR-044` `Status: accepted` at `:4` — Decision-log rows record user acceptance 2026-11-13/2026-11-14. Resolved — `verified 2026-11-14`.
- **M9** `apps/core/internal/models/platform_audit.go:23` (`platform_audit_log`) / `:48` (`platform_audit_log_outbox`) — verified. `platform_logger.go:64` (`Log`) and `public.go:76` (`DeletedAt`). `verify` per cited-not-re-pinned.
- **M10** RFC 3161 TSA — aspiration at `docs/architecture/audit-trails.md:460`; Open Item at `:470`; not built; TKT-126 scope defers it. `verified`
- **M11** No `*dpa*`, `*dpia*`, `*breach*`, `*dsar*`, `*residency*`, `*ropa*` files under `docs/`. Audit workflow stub traces only (`tools`/templates).

## GDPR core — internal-review under standing waiver; not outside counsel's position; global legal risk is owned by the user

| # | Framework · control | State | Evidence (file:line) | Owner | Closure route |
|---|---|---|---|---|---|
| G1 | GDPR Art 6 — lawful basis per purpose | partial | `docs/research/compliance-readiness.md:19` (G1), `:83` (§3 row 1) | product/legal + backend-lead | ruled at dispatch (TKT-102 lane) |
| G2 | GDPR Art 5 / Art 24 — accountability, purpose limitation evidence | partial | `docs/research/compliance-readiness.md:20` (G2), `:89` (§3 row 7) | product/legal | ruled at dispatch |
| G3 | GDPR Art 25 — data protection by design/default | partial | `docs/research/compliance-readiness.md:21` (G3) | security | ruled at dispatch |
| G4 | GDPR Art 32 — TOMs incl. pseudonymisation; restore-test cadence | partial | `docs/research/compliance-readiness.md:22` (G4); ADR-045 D7 honesty note (`docs/adr/ADR-045-data-privacy-and-retention.md:160`); no restore-test artifact found | security + devops | ruled at dispatch; restore-test evidence owed |
| G5 | GDPR Art 28 — DPA with each tenant (platform=processor, tenant=controller) | absent | ADR-045 D2(a) (`docs/adr/ADR-045-data-privacy-and-retention.md:86`) pins the **split only**; the DPA itself "is never pinned here"; `docs/research/compliance-readiness.md:23` (G5), `:88,:106,:124`; M4/M11 | product/legal | ruled at dispatch |
| G6 | GDPR Art 30 — records of processing (RoPA) | absent | `docs/research/compliance-readiness.md:24`, `:89`, `:112`, `:124`; M11 | product/legal | ruled at dispatch |
| G7 | GDPR Art 33/34 — breach notification (≤72h) + runbook | absent | `docs/research/compliance-readiness.md:25` (G7), `:87`; `docs/runbooks/` contains no breach runbook | security + devops | ruled at dispatch |
| G8 | GDPR Arts 12–22 — DSAR rights + record (intake/identification/1-month clock) | absent | `docs/research/compliance-readiness.md:26`, `:85` | product/legal (SLA D-5) + backend-lead | ruled at dispatch |
| G9 | GDPR — portability / export path | absent | `docs/architecture/waivers/2026-11-14.md:21` | product/legal + backend | ruled at dispatch; unmet waiver condition |
| G10 | GDPR Art 17 — erasure mechanism, platform-wide | absent | ADR-045 C5 (`ADR-045:59`); ADR-045 D4 (`:107-116`); `apps/core/internal/audit/retention.go` unwired | backend-lead (TKT-180) + product/legal (D-2) | ruled at dispatch |
| G11 | GDPR — erasure-mechanism sufficiency (crypto-shredding) | waive-risk-owned-by-user | `docs/architecture/waivers/2026-11-14.md:21,:22` (permanent DEFER at this waiver) | user + outside counsel | permanently-unowned at this waiver |
| G12 | GDPR Art 35 — DPIA (minors / counselling / ranking-at-scale) | absent | `docs/research/compliance-readiness.md:27` (G9), `:90`; ADR-043 (accepted) `ADR-043:213,:298`; no DPIA file exists (M11) | security + product/legal | ruled at dispatch (new ticket) |
| G13 | GDPR Art 37 — DPO determination | unknown | `docs/research/compliance-readiness.md:28` (G10) | product/legal | ruled at dispatch — `verify` |
| G14 | GDPR Ch. V — transfers (adequacy/SCC/IDTA/DPF) | absent | `docs/research/compliance-readiness.md:29` (G11), `:94`; M5 | product/legal | ruled at dispatch — `verify` per recipient |
| G15 | GDPR Art 8 — children (age floor / parental authorisation) | partial | `docs/research/compliance-readiness.md:30`, `:91`; ADR-043 accepted `ADR-043:4`; minor values not ruled (`ADR-043:298`) | product/legal + backend-lead | ruled at dispatch |
| G16 | UK DUAA / PECR overlay | unknown | `docs/research/compliance-readiness.md:31` (G13) | product/legal | ruled at dispatch — `verify` |
| G17 | ePrivacy/PECR — marketing consent, soft opt-in, suppression | absent | `docs/research/compliance-readiness.md:33-39`, `:84` | product/legal + backend-lead | ruled at dispatch (before any bulk send) |
| G18 | GDPR Art 19 — downstream notification duty | unknown | named only inside `docs/research/compliance-readiness.md:26` | product/legal | ruled at dispatch — `verify` |
| G19 | GDPR Art 30 — RoPA-equivalent from inventories | absent | `docs/research/compliance-readiness.md:89`, `:112`; M6/M11 | product/legal | ruled at dispatch |
| G20 | Platform-wide retention enforcement at HEAD (purge job) | absent | `apps/core/internal/audit/retention.go:52-64`; unwired (zero call sites re-measured); `docs/architecture/tenancy-data.md:109-120` (PROVISIONAL); ADR-045 C2 (`ADR-045:43`) | backend-lead (TKT-126) | ruled at dispatch (needs D-1 carrier) |
| G21 | ADR-045 D-1 — `retention_config` carrier | absent | ADR-045 D-1 (`ADR-045:229`); C3 (`:47` — zero hits) | backend-dev + database-lead | ruled at dispatch |
| G22 | ADR-045 D-2 — floor/ceiling values per class | absent (unruled) | ADR-045 D-2 (`ADR-045:230`) | product/legal | ruled at dispatch — **user act owed; never invented** |
| G23 | ADR-045 D-3 — jurisdiction matrix | absent (unruled) | ADR-045 D-3 (`ADR-045:231`) | product/legal | ruled at dispatch |
| G24 | ADR-045 D-4 — backup bound | absent (unruled) | ADR-045 D-4 (`ADR-045:232`); D7 (`:153-162`) | product/legal + ops | ruled at dispatch |
| G25 | ADR-045 D-5 — DSR SLA | absent (unruled) | ADR-045 D-5 (`ADR-045:233`) | product/legal | ruled at dispatch |
| G26 | Audit evidence completeness (consent/disclosure/admin-PII-access; actor_id UUID) | absent | `docs/research/compliance-readiness.md:92`, `:113`; TKT-126 `in-progress` | backend-lead (TKT-126) | ruled at dispatch |
| G27 | Audit integrity — per-tenant Ed25519/Transit sign, append-only, JetStream relay | partial | `apps/core/internal/models/audit_bun.go:18,:47`; `apps/core/migrations/000019_platform_audit_log.up.sql` (no CHECK); relay `relay.go` / `platform_relay.go`; `logger.go:62` | backend-lead (TKT-126) | ruled at dispatch |
| G28 | Controller/processor — platform-leg split (SaaS billing ledger + platform audit) | met (shape only) | ADR-045 D2(b,c,d,e) (`ADR-045:87-91`); ADR-029 D1/I1/I2/I8; ADR-041/ADR-008a D12 row 1 | platform SaaS lanes; product/legal (DPA still absent) | ruled at dispatch (no values decided) |
| G29 | GDPR — platform-wide policy shape (ADR-045 accepted) | met (shape only) | ADR-045 `:4`; acceptance `ADR-045:284`; D5 `:122-141`; D6 `:143-151` | user (acceptance act done); product/legal (all values) | ruled at dispatch per D-row |
| G30 | Minor-path safeguarding (ADR-043/043a/043b/043c) | met (shape); builds unbuilt | ADR-043/43a/43b/43c accepted; nothing built at HEAD | product/legal; builds via D-12-class dispatch | ruled at dispatch |
| G31 | Minor-path retention/erasure window (ADR-043 D-2 / D14) | absent (unruled) | ADR-043 D14 (`ADR-043:213`), D-2 (`ADR-043:298`) | product/legal | ruled at dispatch |
| G32 | Processor register (Stripe / SMTP relay / hosting / analytics) + DPAs | absent | `docs/research/compliance-readiness.md:88`, `:106`, `:124` | product/legal | ruled at dispatch |
| G33 | Compliance map (research) | met (document exists; not design) | `docs/research/compliance-readiness.md:1-128`; TKT-132 `done` | project-manager | done (document); its §4 backlog all open |

## SOC 2 Type 1 (CC6 / CC7 / CC8) — internal-review under standing waiver; not outside counsel's position; global legal risk is owned by the user

| # | Framework · control | State | Evidence (file:line) | Owner | Closure route |
|---|---|---|---|---|---|
| S1 | CC6.1 — logical access / tenant isolation (RLS) | partial | `apps/core/migrations/000011_rls_enforcement.up.sql`; `000012_rls_force_rls.up.sql`; `apps/core/internal/db/rls_integration_test.go` (1957 lines); TKT-129 isolation **FAIL 2026-09-21** → handed to TKT-194 | backend-dev + database-modeling (TKT-129); TKT-194 | ruled at dispatch — **must not be cited as isolating until TKT-194 lands green** |
| S2 | CC6.1 — RBAC / B1-admin scope | partial | ADR-004-rbac-rls (accepted); ADR-004b (accepted 2026-11-13) | backend-auth | ruled at dispatch |
| S3 | CC7.2 — monitoring: audit relay + B1 aggregate | partial | `apps/core/internal/audit/relay/relay.go`; `platform_relay.go`; `b1_store.go`; `000019_platform_audit_log.up.sql`; no live production record | backend-dev (TKT-126 `in-progress`) | ruled at dispatch; live records required |
| S4 | CC7.2/CC7.3 — incident detection SLO + alerting | absent | `docs/research/compliance-readiness.md:87`; no alert artifact found | security + devops | ruled at dispatch |
| S5 | CC8.1 — change control (review/migration gates) | partial | `docs/architecture/migration-policy.md`; QA + doc-integrity discipline (`docs/house-rules.md`); no attestation at HEAD | all lanes + devops-qa | ruled at dispatch (process posture only) |
| S6 | CC8.1 — migration discipline (model≡SQL, same commit) | partial | `docs/architecture/migration-policy.md`; 30 migrations in chain | database-modeling | ruled at dispatch |
| S7 | Dispatch-named "ADR-207 breaker stack" | unknown | M2 — no ADR-207 exists; nearest carriers: ADR-014 (accepted); ADR-047 accepted 2026-11-14 C2 — `stripe_resilience.go` — resilience shape, not an audit control | architect / security | permanently-unowned as named; `verify` |
| S8 | D-A-R discipline | unknown | M7 — zero hits anywhere | — | ruled at dispatch — `verify` |
| S9 | ADR-024 — audit-classes vocabulary discipline | partial | ADR-024 accepted; no audit-class registry enforced; classes not unified | backend-lead | ruled at dispatch |
| S10 | Signature-verification discipline (internal verify seam) | partial | `apps/core/internal/audit/s4_actor_proof_test.go:684-690`; `logger.go:59-64`; TKT-126 scope `GET /api/v1/audit/verify/:id` | backend-dev (TKT-126) | ruled at dispatch |
| S11 | SOC 2 Type 1 vs Type 2 — cheapest acceptable lane | unknown | No auditor engagement, no SOC report, no package; **corpus may assert neither** | user + outside auditor | ruled at dispatch — Type 1 is the cheapest; even Type 1 is external-only and user-owned |

## PCI DSS — SAQ-A — internal-review under standing waiver; not outside counsel's position; global legal risk is owned by the user

| # | Framework · control | State | Evidence (file:line) | Owner | Closure route |
|---|---|---|---|---|---|
| P1 | SAQ-A scope — zero cardholder data at HEAD; card-free checkout only | met (HEAD-structural; **untested by any assertion or assessment**) | ADR-044 `:78,:83,:162,:202` — no PAN server-side; ADR-041 D4/D9 (cited); no checkout surface at HEAD | security | ruled at dispatch — assert-by-test owed |
| P2 | Stripe port family never touches PAN — deposit lane | met (shape QA A per ADR-047's record; **never PCI-assessed**) | ADR-047 accepted (2026-11-14) C1 — `stripe_adapter.go:60,271,314,363,412,479`; `:17` single SDK importer | backend-dev (TKT-156b `done` 2026-11-14) | ruled at dispatch; never a PCI claim from this row |
| P3 | Credentialing lane TKT-316g — SetupIntent | absent at HEAD | ADR-047 C5 — zero hits for `SetupIntent\|CreateSubscription\|GetOrCreateCustomer` | backend-dev (`draft`) | ruled at dispatch |
| P4 | Wallet checkout (Apple Pay / Google Pay) | absent | `grep -rni "ApplePay\|GooglePay\|PaymentRequest" docs/ apps/` → zero hits | frontend-dev (if ever cut) | ruled at dispatch; any wallet flips SAQ-A analysis |
| P5 | ADR-007 A1 — payment_events dedup ledger | partial | `apps/core/migrations/000029_payment_event_dedup_ledger.up.sql:84`; `apps/core/internal/models/payment_event.go:54,46-52,58,83` | payment-port lane | ruled at dispatch (retention ruling owed) |
| P6 | Two-MoR separation (platform B2B vs tenant B2C) | met (shape) | ADR-029 accepted (`:3`; D1 `:166-172`, I1 `:174`); ADR-045 D2(e) | tenant/platform MoR lanes | ruled at dispatch |
| P7 | ADR-008 — Stripe-only; capture manual | met (shape) | ADR-008 accepted; `ADR-008-...md:45` as cited by ADR-047 parent note | backend-dev | done (shape) |
| P8 | ADR-012c — payment-method eligibility; no subscription surface at HEAD | met (by absence) | `ADR-012c-...:66-67,:242`; six subscription-named files (NATS/enrollment/relay), zero Stripe | product + backend | ruled at dispatch |
| P9 | TKT-316i — the ONLY Stripe webhook ingress (whp_<uuid>; dedup) | absent at HEAD | ADR-039 round-5 D16 `:292`; TKT-316i `draft`; ADR-041 D11 `:173-191` | backend-dev (`draft`) | ruled at dispatch |
| P10 | Last-4 cache review | unknown | `docs/research/compliance-readiness.md:93` (§3 row 11) | security + backend-qa | ruled at dispatch — `verify` |
| P11 | SAQ-A filing / ASV scan / AOC | absent | No PCI artifact under `docs/` | user + security + QSA | ruled at dispatch (external lane; external only) |
| P12 | Any change at HEAD that alters SAQ-A posture | none found | Wallets zero; SDK importers one; no live checkout | — | `verify` continuously; nothing SHBG expands PCI scope; no claim rides this row |
| P13 | Payout instruments — opaque handles only | absent/deferred | ADR-044 `:78,:162`; ADR-041 `:198` | product/legal + ADR-041/Connect lanes | ruled at dispatch |
| P14 | PCI retention constant (audit lane) | absent (unenforced) | `apps/core/internal/audit/retention.go:37-42,:52-64` | backend-lead (TKT-126) | ruled at dispatch |

## HIPAA BAA lane — internal-review under standing waiver; not outside counsel's position; global legal risk is owned by the user

| # | Framework · control | State | Evidence (file:line) | Owner | Closure route |
|---|---|---|---|---|---|
| H1 | HIPAA BAA — artifact existence (template or executed) | absent | Zero BAA files/artifacts under `docs/`; HIPAA appears only as analysis prose | product/legal + user | permanently-unowned until a per-tenant trigger; ruled at dispatch then |
| H2 | ePHI inventory / minimum-necessary handling | absent | ADR-043a/ADR-044 enumerate PII classes (no PHI class list) | product/legal | ruled at dispatch |
| H3 | HIPAA Security Rule — risk analysis + safeguard policies (§164.308/310/312) | absent | No such document under `docs/` | security | ruled at dispatch |
| H4 | HIPAA audit controls (§164.312(b)) | partial (side effect; **never mapped, never claimed**) | Per-tenant signed audit + relay exists (see S3, G27); break-glass ceremony unbuilt | security | ruled at dispatch |
| H5 | HIPAA breach notification (self-runbook with HIPAA clock) | absent | Runbook void (G7); no HIPAA clock pinned anywhere; do not assert | security + devops | ruled at dispatch |
| H6 | Per-tenant trigger model (not whole-platform) — analysis, not a certification | ruling-analysis only; **no certification; no claim** | BAA attaches when a tenant is a covered entity handling ePHI; e.g. counselling-class regulated vertical (`ADR-038-vertical-policy-subject.md:236,:239`; `:66-68`). Platform-wide HIPAA is NOT triggered by this architecture (white-label isolation cuts both ways; `docs/architecture/tenancy-data.md:120-131`; ADR-045 D2). At HEAD no BAA is signed, drafted, or priced | product/legal + user (per-tenant) | ruled at dispatch, per tenant, only after BAA execution |
| H7 | What would be priced to open it — components only; **pricing/cadence/SKU: product's lane, never this one** | absent | Components: (1) BAA template + per-tenant execution (outside counsel; never this lane); (2) risk analysis + remediation; (3) ePHI flow review + minimum-necessary rules; (4) designated security official + training + sanctions; (5) contingency plan; (6) documentation retention (NOT pinned; `verify`); (7) per-tenant notice + HIPAA-aligned terms; (8) BA-vs-conduit analysis of Stripe/email relay | product/legal + ops + user (pricing); outside counsel (template) | ruled at dispatch, per tenant |
| H8 | Telehealth / endpoint-compromise threat-model challenge — open | unknown | `docs/architecture/chat-messaging.md:800,:1463,:1501,:1505`; `docs/architecture/content-moderation.md:205` | security (ruling owed) | ruled at dispatch — open at HEAD |
| H9 | Single-tenant deployment — HIPAA posture contemplated, unbuilt | absent (unbuilt) | `docs/architecture/single-tenant-deployment.md:261` ("Customer-dependent") | devops-deploy | permanently-unowned until a tenant trigger |

## Roll-up — most important gaps (findings; no commit; no dispatch implied)

1. **Erasure sufficiency is a permanent DEFER at the standing waiver** (G11) and **no platform-wide DSAR/export/erasure path exists at HEAD** (G8–G10).
2. **Retention is unwired and unruled**: constants exist, purger unwired, `retention_config` carrier absent, every value unruled (G20–G25; ADR-045 D-2/D-3/D-4/D-5).
3. **The operational half of GDPR is unbuilt**: Art 28 DPAs (G5), RoPA (G6/G19), DPIA (G12), breach runbook (G7), processor register (G32).
4. **Audit lane mid-flight; a recorded isolation FAIL**: TKT-129 → TKT-194 (S1); RFC 3161 absent (M10/S3); audit-class vocabulary unenforced (S9); `actor_id` UUID + consent/disclosure actions unbuilt (G26).
5. **PCI SAQ-A is by-absence, not by-test**: no SAQ filed, wallet surface untested (P4/P10/P11); assert-by-test owed (P1).
6. **HIPAA does not exist as a lane**: per-tenant trigger only (H1–H5; H6).
7. **SOC 2 is unattested**: Type 1 is the cheapest acceptable direction and still requires an external opinion — none exists (S11).

## Smallest EU-safe path (reasoning from the measured rows; **not a plan, not a commitment, no certification at any step**)

ADR-045 (accepted 2026-11-13) already pins the shape. The minimal honest sequence to a single EU tenant: (1) product/legal rulings — D-2 floor/ceiling values, D-3 jurisdiction matrix, D-5 DSR SLA; (2) D-1 `retention_config` carrier + D6 fail-closed deleter; (3) TKT-126 completion — UUID `actor_id`, consent/disclosure/admin-PII-access audit actions; (4) DSAR minimum path — export + rectification + erasure (rows + blind-index tombstones + backup-window rule); (5) RoPA + basis-per-purpose matrix + processor DPAs (Art 28); (6) breach runbook + processor notice chain + detection SLO; (7) DPIA for minors/counselling/matching before that supply is bookable; (8) the per-tenant Art 28 DPA plus the tenant's controller-side notice. Every artifact rides the waiver disclaimer; **no certification may be claimed at any step; nothing dispatches on the strength of this register alone.**
