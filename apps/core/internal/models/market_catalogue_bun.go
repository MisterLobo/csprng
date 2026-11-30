package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// MarketTemplate is public.market_template — the value-free,
// platform-global market catalogue template carrier (TKT-316n Stage A;
// ADR-041f D2 "template carrier ruling": public.market_template; the
// 2026-11-17 user ruling adds the `type ∈ {plan, addon}` discriminator
// pre-cut; ADR-041f D2 amendment 2026-11-16 pins the persona-grouped
// token set; the 2026-11-17 SUPERSESSION pins twelve seed rows).
//
// Platform-global by construction, mirroring the public.plans posture:
// never tenant-scoped, no tenant_id column, no relations to tenant
// models, RLS N/A by design (not by exemption). Rows are created only
// by the migration (000052_market_catalogue) and the additive
// `cmd/provision-catalog seed --topology=market` backstop — never by a
// runtime mint, never at boot, never in a request path.
//
// The table is value-free authority (ADR-012a D1/D5 lineage;
// ADR-012d D1; ADR-041f Enforcement surfaces "value-free CI grep"): it
// can answer existence/presence/lifecycle/persona/class/keyset, NEVER
// price. The columns are exactly:
//   - key           : TEXT PRIMARY KEY — the opaque, closed-enum-bound
//     identity; the twelve ruled 2026-11-17 tokens are the only seeded
//     keys (`free` + eleven paid rungs, `<segment>-<rung>` lower kebab);
//     byte-equal to the seed, never renumbered
//   - type          : TEXT NOT NULL CHECK (type IN ('plan','addon')) —
//     the 2026-11-17 discriminator. The CHECK is DDL-carried only
//     (Bun cannot render it); the closed enum is additionally enforced
//     at the seams. Seed rows are all type='plan'; no type='addon' row
//     of any kind is seeded until a tenant-authored-add-ons contract
//     exists (none does)
//   - persona       : TEXT NOT NULL — the ladder/segment the rung rides
//     (`consumer` | `provider` | `guardian` | `org`; `universal` for the
//     one Free row, which exists across every segment — see the
//     TKT-316n dispatch note: the persona cell's token spellings are
//     NOT pinned anywhere in the corpus; these are the minimal,
//     mechanical spellings (the `<segment>-<rung>` grammar yields three
//     for free, the ruled packets name the segments verbatim) and are
//     flagged for ratification, never treated as a ruling)
//   - lifecycle     : TEXT NOT NULL — lifecycle cell; tokens exactly
//     `active|retired` (the public.plans closed set is the in-tree
//     precedent); NO CHECK at DDL (consistent with the 000050 posture;
//     the closed enum is enforced at the seams). Rows are never
//     deleted; retired rows stay resolvable
//   - price_present : BOOLEAN NOT NULL DEFAULT false — presence-only
//     signal; never a number, never an amount, never a currency. The
//     flip to true is provisioner-only (ADR-012d D3 lineage, ADR-041f
//     M-PresenceSemantics ruling 2026-11-17: constant-false on this
//     carrier forever; a true here is a value-free gate violation).
//     The migration seeds false everywhere
//
// No price, currency, amount, cadence, interval, period, tier-name,
// SKU, or plan-pointer-to-Price cell may ever ride this struct — the
// value-free gate (market_template_valuefree_test.go) fails closed on
// any of those names landing in the DDL (ADR-041f Enforcement surfaces
// row 2; ADR-012d D-1). Any addition is out of contract absent a new
// user ruling recorded as an ADR amendment.
type MarketTemplate struct {
	bun.BaseModel `bun:"table:public.market_template"`

	Key          string `bun:"key,pk,type:text"`
	Type         string `bun:"type,notnull,type:text"`
	Persona      string `bun:"persona,notnull,type:text"`
	Lifecycle    string `bun:"lifecycle,notnull,type:text"`
	PricePresent bool   `bun:"price_present,notnull,default:false"`
}

