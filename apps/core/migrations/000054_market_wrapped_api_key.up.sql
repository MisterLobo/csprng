-- 000054_market_wrapped_api_key — TKT-316r: the opaque wrap-cell
-- carrier for the browser-side envelope wrap (the paste leg of the
-- market catalogue custody envelope; unwrap is TKT-316n's landed bytes
-- and never fires at this HEAD).
--
--   tenant_template.market_wrapped_api_key — the reference-only
--                                 template shape of the per-tenant
--                                 opaque wrap cells. Per-tenant copies
--                                 ride the tenant-schema regime once a
--                                 TenantModels() registration lands
--                                 (a models/registration lane, out of
--                                 this pair's scope); this pair lands
--                                 the DDL pins only. Zero rows are
--                                 expected in the template schema
--                                 itself — the table exists here as
--                                 the one reviewed shape definition.
--
-- Cell dimensions (pinned at TKT-316r dispatch):
--
--   tid         UUID NOT NULL   — the tenant row identity (logical
--                                 ref to public.tenants.id; no SQL
--                                 FK, no RLS — schema-per-tenant is
--                                 the boundary, ADR-004; tenant-table
--                                 relations are logical by corpus
--                                 ruling). The composite PK carrier.
--   wrap_kid    TEXT NOT NULL   — the full market kid
--                                 `tenant/<tid>/kek/market/v{n}`
--                                 (v{n} >= 1), caller-minted at the
--                                 browser; the SAME kid re-pastes
--                                 reuse (rotation bumps v{n} only on a
--                                 dedicated key-rotation event, never
--                                 at paste).
--   nonce       BYTEA NOT NULL  — AES-256-GCM 96-bit nonce, EXACTLY
--   CHECK (octet_length(nonce) = 12) — 12 bytes, never 24, never an
--                                 xchacha-shaped buffer (GCM96 pin).
--   ct          BYTEA NOT NULL  — the opaque browser-wrapped
--                                 ciphertext bytes. The server never
--                                 decodes, verifies, or inspects them.
--   scope       TEXT NOT NULL   — constant `tenant_market` (decided
--                                 server-side, never by the client).
--   created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
--
-- PRIMARY KEY (tid, wrap_kid) — the re-paste backstop: an
-- INSERT … ON CONFLICT (tid, wrap_kid) DO UPDATE overwrites
-- byte-for-byte (nonce/ct are never reused across pastes). No separate
-- index on wrap_kid: nothing at this HEAD reads by wrap_kid alone, and
-- no speculative index is minted.
--
-- Append/privilege bar (the 000052 re-grounded posture): REVOKE
-- INSERT/UPDATE/DELETE FROM PUBLIC at creation. The table owner keeps
-- the INSERT … ON CONFLICT write path (the wrap absorber's tenant-plane
-- connection); every non-owner role is default-deny. No trigger is
-- installed (house precedent: bars live at the application + privilege
-- layer); FORCE RLS is deliberately not installed (the
-- 000016/000052-grounded ruling — RLS is a placebo on tenant carriers).
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs the durable record of the tenant's
-- browser-wrapped restricted-key cell to exist before the 316q
-- plaintext phase can be sunset under the TKT-316r wire. This migration
-- creates the carrier only: no outbound traffic of any class, no vault
-- read, no artefact effect of any kind. No plaintext of any kind ever
-- rides this table.
--
-- Go-first chain (migration-policy §1): the Bun model + TenantModels()
-- registration this pair would normally be twin to are a models-lane
-- change deliberately out of this pair's scope; the DDL below stands
-- alone as the reviewed template shape until that landing. The handler
-- writes through a raw INSERT … ON CONFLICT … RETURNING, not through a
-- model.
--
-- Down-guard ruling (never by silence): never drop another tenant's
-- committed wrap cells by contorting this pair. If ANY tenant schema's
-- market_wrapped_api_key carries rows at drop time, STOP and escalate —
-- the cells are committed ciphertext whose loss bricks the tenant's
-- Stripe custody recovery path; the per-tenant copies are dropped by
-- per-tenant drop only, never by this pair.

CREATE TABLE IF NOT EXISTS tenant_template.market_wrapped_api_key (
    tid         UUID NOT NULL,
    wrap_kid    TEXT NOT NULL,
    nonce       BYTEA NOT NULL CHECK (octet_length(nonce) = 12),
    ct          BYTEA NOT NULL,
    scope       TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tid, wrap_kid)
);

COMMENT ON TABLE tenant_template.market_wrapped_api_key IS
    'opaque browser-side wrap cells for the tenant market restricted key (TKT-316r): identifiers + opaque bytes only; never decrypted, never inspected, never a value of any class; re-paste overwrites byte-for-byte under PRIMARY KEY (tid, wrap_kid)';

REVOKE INSERT ON tenant_template.market_wrapped_api_key FROM PUBLIC;
REVOKE UPDATE, DELETE ON tenant_template.market_wrapped_api_key FROM PUBLIC;
