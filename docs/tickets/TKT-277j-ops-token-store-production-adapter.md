<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277j — Ops token-store production adapter reading Core pending admin invites

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Blocks:** [TKT-277g end-to-end verification](TKT-277g-end-to-end-verification.md) (its composed-accept proof assumes a wired store)

## Goal

The Ops admin accept endpoints resolve a CLI-issued `b2.org_admin` invite token to a tenant-scoped `AdminInviteRecord` (tenant id, role, bound email, expiry), served by a production adapter behind `IAdminInviteTokenStore` that registers Core `public.pending_admin_invites` rows keyed by token hash, so a CLI-issued invite link returns a view/accept instead of `invite_not_found`.

## Background / context

- [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (done) landed the edge-side capability seam: `IAdminInviteTokenStore` with the `InMemoryAdminInviteTokenStore` implementation that ships EMPTY and fail-closed ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L64), [AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L95)). Its 2026-11-04 decision row records the deferred production adapter explicitly: "the production adapter that forwards to it once exposed over gRPC plugs in behind the same interface" — no Core gRPC accept surface exists, so the adapter was left unwired.
- The store is registered empty at composition: [TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs#L54). Production code calls `Add` only from tests ([SessionFixation.cs](../../apps/ops/Tests/SessionFixation.cs#L56), [AuditAttribution.cs](../../apps/ops/Tests/AuditAttribution.cs#L158)).
- The admin CLI ([TKT-315](TKT-315-admin-b1-resend-invite-cli.md), done) issues `b2.org_admin` invites into Postgres `public.pending_admin_invites` — a different store than the edge's in-process dictionary. The issuance write is `INSERT INTO public.pending_admin_invites (...)` ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L176)); the row shape is `PendingAdminInvite` ([pending_admin_invite.go](../../apps/core/internal/models/pending_admin_invite.go#L57)).
- Result, observed end-to-end 2026-11-05: a CLI-issued invite link hits the accept endpoints (`GET /v1/invitations/{token}`, `POST /v1/invitations/{token}/accept`, [TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs#L87)) and returns `invite_not_found`, because `TryView`/`TryAccept` hash the presented token ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L192)) and find no record in the empty store.
- No existing ticket owns this gap: [TKT-277d](TKT-277d-journey-rest-reimplementation.md) deferred it, [TKT-315](TKT-315-admin-b1-resend-invite-cli.md) owns CLI issuance only, and [TKT-277g](TKT-277g-end-to-end-verification.md) assumes the composed accept works but has no store step.

## Scope

- In scope:
  - A production adapter implementing `IAdminInviteTokenStore` (plus its hosted registration path) that registers `public.pending_admin_invites` rows into the edge store keyed by `AdminAcceptDenial.HashToken(token)` ([AdminAcceptDenialAudit.cs](../../apps/ops/AdminEdge/AdminAcceptDenialAudit.cs#L63)) with tenant id (resolved from the row's `tenant_slug`), role, bound (normalized) email, expiry, and unconsumed marker.
  - Composition wiring in `AddTenantJourney` so the production adapter replaces the empty in-memory registration while tests keep the in-memory seam.
  - Tests for registration, view/accept happy path on a CLI-shaped row, and generic denial on unknown/expired/consumed tokens.
- Out of scope / non-goals:
  - Edge capability logic (`AdminInviteAcceptService.TryView`/`TryAccept`/`TryDecline`, `AdminSurfaceRoles`, `AdminAcceptDenials` generic-denial discipline) — consumed unchanged.
  - Core issuance (`PendingAdminInvite` model, migration `000026_pending_admin_invites`, `AcceptInvite`/`DeclineInvite` in `tenant_invite.go`) — consumed read-only; the backend accept path stays unchanged.
  - The admin CLI (`apps/core/cmd/admin/send_invite.go`) — untouched; this ticket never changes issuance.
  - A Core gRPC accept surface (proto change) — not this ticket; the adapter reads rows without one (see Risks).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `IAdminInviteTokenStore` seam ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L64)) | implements the production adapter + registration path; replaces the empty singleton registration in production composition | [TKT-277d](TKT-277d-journey-rest-reimplementation.md) owns the seam shape and edge capability logic |
| `AdminAcceptDenial.HashToken` ([AdminAcceptDenialAudit.cs](../../apps/ops/AdminEdge/AdminAcceptDenialAudit.cs#L63)) | consumes for keying; never reimplements hashing | [TKT-277b](TKT-277b-accept-entry-point-security.md) owns the denial discipline |
| `public.pending_admin_invites` (Go model + migration `000026`) | reads rows (tenant slug, role, email, token, expiry) to register records | [TKT-141](TKT-141-tenant-isolated-identity.md) / Core owns the table; core issuance and `AcceptInvite` stay unchanged |
| `GET/POST /v1/invitations/{token}` endpoints ([TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs#L87)) | consumes — the adapter makes CLI-issued links resolve; no endpoint edits | [TKT-277d](TKT-277d-journey-rest-reimplementation.md) owns the endpoints |
| [TKT-277g](TKT-277g-end-to-end-verification.md) composed proof | delivers the wired store the proof assumes | the proof itself (EndToEnd suite) is [TKT-277g](TKT-277g-end-to-end-verification.md)'s, not this ticket's |

## Implementation details

- **Adapter shape (this ticket commits to issuance-time registration, not read-through).** The production adapter is a hosted registration source that reads current `public.pending_admin_invites` rows and calls `IAdminInviteTokenStore.Add` with `AdminInviteRecord(TokenHash = AdminAcceptDenial.HashToken(row.Token), TenantId = <tenants.id for row.TenantSlug>, Role = row.Role, Email = normalized row.Email, ExpiresAt = row.ExpiresAt, Consumed = false)`. `TryPeek` and `TryConsumeIf` stay synchronous over the populated store; no per-request DB read, no sync-over-async in the request path.
- **Read seam.** Because no Core gRPC accept surface exists (verified: no `AcceptInvite`/`DeclineInvite` RPC in any `proto/csprng/*/v1/*.proto`; the only accept implementation is in-process Go `AcceptInvite`, [tenant_invite.go](../../apps/core/internal/authz/tenant_invite.go#L133)), the adapter reads via a direct read-only Postgres seam (explicit column list `id, tenant_slug, email, role, token, expires_at` from `public.pending_admin_invites`, `WHERE expires_at > now()`), resolving `tenant_slug` → `tenants.id`. A gRPC read surface is the rejected alternative (recorded in the Decision log).
- **Keying and hygiene.** Records are keyed ONLY by the SHA-256 hash from `AdminAcceptDenial.HashToken`; no plaintext token is persisted in the edge store (the raw token is read from Core rows once per registration and hashed immediately). Email is trimmed + lowercased at registration, matching `TryAccept`'s normalization ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L219)).
- **Fail-closed conventions.** Unknown, expired, or consumed tokens are answered by the existing empty-store path: the adapter registers nothing for them and the service returns false, collapsing onto the ONE generic `invite_not_found` denial. Registration failures (Core unreachable, slug unresolvable) leave the store unchanged — never a fabricated accept. No test token backdoors.
- **What this ticket does NOT change.** The `AdminInviteRecord` shape, `AdminSurfaceRoles`, the `D8` consume-then-create ordering, the denial responder, and the session store are all consumed as-is. The adapter is additive: new adapter + registration wiring + tests.
- **SUPERSEDES the direct-Postgres read seam above for the bound email (2026-11-05, B1 fix): bound-email source is a Core-side decrypt surface, not `row.Email`.** The CLI writes `email` as the empty string ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L168)); plaintext lives only in `encrypted_email` (L3 `pii-email` ciphertext, `PendingAdminInvite.EncryptedEmail` ([pending_admin_invite.go](../../apps/core/internal/models/pending_admin_invite.go#L57))). Directly registering `row.Email` therefore binds an empty email and `TryAccept` denies every CLI accept ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L217)). No smaller existing seam decrypts for Ops: the only Transit-decrypt seam is the CLI's SMTP-boundary `emailDecryptor` ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L308)), callable only from the CLI seat and decrypting at the send boundary ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L468)) via `DecryptEmail` ([email_encrypt.go](../../apps/core/internal/openbao/email_encrypt.go#L77)); no proto RPC touches `pending_admin_invites` — `TenantJourneyService` exposes only slug/tenant/invitation RPCs ([tenant.proto](../../proto/csprng/tenant/v1/tenant.proto)) and is registered in Core at ([server.go](../../apps/core/internal/server/server.go#L1325)). The ticket therefore commits to a new Core gRPC `ResolvePendingInvite` RPC (proto + Core service, served on core `:50051` alongside `TenantJourneyService`) that returns, for a presented token (or its hash), `{ TenantId, Role, Email (decrypted server-side via Transit `pii-email`), ExpiresAt, Consumed }`. Core decrypts; Ops never sees ciphertext (`encrypted_email` is never returned or logged) and holds no Transit capability. Supersedes the Scope "no proto change" line struck by the 2026-11-05 Decision-log row below.
- **SUPERSEDES the direct-Postgres read seam above (2026-11-05): restated read seam (RPC fields, Ops-side keying unchanged).** The production adapter resolves each pending row via `ResolvePendingInvite` and calls `IAdminInviteTokenStore.Add` with `AdminInviteRecord(TokenHash = AdminAcceptDenial.HashToken(token), TenantId = response.TenantId, Role = response.Role, Email = normalized response.Email, ExpiresAt = response.ExpiresAt, Consumed = response.Consumed)`. Ops-side keying is unchanged — records are keyed ONLY by `AdminAcceptDenial.HashToken` and no plaintext token is stored ([AdminAcceptDenialAudit.cs](../../apps/ops/AdminEdge/AdminAcceptDenialAudit.cs#L63)). The explicit Postgres column list (`… email …`) is replaced by the RPC field set; there is no direct Ops read of the `pending_admin_invites` table for email. Fail-closed is unchanged: unknown/expired/consumed or undecryptable rows register nothing, `TryView`/`TryAccept` return false onto the ONE generic `invite_not_found` denial, and registration failures surface as an empty store — never a fabricated accept. Supersedes Plan step 1's "direct read-only Postgres seam" phrasing.
- **Registration cadence (2026-11-05, sufficiency criterion): issuance-time registration via `Add`, refreshed at startup and every 5 minutes.** The adapter registers at issuance, re-syncs on hosted startup, then refreshes on a 5-minute interval (and on demand via the same refresh entry point). A token issued after the last sync denies generic inside the window — correct but confusing — so the staleness window is capped at 5 minutes and recorded here and in `## Risks`.

## Plan

1. backend-lead: implement the production adapter (`apps/ops/AdminEdge/` or its sibling registration file) reading `public.pending_admin_invites` via the read-only seam and registering hashed records via `IAdminInviteTokenStore.Add`; wire it in `AddTenantJourney` behind production composition, keeping the in-memory store for tests.
2. backend-lead: add the named tests in `apps/ops/Tests/` — registration, view/accept happy path on a CLI-shaped row, generic denial for unknown/expired/consumed tokens, and no-plaintext-token assertion.
3. QA gate (owner: backend-testing + backend-qa + team lead): run the ticket's scoped suite with coverage (`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter"`), run static analysis (`dotnet build apps/ops/...` clean), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-05 | Cut as TKT-317, Type feature, P3, child of the ADR-027 / TKT-277 family, Blocks TKT-277g | The gap is owned by no ticket ([TKT-277d](TKT-277d-journey-rest-reimplementation.md) deferred it, [TKT-277g](TKT-277g-end-to-end-verification.md) assumes it), the accepted-decision work is otherwise blocked, and P3 (enabling work on an accepted decision) matches the family's P3 level with nothing currently broken for a live caller. | Extending [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (rejected: done — append-only records forbid rewriting); filing inside [TKT-315](TKT-315-admin-b1-resend-invite-cli.md) (rejected: CLI issuance is done; the acceptance side is a different lane) |
| 2026-11-05 | Issuance-time registration via `Add` over the populated store, sync `TryPeek`/`TryConsumeIf` unchanged | The seam's read methods are synchronous; a read-through adapter would force sync-over-async DB reads into the request path or a seam re-shape. Registration keeps `AdminInviteAcceptService` untouched and preserves the `D8` atomic check-and-consume under one lock. | Read-through per request (rejected: async DB read behind a sync interface); seeding from Core at issuance via a new hook (rejected: touches Core issuance/CLI, both out of scope) |
| 2026-11-05 | Direct read-only Postgres seam for the adapter (no gRPC read surface) | Verified in tree: no Core gRPC accept surface exists in any proto, and adding one is a proto change that widens this ticket to Core. The adapter only READS pending rows — a narrow read-only seam is the smallest honest read. The row's `tenant_slug` (not `tenant_id`) is resolved to `tenants.id` at registration, which is exactly the fact `AdminInviteRecord.TenantId` requires. | New gRPC `GetPendingInvite` RPC (rejected: proto + Core server work — a second lane, not an adapter); adapter calling Core `AcceptInvite` (rejected: that function materializes identity — it is the backend accept, not a read) |
| 2026-11-05 | Renumbered TKT-317 → TKT-277j (supersedes the "Cut as TKT-317" row above; file moved via `git mv`, ticket content otherwise unchanged) | User ruling: the Ops token-store adapter is a child of the TKT-277 family, so it must be lettered under 277 — next letter j, as a–i exist — not a top-level number. Lettered subtickets share the parent numeric ID and the ticket-uniqueness gate excludes lettered subtickets by design, so the rename is gate-clean. | Keeping TKT-317 (rejected: a top-level number misstates the family the ticket belongs to) |
| 2026-11-05 | B1 fix (supersedes the Implementation details rows naming `row.Email` and the Scope "no proto change" line; old rows left untouched): bound-email source is a Core-side decrypt surface — new Core gRPC `ResolvePendingInvite` RPC (`{ TenantId, Role, Email decrypted server-side via Transit pii-email, ExpiresAt, Consumed }`); Ops never sees ciphertext | The Goal as written is unsatisfiable: the CLI writes `email` as empty string ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L168)) and plaintext lives only in `encrypted_email` L3 ciphertext ([pending_admin_invite.go](../../apps/core/internal/models/pending_admin_invite.go#L57)), so registering `row.Email` binds `""` and `TryAccept` denies every CLI accept ([AdminInviteAcceptService.cs](../../apps/ops/AdminEdge/AdminInviteAcceptService.cs#L217)). No smaller seam exists in tree: the only Transit decrypt is the CLI SMTP-boundary `emailDecryptor` ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L308), decrypt at [send_invite.go](../../apps/core/cmd/admin/send_invite.go#L468) via [email_encrypt.go](../../apps/core/internal/openbao/email_encrypt.go#L77)), unreachable by Ops and intentionally send-boundary-only; no proto RPC touches `pending_admin_invites` (`TenantJourneyService` in [tenant.proto](../../proto/csprng/tenant/v1/tenant.proto), registered at [server.go](../../apps/core/internal/server/server.go#L1325)); Ops holds no Transit capability. Core decrypting and returning only plaintext keeps ciphertext off the Ops side. | CLI-push registration injection from the CLI seat (recorded rejected alternative: rejected because issuance stays Core-side and the CLI is not the Ops credential holder — pushing a plaintext-bound record from the CLI seat would make the issuance tool the Ops credential holder); a new Core gRPC read without decryption (rejected: returns ciphertext Ops cannot use, leaving B1 in place) |

## Acceptance criteria

- [ ] AC1 — The adapter registers a CLI-shaped pending row into the store keyed by token hash. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.RegistersPendingRow" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed RegistersPendingRow"` → exit 0.
- [ ] AC2 — `TryView` succeeds for a CLI-issued `b2.org_admin` row registered by the adapter. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.TryViewSucceedsForCliIssuedRow" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TryViewSucceedsForCliIssuedRow"` → exit 0.
- [ ] AC3 — `TryAccept` consumes the token and returns the record with the resolved tenant id, role, and bound email. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.TryAcceptConsumesCliIssuedRow" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed TryAcceptConsumesCliIssuedRow"` → exit 0. Fixture pin: a CLI-shaped row means `email = ''` in Postgres ([send_invite.go](../../apps/core/cmd/admin/send_invite.go#L168)) with the bound email arriving only via the `ResolvePendingInvite` decrypt surface (2026-11-05 B1 fix); the happy-path test seeds through that RPC seam (fake Core RPC returning the decrypted email), never an unfaithful plaintext DB row.
- [ ] AC4 — An unknown token is denied generically (false from the service / `invite_not_found` from the endpoint). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.UnknownTokenDeniedGenerically" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed UnknownTokenDeniedGenerically"` → exit 0.
- [ ] AC5 — Expired and consumed tokens are denied generically. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.ExpiredAndConsumedTokensDenied" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed ExpiredAndConsumedTokensDenied"` → exit 0. Fixture pin: as AC3 — the seeded row carries `email = ''` in Postgres and the bound email via the `ResolvePendingInvite` decrypt surface only; expiry/consumption cases vary `ExpiresAt`/`Consumed` from that same RPC seam, never a plaintext DB row.
- [ ] AC6 — No plaintext token is stored in the edge store (records keyed by `AdminAcceptDenial.HashToken` only). Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~TokenStoreAdapter.RegistrationStoresNoPlaintextToken" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed RegistrationStoresNoPlaintextToken"` → exit 0.
- [ ] AC7 — The Ops test suite stays green with the adapter wired. Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --logger "console;verbosity=minimal"` → exit 0 with `Failed: 0`.
- [ ] AC8 — Doc and ticket gates pass. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet && node scripts/gate-ticket-uniqueness.mjs` → both exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-05 | project-manager | Ticket cut: scope + command-based ACs + owner stated | Status draft; AC boxes unticked; gates run pre-commit — see `## Verification`; landing SHA appended at close |

## Files touched (TKT-277j)

- `docs/tickets/TKT-277j-ops-token-store-production-adapter.md` — this ticket (created 2026-11-05 as TKT-317, renumbered 2026-11-05; see Decision log).
- `docs/tickets/README.md` — one index row for this ticket.

## Risks / open questions

- **No Core gRPC accept surface exists.** The adapter reads rows via a direct read-only Postgres seam (decision above). If Core later exposes an accept/read RPC, the adapter re-points behind the same seam — the seam shape does not change.
- **Registration staleness.** Issuance-time registration means a token issued after the adapter's last sync is unknown until the next sync. The sync cadence (startup + interval) must be fixed in the implementation and its staleness window named in the ticket at close; a CLI-issued link presented inside the window denies generic — correct but confusing, so the window must be small and recorded.
- **`tenant_slug` → `tenant_id` resolution.** The pending row carries a slug; `AdminInviteRecord` requires `tenants.id`. An unresolvable slug registers nothing (fail-closed), which matches the Core accept's own unknown-slug denial — but the adapter must not fabricate an id.
- **No Npgsql in `apps/ops` today.** The read seam is new dependency surface (license-first applies); the QA review must confirm it.
