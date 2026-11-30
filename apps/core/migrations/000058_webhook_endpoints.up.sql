-- 000058_webhook_endpoints.up.sql
--
-- TKT-316i — the Stripe Webhooks endpoint-lifecycle substrate (two
-- public-schema carriers, one pair).
--
--   public.webhook_endpoints — the per-endpoint custody record for the
--                              Stripe Webhooks integration (D12 row 1a;
--                              ADR-041 D11; ADR-039 round-5 D16/D16b;
--                              ADR-008a D2 custodial shape). One row per
--                              (mode × type × tenant) at this cut — the
--                              tenant-lane uniqueness formula below; the
--                              platform-lane cells (unique(mode, type)
--                              WHERE tenant_id IS NULL) move to TKT-316ac
--                              verbatim and are deliberately ABSENT here.
--   public.webhook_events     — the dedup ledger for inbound deliveries
--                              (the db-persisted INSERT … ON CONFLICT
--                              (event_id, mode, lane) DO NOTHING replay
--                              guard; ADR-041 D10.10). Carries EXACTLY the
--                              pinned column set — {event_id plaintext
--                              REQUIRED by D10.10, mode, lane, tenant_id
--                              nullable, event_type, received_at,
--                              created_at} — and never any amount,
--                              currency, PAN, person byte, body correlation
--                              hash (raw_hash is forbidden at this lane),
--                              or PII column. An id surrogate rides for the
--                              row's own identity; it is not part of the
--                              dedup key.
--
-- WHY (migration-policy §1 — production-only purpose): production needs
-- (a) a durable, Transit-ciphered custody record for each Stripe webhook
-- endpoint so the ingress can resolve `whp_<uuid>` → lane/tenant/secret
-- without any provider round-trip, and (b) a durable dedup ledger so a
-- provider redelivery never applies twice, and two API replicas never
-- both win the insert race. Nothing else populates these tables at this
-- lane: no code path creates an endpoint here (creation rides TKT-316ad at
-- the Connect-flip boundary), and no consumer drains the ledger here
-- (TKT-316ae owns the drain). Both tables are inert custody/ledger until
-- those lanes dispatch.
--
-- Tenancy model (ADR-041 D10.1; routing ruling 2026-11-19 — (A) for now):
-- both tables live in public.* with row-class carried in the row
-- (tenant_id NULL = platform lane, never admitted at this cut's door;
-- tenant_id NOT NULL = tenant lane). ENABLE + FORCE ROW LEVEL SECURITY on
-- both; USING-only policies (no WITH CHECK); `app.current_tenant`-first,
-- nullif-aware predicates (`nullif(current_setting('app.current_tenant',
-- true), '')::uuid` — absent or empty context yields zero rows, never
-- permission to read); the platform-lane rows (tenant_id IS NULL) read
-- NOTHING under a tenant context; the B1/service arm
-- (current_setting('app.is_b1_admin', true) = 'true') is the cross-tenant
-- service path for the hint resolver only — never a tenant-reachable
-- limb, and never armed by client input. The platform-context arm of the
-- predicate arrives with TKT-316ac (never at this cut).
--
-- whp_uuid (R14; F-FOLD-4): app-pre-minted bare 128-bit uuid by the
-- caller before Stripe create — NEVER a DB DEFAULT, never gen_random_uuid()
-- here, never NULL. The `whp_` prefix is URL grammar at the route boundary
-- only; storage carries the bare uuid.
--
-- Uniqueness formula (F-19; one formula owns this table):
--   tenant lane:  unique(mode, type, tenant_id) WHERE tenant_id IS NOT NULL
--                 (the named partial unique index below)
--   whp_uuid:     unique (URL-route identity)
--   we_id:        unique (Stripe endpoint reference identity)
--   connected_account_id: unique (D11.7 candidate-selector enrollment);
--                 POSTGRES treats NULLs as distinct, so multiple
--                 NULL-carrying rows (platform lane, TKT-316ac) coexist —
--                 the plain UNIQUE is partial in effect, which is the
--                 pinned posture, not an oversight.
-- NO platform-cell unique at this cut.
--
-- REVOKEs: REVOKE ALL FROM PUBLIC on both carriers — neither table ever
-- holds a PUBLIC grant; the app connects as the migration-owning role,
-- and no member of PUBLIC may read either.
--
-- Go-first chain (migration-policy §1): the Bun models
-- (models.WebhookEndpoint / models.WebhookEvent in
-- apps/core/internal/models/public.go, registered in PublicModels() in the
-- same commit) land WITH this pair — the DDL below is the hand-reviewed
-- twin of the models. There is no `cmd/migrate diff` at HEAD (verified
-- 2026-11-19; apps/core/cmd/migrate/main.go registers only
-- up|down|fresh|status|one|up-to) — the pair is hand-reviewed, never
-- generated.
--
-- Rollback: .down.sql drops the two tables IF EXISTS (policy and RLS
-- state ride with them). Dropping discards endpoint custody rows and the
-- dedup ledger; both are re-creatable by their owning lanes; at this cut
-- no rows exist anywhere (no creation path, no delivery path). If either
-- table carries rows at rollback time, STOP and escalate.

