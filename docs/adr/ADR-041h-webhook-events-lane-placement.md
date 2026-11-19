<!-- Structure: docs/adr/TEMPLATE.md — read before reviewing, editing, or accepting -->

# ADR-041h: Webhook-events placement split — tenant-lane events live in `tenant_{slug}.webhook_events`, platform-lane events in `public.webhook_events`; placement is creation-time-bound forever by `public.tenants.webhook_carrier` — amendment by addition to ADR-041 D10.1

- **Status:** draft
- **Tags:** architecture, database, security
- **Date:** 2026-11-19
- **Linked ticket:** none at cut — design-first; the successor cut (`000059_webhook_events_tenant` and `EnsureTenantSchema` extension) is its first consumer at acceptance; dispatch owed to the user
- **Author:** Supervisor · **Reviewers:** architect · backend-lead · security
- **Parent:** [ADR-041](ADR-041-tenant-admin-journey-transport.md) — this ADR amends **D10.1** by addition only; no byte of ADR-041 is edited, renumbered, or retired

## Purpose

ADR-041 D10.1 pins integration state into `public.*`; that pin was load-bearing when the ingress carried two lanes with one carrier. The 2026-11-19 user rulings re-divided the carrier by lane class and made placement creation-time-bound, not migration-time-bound: pre-ruling tenants stay `public.webhook_events` forever; post-ruling tenants mint directly into `tenant_{slug}.webhook_events`. The split is additive-by-nature; ADR-041's verbatim D10.1 stays intact as a ruling for pre-ruling rows.

## Audience

- **architect:** owns the discriminator pin and the successor migration's shape (`000059`); the carrier rules and the creation-time-bound invariant.
- **backend-lead:** reviews the buildability half — migration number, `public.tenants.webhook_carrier` ALTER at one commit, `EnsureTenantSchema` extension, RLS-pin re-verification at pg15432 venue, the tenant-local carrier's isolation tests.
- **security:** reviews the exposure half — the per-tenant RLS isolation boundary at the successor cut; `webhook_carrier` row-class boundary; verifier-order invariants under the split arrangement; no platform-lane row ever lands in a tenant carrier.
- **project-manager:** cuts the successor ticket at dispatch (after acceptance).

## Context

At HEAD, webhook integration state is pinned entirely to `public.*` by ADR-041 D10.1 verbatim:

> "Integration state lives in the `public.*` schema, the codebase's platform-wide routing/identity registry (`tenants`, `opaque_records`, `b1_admins`, `memberships`, `invitations`, `users`, `platform_audit_log`), as dedicated tables …"

ADR-041 D11.1 splits the door by lane class (`/api/v1/webhooks/stripe/<whp_uuid>` for the tenant lane, `/api/v1/webhooks/platform` for the platform lane) but doesn't re-pin the carrier placement; D10.1's placement pin carries as-is to both doors at HEAD.

User rulings 2026-11-19, verbatim (recorded at `docs/sessions/2026-11-19.md`):

