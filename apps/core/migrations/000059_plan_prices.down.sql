-- 000059_plan_prices.down.sql
--
-- Reverse of 000059_plan_prices.up.sql: drops public.plan_prices
-- wholesale. The REVOKE pair and the COMMENT drop with the table.
-- Nothing outside this pair references the object at this cut, and no
-- seed rides the pair — reversing loses only reconciled artefact
-- pointers and amounts (never created at this lane; rows = 0 at cut).
-- If the table carries rows at rollback time, STOP and escalate —
-- those rows are the reconcile path's pointer + amounts (deploy-time
-- authority); dropping them silently would strand the reconcile cursor
-- and unpublish verified prices from any renderer holding a stale
-- read. Never drop by silence and never narrow a guard by contorting
-- the check.

DROP TABLE IF EXISTS public.plan_prices;