CREATE TABLE IF NOT EXISTS public.webhook_endpoints (
    id                   UUID        NOT NULL DEFAULT gen_random_uuid(),   -- internal row identity; Stripe's reference rides we_id; the route hint rides whp_uuid
    tenant_id            UUID        NULL,                                 -- tenant lane when NOT NULL; platform lane (NULL) never admitted at this cut's door
    mode                 TEXT        NOT NULL CHECK (mode IN ('test','live')),
    type                 TEXT        NOT NULL CHECK (type = 'stripe'),      -- 'stripe' at this cut ('smtp' reserved, never admitted)
    whp_uuid             UUID        NOT NULL,                              -- app-pre-minted route hint; bare 128-bit uuid; never a DB default
    we_id                TEXT        NOT NULL,                              -- Stripe endpoint reference (we_*); opaque provider token, never a uuid
    secret_ciphertext    BYTEA       NOT NULL,                              -- Transit-wrapped whsec_; decrypted ONLY at verify-time inside core; never logged, serialized, returned, or echoed
    kid                  TEXT        NOT NULL,                              -- Transit wrap-key id — bookkeeping only; never a filter, never a gate (S-7)
    connected_account_id TEXT        NULL,                                  -- enrolled Connect account (acct_*); candidate-selector fallback enrollment (S-6/D11.7)
    endpoint_hint        TEXT        NOT NULL,                              -- display-only mask-only hint; never a join key
    active_status        TEXT        NOT NULL CHECK (active_status IN ('disabled','test_only','live')),
    event_count          BIGINT      NOT NULL DEFAULT 0,                    -- delivery counter (monotone at the seam; never a decision input)
    configuration_version BIGINT     NOT NULL DEFAULT 1,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    retire_after         TIMESTAMPTZ NULL,                                  -- NULL while the row is operative; set by the successor rotation lane at confirm (S-8)
    PRIMARY KEY (id),
    CONSTRAINT webhook_endpoints_whp_uuid_key UNIQUE (whp_uuid),
    CONSTRAINT webhook_endpoints_we_id_key UNIQUE (we_id),
    CONSTRAINT webhook_endpoints_connected_account_id_key UNIQUE (connected_account_id)
);

-- Tenant-lane uniqueness formula (F-19): one row per (mode, type, tenant).
CREATE UNIQUE INDEX IF NOT EXISTS webhook_endpoints_mode_type_tenant_key
    ON public.webhook_endpoints (mode, type, tenant_id)
    WHERE tenant_id IS NOT NULL;

COMMENT ON TABLE public.webhook_endpoints IS
    'Transit-ciphered Stripe Webhooks endpoint custody record (TKT-316i, 000058, ADR-041 D11/D10, ADR-039 D16): one row per (mode,type,tenant) at this cut; whp_uuid is the app-pre-minted bare-uuid route hint (the whp_ prefix is URL grammar at the route boundary only); secret_ciphertext is decrypted only at verify-time inside core and never leaves it; tenant_id NULL rows (platform lane) arrive with TKT-316ac and are refused at this cut''s door';
