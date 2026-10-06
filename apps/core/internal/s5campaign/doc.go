// Package s5campaign is the S5 re-registration campaign driver
// (TKT-218c): the tenant-by-tenant execution AROUND the landed split
// procedure — the published tenant order, the per-tenant cutover
// records, the contact and notice surfaces, the provider-approval
// re-entry gate, the servability interlock and the closing census.
//
// The split procedure itself is NOT here and is NOT modified: it lives
// in internal/s5split (TKT-218b), which exports Preflight and Run and
// stays the single writer of the per-person ceremony, the tenant-local
// audit trail and the legacy-row release. This package decides WHO is
// cut, IN WHICH ORDER, and what the campaign records about it.
//
// Order of execution (the parent's decision, 2026-10-04): machine rows
// first (the procedure's P4 vault and P3 seed-double arms, one call),
// then human rows TENANT BY TENANT — one tenant fully cut, recorded
// and closed before the next opens.
//
// Hard boundaries (each one load-bearing, each one testable):
//
//   - NO HUMAN-TO-TENANCIES MAP. The campaign never holds, derives or
//     persists a view of which human is in which tenancies. Every
//     roster read is pinned to ONE tenant's scope in a transaction
//     (SET LOCAL app.current_tenant), the per-tenant roster is
//     discarded at that tenant's terminal event, and the campaign's
//     own SQL lives in queries.go so the AC-2 static gate can prove
//     no query crosses a tenancy boundary.
//   - TENANCY-SILENT SURFACES. A notice names no tenancy, carries no
//     tenancy count and no per-tenant link (ADR-025 §2). The load-
//     bearing part is not the wording but the COUNT: one notice per
//     anchor per campaign window, enforced by a single tenant-blind TTL
//     bit, because two tenancy-silent notices at one address are
//     themselves the cross-tenant disclosure (ADR-025 §2 binds the
//     holder, not only bystanders).
//   - THE CUTOVER RECORD IS SIXTEEN FIELDS, NO SEVENTEETH, ONE PER
//     TENANT, WRITTEN EXACTLY ONCE at that tenant's terminal event.
//     No per-member row, no other tenancy's slug, no tenancy count, no
//     query text, no roster snapshot. The only value appearing in more
//     than one record is the campaign run id, so two records cannot be
//     aligned into a human-to-tenancies map (ADR-025 §8).
//   - THE CLOSING CENSUS MEASURES, IT DOES NOT ASSUME. AC-6's cross-
//     tenant property cannot be read from inside one tenancy's isolation
//     (000011 gives public.memberships no operator bypass, so the quoted
//     global probe reads zero at every instant — measured, with a known
//     multi-tenant anchor seeded). The census therefore samples DISTINCT
//     tenant ids per NAMED anchor under EACH tenancy's own SET LOCAL and
//     joins the samples OUTSIDE SQL, and the cutover record carries that
//     measurement. A tenancy whose window never opened records
//     `not_measured`, which is a different claim from a measured zero and
//     is cross-checked against the terminal state before a record is
//     accepted. The reader refuses rather than answering when it cannot
//     take a census at all (no anchor, no scope, wrong scope), and a
//     positive control proves the read can fail.
//   - PROVIDER TENANTS DEFER. A tenant whose OWN roster names a
//     provider-kind membership is not cut while the approval seam would
//     self-assert an active (therefore bookable) membership: its
//     terminal state is blocked_pending_tkt_103a, its contact counters are
//     all zero and its census reads not_measured (nothing ran, so nothing
//     is known), and the published order places provider tenancies LAST so
//     they never block the others.
//   - SERVABILITY BEFORE DELETION. A legacy row is released only after
//     the fresh triple serves a channel login. The campaign's own gate
//     is that only members holding a completed ceremony enter the
//     procedure's plan; the procedure's gate is the servability
//     confirmation the ticket's Prerequisites already name. Neither is
//     waivable here, and an unresponsive member's rows are released by
//     the campaign's OWN window-close arm under the Supervisor's
//     2026-10-06 adjudication — recorded on PurgeRequest and in the
//     ticket, never smuggled through the procedure's P3 arm as a
//     mislabelled "seed double".
//   - NO PERSISTED CORRELATOR. The suppression bit is ephemeral and
//     TTL-bounded (ADR-025 §7's store class), carries no tenancy and no
//     count, and is destroyed at the window's close.
package s5campaign
