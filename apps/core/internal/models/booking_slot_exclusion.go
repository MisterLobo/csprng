package models

import "strings"

// Bookings single-winner slot invariant as a TABLE property (TKT-213;
// design authority: ADR-007 `Amendment 2026-10-04` §M4–§M8, which
// supersedes ADR-007 §4.1's `UNIQUE (provider_id, start_time)`).
//
// WHY A CONSTRAINT AND NOT ONLY APPLICATION LOGIC. The durable store
// already takes the provider-row lock and re-checks the overlap
// (internal/booking/bun_store.go:132-133, :744-760), and that is sound
// ONLY at the transaction's default isolation — `RunInTx(ctx, nil, …)`
// (bun_store.go:299) means READ COMMITTED, and under REPEATABLE READ the
// post-`FOR UPDATE` re-read runs against the old snapshot, cannot see the
// winner's committed row, finds no overlap, inserts, and commits. Every
// racer wins and nothing reports an error (ADR-007 amendment M3). A money-
// adjacent correctness property held by an unstated per-transaction
// configuration default is the defect; the constraint moves it to a
// property of the table that every writer inherits for free —
// `booking.Service.Create`, `SagaService.ReserveSlot`, the journey-embedded
// creator TKT-051 sanctions and that does not exist yet, any backfill, any
// repair script, any future second process.
//
// WHY NOT A UNIQUE INDEX / btree. `bookings_provider_slot_idx`
// (000001_init.up.sql:107-108) is a plain btree on `(provider_id,
// slot_start)`; it makes the DETECTION query fast and carries no semantics
// at all. It permits any number of rows sharing a `(provider_id,
// slot_start)` pair and permits arbitrarily overlapping windows with
// different starts. Slot length is provider-configurable
// (`provider_settings.slot_duration_minutes`), so ADR-007 §4.1's
// `UNIQUE (provider_id, start_time)` is satisfied by BOTH of two genuinely
// overlapping bookings (10:00–11:00 and 10:30–11:30): its stated guarantee
// is false, which is why the amendment supersedes it rather than adding to
// it. An index is not a weaker constraint; it is not a constraint.
//
// WHY THIS IS NOT A `TableCheck`. See the TableCheck doc note in
// availability.go for the full argument; the short form is that
// `ADD CONSTRAINT … CHECK (<expr>)` cannot carry an operator class, an
// element operator list, or a partial predicate, so the descriptor needed
// three fields `TableCheck` does not have. Overloading `TableCheck.Expr`
// with a pre-rendered `EXCLUDE …` string would have rendered every
// existing consumer (the CHECK renderer's `CHECK (` wrapper, the TKT-149
// parity assertions that build `"CONSTRAINT " + Name + " CHECK (" + Expr +
// ")"`) silently wrong.

// TableExclusion is a named EXCLUDE constraint that Bun v1.2.18 cannot
// render from struct tags — for the same reason TableCheck and TableIndex
// exist (no `check:`/`index:` tag options in schema/table.go; verified
// against the module source, availability.go:18-21). Bun renders a table
// definition and its inline constraints; it does not render a GiST
// exclusion, and there is no tag for `USING gist`, for `tstzrange(…)`, or
// for a partial `WHERE`.
//
// It is BROADER THAN THE NAME "exclusion constraint" implies in exactly
// one respect worth stating: the partial `WHERE` predicate here is
// rendered from StatusTokens, so the descriptor carries row-value data,
// not only structure. That is deliberate — see BookingSlotExclusions.
//
// Fields:
//
//   - Table: unqualified table name, matching the TableCheck.Table /
//     TableIndex.Table convention so one registry can hold all three.
//   - Name: the SQL constraint name, shared by the migration SQL and by
//     EnsureTenantSchema. Constraint names are per-schema, so a duplicate
//     across two tenant schemas is legal and expected.
//   - Elements: the parenthesised exclusion element list INCLUDING the
//     outer parentheses, e.g.
//     `(provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)`.
//     Code-defined; never user input.
//   - StatusTokens: the lowercase stored-vocabulary tokens of the states
//     that occupy a slot. It renders the partial predicate, and it is the
//     one place the SQL-side status list exists — see the binding note on
//     BookingSlotExclusions.
type TableExclusion struct {
	Table        string
	Name         string
	Elements     string
	StatusTokens []string
}

