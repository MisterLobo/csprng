-- 000053_price_overrides_extend — rollback: drop exactly the three
-- cells this pair adds (IF EXISTS, idempotent).
--
-- Down-guard ruling (never by silence): dropping these columns
-- destroys committed tenant business data (authored override amounts).
-- If ANY row of any tenant schema carries a non-NULL
-- unit_amount_minor at drop time, STOP and escalate — never drop by
-- silence and never narrow the guard by contorting the check. Legacy
-- and verdict-only rows (all three cells NULL) round-trip cleanly:
-- up ⇒ columns born NULL, down ⇒ columns gone, up ⇒ columns born NULL
-- again.

ALTER TABLE tenant_template.price_changes
    DROP COLUMN IF EXISTS interval,
    DROP COLUMN IF EXISTS currency,
    DROP COLUMN IF EXISTS unit_amount_minor;
