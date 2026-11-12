# ADR-012: Entitlement matrices — per-layer ownership (platform capability vs tenant reselling)

- **Status:** proposed
- **Tags:** backend, security, access-control
- **Date:** 2026-09-07 (authored) · **Re-scoped:** 2026-11-12 — this revision supersedes the 2026-09-07 text wholesale; see D5 and the 2026-11-12 Decision-log rows
- **Linked ticket:** `docs/tickets/TKT-355-entitlement-matrix-adr-rescope.md`
- **Author:** architect · **Reviewers:** `security` + `backend-lead` (named by the tags above)
- **Audience routing (recorded 2026-11-12):** `security` and `backend-lead` review the whole text. This ADR carries **no `architecture` tag and is not an architecture decision** — it is a backend/security decision about which layer owns which entitlement matrix and at which seams it is enforced, and it stays that way. No structural reviewer is owed by this ADR and none may be substituted. If a future revision adds an `architecture` tag, a third non-author structural reviewer is owed before `reviewed` (`docs/adr/README.md:9-10` discipline); this one does not.

## Purpose

This ADR decides **which layer owns which entitlement matrix for the two-leg marketplace this system builds**, and it decides nothing else about plans, money or features.

1. **Ownership follows the merchant of record (MoR) on each leg.** The platform owns the **platform catalog** — paid SaaS plan rows, operator capabilities, and usage envelopes — and binds it on the platform API seam. The tenant owns the **tenant catalog** — its marketplace memberships, provider-ranking boost purchase windows, provider-verified surfacing passes, consumer passes, and tenant-side premium treatments — bound on the tenant API seam.
2. **Both legs fail-closed on breach.** A missing entitlement, an absent plan row, an over-envelope meter — each refuses at the gate with a notice, never silently degrades, never delays, never warns.
3. **The 2026-09-07 text is superseded wholesale** (D5): the per-org paywall framing, the billing-engine integration, the illustrative Free/$49 price cells, the upgrade-prompt UX and the feature-flag middleware sketch of that text are **not carried forward**. No decision number survives from it. The only surviving shape is the per-feature-entitlement ambition itself, re-decided here per layer.
4. This ADR takes **no position on pricing, plan composition, or what any plan contains** — those are product's rulings (R-number lane), carried as Deferred rows with owners and triggers, never as decisions made here.

## Audience

- **architect:** owns this ADR; owns the per-layer ownership rule, the fail-closed rules and the supersession record.
- **backend-lead:** **reviewer.** Owns buildability — whether the named seams are real, whether the metering write belongs on the hot path, and whether the Enforcement surfaces table is an admission view rather than a wish list.
- **security:** **reviewer.** Owns the trust model — fail-closed semantics, the mask-only read discipline, the audit obligations, and the negative test surface.
- **backend-dev:** implementer — the enforcement seams: the plan-check middleware at the platform API seam, the marketplace entitlement gate at the tenant API seam, the metering counter buffer.
- **backend-qa:** tests for the refuse-paths — every fail-closed rule in D2/D3/D8 states a refusal, and a refusal with no test is an aspiration.
- **database-lead:** entitlement rows, envelope meters — schema for plan rows, capability rows, the meter counter/buffer and the flush ledger, and the `PlanCatalogLock` corpus.
- **frontend-lead:** UI masks only — renders the masked representation per D4; builds no enforcement, decides no entitlement, carries no grant listing.
- **product:** plan numbers, tier composition, pricing, meter constants, grandfathering — **not this ADR**; every such row is a Deferred row with product as owner.
- **backend-auth:** gate at the edge seam for the tenant-side actions — the provider-ranking boost gate binds at rank-time (D2, D7), the member-action gate on the tenant API seam; both fail-closed.

## Context

Facts only. Every claim below was re-measured at HEAD on 2026-11-12 (this revision) or is cited to a record that was.

### What this revision supersedes

The 2026-09-07 text encoded a per-organization paywall: a free tier at $0, a Pro tier at an illustrative $49, an Enterprise-custom tier, a billing-engine integration with per-org subscription objects, a feature-flag entitlement middleware with a five-minute cache TTL, an upgrade-prompt paywall component, and all associated design/pricing cells. That shape contradicts the frozen two-MoR record (below) and the payment-provider decision (ADR-008). It is superseded wholesale by D5; it is not carried forward, and no decision number survives from it.

### Context pins