- "the path is hinted not platform-wide" (hinted path = tenant lane always; NULL-tenant rows never accepted on this door).
- "zero changes to verification order only changes is where it writes to" (verification order invariant).
- "(A) for now (B) later hows that sound" (placement pinned public at this cut; split rides this ADR at the successor).
- "lock it in" (the split's shape — one carrier per lane, immutable thereafter — locked at this ruling).
- "041h also owns backfill to pre-ruling tenant schemas" (this ADR owns the backfill of pre-ruling rows — later superseded by the discriminator ruling).
- "then in public.tenants add discriminator: 1 for pre 2 for post" (placement by row column, not by backfill).
- "wait defer the discriminator to 041h" (the discriminator column lands at this ADR's commit, never at this cut).
- "always public.webhook_events today until 041h lands" (today and at every cut prior to this ADR's merge, single `public.webhook_events` for both lanes).

Measured at this HEAD:

- `public.tenants` has no webhook-carrier discriminator column at HEAD; no table of shape `tenant_{slug}.webhook_events` at HEAD; `000058_webhook_endpoints` lands `public.webhook_endpoints` + `public.webhook_events` at the next dispatch; venue pg15432/csprngtest empty of both at this cut.
- The shape of `public.webhook_events` at this cut is keyed with `unique(event_id, mode, lane)`; per ADR-041 D10.10 — dedup predicate carries both lanes' row-classes.

## Decision

**D1 — The placement of integration events splits by lane class at this ADR's merge commit; the lane class pins at the route, never the row-tag.** Tenant-lane rows route to `tenant_{slug}.webhook_events` after this ADR's merge; platform-lane rows route to `public.webhook_events`. The hinted door (`POST /api/v1/webhooks/stripe/<whp_uuid>`) is tenant-lane strictly (ADR-041 D11.1 + this ADR's D4 — both permanent, no row-class probing at the edge). The class-marked door (`/api/v1/webhooks/platform`) is platform-lane strictly.

**D2 — `public.tenants.webhook_carrier SMALLINT NOT NULL DEFAULT 2` pins at the ADR-041h commit; every row existing at this commit is pinned `1` by that same commit** (the one-time constant fill; `DEFAULT 2` governs rows minted thereafter); placement is creation-time-bound forever — a tenant row pinned `1` never migrates to `2`; a tenant row pinned `2` never reverts. The discriminator is immutable; no migration re-keys an existing tenant; no migration trucks rows between carriers. `1` = pre-ruling (public carrier forever); `2` = post-ruling (tenant-local carrier forever).

**D3 — `tenant_{slug}.webhook_events` lands at the successor cut, same commit as the discriminator column.** The successor migration's exact number is owed at that cut (`000059` is the working pin; `000058` is already owed by TKT-316i); the up migration creates `tenant_{slug}.webhook_events` per tenant schema via the `EnsureTenantSchema` carrier; down drops. At one commit only, both: `ALTER TABLE public.tenants ADD COLUMN webhook_carrier SMALLINT NOT NULL DEFAULT 2`, with rows existing at that commit pinned `1` in the same migration (the one-time constant fill — never a row re-key); `EnsureTenantSchema` extended to register the table model; the venue's isolation tests rerun at this commit for every tenant currently enrolled (only one row pinned `1` per pre-ruling tenant — no row-placement is moved; no RLS bypass of any existing row is changed by the commit).

**D4 — Verification order unchanged at the split.** Resolve hint → arm `app.current_tenant` → verify signature+timestamp → dedup → write to `tenant_{slug}.webhook_events` (tenant-lane) OR `public.webhook_events` (platform-lane). The pre-verify route repair carries at exactly one gate; the post-verify write is per-lane at its table. No webpage or surface dynamic switches at any ambient seam.

**D5 — `public.webhook_events` predicates collapse to the platform-lane class only (`tenant_id IS NULL`) after this ADR's merge commit.** The `app.current_tenant`-vs-platform-context predicate split replaces row-class union at both tables. Tenant-lane rows no longer exist in `public.webhook_events` post-commit; platform-lane rows no longer exist in any tenant carrier. The predicate switch is an additive override at both tables; RLS pin-sweeping remains at the same venue (pg15432/csprngtest as named at HEAD).

**D6 — `unique(event_id, mode, lane)` exists per carrier post-split, not globally.** Each carrier owns its own dedup predicate; two different lanes may carry identical `(event_id, mode, lane)` — they are independent at the split boundary. Verification-order consumers never compare across carriers post-split.

**D7 — Placement keys of pre-ruling rows never re-key; zero event rows move.** At this ADR's commit, the only write is the one-time constant fill of the new `webhook_carrier` column (`1` for rows existing at the commit; `DEFAULT 2` governs rows minted thereafter); no event row changes carrier, ownership, or key; visibility of pre-ruling rows is unchanged at both tables.

**D8 — No backfill ever.** Placement is creation-time-bound; nothing is backfilled; the backfill ruling from the pre-locking discussion (the "041h also owns backfill" ruling) is retired by the discriminator ruling (`public.tenants.webhook_carrier`).

**D9 — ADR-041 D10.1 stays in force, in letter, for pre-ruling rows; this ADR does not amend it nor edit any byte.** Post-merge, placement for pre-ruling rows is `public.*`; placement for post-ruling rows is `tenant_{slug}.*`; both are lawful at the same HEAD.

**D10 — RLS isolation test matrix at the successor commit** — both carriers test: (i) tenant-lane row is unreadable under another tenant context or under any platform-lane context; (ii) platform-lane row unreadable under any `app.current_tenant`-armed context; (iii) pre-ruling `tenant_id IS NOT NULL`-valued row in `public.webhook_events` is unreadable by any `current_tenant` mismatch between its row and the caller's context.

## Alternatives rejected

- **Edit ADR-041 in place** — rejected: accepted ADRs never amend in place; the lettered sibling form is the only accepted by-addition form.
- **Backfill at the split boundary** — rejected by ruling: pre-ruling rows are honored verbatim forever; a data migration risks re-keying tenants into carriers never meant; creation-time-bound rules the matter.
- **Coupled discriminator-at-cut (add the column now)** — rejected by ruling: this cut ships `000058_webhook_endpoints` with only `public.*` carriers as pinned at TKT-316i; the column and the tenant-local carrier land atomically at the successor's merge commit, one commit, never piecewise.
- **Union-any-of-N-types predicate** — rejected: row-class becomes opaque to callers; discriminator is the entry point for placement decisions at every gate.
- **Compute discriminant from `created_at`** — rejected ("wait defer the discriminator to 041h" plus "1 for pre 2 for post" — explicit pin at the row, never derived); re-seeding breaks timestamp-based rules; the column value is authoritative forever.
- **No discriminator — backfill+split migration** — rejected; the migration wave is not executed at this corpus's cadence; creation-time-bound rules the matter; per ruling verbatim.

## Consequences

- **Acceptance**: both halves (architect, backend-lead, security) must return ACCEPT at the resulting HEAD; the user accepts at the close. No enforcement-directed dispatch happens between reviewed and accepted.
- **Deferred gaps at this HEAD**: no `webhook_events` table at HEAD at either schema; `000059` not cut; venue at `pg15432/csprngtest` holds no such carrier yet; dry-run evidence owes the backfill-retirement reading at the successor.
- **Affects**: TKT-316i (migration shape), TKT-316z (webhook-pinned replan at dispatch), TKT-316ad (tenant-lane endpoint at Connect-flip — inherits carrier rule), TKT-316ac (platform lane — inherits carrier rule).
- **Scope exclude**: `public.webhook_endpoints` unchanged (stays in `public` — hint resolution requires it); the `whp_<uuid>` parsing and Transit custody ride untouched; webhook ingress at `POST /api/v1/webhooks/stripe/<whp_uuid>` unchanged.
- **Review authority**: architect (D1/D2/D3/D9), backend-lead (D3, D5, D6 — buildability), security (RLS D10 + D5/D6 — isolation).
- **Tracking**: any drift at the successor cut is recorded in this ADR's or the successor's own `## Decision log` and `## Review record` — not in ADR-041's.

## Deferred

| # | Item | Owner | Blocks | Trigger |
|---|------|-------|--------|---------|
| 1 | `000059_webhook_events_tenant` migration at the successor cut | backend-dev | all tenant-lane webhook event writes | successor cut's dispatch word; never at this cut |
| 2 | `EnsureTenantSchema` extends to register `WebhookEvent` at the successor commit | backend-dev + database-lead | tenant-local carrier at creation-time for new tenants | same commit as (1); same cut; not at TKT-316i |
| 3 | Isolation tests migrate from `pg15432/csprngtest` carry pin to split-carrier venue + tenant-carrier pin | database-qa | the successor cut's done gate | same commit as (1); same cut |
| 4 | `public.webhook_events` predicate narrowing — `app.current_tenant IS NULL OR allow_platform_lane` at RLS policy | security + backend-dev | platform lane at successor | same commit as (1) |
| 5 | Successor ticket cut at the successor cut's dispatch — `TKT-316ah` or next letter | project-manager | ADR-041h verification | after acceptance |

## References

- [ADR-041](ADR-041-tenant-admin-journey-transport.md) — D10.1 (placement pin), D11.1 (two doors; class markers), D10.10 (`unique(event_id, mode, lane)` shape). The placement pin is never amended in this ADR; lettered sibling discipline.
- [ADR-050](ADR-050-bun-go-first-model-discipline.md) — model discipline; D1/D2/D4/D6/D7 (constraint carriers vs types; direction law; the two registries; the Bun BaseModel-first direction; embedded carrier discipline).
- [TKT-316i](../tickets/TKT-316i-stripe-webhooks-endpoint-lifecycle.md) — the consuming lane; its `Deferred row 4` pins this ADR at acceptance, and its `Routing ruling (locked, by addition)` triple pins this contract byte-for-byte at the dispatch.
- [TKT-316z](../tickets/TKT-316z-saas-lane-admit-and-walk.md) — same carrier discipline; no change at this ADR's cut.
- [TKT-316ac](../tickets/TKT-316ac-webhooks-platform-lane.md) — platform lane at its own door (`/api/v1/webhooks/platform`); inherits this split at the same cut.
- [TKT-316ae](../tickets/TKT-316ae-webhooks-drain-successor.md) — the drain successor; its carrier reads per row class accordingly.
- [TKT-316ad](../tickets/TKT-316ad-tenant-lane-endpoint-creation.md) — endpoint creation at Connect-flip; its events land at the carrier split pinned here.
- [TKT-316h](../tickets/TKT-316h-saas-connect-subscriptions.md) — the SaaS subscription consumer; unchanged.
- `docs/sessions/2026-11-19.md` — verbatim rulings, exact phrases.
- `apps/core/internal/models/tenant.go:371` — `TenantModels()` — the registration target for the tenant-lane carrier; `apps/core/internal/models/public.go:115` — `PublicModels()`.
- `apps/core/migrations/000042_orgs_schema_carrier.up.sql:80,83` — the sentinel CHECK pin reference (the discriminator discipline is identical in shape to ADR-050 D5's pin of the sentinel carrier).

## Cut-time errata (2026-11-19, pre-commit — nothing in history existed)

Edits applied to this draft before its first commit — the file had no committed bytes at cut time, so no log or history was rewritten; each edit below is anchored to the 2026-11-19 user rulings pinned at TKT-316i `F-ROUTING-3` / `Deferred row 4`:

1. **D2** `DEFAULT 1` → `DEFAULT 2` (the ruling's pin: `1` pre-ruling / `2` post-ruling; `DEFAULT 2` governs newly minted rows; existing rows are pinned `1` at the merge commit by the one-time constant fill — never a re-key). The earlier `DEFAULT 1` contraindicated the ruling and D3's own note.
2. **D2** duplicate sentence collapsed — the draft carried the placement/immutability sentence twice; one copy retained (no semantic change).
3. **D3** migration byte `DEFAULT 1` → `DEFAULT 2` + "rows existing at that commit pinned `1` in the same migration" made explicit; typo `venue venue's` → `the venue's`.
4. **D7** reframed from "never move zero rows" to "zero event rows move / never a placement re-key / the constant fill of the new column is the only write at the cut" — resolves the D2/D7 self-contradiction created at round (1); visibility of pre-ruling rows unchanged at both tables is unchanged in substance.
5. **"discriminatorcolumn"** → **"discriminator column"** (typo).
6. **"two Americnas (\"migration in one commit vs two\")"** → **"two commits (\"one atomic migration vs a split pair\")"** — garbled token at the alternatives row, replaced with the rejection it was gesturing at.

No ruling text, no decision row, no boundary pin was relaxed; the D2/D3/D7 reshape only aligns the draft with the locked ruling's DEFAULT-2/pins-existing-1 shape. Both halves' reviews remain owed at this HEAD.

## Review rubric

Ungraded at cut — draft at this HEAD; both halves' reviews pending; overall grade never claimed here.

## Review record

| Date | Reviewer | Verdict | Notes |
| ---- | -------- | ------- | ----- |
| 2026-11-19 | Supervisor (author) | **Draft — ADR-041h cut parked at `draft`** | Placement amendment by addition; dispatch owed to the user; both halves owe reviews at the next HEAD. |

**The round cap is 10, and it is hard.** This ADR does not promote at fewer than ACCEPT on both halves; acceptance is the user's act alone; no agent flips `accepted`.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Draft cut: placement split by lane class at the successor cut commit; discriminator pinned at `public.tenants.webhook_carrier` (`1|2`, creation-time-bound); verification order unchanged; platform lane stays `public.webhook_events`; tenant lane lands `tenant_{slug}.webhook_events` at `EnsureTenantSchema`** | User rulings 2026-11-19 verbatim recorded in `docs/sessions/2026-11-19.md`: "the path is hinted not platform-wide"; "zero changes to verification order only changes is where it writes to"; "(A) for now (B) later hows that sound"; "lock it in"; "041h also owns backfill to pre-ruling tenant schemas"; "then in public.tenants add discriminator: 1 for pre 2 for post"; "wait defer the discriminator to 041h"; "always public.webhook_events today until 041h lands". The amended by-layer pin says the row data never moves, only the placement of newly minted event rows splits by creation boundary; row-class is column-pinpoint at the row itself forever; no backfill ever re-keys a pre-ruling row; EnsureTenantSchema carries one carrier per lane at one commit; the migration rides a single commit not to scatter the placement at partial states. | In-place edit of ADR-041 (rejected — acceptance is by-addition; lettered sibling is the only form); backfill of pre-ruling rows at the split (rejected by ruling; creation-time-bound forever; verify order unchanged regardless); two commits ("one atomic migration vs a split pair") — rejected: one commit must guarantee no riding partial carrier states at intermediate HEADS |
