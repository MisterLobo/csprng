ALTER TABLE public.tenants ALTER COLUMN "fee_kind" DROP NOT NULL, ALTER COLUMN "fee_kind" DROP DEFAULT;
ALTER TABLE public.tenants ALTER COLUMN "fee_application" DROP NOT NULL, ALTER COLUMN "fee_application" DROP DEFAULT;
ALTER TABLE public.tenants ALTER COLUMN "fee_value" SET DATA TYPE bigint, ALTER COLUMN "fee_value" DROP NOT NULL, ALTER COLUMN "fee_value" DROP DEFAULT;