1. **The two-MoR ruling (2026-10-05, user ruling).** Platform is MoR on B2B only; the tenant is MoR on B2C. Recorded in `TKT-093`'s Decision log rows dated 2026-10-05 (`docs/tickets/TKT-093-marketplace-settlement-model.md:58-63`): platform revenue is subscriptions, provisioned resources and enterprise features; **zero platform revenue from the marketplace side** (`:58`); the booking fee is the tenant's — "a fee the tenant must refund but never received is a fee it cannot refund" (`:59`); the funds-path facts — the platform never holds provider earnings, does no manual payouts, collects only from the tenant (`:60`). ADR-029 pins this as binding: **D1** (two MoR legs, `ADR-029:166-172`), **I1** (the platform revenue ledger is derived exclusively from B2B charges; a C-side subscription appearing in it is an I1 event that **errors**, round-9 revised — `ADR-029:174`), **I2** (no fee crosses an MoR boundary in attribution, retention or economic bearing — `ADR-029:182`), and **D2/D4** (the booking fee and the per-session dispute-window mechanics — `ADR-029:176-189`, `:209-233`). `monetization.md:10` ("Platform revenue is **B2B only**"), `:63-64` (the tenant sets, keeps and refunds the booking fee; the platform receives nothing), `:173` (platform monetizes via B2B subscriptions + enterprise features). `marketplace-settlement-model.md:63` (session fee row — Provider payout 100%), `:64` (booking-fee row — **Tenant revenue** (MoR)), `:65-67` (the C-side subscription rows read "UNRESOLVED — see §12.1"; the Enterprise row is platform revenue).
2. **Platform collects only from tenants; never from C-side actors.** `TKT-093:60`; `ADR-029` I1/I4 (`ADR-029:174`, `:201`); a C-side subscription in the platform revenue ledger is an I1 event and the reconciliation **errors rather than warns**. `monetization.md:190-191` records both C-side premium tiers as UNRESOLVED with owner **product**; this ADR re-states that neither may be sold by the platform to a C-side actor, ever, without a product ruling that closes that row.
3. **ADR-029 settlement layers** (D-1 Connect shape pending): **nothing in this ADR presumes the Stripe account model** — not D-1's adoption-first ordering, not destination charges, not separate charges and transfers. The entitlement matrixes are MoR-shaped, not Connect-shaped: the platform catalog binds the platform leg, the tenant catalog binds the tenant leg, and either answer to D-1 leaves that split true.
4. **ADR-008 is the payment-provider decision.** Stripe is the only adopted provider (`ADR-008` header: "Status: accepted … Stripe ONLY adopted; Paddle, Lightning, Kill Bill rejected"; the provider table; "No JVM overhead: No self-hosted billing engine (Kill Bill rejected)"). **This ADR must not reintroduce a billing-engine choice.** No billing engine, no subscription store of record, no invoice generator is decided or implied here; plan rows and envelopes are entitlement state, not invoices, and Stripe remains ADR-008's to govern.
5. **ADR-026 owns the key hierarchy and the recording gate.** Recording gating — Option A (host-mediated) vs Option B (per-client POV) — lives in `docs/adr/ADR-026-recording-key-hierarchy.md` and `docs/architecture/session-recording.md:21-28` (the two-tier table); v1 ships Option A only (`ADR-026:146`). **The recording-tier decision is NOT this ADR's.** This ADR decides only that the platform-side recording **capabilities** (recording ingest/playback as a plan capability and the `recording_gb` envelope meter) are platform-catalog artifacts (D7), while **which key construction gates playback stays in ADR-026**. The appeal path is never entitlement-gated (see Consequences and References, `TKT-247`).
6. **ADR-041 carries the plans-as-journey-object pin.** The plan travels as a named field through the tenant-settings operation family — `patchTenant(slug, { plan })` — with no card fields, read back mask-only; the billing step of the tenant-admin journey is exactly this (`ADR-041` — the `/tenant-onboard/billing` row: `patchTenant(slug, { plan })` confirm/change only, `ADR-041:139`; the mask-only read discipline, `ADR-041:147`; and ADR-041 D10/D11, `:157`, `:173`, name the same class of masking rule this ADR's D4 requires of entitlement reads). The entitlement gate rides the same enforcement seams as the tenant-journey and integration lanes (ops edge → core domain); it does not get a parallel transport.
7. **`docs/tickets/TKT-093-marketplace-settlement-model.md` is the source ruling** (two-MoR, 2026-10-05; its `:58-63` rows are cited throughout, and `:115` carries the "MUST be resolved before the refund saga is built" heading for the two-MoR bullets at `:117-122` — this ADR does not re-litigate them).
8. **Paying-only ruling (user, this session 2026-11-12, recorded from conversation).** Platform SaaS plans are **paid only** — there is no Free tier for tenants. Tenant workspace plans are paid-only; consumers and providers join a tenant's marketplace **free**; the tenant may resell/offer its own consumer-side plans on its marketplace if it chooses (tenant-MoR leg, legal per the two-MoR split); the platform never collects from C-side actors and never from providers directly — only from the tenant on the B2B leg (`TKT-093:58-63`; `ADR-029` D1/I1).
9. **Provider ranking purchase (Upwork-style promoted placement) is tenant-marketplace revenue, not platform revenue.** Tenants may sell promoted ranking windows to providers in their marketplace; the platform sells **no** ranking slots to C-side actors (parent ruling 2026-11-12). Provider boosts are legitimate tenant commerce and belong to the tenant catalog (D1, D7).
10. **Enterprise = TBD per tenant, custom naming, fixed 3-tier structure, flat-rate per tier** (`monetization.md:95`; `marketplace-settlement-model.md:67`; `:298` — "3 fixed tiers", "custom naming"). **Pricing is not this ADR's to decide**; the Enterprise floor and the renegotiation policy are Deferred rows with owner product.
11. **`TKT-316e`/`TKT-316f` — tenant fee configuration and the fee modes.** The booking fee is the tenant's (percent or fixed; commission or surcharge application mode); consumer or provider pays per the tenant's setting (`TKT-316e`, `TKT-316f`). The booking-fee award is tenant-only. This ADR does not decide pricing, only ownership and enforcement; the percent-of-deposit vs percent-of-session-fee capture base is **product's ruling owed** (referenced here, decided nowhere here).
12. **Session-recording two-tier stays out of scope** — it lives in ADR-026 / `session-recording.md` and is named here only to mark the boundary.
13. **Enforcement surfaces at HEAD (measured 2026-11-12).** There is **no entitlement middleware, no plan-check seam, no seat quota, no consumer-count gate, no envelope meter** anywhere in `apps/core`, `apps/gateway`, `apps/signal` or `apps/ai` at HEAD. What exists: the composed-search entrypoint with its uniform refusal and rate-limit charge (`apps/core/internal/server/pipeline_wiring.go`), the search visibility gate (`apps/core/internal/ranking/search_gate.go:175`), the ranking engine (`apps/core/internal/ranking/ranking.go:257`), the enrollment path (`apps/core/internal/authz/enrollment.go`), the membership/invitation tables (`public.users` / `public.memberships` / `public.invitations`, `apps/core/internal/models/membership.go`), the provider-evidence/verification pipeline seam (`apps/core/internal/providerjourney/service.go:51-54`, `:125-129`), the enrollment/invariant audits, and the tenant-admin journey seam (ADR-041). The inventory in D7 is therefore **authored as a contract at ADR altitude, with every row's HEAD state stated** — not as a description of built code.
14. **Appeal access is never gated by entitlement.** The recording-appeal mechanism (`docs/tickets/TKT-247-recording-appeal-break-glass.md`, break-glass/appeal tradeoff) is reachable by any participant, premium or not; no entitlement row in D7 may name the appeal path as a gate point.

## Decision

Numbering note: D1–D6 are the original mandate's blocks; **D7** (the entitlement inventory) and **D8** (the `PlanCatalogLock` invariant) are added by the 2026-11-12 amendment to this re-scope, as fresh numbers after D6. No prior D-number is renumbered or reused; every 2026-09-07 D (Kill Bill-era) is retired and none survives.

**D1 — Ownership of the entitlement matrix follows the MoR on that layer.**

- **The platform owns the platform catalog** — the plan rows for paid SaaS plans and the operator capabilities sold to tenants: analytics, verification-as-a-service, the recording capabilities, priority support, dedicated support, custom integrations, Enterprise SSO/SLA — plus **usage envelopes**: named meters `search_queries_per_day`, `sfu_minutes_per_month`, `recording_gb`, `transcript_minutes`, `embedding_ops`, `provider_seats`, `marketplace_consumers`.
- **The tenant owns the tenant catalog** — its white-label marketplace grants: marketplace memberships, provider-ranking boost purchase windows, provider-verified surfacing passes, consumer passes, tenant-side premium treatments. The platform cannot grant any of these to a tenant C-side actor.
- **Grant vectors are named:** platform→tenant grants (plan purchase/activation/entitlement write; additive only, delivered by the platform's billing-of-record under ADR-008 — never by a browser); tenant→marketplace grants (the tenant's own commerce layer, entitlement-gated by D2). Marketplace-side grants ride the same fail-closed gate as platform-side grants; neither is advisory.
- The **tenant cannot exceed its platform envelope**: however rich the tenant catalog is, a tenant over its platform envelope is refused by the platform leg per D3.

**D2 — Enforcement seams, named.**

- **Platform leg.** A plan-check middleware at the **platform API seam**. Every billable action binds the attribution tuple **`(tenant_id, feature, unit, period, count)`**; every billable action emits that row to the metering path (D3). The middleware is authoritative — there is no "advisory mode", no warn-then-allow, no delayed degrade, no "soft block".
- **Tenant leg.** A marketplace entitlement gate at the **tenant API seam**. Provider-boost windows are honoured **only at rank-time** via this gate (`apps/core/internal/ranking/ranking.go:257` — the tenant-policy layer of the rank pipeline is where a sold window applies). Memberships gate member-only actions. Consumer passes gate consumer actions.
- Both legs **fail-closed**. On any unreadable, absent or ambiguous entitlement state, the seam refuses; it never defaults to allow.

**D3 — Fail-closed envelope enforcement.**

Over-envelope (`tenant_id`, `feature`) within a period → the **next** request for that feature on that tenant is **blocked with notice** — blocked plus alerted, with a renegotiation/upgrade request surfaced. Never silently degraded. Never delayed (no "allow now, block later"). Never "soft". The gate blocks **at the concrete handler**, never at a generic middleware that cannot name the feature: search path, recording ingest/playback path, payment path, embedding path, provider-seat gate, and the consumer-count gate (next consumer admission) — enumerated row-by-row in the Enforcement surfaces table (D7 rows).

**D4 — Mask-only surfaces for entitlements.**

Any read of entitlement or plan state at a browser/journey surface renders a **masked representation** of the `connected|not_connected|misconfigured|error` class (ADR-041 D10's mask-only class; `ADR-041:147` for the shape) — never a raw grant listing. Raw entitlement state, meter counts, plan internals and catalog rows **never render** in any client. Logging is mask-only: logs carry the tuple `(tenant_id, feature, verdict)` and never a grant listing, a plan document, or a catalog dump.

**D5 — Supersession recorded.**

Decision-log row 2026-11-12 (below): this revision supersedes the 2026-09-07 text wholesale — the per-org paywall framing, the billing-engine subscription pin, the $0/$49 illustrative price cells, the feature-flag entitlement middleware with a five-minute cache TTL, the upgrade-prompt paywall component, the recording-protection section, the subscription-table sketch and every pricing/design cell of that text. **No decision number survives from it.** The surviving shape is the two-layer ownership ruling only. The old text carried **no Review record at all** (it sat unreviewed at `proposed` — the cautionary case); nothing historical remains to preserve byte-identically, and the append-only discipline binds the Review record from the rows below forward. `Status` remains `proposed` through this revision; promotion to `reviewed` follows the two full re-reads (`security`, `backend-lead`) at ACCEPT at ≥B−; **acceptance is the user's alone**; no agent sets `reviewed` or `accepted`.

**D6 — Audit obligations.**

Every entitlement state transition writes an audit row: plan activation/defer; envelope breach block (with the meter, the period, the count, and the notice sent); administrative override — the platform admin has **never** a grant/Deny at runtime except through renegotiation flows, and any such exception is an explicit recorded deny or an explicit recorded renegotiation row, never a silent override; tenant-side member grant/revoke (member-only action admitted or refused, with the pass class). An audit row is written on the refuse path as well as the allow path — a refusal with no audit row is indistinguishable from a bug, and this ADR forbids that ambiguity.

**D7 — The entitlement inventory.**

*Numbering: D7 is the amendment's new block, placed after D6; the amendment's `PlanCatalogLock` is D8. Fresh numbers only; nothing renumbered.*

This is the **inventory**, not the assignment: which plans buy which entitlements is Deferred (product, R-number lane) and this ADR assigns nothing. The named-key tables below pin every gate point as of 2026-11-12; rows are extensible **by amendment** (D7.5) with the same fail-closed class and the same mask-only read discipline.

**D7.1 — Platform layer.** Meter column: the named envelope meter (`max per period`) or `flag` (no meter; presence/absence).

| Entitlement key | Layer | Seam where enforced (HEAD anchor) | Failure direction | Meter |
| --- | --- | --- | --- | --- |
| `provider_seats` | platform | B2 org-seat acceptance — `apps/core/internal/authz/tenant_invite.go:133` (`AcceptInvite`, invitation/seat grant); provider admission rides the provider journey (`apps/core/internal/providerjourney/service.go`) | refuse admission past quota | `provider_seats_per_month` |
| `marketplace_consumers` | platform | consumer-create admission — `apps/core/internal/authz/enrollment.go` (the enrollment triple) + `tenant_template.consumers` (`apps/core/migrations/000001_init.up.sql:152`) | refuse admission | `marketplace_consumers_per_month` |
| `search_queries_per_day` | platform | composed-search handler entry — `apps/core/internal/server/pipeline_wiring.go:133` (`SemanticRetrievalGRPCServer.Search`); scope gate `apps/core/internal/ranking/search_gate.go:175` | block with notice + renegotiation link | `search_queries_per_day` |
| `sfu_minutes_per_month` | platform | session/SFU allocate — Rust RTC plane `apps/signal/src/rtc/room_map.rs` / `signaling/room_lifecycle.rs` implementing `csprng.rtc.v1.Rtc/CreateRoom` (contract `apps/core/internal/grpc/pb/csprng/rtc/v1/rtc.pb.go`); `:50051` | block at ceiling + notice | `sfu_minutes_per_month` |
| `recording_gb` | platform | recording ingest path — **not built at HEAD** (design `docs/architecture/session-recording.md`; consent seam `apps/core/internal/recordingconsent/consent.go`); when built, the meter rides the ingest seam | refuse upload | `recording_gb` |
| `transcript_minutes` | platform | transcript service seam — **not built at HEAD** (no transcript service exists in `apps/core`, `apps/ai` or elsewhere); the meter rides it when built | block at ceiling | `transcript_minutes` |
| `embedding_ops` | platform | embedding path — `apps/core/internal/server/embedding_client.go` + `provider_embeddings_writer.go` (core→AI client); embedding service `apps/ai` (e.g. `apps/ai/src/embedding_servicer.py`) | block at ceiling | `embedding_ops` |
| `recording_option_b` | platform | recording tier select — tier table `docs/architecture/session-recording.md:21-28`; tier scope `ADR-026:146` | degrade to Option A (host-mediated), loudly labelled | `flag` |
| `analytics_dashboard` | platform | analytics read seam — **not built at HEAD** (design `docs/architecture/b2-tenant-analytics.md`; models at `:333-336` of that doc); the flag rides the read seam when built | 403 + upgrade notice | `flag` |
| `verification_as_service` | platform | verification pipeline entry — `apps/core/internal/providerjourney/service.go:51-54` (`Verification` writer seam) and `:125-129` | refuse at pipeline admission | `flag` |
| `priority_support` | platform | tenant-tier admission + support-route seam — **not built at HEAD** (no support-routing code exists; Enterprise is sales-led, `monetization.md:95`) | upgrade-only path | `flag` |
| `dedicated_support` | platform | tenant-tier admission + support-route seam — **not built at HEAD** | upgrade-only path | `flag` |
| `custom_integrations` | platform | tenant-tier admission + integration allowlist seam (ADR-041 D11/D12 lane) | upgrade-only path | `flag` |
| `sso_sla` | platform | tenant-tier admission + Enterprise SSO/SLA seam — **not built at HEAD** (`sso` appears only in design surfaces) | upgrade-only path | `flag` |

**D7.2 — Tenant layer.**

| Entitlement key | Layer | Seam where enforced (HEAD anchor) | Failure direction | Meter |
| --- | --- | --- | --- | --- |
| `membership_pass` | tenant | consumer-create admission + member-action seam — consumer admission `apps/core/internal/authz/enrollment.go`; member-only actions on the tenant API seam (tenant-journey lane) — **tenant pass commerce not built at HEAD** | refuse member-only action | `flag` |
| `consumer_pass` | tenant | consumer admission (gates the consumer's own actions, e.g. pass-gated search/booking surfaces) — same admission seam — **not built at HEAD** | refuse consumer action | `flag` |
| `provider_ranking_boost` | tenant | discovery rank-time seam — `apps/core/internal/ranking/ranking.go:257` (`Rank`; the `tenant_policy_filter` layer, `:18`) invoked from `apps/core/internal/server/pipeline_wiring.go` (Stage 7); gate on the tenant API seam at purchase time, honoured **only at rank-time** | window not applied | `flag` |
| `verified_placement` | tenant | search render path at rank-time — rank-time seam above; render at `apps/web/src/app/discovery/components/provider-card.tsx` (provider card at HEAD; badge absence is a fact, not a bug) — **surfacing passes not built at HEAD** | unbadged listing renders | `flag` |

**D7.3 — Envelope mechanics.** The meter rows bind by D2 (attribution tuple on the billable action) and D3 (next-request-blocked-with-notice at the ceiling; no silent degrade; no soft block; the block is an alert + a renegotiation request) and D6 (an audit row on every block). `flag` rows carry no meter; presence/absence of the grant is the check, and its refusal is identical in shape.

**D7.4 — Explicit non-decisions (carried as Deferred rows, owner product + trigger).**

- Per-plan assignment — which plan buys which entitlement, at what tier: **owner product**; trigger: the R1/R2/R5 rulings recorded in their tickets, then this ADR's user acceptance.
- The concrete meter constants and the reset periods: **owner product**; trigger: same.
- The grandfathering rule on tier change: **owner product**; trigger: same.
- Pricing — never this ADR's; **owner product** (R-number lane).

**D7.5 — Extensibility.** A new gate **is** a new inventory row **plus** the same fail-closed class **plus** `PlanCatalogLock` coverage (D8). No row without an enforcement seam named. No seam without a mask-only read discipline for its state (D4). No row is added by a code change alone; adding a row is an ADR amendment (or a new ADR superseding this one) and names the same reviewers by its tags.

**D8 — `PlanCatalogLock`.**

The platform's plan/catalog rows and the platform's enforcement middleware **must agree on the key set**: an enforcement for an absent catalog key, or a catalog key that nobody enforces, is a **REJECT** of the whole change that introduces it — this is the I1 shape of this surface (`ADR-029:174`), applied to the catalog↔enforcement pair. The check is a paired-consistency assertion over (catalog keyset) × (middleware keyset), runnable in CI and in the suite; it fails closed like everything else in this ADR. **At HEAD no such test exists, no such middleware exists, and no such catalog exists** — the lock is owed to the build, not claimed present. Owner for the Enforcement-surfaces row: **backend-dev** (authors the lock test with the entitlement middleware) with **backend-qa** (the refuse-paths suite carries it); trigger: dispatch of the entitlement-enforcement build.

## Enforcement surfaces

Named honestly, including current state — **none of the entitlement gates below is built; every row's state column says so**:

| Seam → check | Failure direction | Audit / measurement hook | HEAD state |
| --- | --- | --- | --- |
| Platform API seam → plan-check middleware binds `(tenant_id, feature, unit, period, count)`; every billable action emits the attribution row | refuse 4xx + notice (never allow) | attribution row per billable action; D6 audit row on refuse and allow | **does not exist**; no middleware, no meter, no catalog |
| Search handler entry (`pipeline_wiring.go:133`) → `search_queries_per_day` meter check before retrieval | block with notice + renegotiation link | meter row (tenant_id, feature, period, count) + D6 audit on block | meter **not built**; search path exists (`SemanticRetrievalGRPCServer.Search`) |
| Search visibility gate (`ranking/search_gate.go:175`) → scope resolution feeds the same seam | refuse (uniform refusal, `searchNotPermitted` — never an oracle) | existing scope-resolution audit | exists at HEAD (visibility, not envelope) |
| SFU allocate (`apps/signal` room_map / room_lifecycle; `csprng.rtc.v1.Rtc/CreateRoom`) → `sfu_minutes_per_month` meter check at allocation | block at ceiling + notice | meter row per allocated minute-block + D6 audit on block | meter **not built**; allocate seam exists |
| Recording ingest path → `recording_gb` meter/refuse; playback gate (entitlement AND ADR-026 key-hierarchy gate — both required, neither sufficient) | refuse upload (ingest) / refuse playback (entitlement; keys fail separately) | meter row + D6 audit on block | **not built** (ADR-026 owns the key gate; consent seam `recordingconsent/consent.go` exists) |
| Recording tier select (`session-recording.md:21-28`) → `recording_option_b` flag | degrade to Option A, loudly labelled | D6 audit on degrade | flag **not built** |
| Embedding path (`embedding_client.go` / `provider_embeddings_writer.go` / `apps/ai`) → `embedding_ops` meter check | block at ceiling | meter row + D6 audit on block | meter **not built**; path exists |
| Provider-seat gate (`tenant_invite.go:133` `AcceptInvite`; provider journey `service.go`) → `provider_seats_per_month` check at admission | refuse admission past quota | D6 audit on refuse; membership row written only under quota | quota **not built**; seam exists |
| Consumer-count gate (`authz/enrollment.go`; `tenant_template.consumers` `:152`) → `marketplace_consumers_per_month` check at admission | refuse next consumer admission | D6 audit on refuse | quota **not built**; seam exists |
| Tenant API seam → marketplace entitlement gate (member member-only actions; consumer consumer actions; **provider-boost windows honoured only at rank-time** via `ranking.go:257`) | refuse member-only / consumer action; rank-time: window not applied | D6 audit on refuse/grant; membership grant/revoke rows | gate **not built**; rank seam exists |
| Rank-time boost window application (`ranking.go:257`, `tenant_policy_filter` layer `:18`) → window honoured or not | window not applied (unboosted order) | rank audit layer trace (`LayerTrace`) records the policy layer's verdict | window **not built**; trace exists |
| Transcript seam → `transcript_minutes` meter | block at ceiling | meter row + D6 audit | **not built** (no transcript service at HEAD) |
| Analytics read seam → `analytics_dashboard` flag | 403 + upgrade notice | D6 audit on refuse | **not built** (design `b2-tenant-analytics.md`) |
| Verification pipeline entry (`providerjourney/service.go:51-54`, `:125-129`) → `verification_as_service` flag | refuse at pipeline admission | D6 audit on refuse | flag **not built** (internal verification seam exists) |
| Support-route seam / Enterprise admission (`monetization.md:95`) → `priority_support` / `dedicated_support` / `custom_integrations` / `sso_sla` | upgrade-only path | D6 audit on refuse | **not built** (sales-led) |
| Platform catalog ↔ middleware ↔ lock test (`PlanCatalogLock`, D8) | REJECT on mismatch | lock-test run in CI + suite | **not built**; owner backend-dev (D8); trigger: enforcement build dispatch |
| Appeal path (`TKT-247`) | **never gated** — appeal reachable by any participant regardless of entitlement | appeal audit (existing appeal mechanism's own rows) | unaffected by this ADR; invariant recorded, not implemented here |
| Entitlement/plan read at any browser journey surface → mask-only envelope (D4) | mask renders; raw grant never renders | mask-only log tuple `(tenant_id, feature, verdict)`; no audit requirement on reads beyond D6 blocks | mask discipline exists in class (ADR-041 pattern); entitlement mask **not built** |

## Alternatives rejected

| Rejected option | Why rejected |
| --- | --- |
| Per-org paywall of the 2026-09-07 text (billing-engine per-org tiers) | Rejected 2026-11-12: the billing engine was rejected at ADR-008 (`ADR-008` header + provider table); the per-org tier numbers were illustrative ($0/$49) and unpriced; and the per-org shape contradicts the two-MoR frozen record (`TKT-093:58-63`; `ADR-029` D1/I1). Kept as a name only, inside the dated supersession rows — it is the thing D5 supersedes. |
| Platform owns **both** catalogs | Rejected 2026-11-12: kills tenant sovereignty over the tenant's own marketplace (memberships, provider boosts, consumer passes), is unsellable as a white-label product, and contradicts the tenant-is-MoR-on-B2C leg. |
| Tenant owns **both** catalogs | Rejected 2026-11-12: inverts platform authority — the platform could not enforce its own plan boundaries (its envelopes, its operator capabilities) against its own enforcing seam; the platform leg ceases to exist. |
| Licensing copies (producer model) | Rejected 2026-11-12: copying entitlement state per producer/seat breaks custody isolation across tenants — one catalog mutation would fork into N unenforceable copies; the envelope must be centrally authoritative at both seams. |
| Per-group envelope in two layers with a shared runtime (one runtime serves both layers' checks) | Rejected 2026-11-12: diverges under every failure scenario that matters (one leg's outage becomes both legs' failure; one leg's cache becomes both legs' cache) and re-derives this decision next quarter — recorded as the standing alternative this ADR exists to preclude. |

## Consequences

### What becomes true

- Both legs are fail-closed: a breach on either leg is a refusal with notice and an audit row, never a degradation.
- The envelope is spelled out as **named meters with a concrete gate point each** (D7), bound at the handler, not at a generic middleware.
- Provider ranking boosts are legitimate tenant commerce — the tenant sells promoted windows, the platform sells none (parent ruling 2026-11-12); the boost is applied only at rank-time via the tenant gate.
- The platform cannot grant to C-side actors; the tenant cannot exceed its platform envelope; the `PlanCatalogLock` makes catalog↔enforcement drift a build failure, not a review comment.
- Appeal access (`TKT-247`) remains reachable by any participant regardless of entitlement state — appeal is never a gate point.
- SaaS plan binding has an ownership ruling to dispatch against — `TKT-316h`'s blocker ("no accepted ADR binds the ownership question") is supplied by this ADR's `proposed` text, subject to its acceptance.

### What becomes harder — evidenced, not hedged

1. **The platform now carries a metering write on the hot path.** Count this, attribute this, emit this — for every billable action at every named seam. This is the price of D3 and it is real. It is bounded by design: **no gratuitous O(N) table churn** — the meter is an **aggregated counter buffer** (per-process, per-`(tenant_id, feature, period)`), flushed on a bounded interval and on count threshold, with the flush writing the aggregated counts, not the per-action events; the per-action attribution is reconciled at flush. A missed flush is an **alert**, not a silent undercount; the buffer is lossy only under process death, and the flush interval is the documented recovery bound.
2. **The audit row volume grows** (D6): every allow and every refusal on every gated seam writes one. The refuse path is the rare path; the allow path is not — the flush-amortized meter plus the D6 audit on blocks (and on grants/revokes) is the load shape that must be sized, not guessed.
3. **Two gate implementations now exist where one was sketched** — the platform plan-check middleware and the tenant marketplace gate. They share the mask-only discipline, the fail-closed class and the audit shape, and they share **no** state: each is authoritative for its own layer, and neither reads the other's catalog.
4. **One new invariant with no test yet** (D8): a review that passes an unenforced catalog key ships a false surface. The lock is named as owed with owner and trigger rather than asserted present.

### What breaks

- Any feature that assumes a **single-layer entitlement** (the 2026-09-07 shape — one middleware, one cache, both layers) is unsound under this decision. **Nothing on record verifies that such a feature exists at HEAD** — there is no entitlement middleware at HEAD at all (measured, Context pin 13) — so nothing is broken by this ADR today; the assumption is forbidden from here forward.
- The `TKT-316h` execution context ("must not dispatch against an ADR whose ownership ruling is absent") stays blocked on **acceptance**, not on this text's existence.
- Enterprise SSO/SLA and the other Enterprise-admission rows exist in the inventory as `flag`s over an **unbuilt** seam; a tenant sold Enterprise today is admitted by hand, not by gate — recorded as a gap with owner, not as a capability.

## Deferred

| # | Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- | --- |
| D-1 | **Plan UI rides the billing page tickets** (`TKT-316a`/`TKT-316b`) — plan select, confirm/change, mask-only read, "effective next cycle" copy | frontend-lead | any entitlement state rendering at journey surfaces (D4) | `TKT-316a`/`TKT-316b` dispatch (316a already carries the billing step) |
| D-2 | **Per-plan assignment** — which plan buys which entitlement, at what tier; **the concrete meter constants and reset periods**; **the grandfathering rule on tier change** (one row per amendment-D item) | **product** | filling in D7's rows against real plans; the R1/R2/R5 enforcement | the R1/R2/R5 rulings recorded in their tickets, then this ADR's user acceptance |
| D-3 | **Pricing** — never this ADR's; R-number lane | **product** | every price cell anywhere | product's ruling (R-numbers) |
| D-4 | **Enterprise renegotiation policy** — trigger, process, who signs; **the Enterprise floor** | **product** | any Enterprise sale past the flat-rate pin (`monetization.md:95`) | Enterprise pricing ruling |
| D-5 | **The envelope's administrative override** — who may renegotiate, at what step, and how the explicit deny/grant rows are written | **backend-auth** | any first renegotiation flow | first renegotiation dispatch |
| D-6 | **Provider-promotion purchase seam** — the tenant-side commerce lane that sells boost windows | **backend-lead** (+ product for the commerce policy) | provider_ranking_boost rows (D7.2) going live | dispatch of the tenant-marketplace commerce lane |
| D-7 | **Percent-of-deposit vs percent-of-session-fee base** — the capture base for the booking fee | **product** (with `TKT-316f`) | the fee-application commit | product ruling recorded in `TKT-316f` or its successor |
| D-8 | **Meters not yet built at HEAD** — `search_queries_per_day`, `sfu_minutes_per_month`, `recording_gb`, `transcript_minutes`, `embedding_ops`, `provider_seats`, `marketplace_consumers` | **product** + **backend-dev** | every meter row of D7 enforced for real | dispatch of the metering-seam build |
| D-9 | **`PlanCatalogLock` test** — catalog keyset × middleware keyset paired-consistency assertion, CI-runnable | **backend-dev** + **backend-qa** | D8 as an enforceable invariant | dispatch of the entitlement-enforcement build |
| D-10 | **Enterprise SSO/SLA seam** (rows exist as flags over an unbuilt seam) | **backend-dev** + **security** | `sso_sla`, `custom_integrations` enforcement | first Enterprise contract with SSO/SLA clause |
| D-11 | **Recording Option B ship** — per-client POV recording; ADR-026 owns the key construction; this ADR never decides it | **backend-lead** (ADR-026 lane) + **TKT-182** | `recording_option_b` ceasing to degrade to Option A | `TKT-182` (pairwise-or-MLS) closes; ADR-026 as gate |
| D-12 | **Provider-verified surfacing passes** — tenant-side verified-badge commerce | **product** + **backend-lead** | `verified_placement` and `verification_as_service` (tenant side) going live | tenant-marketplace commerce lane dispatch |
| D-13 | **Session-recording two-tier** — permanently out of scope here | **ADR-026** (+ `session-recording.md`) | nothing in this ADR | never, in this ADR |

## Review record

The 2026-09-07 text carried **no Review record** — it sat unreviewed at `proposed`, and ADR-029's decision log records it as the cautionary case. There are therefore **no prior rows to preserve byte-identically**; the append-only discipline this section records binds from this row forward.

| Date | Reviewer | Verdict | Items raised / disposition |
| --- | --- | --- | --- |
| 2026-11-12 | architect (author, no grade) | **NOT YET REVIEWED — full re-read required** | Re-scope landed 2026-11-12 (this revision; the 2026-11-12 amendment — the D7 inventory and D8 PlanCatalogLock — landed in the same commit). Reviewers owed by the tags: `security` + `backend-lead`, both FULL reads of the whole text, not delta checks; floor ≥B− per the house rubric (below). `Status` stays `proposed` until both ACCEPT and the Supervisor promotes; **acceptance is the user's alone**. |

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades its own domain's half and names it; the overall grade is the **lowest** half grade. The six criteria, as they bind this text:

| Criterion | What must be true of this ADR |
| --- | --- |
| A — Context | every HEAD claim cited, not re-derived; the two-MoR ruling, ADR-008/026/041 pins, the paying-only ruling and the HEAD absence of any entitlement code are all cited at measured locations |
| B — Goal | the goal is stated once, precisely: per-layer ownership + both legs fail-closed + supersession, and nothing more |
| C — Substance | each rule reachable (a named seam exists at HEAD or is named-as-absent with owner and trigger) and expressible (the failure direction is a concrete refusal class) — the D7 inventory is the reachability ledger for this criterion |
| D — Alternatives | every rejection carries its date and its reason (the five above); no reason-free row |
| E — Deferred | every open row carries owner, blocks and trigger (D-1…D-13); nothing implicit |
| F — Exposure | fail-closed throughout; the exposure windows that exist (no gate built; Enterprise SSO admission unenforced; metering buffer loss on process death) are stated, owned and triggered — never papered over |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Re-scope ADR-012 in place, wholesale — the 2026-09-07 per-org paywall text is **superseded**, not amended; D1–D6 are fresh numbers; D7/D8 added by the amendment of the same date | User ruling 2026-11-12 (recorded from conversation, carried in `TKT-355`): "begin the re-scope"; the paying-only ruling (tenant plans paid-only; free C-side joins; tenant resells its own catalog; provider ranking purchase is tenant revenue; platform never collects from C-side actors or providers — only the tenant, on the B2B leg). The old shape contradicts ADR-008 and the two-MoR frozen record; a partial fix would leave the contradiction live. In-place re-scope preserves the artifact id (`ADR-012`) and the tag routing. The amendment (2026-11-12, user ruling: "the ADR should also pin the entitlements and gated features — the inventory, not the assignment") lands in the same commit: D7 (named-key inventory, extensible) and D8 (`PlanCatalogLock`), numbered after D6; per-plan assignment, meter constants, reset periods, grandfathering and pricing remain product's (D-2…D-4) and are recorded as non-decisions. | (1) Cut a new ADR and delete this one (rejected: same body of text with a new id; the artifact id and the reviewer routing would both fork for zero gain). (2) Incremental amendments to the old text (rejected: partial fixes are this repo's most common failure mode — the old tags, the old pricing cells and the old middleware sketch would each survive unexamined). (3) A single-layer entitlement design with two configuration tables (rejected: that is the 2026-09-07 failure with new tables — the enforcement must follow MoR per layer, with independent authority). (4) Deciding per-plan assignment here (rejected: pricing/plan composition is product's ruling (R-number lane); this ADR assigns nothing). (5) A new lettered sibling ADR-012a for the inventory (rejected: one artifact keeps the tags, the record and the gate in one place; siblings fork the archaeology). |
| 2026-11-12 | The **`architecture` tag is absent** and stays absent; routing is `security` + `backend-lead` only | The decision is about which layer owns which matrix and at which seam it is enforced — a backend/security concern, not a structural one; `docs/adr/README.md` routes `architecture`-tagged decisions to `architect`, and the author of this ADR is `architect`. Adding the tag would both self-route and mis-describe the decision's substance. The `backend, security, access-control` set routes exactly the two full re-reads this re-scope needs. | Keeping `architecture` in the tags (rejected: self-routing and mis-description — cf. the ADR-029 escalation). Retagging to `backend, frontend, payment` (rejected: `payment` mis-routes money questions this ADR declines to decide). |
| 2026-11-12 | **Supersession of the 2026-09-07 text — no decision number survives** | `D5` in this revision: the old text encoded a billing-engine-backed per-org paywall with illustrative prices; ADR-008 rejected the engine; `TKT-093:58-63` and `ADR-029` D1/I1 rejected the single-leg monetization the paywall presumed. Append-only supersession (a dated row, the old text read as historical context via D5) is the honest form; a rewrite of the old record would destroy the very audit trail the row exists to carry. | Editing the old text's pricing cells in place (rejected: deletes the record of what was decided when). Retaining the old text as a "named alternative" in the current body (rejected: an alternative rejected with no force and no price is noise, not a record — the dated supersession row carries it). |
| 2026-11-12 | Both legs fail-closed; envelope breach blocks the NEXT request with notice; no soft block, no degrade | Authoritative decision: a gate that sometimes allows is not a gate. The envelope is a boundary, not a target; the over-envelope tenant's next request is refused with a renegotiation path, and the refusal is alerted and audited (D2/D3/D6). | Warn-then-allow (rejected: trains the system to be lied to); delayed degrade (rejected: a scheduled breach is an admitted breach); silent clamp (rejected: stored state lies about effective policy — the ADR-029 I6 lesson restated). |
| 2026-11-12 | Provider ranking boosts are tenant commerce; the platform sells no ranking slots | Parent ruling 2026-11-12 (`TKT-355` Background); consistent with `monetization.md:173` and `ADR-029` D1/I1. The boost applies only at rank-time through the tenant gate (D2/D7.2) — not at query time, not at render time, never on the platform leg. | Platform-sold ranking slots (rejected: a C-side sale by the platform — forbidden; `TKT-093:58`). Boost applied at query time (rejected: not what was sold — promoted placement is a rank-time effect; applying it earlier grants visibility the window never bought). |
| 2026-11-12 | `D7` inventory rows name HEAD seams honestly — rows with no HEAD seam are marked **not built** with owner+trigger (Deferred D-8…D-11); none is asserted live | The inventory is a contract at ADR altitude; asserting a seam that does not exist would be the exact defect class (rules with no carrier) this repo's review loops exist to catch. Every row was re-measured 2026-11-12: `pipeline_wiring.go:133`, `search_gate.go:175`, `ranking.go:257` (`tenant_policy_filter` `:18`), `tenant_invite.go:133`, `authz/enrollment.go`, `000001_init.up.sql:152`, `embedding_client.go`, `providerjourney/service.go:51-54`/`:125-129`, `recordingconsent/consent.go`, `session-recording.md:21-28`, `ADR-026:146`, `b2-tenant-analytics.md`, `provider-card.tsx`; `apps/signal` RTC room lifecycle. Meters, flags, gates: none live at HEAD (Context pin 13). | Writing "future row" placeholders without measurements (rejected: an unmeasured inventory is a wish list). Deleting the unbuilt rows (rejected: the inventory would then not name the gate points, which is its entire purpose). |
| 2026-11-12 | `PlanCatalogLock` — catalog keyset × middleware keyset paired-consistency assertion; unenforced catalog key or unenforced enforcement = REJECT | The fail-closed rule applied to this surface itself (the I1 shape): a catalog that names a feature the middleware does not check is a false promise to the buyer; an enforcement with no catalog row is an unowned control. Both are rejects. No test exists at HEAD (D8 names owner backend-dev + backend-qa and trigger: the enforcement build dispatch). | A review-time checklist (rejected: checklists drift); a linter on the Go keyset only (rejected: catalog rows live outside Go; the assertion must span the pair). |

## References

- `docs/tickets/TKT-093-marketplace-settlement-model.md` — two-MoR ruling, 2026-10-05 (`:58-63`, `:115`, `:117-128`). The source ruling; cited, not re-derived.
- `docs/adr/ADR-029-settlement-merchant-of-record.md` — round 9 (2026-11-12); D1/I1/I4 (`:174`, `:201`), D2/I2 (`:176-189`), D4/D4c (`:209-233`), the invariant-index numbering note (`:164`). Read for the two-MoR binding text only; this ADR does not edit it.
- `docs/adr/ADR-008-payment-provider.md` — Stripe only; Kill Bill rejected (header; provider table; "No JVM overhead"). This ADR reintroduces no billing engine.
- `docs/adr/ADR-026-recording-key-hierarchy.md` — recording two-tier and the Option A/B split (`:146`); this ADR decides only the platform-capability/meter rows.
- `docs/adr/ADR-041-tenant-admin-journey-transport.md` — plans as a journey object (`patchTenant(slug, { plan })`, `:139`); mask-only reads (`:147`); D10/D11 mask-only and integration lanes (`:157`, `:173`, `:190`).
- `docs/architecture/monetization.md` — `:10` (B2B-only platform revenue), `:56-57` (session fee — providers earn 100%; the platform receives nothing), `:62-64` (booking fee: the tenant sets, keeps and refunds; the platform receives nothing), `:95` (Enterprise TBD per tenant), `:97` (per-tenant configurable note), `:132-133` (guardrails: 0–15% band; 3 fixed tiers, custom naming), `:173`, `:190-194` (the UNRESOLVED C-side rows). Line numbers verified at HEAD 2026-11-12.
- `docs/architecture/marketplace-settlement-model.md` — `:56-57` (charge flow), `:63` (session fee), `:64` (booking fee — Tenant revenue (MoR)), `:65-67` (C-side subscriptions UNRESOLVED; Enterprise platform revenue), `:296-301` (Enterprise tier), `:298` ("3 fixed tiers" / "custom naming"). Derived text; no decision is re-derived from it here.
- `docs/adr/ADR-007-booking-scheduling-engine.md` — referenced for the booking/payout FSM only (`:122-183` §2.x `COMPLETED` terminal; `:494-501` §5.1 refund tiers; `:306-334` §3.3 `BookingCancellationWorkflow`). This ADR does not amend ADR-007.
- `docs/tickets/TKT-316a-tenant-admin-onboard-core-build.md`, `TKT-316b-tenant-admin-integrations-build.md`, `TKT-316e-tenant-admin-booking-fee-stub.md`, `TKT-316f-booking-fee-schema-and-live.md`, `TKT-316h-saas-connect-subscriptions.md` — entitlement-adjacent tenant tickets (plans, fee config, SaaS subscriptions). **None is edited by this ADR.**
- `docs/tickets/TKT-247-recording-appeal-break-glass.md` — the appeal mechanism invariant: **appeal access is never gated by entitlement**; recorded as binding on this ADR (Context pin 14; Enforcement surfaces).
- `docs/adr/ADR-041` `D12` + `docs/tickets/TKT-316h-saas-connect-subscriptions.md` — the SaaS Connect lane this ADR's acceptance unblocks; nothing here widens ADR-041's `patchTenant(slug, { plan })` surface.
- `docs/adr/README.md` — the review rubric and the `architecture`-tag routing (`:9-10`); the reason this ADR carries no `architecture` tag.
