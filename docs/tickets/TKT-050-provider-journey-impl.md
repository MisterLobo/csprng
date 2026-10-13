# Ticket: Provider journey implementation — invite accept + profile + availability

- **Type:** feature
- **Tags:** frontend, backend
- **Status:** draft
- **Blocked by:** TKT-049 (tenant invite issuance — provider P1 consumes the T2 invite link)
- **Responsible agent:** backend-lead
- **Created:** 2026-09-07
- **Linked sessions:** `docs/sessions/2026-09-07.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §1 (availability model), [ADR-011 tenant provisioning](../adr/ADR-011-tenant-provisioning.md) (tenant-scoped invites)
- **Linked tickets:** TKT-044 (mockups), TKT-045 (auth: provider-invite-accept, SSO), TKT-049 (tenant journey — invite source)

## Goal

Ship a working provider onboarding journey: invite-link landing → profile setup → block-based availability configuration, all backed by real tenant-scoped APIs, so that onboarded providers with saved availability become discoverable/bookable supply for the client journey (TKT-051).

## Background / context

- **Mockups (TKT-044, done):** `docs/design/onboarding/provider-invite.html` (P1: org name, role acceptance, initial profile capture, Pro-features soft upsell), `provider-profile.html` (P2: display name, bio, avatar, service types, timezone), `provider-availability.html` (P3: Mon–Sun block grid, time ranges, buffer minutes, timezone display per ADR-007 §1.1), `provider-availability-mobile.html` (P3M), flow map in `docs/design/onboarding/README.md` (T2 invite link → P1 → P2 → P3 → provider dashboard; tenant T2 views pending invites).
- **Auth-adjacent mockups (TKT-045, done):** `docs/design/auth/provider-invite-accept.html` (org-context banner, accept/decline, existing-account prompt, privacy banner) and `sso-login.html` (tenant-scoped SSO entry) — provider invite acceptance must honor these patterns (org context before auth round-trip, generic errors, OPAQUE loading state).
- **TKT-044 decision (carried forward):** providers don't self-register; they receive tenant-admin invites (tenant isolation model). Implementation must enforce this — no open provider signup.
- **ADR-007 §1 (accepted):** block-based availability (`availability_block`: provider_id, org_id, day_of_week, start/end_local, timezone, buffer_minutes, is_active), slot generation at query time (not stored), override blocks for vacation/one-offs (`availability_override` with `is_blocking`), buffer gaps, IANA timezone rules. Data additions in ADR-007 §7 (`availability_blocks`, `availability_overrides`, `provider_settings` with `slot_duration_minutes`, `org_booking_policies`).
- **Upstream dependency:** TKT-049 builds invite issuance from tenant step 2. This ticket consumes those invite links; it cannot be tested end-to-end until TKT-049 ships invite records.

## Scope

- In scope:
  - Frontend: implement P1–P3 pages from mockups (`provider-invite`, `provider-profile`, `provider-availability` + mobile variant) as real app pages, including TKT-045 invite-accept patterns (org-context banner, accept/decline, existing-account path).
  - Backend: invite-acceptance API (verify token, bind provider identity into the inviting tenant's scope, enforce expiry semantics — TKT-044 deferred expiration UX, so record the chosen rule).
  - Backend: provider profile CRUD (display name, bio, avatar, service types, timezone) tenant-scoped per ADR-011 isolation.
  - Backend: availability CRUD per ADR-007 §1/§7 (weekly blocks, override blocks, `provider_settings.slot_duration_minutes` + buffer), with validation (e.g. end > start, day 0–6, slot duration divides block window).
  - Frontend: availability grid editor (add/edit/delete blocks, override creation) + mobile editor, persisting to API (no mock blocks).
  - Provider-dashboard post-state (profile complete + availability set + visible/accepting-bookings flags) sufficient for TKT-051 discovery to query.
  - QA gate per repo rules (`go test ./...`, `go vet ./...`, ≥60% coverage for touched `internal/` packages).
- Out of scope / non-goals:
  - Tenant journey (wizard, provisioning, invite issuance) — TKT-049.
  - Client journey (signup, discovery, booking/confirmation) — TKT-051.
  - Booking state machine / payment / reminders (ADR-007 §§2–3, §5) — exercised by TKT-051, not built here (availability query path only as needed for "visible to clients" flag).
  - Kill Bill deposit capture; passkey enrollment (P1 per TKT-045).

## Plan

1. **backend-lead:** define invite-accept + profile + availability API contracts (token format/expiry, tenant scoping, validation rules) consistent with ADR-007 §1/§7 and ADR-011 isolation.
2. **backend-lead:** implement invite-acceptance (token verify, tenant bind, accept/decline, expiry handling) against TKT-049 invite records.
3. **backend-lead:** implement profile CRUD + availability CRUD (blocks, overrides, provider settings) with migrations for `availability_blocks`, `availability_overrides`, `provider_settings`.
4. **frontend-lead:** build P1–P3 real pages (invite landing with org context, profile form, availability grid + mobile editor), wired to the APIs above.
5. **frontend-lead + backend-lead:** wire provider-dashboard post-state; verify a provider with saved availability surfaces as bookable supply for TKT-051 discovery queries.
6. **backend-testing:** run `go test ./... -coverprofile=coverage.out`, review coverage; **backend-qa:** run `go vet ./...`; fix until green.
7. **backend-lead:** record invite-expiry rule + any ADR-007 schema deltas in Decision log; unblock TKT-051.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                          | Reasoning                                                                                                                                                                                                                                                                                                                                                    | Alternatives rejected (and why)                                                                                                                                                                                                                                 |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-07 | Sequence this ticket after TKT-049 (Blocked by 049)                                                                                                                                               | Provider onboarding consumes tenant invite issuance (T2 → P1 link) and requires a provisioned tenant scope (ADR-011 namespace/schema) to bind the provider into. Building before TKT-049 would mean stub tenants/invites and invite-acceptance rework once real issuance lands.                                                                              | Parallel/stubbed invites (rejected: acceptance logic would be validated against throwaway fixtures)                                                                                                                                                             |
| 2026-09-07 | Sequence before TKT-051 (client books provider supply)                                                                                                                                            | Client discovery/booking needs real provider supply with saved availability (ADR-007 blocks → generated slots). Provider supply must precede client booking, otherwise TKT-051 tests against fake providers.                                                                                                                                                 | Client-first with fake providers (rejected: booking engine validated against mocks, hides availability-shape bugs)                                                                                                                                              |
| 2026-09-07 | Invite-only provider entry (no open signup)                                                                                                                                                       | Carries forward the TKT-044 decision: tenant isolation requires providers to join via admin invite; open signup would break the namespace/schema scoping model.                                                                                                                                                                                              | Self-service provider registration (rejected: breaks ADR-011 tenant isolation)                                                                                                                                                                                  |
| 2026-09-12 | [Registration model] Partner form consumes the TKT-049 T2 invite token (token = authority, slug-in-URL = routing/display only); no-token submissions go to approval queue or reject, never attach | The invite token is the capability that authorizes the tenant bind; the slug in the URL is a routing/display hint only, never authority. A submission presenting a valid token attaches to the inviting tenant scope; a submission with no token carries no proof of invitation, so it can only go to the approval queue or be rejected — it never attaches. | Slug-as-authority / bare-slug attach (rejected: slug is an enumerable identifier, not an unguessable capability — breaks tenant isolation); auto-attach of no-token submissions (rejected: open provider signup by another name, contradicts invite-only entry) |
| 2026-10-13 | (backend-doc) Pin uniform onboarding per TKT-103 colon 53 against the two rows above without rewriting them. Uniform self-join intake is the default for all providers. Org-member tenant-attach still requires the invite capability. Solo independents self-join with evidence and no invite. A tenant B2 admin may close self-serve intake for their own tenancy per TKT-234 colon 152. P1 invite-accept is the unchanged org-member path. | Supervisor-reconciled rule keeps the invite token as the org-member attach authority while removing it from the solo critical path. The vertical decides what proof is required never whether one may join. Code complies per enrollment.go audience table with no vertical branch and colon 1158 citing TKT-103. | Invite-gated solo entry retained (rejected, contradicts the uniform default and excludes legitimately licensed but uninvited providers). No-token auto-attach (rejected, open signup by another name, already barred by the 2026-09-12 row above). |

## Acceptance criteria

- [ ] P1 page live: opening a real TKT-049 invite link renders org context (tenant name, role badge) from API; accept binds the provider into the inviting tenant scope; decline is recorded; expired/invalid tokens show a safe error (no account/org enumeration).
- [ ] P2 page live: profile form (display name, bio, avatar, service types, timezone) persists via API tenant-scoped; reload reflects saved values (no mock data).
- [ ] P3 page live: availability block grid (Mon–Sun, start/end, timezone, buffer minutes) supports add/edit/delete via API; validation rejects bad blocks (end ≤ start, bad day/timezone, slot duration not dividing window).
- [ ] Override blocks live: provider can create blocking (vacation) and non-blocking (extra availability) overrides per ADR-007 §1.3; stored and returned correctly.
- [ ] Provider with completed profile + active blocks is flagged visible/accepting-bookings and appears in the supply query that TKT-051 discovery will consume.
- [ ] Mobile availability editor (P3M) persists blocks correctly at ≤480px.
- [ ] No mock data anywhere in the provider journey (invites, profile, blocks all from APIs).
- [ ] `go test ./...` passes and `go vet ./...` is clean; coverage gate met for touched `internal/` packages.

## Verification

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
# manual: accept a real TKT-049 invite → set profile → save blocks + override → confirm provider surfaces as bookable supply
```

