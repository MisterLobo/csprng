// Package policy implements the TKT-103a policy core: the vertical
// vocabulary with typed per-vertical evidence requirements, the
// tenant-scoped verification state machine, the B1-default vs B2-override
// precedence engine with permission classes and who-set-it audit, and the
// read-path predicate contract (with its tenant scope in the same clause)
// that the discovery (TKT-051) and payout (TKT-093) surfaces must honor.
//
// The package is deliberately pure: stdlib plus google/uuid only, no
// database, no booking, no ranking imports. Verification persistence lands
// as nullable columns on public.memberships per the database-lead ruling
// (TKT-103a decision row 2026-10-13, commit b94cfcea); VerificationState
// mirrors those ruled columns field-for-field so the model change is a
// transcription, not a redesign, once `migrate diff` can produce the chain
// (recorded blocker: no diff tooling exists in the tree and the pgtest
// venue at 15432 is unscheduled).
package policy
