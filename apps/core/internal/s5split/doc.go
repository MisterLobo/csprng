// Package s5split implements the S5 idempotent split procedure
// (TKT-218b): it converts every legacy shared identity named in its
// plan into per-tenant isolated identities — fresh `sub`s per tenancy,
// no data move — exactly per the 218a disposition design recorded in
// the ticket's Decision log.
//
// Dispositions consumed, not re-decided:
//
//   - P1 (multi-tenant user_id): fresh ceremony per tenancy, legacy
//     C-side grant rows in public.memberships DELETED post-confirmation,
//     anchor public.users row RETAINED (routing + SMTP only).
//   - P2 (shared sub verifier): fresh ceremony only, legacy shared row
//     in public.opaque_records DELETED post-confirmation.
//   - P3 (dual-tenant seed emails): synthetic doubles DELETED outright,
//     no ceremony; dev re-seeds through the deterministic seeder.
//   - P4 (vault:v1 dead-tenant rows): DELETED outright, no ceremony.
//   - P5 (legacy C-side user_id values): NEVER re-erased here —
//     Preflight asserts 000027 applied and refuses otherwise.
//
// Execution order: fail-closed preflight FIRST, machine rows
// (P4 vault, P3 seed doubles) before human rows (P1+P2), human rows in
// campaign-plan order. Every step is idempotent: a second run exits 0
// touching zero rows.
//
// Boundaries (hard):
//
//   - The procedure never re-erases user_id (P5 — asserts, never repeats).
//   - A person's Email and AnchorID are ONE fact: the email is resolved
//     against the anchor row before any write and the run refuses on a
//     mismatch or a miss, and the ceremony runs through a directory
//     that serves only that resolved id and cannot create a row. The
//     split therefore never mints an anchor nobody consented to, never
//     enrolls one human under another human's plan row, and never
//     retires the grants of anyone but the anchor it enrolled.
//   - The procedure drives the EXISTING tenant-channel registration
//     ceremony (authz.Enroll, consumer audience) per tenancy — no new
//     enrollment or credential UX, no credential minting of its own:
//     per-tenancy verifier bytes arrive as plan INPUT (in production
//     from the human's fresh ceremony via the campaign; in rehearsal
//     as fixture bytes).
//   - The procedure never builds the human-to-tenancies map: the plan
//     names each person's tenancies explicitly (campaign inventory),
//     and no code path lists tenancies for an anchor as a discovery
//     step. Post-confirmation deletion reads retire rows; they discover
//     nothing.
//   - B1/operator anchors (active public.b1_admins row) keep the shared
//     regime per ADR-025:29 and are SKIPPED, never split.
//   - Provider/independent audiences are refused: provider tenancies
//     re-enter through invite/approval states owned by TKT-103 and the
//     218c campaign, and the procedure cannot mint the inviter's
//     capability.
//   - Audit entries are tenant-local (tenant.audit_log) carrying no
//     plaintext legacy sub and no anchor id. Dead-tenant vault rows
//     have no live tenant to own an entry, so they are reported in the
//     run result only — placing them in any live tenant's log would
//     fabricate the tenancy relationship section 8 forbids.
package s5split