## Risks / open questions

- **Risk (blocked on TKT-049):** invite token format, issuance API, and tenant-scope binding are defined in TKT-049. Any drift there breaks P1 acceptance — track TKT-049 Decision log for the canonical contract.
- **Risk (TKT-048 upsert-vs-update drift, inherited):** provider records live inside the tenant schema/scope created by provisioning; if the tenant identity model changes while reconciling the upsert drift (see TKT-049 Risks), tenant-scoped provider writes must follow. Confirm scope key before building migrations.
- **Risk (availability/booking engine readiness):** ADR-007 §7 tables and §1.2 slot generation may not be implemented yet — this ticket needs at least the schema + CRUD; full slot-generation correctness is proven in TKT-051. If the engine lags, P3 persists blocks but "visible supply" cannot be verified end-to-end.
- **Risk (invite expiration):** TKT-044 deferred invite-link expiration UX (mockup shows "pending" only). This ticket must choose and enforce a rule (TTL + expired-state UX) — record it in the Decision log.
- **Open question:** multi-service providers with per-service slot durations (`service_slot_durations` JSONB, ADR-007 §8.3) — v1 single default vs per-service editor? Propose single default now, per-service later; confirm with product.
- **Open question:** avatar upload storage path (object store vs inline) — undecided; pick simplest tenant-safe option and record it.
