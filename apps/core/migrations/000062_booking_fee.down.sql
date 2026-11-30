-- 000062_booking_fee.down.sql
--
-- Rollback of 000062_booking_fee.up.sql (TKT-316f). Drops exactly the three
-- booking-fee carrier columns and nothing else. See the .up.sql header for
-- the machine-generation evidence, WHY statement and disclosed transcription
-- edits. No backfill rides this pair, so rollback loses no lane-minted data.

ALTER TABLE public.tenants DROP COLUMN fee_value;
ALTER TABLE public.tenants DROP COLUMN fee_kind;
ALTER TABLE public.tenants DROP COLUMN fee_application;
