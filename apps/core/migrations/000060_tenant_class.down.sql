-- 000060_tenant_class.down.sql
--
-- Reverse of 000060_tenant_class.up.sql: drops public.tenants.class,
-- the tenant-class discriminant (TKT-316z R11). Bun-rendered rollback,
-- transcribed verbatim from migrate.NewAutoMigrator(...).CreateSQLMigrations
-- (bun v1.2.18) with the same single disclosed edit as the up file —
-- quoted identifiers unquoted to the executable template form
-- (`"public"."tenants"` → `public.tenants`, `"class"` → `class`);
-- ddlparity's ALTER regex accepts unquoted qualified names only.
--
-- The column is nullable with no CHECK/NOT NULL (F-DISPATCH-2), so no
-- constraint is dropped here — only the column. Any class value minted
-- at this lane lives solely in this column; dropping it removes the
-- persisted discriminant, and GetTenant/GetStatus no longer carry it.
-- No index, FK, or trigger references the column, so the plain DROP is
-- complete. No pre-existing row is rewritten by this direction.

ALTER TABLE public.tenants DROP COLUMN class;
