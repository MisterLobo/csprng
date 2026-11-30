-- 000051_plan_manifest — rollback: drop the manifest carrier.
-- IF EXISTS is pinned (000048/000049/000050 precedent): the drop is
-- complete and reversible by re-applying .up.sql (the seed is idempotent
-- — ON CONFLICT (plan_key) DO NOTHING — so re-apply reseeds exactly
-- the four ruled keys as sentinel rows).
--
-- Down-guard ruling (TKT-365d, recorded here — never by silence):
-- no sentinel/locking guard. Sentinel rows are re-seedable, and no
-- verified row can exist at any close this pair is written against
-- (pre-provisioner posture; the provisioner is the only writer of a
-- verified digest and it has not run). If a status='verified' row is
-- ever found at drop time, STOP and escalate — never drop verified
-- state by silence.

DROP TABLE IF EXISTS public.plan_manifest;
