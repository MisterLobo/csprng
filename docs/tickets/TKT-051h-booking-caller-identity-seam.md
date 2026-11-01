<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051h — Booking caller-identity seam (`CallerIdentityResolver` + `SelectRole`)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051g](TKT-051g-core-booking-read-transport.md) (consumer), [TKT-051a](TKT-051a-backend-apis.md) (port owner), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D25/D25b/D31a/D31b/D32a/D32c)

## Goal

Land a concrete `booking.CallerIdentityResolver` behind the port at `apps/core/internal/booking/identity_port.go:9-11`, a `bookingconfig.SelectRole` helper in `apps/core/internal/bookingconfig/`, and the D31a multi-role refusal rule — so the booking transport can resolve a caller's role and tenant-local entity ids without inventing a membership source that does not exist.

## Background / context

The booking read and create paths need a caller identity, and the seams are declared but unpopulated:

- `booking.CallerIdentityResolver.ResolveIdentity` is declared at `apps/core/internal/booking/identity_port.go:9-11`. An implementation already exists: `bookingIdentityResolver` (unexported, `apps/core/internal/server/booking_wiring.go:17-25`), wired at `server.go:1443` and consumed by `booking_grpc.go`. This ticket's `SelectRole` and the compile-time pin are the missing pieces; the resolver itself is landed. The ticket must not introduce a second competing type — it reconciles with the existing `bookingIdentityResolver` (rename/wrap or add the pin to it).
- `bookingconfig.SelectRole` is **named by ADR-039 D31b** but does **not exist** (`grep -rn 'SelectRole' apps/core/internal/bookingconfig/` returns no hits). `bookingconfig.RoleFromAuthz` exists (`bookingconfig/config.go:36-48`) but maps one authz role to one booking role; it does not select among a role set or refuse a multi-role claim.
- ADR-039 **D31a** pins the rule: a claim carrying **more than one** bookable role is **refused** (`403 FORBIDDEN_ROLE`), not resolved by precedence. A claim carrying exactly one bookable role resolves to that role. The platform-admin role is selected only when the claim carries no other bookable role.
- ADR-039 **D32a** states plainly: **there is no production membership source in the tree today.** `deps.AvailabilityIdentityResolver` is declared (`server.go:291`, comment at 286) and read (`availability_wiring.go:110`) but assigned nowhere in `apps/core`; the only `IdentityResolver` implementation is the hermetic `MapIdentityResolver` (`availability/ports.go:223-242`). This ticket must **not** fabricate a substitute for the provider/org half.

- **Dependency note (TKT-051g already `done`).** TKT-051g (consumer) is already `done` and already consumes `bookingconfig.SelectRole` + `CallerIdentityResolver`. This ticket's original framing ("051h unblocks 051g") is therefore inverted relative to the landed state: 051g shipped against the existing `bookingIdentityResolver` without a compile-time pin and without `SelectRole`. This ticket is now a follow-up hardening ticket — it adds `SelectRole`, the compile-time pin, and tests that retroactively prove the seam. AC bars measure new work (SelectRole, pin, tests), not retroactive proof of 051g's transport.

## Scope

- In scope:
  - **`bookingconfig.SelectRole`.** Implement `func SelectRole(roles []authz.Role) (bookingconfig.Role, bool)` (or the package-local equivalent that both `booking` and `availability` can call) in `apps/core/internal/bookingconfig/`. It returns the single selected role and `true`, or `false` for an empty set and for a multi-role set. It never applies precedence.
  - **Concrete `booking.CallerIdentityResolver`.** Implement `ResolveIdentity(ctx, kid, sub string, role booking.Role) (booking.CallerIdentity, error)` in `apps/core/internal/server/`. It resolves **only the ids the selected role is entitled to** (D25b): consumer → `ConsumerID`; provider → `ProviderID`; org-admin → `OrgID`; platform admin → no entity id. An id the role is not entitled to is never populated.
  - **Positive half.** The resolver must be provable for the consumer role against a real or hermetic source that exists. A resolver that only returns errors is not a working seam and does not satisfy this ticket.
  - **Multi-role refusal.** The adapter-level role gate refuses a claim carrying more than one bookable role (D31a) and asserts the refusal, not merely the absence of a crash.
  - **Tests.** `TestSelectRoleSelectsSingleRole`, `TestSelectRoleRefusesMultiRole`, `TestBookingCallerIdentityResolverResolvesConsumer`, `TestBookingRoleGatingRefusesMultiRole`, and `TestBookingIdentityProviderFailsClosed`.
- Out of scope / non-goals:
  - The **provider/org membership source** if none exists. ADR-039 D32a says there is none today; this ticket records it as a **named external dependency** and fails those paths closed. It must never fabricate a substitute, a global lookup, or an unscoped membership path.
  - The transport, registration, tenant-scope resolver, D30e ordering, and production store/service composition — [TKT-051g](TKT-051g-core-booking-read-transport.md).
  - The read-audit emitter — [TKT-051f](TKT-051f-booking-read-audit-emitter.md).
  - The gateway leg — [TKT-051i](TKT-051i-gateway-booking-read-leg.md).
  - Any schema, migration, proto, or frontend change.

