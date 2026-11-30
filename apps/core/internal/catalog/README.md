# internal/catalog — the market-catalogue override-commit pipeline

TKT-316n Stage C-1b. This package is the server-side half of the authoring
Save's pg-first, all-at-once contract (ADR-041f D4; ADR-042 D4 carrier;
TKT-316n decision log, 2026-11-17): one call, `CommitOverrides`, takes the
caller's _pre-bound_ tenant-schema pg handle
(`models.NewSchemaScopedDB(dsn, "tenant_<slug>")` — the startup
`search_path` pattern; this package never re-scopes, never re-derives
routing, and refuses a public-bound handle fail-closed), floor-checks every
authored override against the compiled constants in
`internal/cataloginfo` (preset rungs — key present in `public.market_template`
— refuse below-floor with `floor_escalation` before any write; custom
tiers are floor-free by absence; `interval ∈ {month, year}`,
`currency = "USD"`, annual floors exactly 10× monthly), then persists the
override rows into the tenant `price_changes` ledger and inserts exactly
one `public.mint_outbox` row (`marketplace.<slug>.mint`, payload
`{"snapshot_uuid":"..."}` and nothing else, `pub_at` NULL, UNIQUE
`snapshot_uuid` as the pre-publish backstop) in a single transaction —
INSERT-only (`price_changes` is append-only; there is no update path and
no delete path anywhere in this package). Publish-after-commit is by
construction: no Stripe call exists anywhere on this path; the mint
consumer (Stage B, `internal/mint`) is the only path from committed pg
state to artefacts. Refusal classes are the closed set
`floor_escalation | shape_check | subject_rejected | override_insert_failed | outbox_insert_failed | snapshot_mismatch`;
raw SQL driver text never crosses the boundary.

What it deliberately does NOT do: no HTTP, no UI, no gRPC wiring, no
wizard, no admin route, no flag — nothing here is reachable from a
request until a later stage wires it (and wire-emitting surfaces are not
this slice's). It is not a drain/relay for the outbox (Stage C-2 owns
draining), not a `market_template` mutation seam, not a retrieval API,
and not a carrier of secrets, amounts, or identities beyond the authored
tuples themselves. It makes no promise about who calls it; the caller
owns routing, custody, and authz at its boundary.