COMMENT ON COLUMN public.webhook_endpoints.secret_ciphertext IS
    'Transit-wrapped whsec_ material. Opaque bytes. Never logged, never serialized above core, never returned to any surface. Decrypt-at-use only (R4).';
COMMENT ON COLUMN public.webhook_endpoints.whp_uuid IS
    'Bare 128-bit uuid, app-pre-minted before Stripe create. The whp_ prefix is URL grammar at the route boundary only — never storage, never a string column (R14).';
COMMENT ON COLUMN public.webhook_endpoints.endpoint_hint IS
    'Display-only mask-only hint. Never a join key, never a filter, never authorization.';

REVOKE ALL ON public.webhook_endpoints FROM PUBLIC;

CREATE TABLE IF NOT EXISTS public.webhook_events (
    id          BIGINT      NOT NULL GENERATED ALWAYS AS IDENTITY,       -- surrogate row identity; NOT part of the dedup key
    event_id    TEXT        NOT NULL,                                    -- provider event id (evt_*); plaintext REQUIRED by ADR-041 D10.10
    mode        TEXT        NOT NULL CHECK (mode IN ('test','live')),
    lane        TEXT        NOT NULL CHECK (lane IN ('tenant','platform')),
    tenant_id   UUID        NULL,                                        -- NULL = platform lane (TKT-316ac); tenant lane at this cut
    event_type  TEXT        NOT NULL,                                    -- provider event name; repeats by design; no uniqueness attached (F-4)
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),                      -- sweep key; the readback SQL orders by (received_at, event_id)
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT webhook_events_event_id_mode_lane_key UNIQUE (event_id, mode, lane)
);

COMMENT ON TABLE public.webhook_events IS
    'db-persisted webhook dedup ledger (TKT-316i, 000058, ADR-041 D10.10): unique(event_id, mode, lane); one insert wins a redelivery race, losers no-op; carries exactly {event_id, mode, lane, tenant_id, event_type, received_at, created_at}; no amount/currency/PAN/person bytes, no body correlation hash (raw_hash forbidden); plaintext event_id only by the D10.10 pin';
COMMENT ON COLUMN public.webhook_events.event_id IS
    'Provider event id, plaintext (ADR-041 D10.10). The dedup key is (event_id, mode, lane) — a live-lane delivery never blocks a test-lane replay; tenant and platform lanes never cross-block.';

REVOKE ALL ON public.webhook_events FROM PUBLIC;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'webhook_endpoints'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.webhook_endpoints ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'webhook_endpoints'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.webhook_endpoints FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'webhook_events'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.webhook_events ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'webhook_events'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.webhook_events FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_webhook_endpoints'
          AND polrelid = 'public.webhook_endpoints'::regclass
    ) THEN
        DROP POLICY tenant_isolation_webhook_endpoints ON public.webhook_endpoints;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_webhook_events'
          AND polrelid = 'public.webhook_events'::regclass
    ) THEN
        DROP POLICY tenant_isolation_webhook_events ON public.webhook_events;
    END IF;
END
$$;

-- B1/service arm first for readability; the OR is order-insensitive.
-- app.current_tenant arm is nullif-aware: absent or empty context yields
-- zero rows, never permission to read. Platform-lane rows (tenant_id IS
-- NULL) read NOTHING under a tenant context — the NULL never equals the
-- armed uuid. The platform-context arm arrives with TKT-316ac, never here.
CREATE POLICY tenant_isolation_webhook_endpoints ON public.webhook_endpoints
    USING (
        current_setting('app.is_b1_admin', true) = 'true'
        OR (
            nullif(current_setting('app.current_tenant', true), '') IS NOT NULL
            AND tenant_id = nullif(current_setting('app.current_tenant', true), '')::uuid
        )
    );

CREATE POLICY tenant_isolation_webhook_events ON public.webhook_events
    USING (
        current_setting('app.is_b1_admin', true) = 'true'
        OR (
            nullif(current_setting('app.current_tenant', true), '') IS NOT NULL
            AND tenant_id = nullif(current_setting('app.current_tenant', true), '')::uuid
        )
    );
