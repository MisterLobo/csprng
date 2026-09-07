-- 000001_init down — reverse of 000001_init.up.sql.
--
-- Drops in inverse order so foreign keys / views that depend on later
-- objects are torn down first. The template schema is dropped last
-- because it references none of the other objects.

DROP INDEX IF EXISTS public.org_settings_org_idx;
DROP TABLE IF EXISTS public.tenant_template.org_settings;

DROP TABLE IF EXISTS public.tenant_template.consumers;

DROP INDEX IF EXISTS public.providers_org_idx;
DROP TABLE IF EXISTS public.tenant_template.providers;

DROP INDEX IF EXISTS public.sessions_consumer_idx;
DROP INDEX IF EXISTS public.sessions_provider_idx;
DROP INDEX IF EXISTS public.sessions_booking_idx;
DROP TABLE IF EXISTS public.tenant_template.sessions;

DROP INDEX IF EXISTS public.bookings_org_status_idx;
DROP INDEX IF EXISTS public.bookings_consumer_idx;
DROP INDEX IF EXISTS public.bookings_provider_slot_idx;
DROP TABLE IF EXISTS public.tenant_template.bookings;

DROP SCHEMA IF EXISTS public.tenant_template;

DROP INDEX IF EXISTS public.schema_migrations_name_idx;
DROP TABLE IF EXISTS public.schema_migrations;

DROP INDEX IF EXISTS public.tenants_schema_name_idx;
DROP INDEX IF EXISTS public.tenants_subdomain_idx;
DROP TABLE IF EXISTS public.tenants;