// MintOutbox is public.mint_outbox — the pre-publish carrier for the
// market-mint snapshot events (TKT-316n Stage A; Scope item 12 / AC13;
// user ruling 2026-11-17 in-session: 'outbox'; ADR-042 D4 shape — a
// public-schema outbox drained on the PlatformRelay shape; ADR-042
// accepted by the user 2026-11-17 `bd9a3442`).
//
// The Save transaction writes the snapshot row and this outbox row
// atomically (pg-first; publish strictly after commit by construction).
// A relay instance drains it in the internal/audit/relay/platform_relay
// shape and publishes to the tenant lane with subject
// `marketplace.<slug>.mint`-class per ADR-042 D5 (this lane pins no
// subject registry; none exists in-tree) and Nats-Msg-Id
// `market.mint:<snapshot_uuid>`. At-least-once delivery; dedup by
// snapshot_uuid.
//
// UNIQUE(snapshot_uuid): one outbox row per save snapshot, ever — the
// mint is all-or-nothing per snapshot and a re-Save under an identical
// snapshot identity collapses at insert time. The dedup authority for
// the mint consumer itself is the tenant-schema mint_dedup_ledger,
// never this table; this UNIQUE is the pre-publish idempotency backstop.
//
// The payload carries snapshot identity ONLY (opaque rowset reference):
// never amounts, never artefact ids, never key material, never person
// identifiers (ADR-041f D4 step 3, pinned 2026-11-16; AC5). The
// consumer re-derives the artefact set from committed pg rows, never
// from the payload.
//
// Platform-global by construction: no tenant FK, no tenant_id column
// (the tenant travels on the subject at publish time, from committed
// pg context, per ADR-042 D5 — never from the payload, never a column
// here), RLS N/A by design. The audit-log outboxes are NOT this table
// and are untouched by this lane (ADR-041f not-decided 17; ADR-042 D1).
type MintOutbox struct {
	bun.BaseModel `bun:"table:public.mint_outbox"`

	ID      uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Subject string    `bun:"subject,notnull,type:text"`
	// json.RawMessage (not []byte): bun inlines []byte into a jsonb column
	// as a base64 STRING literal, never the object (TKT-316n fix lane;
	// measured 2026-11-17). RawMessage rides bun's appendJSONRawMessageValue
	// — the literal object, byte-exact, no cast needed.
	Payload      json.RawMessage `bun:"payload,notnull,type:jsonb"`
	SnapshotUUID uuid.UUID       `bun:"snapshot_uuid,notnull,unique,type:uuid"`
	PubAt        *time.Time      `bun:"pub_at,nullzero"`
	CreatedAt    time.Time       `bun:"created_at,notnull,default:now()"`
}