// Predicate renders the partial predicate as it appears after `WHERE`,
// parenthesised exactly as the normative shape in ADR-007 §M4 writes it.
func (ex TableExclusion) Predicate() string {
	tokens := make([]string, 0, len(ex.StatusTokens))
	for _, token := range ex.StatusTokens {
		tokens = append(tokens, quoteSQLLiteral(token))
	}
	return "(status IN (" + strings.Join(tokens, ", ") + "))"
}

// Clause renders `EXCLUDE USING gist (<elements>) WHERE (<predicate>)`.
//
// NOT DEFERRABLE, and that is a decision rather than an omission
// (ADR-007 §M6): every reservation in this system is a single-statement
// write inside one transaction, so deferral buys nothing, and immediate
// checking is what raises `23P01` at the statement a caller can attribute
// to one booking attempt rather than at COMMIT. Deferring would also let a
// racer insert a temporarily-overlapping row that another transaction can
// read under READ COMMITTED — widening the very window the invariant exists
// to close. Revisiting it takes a new dated decision, not a silent
// `ALTER TABLE`; TestBookingSlotExclusionIsNotDeferrable holds the line.
func (ex TableExclusion) Clause() string {
	return "EXCLUDE USING gist " + ex.Elements + " WHERE " + ex.Predicate()
}

// ConstraintClause renders the whole `ADD CONSTRAINT …` clause — the exact
// substring the migration SQL must carry verbatim. It is exported because
// the parity assertions in internal/booking
// (TestBookingSlotExclusionMigrationCarriesTheClause) compare the migration
// file against this rendering, which is what stops the template shape and
// the runtime shape from drifting.
func (ex TableExclusion) ConstraintClause() string {
	return "ADD CONSTRAINT " + quoteIdent(ex.Name) + " " + ex.Clause()
}

