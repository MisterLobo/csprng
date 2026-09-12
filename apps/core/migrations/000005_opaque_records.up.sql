-- 000005_opaque_records — Core-side OPAQUE verifier-record store.
--
-- Context: TKT-070 A-narrow (Signal computes, Core stores). Signal
-- runs the PAKE against WASM clients and fetches the stored record
-- over the narrow `OpaqueRecordService.GetRecord` RPC (sub-only in,
-- found-never-NOT_FOUND); Core resolves sub→tenant→record
-- server-side via its membership lookup (Repair R3: tenancy never
-- comes from the caller).
--
-- Placement: GLOBAL `public.opaque_records` keyed by `sub`,
-- following the TKT-052 membership precedent — NOT per-tenant
-- schema tables. A record is cross-tenant-addressed by `sub`
-- exactly like a membership row: the GetRecord caller presents only
-- `sub`, and a record cannot meaningfully live inside two tenant
-- schemas at once. rbac-rls.md §3.1's "no tenant_id column" rule
-- applies to TENANT-SCOPED tables (bookings, sessions, …) whose
-- schema IS the boundary — not to this GLOBAL table, which
-- REFERENCES tenants instead of living inside one. Rejected
-- alternative (per-tenant-schema record tables): the resolver
-- would have to fan out across N tenant schemas per lookup
-- (or trust a caller-presented tenant, violating R3) — recorded
-- in the TKT-070 Decision log.
--
-- Tables added in this migration:
--
--   public.opaque_records — one row per stable opaque `sub`.
--     sub        TEXT PRIMARY KEY (1–256 bytes via
--                opaque_records_sub_len_chk, mirroring Signal's
--                MAX_SUB_LEN=256). TEXT, not UUID: the store never
--                rejects a well-formed Signal `sub` at the SQL
--                layer; non-UUID subs resolve to found=false at the
--                service layer. No FK to public.users (same v1
--                simplification as memberships: the row may precede
--                the user row; see 000003 + TKT-052 Decision log).
--     tenant_id  UUID NULL REFERENCES public.tenants(id)
--                ON DELETE CASCADE — enrollment tenant (audit +
--                tenant-match gate). NULL = B1 platform
--                (tenant-less) record: B1 admins have no tenant by
--                design (see public.b1_admins), so NOT NULL would
--                invent a fake tenant or block B1 enrollment.
--     record     BYTEA NOT NULL — opaque OPAQUE record bytes. Core
--                stores + serves, never interprets PAKE interiors.
--                Bounded by opaque_records_record_len_chk
--                (spike-interim storage guard, NOT a ratified wire
--                value — final envelope sizes OPEN per ADR-017).
--
-- Idempotency: CREATE TABLE IF NOT EXISTS plus the DO $$ ...
-- pg_constraint ... $$ pattern that 000002/000003 established, so
-- re-running the migration against a partially-applied schema
-- converges instead of failing.

-- ---------------------------------------------------------------------
-- public.opaque_records
-- ---------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS public.opaque_records (
    sub         TEXT PRIMARY KEY,
    tenant_id   UUID,
    record      BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Sub length CHECK — 1–256 bytes (Signal MAX_SUB_LEN parity).
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'opaque_records_sub_len_chk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records
            ADD CONSTRAINT opaque_records_sub_len_chk CHECK (
                char_length(sub) BETWEEN 1 AND 256
            );
    END IF;
END
$$;

-- Record-bytes length CHECK — non-empty, spike-interim 8 KiB cap.
-- Real OPAQUE server records are sub-KiB; the cap is abuse guard
-- only (storage, not wire — final envelope sizes OPEN per ADR-017).
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'opaque_records_record_len_chk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records
            ADD CONSTRAINT opaque_records_record_len_chk CHECK (
                octet_length(record) BETWEEN 1 AND 8192
            );
    END IF;
END
$$;

-- FK to public.tenants(id) — NULL (B1) rows skip the check;
-- non-NULL rows die with their tenant (stale records cannot
-- outlive the tenant they were enrolled under).
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'opaque_records_tenant_id_fk'
          AND conrelid = 'public.opaque_records'::regclass
    ) THEN
        ALTER TABLE public.opaque_records
            ADD CONSTRAINT opaque_records_tenant_id_fk
            FOREIGN KEY (tenant_id) REFERENCES public.tenants(id)
            ON DELETE CASCADE;
    END IF;
END
$$;

-- Lookup index for the per-tenant admin path (list a tenant's
-- enrolled records). The hot GetRecord path (by sub) is covered
-- by the PRIMARY KEY.
CREATE INDEX IF NOT EXISTS opaque_records_tenant_idx
    ON public.opaque_records (tenant_id);