## Implementation details

- **`SelectRole` signature and home.** In `apps/core/internal/bookingconfig/`, add:
  - `func SelectRole(roles []authz.Role) (Role, bool)`.
  - `booking.Role` is a **type alias** for `bookingconfig.Role` (`apps/core/internal/booking/authz.go:17`), so the one helper serves both domains.
  - Bookable roles are the four the booking domain recognizes: consumer, provider, org-admin, platform-admin (`booking/authz.go:21-24` and the `bookingconfig` role constants).
  - Return `(role, true)` only when the set contains exactly one bookable role. Return `(zero, false)` for zero bookable roles and for more than one. A non-bookable authz role is ignored; it never selects a bookable role.
  - Platform-admin is selected only when it is the **only** bookable role in the set. A set carrying platform-admin plus consumer is refused, not widened.
- **Resolver shape.** The concrete type already exists: `bookingIdentityResolver` (unexported, `apps/core/internal/server/booking_wiring.go:17-25`). This ticket does NOT introduce a second type. Its work on the resolver is limited to:
  - Adding the compile-time pin: `var _ booking.CallerIdentityResolver = (*bookingIdentityResolver)(nil)` (currently absent — `grep -rn 'CallerIdentityResolver =' apps/core/` returns no hits).
  - If the existing implementation's consumer/provider/org paths are incomplete, completing them per the rules below; otherwise the resolver is already landed and this ticket's scope reduces to `SelectRole` + the pin + tests.
- **Role gating.** The adapter (TKT-051g) calls `SelectRole` first and refuses a multi-role claim with the `FORBIDDEN_ROLE` machine code. This ticket provides the helper and the tests; the adapter wiring is TKT-051g's. The positive test asserts that a single consumer role reaches the resolver and returns a consumer id; the negative test asserts that a two-role claim is refused before the resolver is called.
- **Boundary summary:** this ticket owns `SelectRole`, the concrete resolver, the positive consumer half, the multi-role refusal and the fail-closed provider/org half. TKT-051g owns the adapter that calls them. The membership source, if it ever exists, arrives behind the same port; nothing at the call site changes.
- **No fabrication.** The provider/org half must not read a global user table, a slug-to-provider map, or the request body to derive an id. If the only available source is hermetic, the production resolver returns an error for provider/org and the test asserts that error.

## Plan

