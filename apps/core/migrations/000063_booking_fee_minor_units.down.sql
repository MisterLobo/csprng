ALTER TABLE public.tenants ALTER COLUMN "fee_kind" SET NOT NULL;
ALTER TABLE public.tenants ALTER COLUMN "fee_application" SET NOT NULL;
ALTER TABLE public.tenants ALTER COLUMN "fee_value" SET DATA TYPE numeric, ALTER COLUMN "fee_value" SET NOT NULL, ALTER COLUMN "fee_value" SET DEFAULT 0.00;