// BookingSlotExclusions is the single source for the exclusion
// constraints applied to tenant tables. Consumed by
// 000030_bookings_slot_exclusion.up.sql (the template shape) and by
// EnsureTenantSchema (every materialised per-tenant shape); pinned by
// parity tests on both sides.
//
// WHY partial (`WHERE`), and why the predicate must exist at all.
// `Status.OccupiesSlot()` (internal/booking/status.go:147-153) returns true
// for exactly PENDING / HELD / CONFIRMED. A BLANKET `EXCLUDE` would let one
// CANCELLED booking block its own window forever: the cancelled row is
// itself the conflicting row, so nothing could ever rebook that slot. That
// is an unrecoverable denial of the provider's inventory, and cancellation
// is a required transition (ADR-007 §2.3). The predicate mirrors
// OccupiesSlot() and nothing more.
//
// WHY adjacency stays legal: `tstzrange(slot_start, slot_end)` with no
// third bound argument is `[)`-canonical, and `&&` on half-open ranges does
// not treat `[10:00,11:00)` and `[11:00,12:00)` as overlapping.
// Back-to-back slots are the normal case and must not be a violation. Do
// not "fix" this with a third bound argument — that would make every
// consecutive pair of slots on a provider's day mutually exclusive.
//
// WHY scoped per provider: `WITH =` is part of the exclusion key, so the
// same window claimed by a DIFFERENT provider is legal. The invariant is
// about one provider's inventory, not about wall-clock time in general.
//
// WHY `provider_id` is a UUID term. The template declared it TEXT
// (000001_init.up.sql:93) but 000021_entity_id_uuid_convergence.up.sql:43-44
// converts it, and models.Booking.ProviderID is `uuid.UUID`. GiST has no
// native opclass for `uuid` (nor for `text`), so the `WITH =` term has no
// operator class to bind to and the EXCLUDE cannot be created at all
// without `btree_gist`, which supplies `uuid_ops`. The range-overlap term
// needs NO extension: `range_ops` for `tstzrange` is core GiST in
// `pg_catalog`. Writing the DDL against the template's original TEXT would
// not apply to the shape the chain leaves behind.
var BookingSlotExclusions = []TableExclusion{
	{
		Table:    "bookings",
		Name:     "bookings_slot_no_overlap",
		Elements: "(provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)",
		// THE SINGLE-HOME RULE (ADR-007 §M8). This list is NOT a second
		// ruling and must never be edited on its own. `status.go` declares
		// itself the stored status vocabulary's only home
		// (storedVocabulary, status.go:178-187) and `OccupiesSlot()`
		// (status.go:147-153) is the ruling on which states occupy; these
		// three tokens are the lowercase stored rendering of that ruling
		// (pending / held / confirmed). The binding is enforced by
		// TestBookingSlotExclusionPredicateMatchesOccupiesSlot in
		// internal/booking, which derives the expected set from
		// OccupiesSlot() over the full canonical vocabulary and fails in
		// BOTH directions — a state added to OccupiesSlot() but not here,
		// and a token here that OccupiesSlot() does not claim.
		//
		// WHY the binding is a test and not a compile-time derivation:
		// `booking` imports `models` (bun_store.go:11), so `models` cannot
		// import `booking` without an import cycle. A literal here plus a
		// red-on-drift test in the package that owns the vocabulary is the
		// only shape the current import graph allows, and it is the shape
		// TKT-149's AvailabilityChecks parity tests already use. The
		// rejected alternative (init-time registration of the vocabulary
		// into models) would make a tenant schema silently miss the
		// constraint whenever the booking package is not linked into the
		// caller's binary — a worse failure than a duplication a test can
		// catch. Recorded in TKT-213's decision log.
		StatusTokens: []string{"pending", "held", "confirmed"},
	},
}

// BookingSlotExclusionExtensions is the single source for the PostgreSQL
// extensions the exclusion constraints above require at constraint-creation
// time. An operator class must EXIST when the `EXCLUDE` is created, so this
// list has to be installed before any exclusion is added — hence
// EnsureTenantSchema runs ensureTenantExtensions before
// ensureTenantExclusions, and 000030 installs it before the ALTER.
//
// This is a named array of extension names and nothing else: no DSN, no
// credentials, no connection config (migration-policy.md §4). Names are
// quoted by the renderer and are code-defined.
//
// Two obligations follow from `btree_gist` and both are easy to miss:
//
//  1. EXTENSIONS ARE PER-DATABASE, not per-instance. It must be present in
//     every database that will hold a tenant schema — every venue, every
//     tenant-side test database, every production database. Installed in
//     `postgres`, it does nothing for `csprng_prod`.
//  2. THE INSTALLING ROLE NEEDS CREATE ON THAT DATABASE. `btree_gist` is a
//     TRUSTED extension (measured on the live venue 2026-10-04: offered at
//     1.8, `superuser = f`, `trusted = t` in pg_available_extension_versions),
//     so no superuser is required — but CREATE on the database still is,
//     and a role without it gets a plain permission error here rather than
//     an opaque "operator class uuid_ops does not exist" at the ALTER.
//
// License: bundled PostgreSQL contrib, PostgreSQL Licence — the explicit
// GREEN tier of docs/architecture/license-policy.md:26. The registry row is
// owed by the research lane per that policy's Audience, not asserted here.
var BookingSlotExclusionExtensions = []string{
	"btree_gist",
}

// quoteSQLLiteral renders s as a single-quoted SQL string literal. Doubling
// embedded quotes is defense in depth: the values are code-defined stored
// vocabulary tokens, but the function that ultimately feeds them is the
// booking status mapping, and a renderer that cannot represent a quote is a
// renderer someone will one day hand a hostile value.
func quoteSQLLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
