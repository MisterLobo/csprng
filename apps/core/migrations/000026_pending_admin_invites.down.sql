-- 000026_pending_admin_invites — rollback for TKT-141 Slice 2.
--
-- WHY: every migration carries a matching .down.sql so `migrate down`
-- rolls back cleanly during local iteration (migration-policy §1 Rules).
-- Drops the single platform-global pending table; the UNIQUE constraints
-- drop implicitly with it. Nothing else is touched: the tenant identity
-- tables came from 000025, public.invitations / public.memberships /
-- public.opaque_records / public.users are unchanged, and no row in any
-- other table references this one (the accept path destroys rows here;
-- it does not point at them).

DROP TABLE IF EXISTS public.pending_admin_invites;