// PriceChanges is tenant.price_changes — the append-only, audit-like
// D4 authoring history for the market catalogue Save (TKT-316n Stage A;
// ADR-041f D4 step 2: "persist ... the append-only price_changes
// history rows in the same transaction"; never updated, never deleted;
// a price change is a new row; revisiting a price appends).
//
// Tenancy is the schema (rbac-rls.md §3.3): no tenant_id column, no
// SQL FKs (not even within the tenant — every relation in this table is
// to the snapshot identity it serves, spoken in uuids; the schema is
// the boundary), and RLS is N/A for the same reason it is on every
// tenant table (ADR-041f D10 row 1, re-grounded 2026-11-16 by addition:
// the FORCE RLS shape was rejected as default-deny/placebo on tenant
// carriers; the pinned default is REVOKE UPDATE/DELETE + append-only
// bar). The REVOKE pair lives in the 000052 migration; per-tenant
// copies inherit the default PUBLIC no-privilege posture (PUBLIC never
// holds privileges on a new table) plus schema isolation.
//
// Tuple shape, pre-000053, was hash-only/mask-only per ADR-043a
// discipline and the ADR-041f Rejected cell: "identifiers, versions and
// verdicts only — (tenant_id, plan_key-or-unresolved, old/new artefact
// reference-class, verdict, policy_version, created_at)-class cells —
// never an amount, in any encoding". The 2026-11-17 Option A user ruling
// ('A', in-session) narrows that to the verdict cells: AUTHORING rows
// now carry the tenant's override amounts in-pg as TENANT BUSINESS
// DATA (000053_price_overrides_extend). The value-free law is untouched:
// it binds the PUBLIC carrier (public.market_template) and the
// two-source-drift principle; the public carrier gains no value-class
// cell of any kind, ever. Verdict-only rows (e.g. D13(b) mint-refused
// markers) keep all three amount cells NULL forever. The landed column
// set:
//   - id            : UUID PK, server-side gen_random_uuid() — surrogate
//     row identity; house pattern for every tenant table;
//     there is no natural key (revisiting a price appends
//     rows with an identical rung in a new snapshot)
//   - snapshot_id   : UUID NOT NULL — the Save snapshot identity; one
//     snapshot ⇒ N rows (one per changed rung); the
//     same snapshot identity the mint_dedup_ledger and
//     the mint_outbox key on
//   - rung_key      : TEXT NOT NULL — the market_template key of the
//     changed rung (the ADR tuple's "plan_key-or-unresolved" cell, in
//     market-carrier vocabulary); the byte-equal template key, never
//     an amount
//   - verdict       : TEXT NOT NULL — the Save-time verdict class token
//     (mask-only, class-only; the verdict taxonomy is the Save's own
//     seam to pin; never a value, never an amount, never a reason
//     string with free text)
//   - policy_version: TEXT NOT NULL — the policy/ADR literal the Save
//     ran under (the ADR-041f "policy_version" cell); the AAD/policy
//     version binding is the custody seam's to pin
//   - unit_amount_minor : INTEGER NULL (000053) — the authored override
//     amount, minor units of currency (integer; corpus money
//     grammar ADR-012e D-1 lineage); NULL on legacy rows and
//     on verdict-only rows forever; tenant business data, never
//     template data
//   - currency      : TEXT NULL (000053) — ISO 4217 alpha-3 code of the
//     authored override; NULL exactly when unit_amount_minor is NULL
//   - interval      : TEXT NULL (000053) — the authored Price cadence
//     token; closed set {month, year} enforced at the seams, never
//     at DDL; NULL exactly when unit_amount_minor is NULL
//   - created_at    : TIMESTAMPTZ NOT NULL DEFAULT now() — append time;
//     the sweep key for any future retention ruling (not set here)
//
// Deliberately absent, per ADR-041f as narrowed by the 2026-11-17
// Option A ruling: no artefact id (artefacts are minted post-commit by
// the consumer; ids travel in the refusal tuple, never here); no person
// identifier; no old/new artefact reference-class cell YET — that one
// ADR tuple cell is not expressible without a pinned artefact-reference
// vocabulary and is recorded as a pin-deferred note to the Supervisor
// rather than invented. Amounts, once admitted by Option A, are the
// tenant's business data and are pinned to the three cells above —
// never any other value-class cell, in any encoding.
//
// APPEND-ONLY BAR: this table is never UPDATEd and never DELETEd at
// the application layer (house precedent, 000015_audit_log) and the
// migration revokes UPDATE/DELETE from PUBLIC; there is no DELETE
// keyword anywhere in the lane. A DB-enforced bar (trigger or a new
// EnsureTenantSchema TableTrigger seam) is deliberately NOT built
// here — see the 000052 migration header (house trigger precedent;
// tenant_template-only enforcement would fork the runtime per-tenant
// shape); if an owner rules it, it rides a follow-up migration.
type PriceChanges struct {
	bun.BaseModel `bun:"table:price_changes"`

	ID            uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SnapshotID    uuid.UUID `bun:"snapshot_id,notnull,type:uuid"`
	RungKey       string    `bun:"rung_key,notnull,type:text"`
	Verdict       string    `bun:"verdict,notnull,type:text"`
	PolicyVersion string    `bun:"policy_version,notnull,type:text"`
	// 000053 (option A, 2026-11-17): the authored override amounts as
	// tenant business data; nullzero keeps verdict-only rows NULL and
	// scans NULL back as nil pointers — never a fabricated zero.
	UnitAmountMinor *int32    `bun:"unit_amount_minor,nullzero,type:integer"`
	Currency        *string   `bun:"currency,nullzero,type:text"`
	Interval        *string   `bun:"interval,nullzero,type:text"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:now()"`
}

