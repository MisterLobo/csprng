-- 000063_booking_fee_minor_units.down.sql
--
-- Rollback of 000063_booking_fee_minor_units.up.sql (TKT-316f / ADR-012f).
-- Restores the landed 000062 shape exactly: fee_value returns to
-- numeric(11,2) NOT NULL DEFAULT '0.00'. The division by 100 is the exact
-- inverse of the up conversion's `v*100`, so 250 -> 2.50, 1250 -> 12.50
-- and 99999999999 -> 999999999.99. fee_application / fee_kind are untouched.
-- See the .up.sql header for the machine-generation evidence, WHY statement
-- and disclosed transcription edits.

ALTER TABLE public.tenants
  ALTER COLUMN fee_value TYPE numeric(11,2) USING (fee_value::numeric / 100),
  ALTER COLUMN fee_value SET DEFAULT '0.00';