1. **backend-dev:** add `SelectRole` to `apps/core/internal/bookingconfig/` with the D31a refusal rule and unit tests for single-role, empty-set and multi-role inputs.
2. **backend-dev:** add the concrete `BookingCallerIdentityResolver` in `apps/core/internal/server/` with the compile-time port pin.
3. **backend-dev:** implement the consumer positive half against the existing tenant-local source; implement provider/org as fail-closed with a named dependency comment citing ADR-039 D32a.
4. **backend-dev:** add the adapter-level role-gating tests that assert the positive half and the multi-role refusal (the adapter itself is wired by TKT-051g; this ticket's test may use a test double that exercises the same gate).
5. **backend-testing + backend-qa + backend-lead:** QA gate — run the scoped suite with coverage (`cd apps/core && go test ./internal/bookingconfig/ ./internal/server/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`cd apps/core && go vet ./...`), and have the team lead perform the seven-criterion code review (`A` floor) with the grade and per-criterion findings recorded in `## Audit`.
6. **backend-lead:** lead close-out — verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict and commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Cut TKT-051h as a draft child of TKT-051 for the booking caller-identity seam | `ResolveIdentity` has an existing implementation (`bookingIdentityResolver`, unexported, `booking_wiring.go:17-25`) and `SelectRole` does not exist, so the booking transport cannot resolve a role or a tenant-local id via the missing `SelectRole` helper. The work is one lane (identity), independently landable, and it reconciles with the existing resolver rather than introducing a second type. | Fold it into TKT-051g (rejected: the transport and the identity seam have different failure modes and different test surfaces); fold it into TKT-051a (rejected: 051a is `done`); leave it untracked (rejected: the seam would stay absent with no owner). |
| 2026-10-27 | Provider/org half is a named external dependency, not an implementation target | ADR-039 D32a states there is no production membership source in the tree today, and D32b requires the slice to wire **no** production implementation so every provider/org path fails closed. Fabricating a source would be a larger identity decision than this lane owns and would re-litigate ADR-025 from inside the booking seam. | Write a hermetic resolver and ship it as production (rejected: it would pass the ACs while the provider path resolves nothing real); read a global user table (rejected: a global-sub lookup is exactly the cross-tenant join the audit and authz rules forbid). |
| 2026-10-27 | `SelectRole` refuses multi-role claims instead of applying precedence | ADR-039 D31a pins refusal, because the retired `availabilityRole` precedence table (formerly in the availability handler, now removed with the Fiber route retirement) disappears with the Fiber route retirement and a hybrid claim was already denied rather than guessed (`AuthorizeCancel`/`AuthorizeCreate` in `booking/authz.go`, doc comment at line 386). One rule, not two, serves both domains. | Carry the old precedence table forward (rejected: D31a supersedes it); widen a hybrid claim to platform-admin (rejected: that is the widened-authority path N21 identified). |
| 2026-10-27 | Carry a `Priority:` line at P3 on a pre-200 ticket | TKT-051h is numbered below 200, so the 2026-10-03 directive grandfathers it and a `Priority:` line is technically out of scope. It is carried at P3 because the sibling family carries P3 and the index mirrors it. The doc-integrity gate reports this as HISTORICAL-DISCLOSED, non-blocking. | Omit the line (rejected: the index row would show `—`, which reads as "no level" and diverges from the family); carry a different level (rejected: no evidence justifies departing from the family's P3). |

## Acceptance criteria

- [x] **AC1 — `SelectRole` is declared in `bookingconfig`.** Pass bar: `cd apps/core && grep -nE '^func SelectRole\(' internal/bookingconfig/*.go` → exit 0, printing the declaration line.
- [x] **AC2 — a single bookable role is selected.** Pass bar: `cd apps/core && out=$(go test ./internal/bookingconfig/ -run 'TestSelectRoleSelectsSingleRole' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestSelectRoleSelectsSingleRole'` → exit 0 and the PASS line printed.
- [x] **AC3 — a multi-role claim is refused.** Pass bar: `cd apps/core && out=$(go test ./internal/bookingconfig/ -run 'TestSelectRoleRefusesMultiRole' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestSelectRoleRefusesMultiRole'` → exit 0 and the PASS line printed.
- [x] **AC4 — a concrete resolver implements the booking port.** Pass bar: `cd apps/core && grep -nE '_ booking\.CallerIdentityResolver' internal/server/*.go` → exit 0, printing the compile-time pin.
- [ ] **AC5 — the consumer role resolves a positive consumer id.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestBookingCallerIdentityResolverResolvesConsumer' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestBookingCallerIdentityResolverResolvesConsumer'` → exit 0 and the PASS line printed.
- [ ] **AC6 — the adapter-level role gate refuses a multi-role claim.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestBookingRoleGatingRefusesMultiRole' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestBookingRoleGatingRefusesMultiRole'` → exit 0 and the PASS line printed.
- [ ] **AC7 — the provider/org path fails closed with no fabricated source.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestBookingIdentityProviderFailsClosed' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestBookingIdentityProviderFailsClosed'` → exit 0 and the PASS line printed.
- [ ] **AC8 — static analysis is clean.** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC9 — the touched packages' full suites pass.** Pass bar: `cd apps/core && go test ./internal/bookingconfig/ ./internal/server/ -count=1` → exit 0 with an `ok` line for each package.

## AC waivers

None — no acceptance criterion is waived.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && grep -nE '^func SelectRole\(' internal/bookingconfig/*.go
cd apps/core && go test ./internal/bookingconfig/ -run 'TestSelectRole' -count=1 -v
cd apps/core && grep -nE '_ booking\.CallerIdentityResolver' internal/server/*.go
cd apps/core && go test ./internal/server/ -run 'TestBookingCallerIdentityResolver|TestBookingRoleGating|TestBookingIdentityProvider' -count=1 -v
cd apps/core && go vet ./...
cd apps/core && go test ./internal/bookingconfig/ ./internal/server/ -count=1
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Cut as a draft child of TKT-051 | No QA run yet; the ticket is `draft` and not dispatched. |

## Files touched (TKT-051h)

- `docs/tickets/TKT-051h-booking-caller-identity-seam.md` — created (this cut; commit SHA recorded at close).
- `docs/tickets/TKT-051-client-journey-impl.md` — parent map updated in the same cut (commit SHA recorded at close).
- `docs/tickets/README.md` — index row added in the same cut (commit SHA recorded at close).
- **No code changes yet — cut only.** Expected implementation paths at open: `apps/core/internal/bookingconfig/` (new `SelectRole` + test), `apps/core/internal/server/` (concrete resolver + role-gating test).

## Risks / open questions

- **Risk (no membership source).** The provider and org-admin halves cannot resolve ids until a production membership source exists (ADR-039 D32a). The resolver fails those paths closed, which is correct but means the provider read stays refused after this ticket closes. The dependency is named in the ticket, not invented.
- **Risk (role vocabulary drift).** `booking.Role` is an alias of `bookingconfig.Role`, so `SelectRole` is usable by both domains, but a future role added to one side without the other would make the helper select an unknown role. The helper must enumerate the bookable roles explicitly and ignore non-bookable authz roles.
- **Risk (positive half).** The consumer path needs a tenant-local source that actually exists. If the only source is hermetic, the ticket must land the resolver against the real consumer source or record the consumer half as blocked too — a resolver that only errors is not a working seam.
- **Risk (multi-role test double).** The role-gating test may use a test double if the adapter wiring lands in TKT-051g. The test must assert the refusal and the positive half, not merely that a call returns an error.
- **Open question (platform-admin sub).** The platform-admin same-kid read carries no entity id, but the read-audit emitter still needs a tenant-local `Sub` (TKT-051f). Whether the platform-admin claim carries a tenant-local sub or a global UUID is a TKT-051g decision; this ticket only selects the role.
