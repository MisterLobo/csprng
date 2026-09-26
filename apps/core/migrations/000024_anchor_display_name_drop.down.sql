-- 000024_anchor_display_name_drop.down.sql — TKT-141 Slice 0 rollback.
-- Restores SHAPE ONLY (nullable TEXT per 000003): dropped display
-- names are unrecoverable — profile data was never authoritative
-- on the anchor. Does NOT resurrect the plaintext `email` column
-- (000014's drop stands; the model does not declare it).

ALTER TABLE public.users ADD COLUMN IF NOT EXISTS display_name TEXT;
