-- 000050_plan_registry — rollback: drop the value-free plan registry.
-- IF EXISTS is pinned (000048/000049 precedent): the drop is complete
-- and reversible by re-applying .up.sql (the seed is idempotent —
-- ON CONFLICT (plan_key) DO NOTHING — so re-apply reseeds exactly
-- the four ruled keys with price_present=false).
--
-- Down-guard ruling (TKT-365b, recorded there — never by silence):
-- no sentinel/locking guard. Value-free rows are re-seedable, and no
-- price_present=true row can exist at any prior close this pair is
-- written against (pre-365c posture; the provisioner is the only
-- flipper and it has not run). If a flipped row is ever found at drop
-- time, STOP and escalate — never drop a flipped row by silence.

DROP TABLE IF EXISTS public.plans;