// MintDedupLedger is tenant.mint_dedup_ledger — the consumer-side
// pre-insert dedup store for the market mint (TKT-316n Stage A;
// security ruling 2026-11-17, M-IdempotencyKey: consumer-side UNIQUE
// BEFORE any Stripe call; SHA-256 digest comparison; never a value;
// mismatch ⇒ refuse fail-closed; Stripe Idempotency-Key reuse is
// belt-2 only).
//
// The mint consumer pre-inserts (snapshot_uuid, kind, item_token) with
// the canonical-tuple digest BEFORE the Stripe artefact call; a replay
// with an identical digest is a no-op ack; a replay with a different
// digest on the same key refuses fail-closed (records the refusal
// tuple; never a Stripe call; never log-and-continue). The digest is
// compared at the Query boundary where the service code supplies it —
// the ledger never re-derives and never sees an amount.
//
// kind is the closed artefact-kind set {product, price,
// webhook_endpoint, customer} (plus subscription_shell per the
// security proviso in the 2026-11-17 ruling rows); item_token is the
// value-free template key / snapshot-local opaque item id (charset
// [a-z0-9._-], ≤255 bytes, ':' excluded by construction). No amount,
// currency, person id, email, tenant slug, or Stripe artefact id ever
// rides this table (security ruling 2026-11-17, M-IdempotencyKey
// security half).
//
// The dedup artifact is the composite PRIMARY KEY over
// (snapshot_uuid, kind, item_token) — unique by definition over exactly
// those three key columns (one unique btree index, no second index),
// carried as the table's PRIMARY KEY because Bun requires every tenant
// model to declare at least one primary key (models_test.go
// TestTenantModelsRegisterWithBun). The security ruling's "UNIQUE
// constraint on the full key" is enforced exactly as pinned; the
// refusal-vs-no-op decision rides this key, never a read-then-write
// race. Tenancy is the schema; no tenant_id column; no SQL FKs.
// digest is NULLABLE: a row may exist as a pre-insert marker before
// the digest is known (the digest is written in the same statement
// when available; NULL means "key claimed, digest pending" and is
// never a verdict).
type MintDedupLedger struct {
	bun.BaseModel `bun:"table:mint_dedup_ledger"`

	// The three key columns carry the composite PRIMARY KEY: unique by
	// definition over exactly (snapshot_uuid, kind, item_token) — the
	// pinned dedup artifact. Bun requires every tenant model to declare
	// at least one primary key (models_test.go
	// TestTenantModelsRegisterWithBun), so the artifact IS the primary
	// key: one unique btree index serves both, no second index. The
	// security ruling's "UNIQUE constraint on the full key" is enforced
	// exactly as pinned; the literal constraint class is the composite
	// PK rather than a separate UNIQUE (flagged for database-lead — see
	// the 000052 migration header).
	SnapshotUUID uuid.UUID `bun:"snapshot_uuid,pk,notnull,type:uuid"`
	Kind         string    `bun:"kind,pk,notnull,type:text"`
	ItemToken    string    `bun:"item_token,pk,notnull,type:text"`
	Digest       *string   `bun:"digest,nullzero,type:text"`
	CreatedAt    time.Time `bun:"created_at,notnull,default:now()"`
}

// MarketWrappedAPIKey is tenant.market_wrapped_api_key — the per-tenant
// opaque wrap cells for the market restricted key (TKT-316r; the
// browser-side envelope wrap; the paste phase of the market catalogue
// lane). Encrypted bytes the server never decodes, never inspects,
// never logs, and never verifies; AAD (at Transit) is the full kid
// byte-exact — this table never even sees the plaintext.
//
// Envelope contract (TKT-316r file pins; security ruling 2026-11-17, trued 2026-11-18):
// the tenant uploads the restricted key from the browser **wrapped
// with a direct RSA-OAEP-SHA256 encryption against its own tenant's
// OpenBao Transit public half** (dispatch ruling 2026-11-18; no
// AES-256-GCM, no HKDF, no CEK); the server writes ONLY the opaque
// ciphertext (`ct`) and the `wrap_kid` identifier — nothing about the
// artefact's key material, issuer, or amount. Re-paste with the same
// `wrap_kid` replaces the row byte-for-byte (the `INSERT ... ON
// CONFLICT` idiom in the absorber); `v{n}` is pinned per key-rotation
// event only, never at paste. Migration 000055 drops the retired
// `nonce` column (000054 landed with it under the struck construction).
//
// No SQL FKs, no tenant_id column: tenancy is the schema boundary
// (schema-per-tenant, ADR-004); relations to `public.tenants.id` are
// logical, never enforced. The composite PK (tid, wrap_kid) makes the
// re-paste overwriting deterministic and prevents orphan wrap_kids —
// rows survive until rotation decommissions them.
//
// Transactionally-written by the absorber via Bun; the existence of
// any row in `tenant_<slug>.market_wrapped_api_key` is NOT a claim that
// the key matches Stripe's expectations — the mint consumer's own
// AAD + receipt discipline remains the last word.
type MarketWrappedAPIKey struct {
	bun.BaseModel `bun:"table:market_wrapped_api_key"`

	Tid       uuid.UUID `bun:"tid,pk,notnull,type:uuid"`
	WrapKid   string    `bun:"wrap_kid,pk,notnull,type:text"`
	Ct        []byte    `bun:"ct,notnull,type:bytea"`
	Scope     string    `bun:"scope,notnull,type:text"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}
