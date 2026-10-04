package booking

// TKT-213: the single-home rule for the slot-occupancy vocabulary
// (ADR-007 `Amendment 2026-10-04` §M8).
//
// THE PROBLEM THIS FILE EXISTS TO MAKE IMPOSSIBLE. `status.go` declares
// itself the stored status vocabulary's only home (`storedVocabulary`,
// status.go:178-187) and `OccupiesSlot()` (status.go:147-153) is the ruling
// on which states claim a provider's slot. The database needs the same
// ruling as a partial `EXCLUDE` predicate, so the list exists in two
// representations — and drift between them is silent in BOTH directions:
//
//   - TOO NARROW (SQL missing a state OccupiesSlot() claims): that state's
//     booking stops blocking its slot and the provider is double-booked.
//   - TOO WIDE (SQL carrying a state OccupiesSlot() does not claim): a
//     CANCELLED booking blocks its window forever, because the cancelled
//     row is itself the conflicting row — an unrecoverable denial of the
//     provider's own inventory.
//
// Neither raises an error. The only defence that scales with the state
// machine is binding the two representations together mechanically, which
// is what the test below does and what AC 3 requires.
//
// WHY THIS TEST LIVES HERE AND NOT IN internal/models. `models` holds the
// SQL descriptor (models.BookingSlotExclusions) and `booking` holds the
// vocabulary; `booking` imports `models` (bun_store.go:11), so `models`
// CANNOT import `booking` — the test has to sit on the side of the import
// arrow that can see both. That constraint is why the descriptor carries
// the tokens as data with a red-on-drift test rather than as a
// compile-time derivation; the trade-off and the rejected alternative are
// recorded on the descriptor and in TKT-213's decision log.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/csprng/core/internal/models"
)

// slotExclusionMigrationsDir is apps/core/migrations relative to this
// package — the same relative shape availability_test.go and
// models/tenant_integration_test.go use.
const slotExclusionMigrationsDir = "../../migrations"

// bookingsSlotExclusion returns the bookings exclusion descriptor,
// failing if it is absent (an absent descriptor is drift too: the table
// would have no single-winner guarantee at all).
func bookingsSlotExclusion(t *testing.T) models.TableExclusion {
	t.Helper()
	for _, ex := range models.BookingSlotExclusions {
		if ex.Table == "bookings" {
			return ex
		}
	}
	t.Fatal("models.BookingSlotExclusions carries no descriptor for the bookings table — the single-winner slot invariant has no storage home")
	return models.TableExclusion{}
}

// occupyingStoredTokens derives the SQL-side status list FROM the Go
// constants: walk the CLOSED canonical vocabulary and keep the states that
// occupy a slot, rendering each through StoredStatus so the SQL side gets
// the lowercase form a row actually holds.
//
// Walking the whole vocabulary (not a hand-listed trio) is what makes the
// comparison catch a status added to OccupiesSlot() alone.
func occupyingStoredTokens(t *testing.T) []string {
	t.Helper()
	var tokens []string
	for _, s := range statusVocabulary() {
		if !s.OccupiesSlot() {
			continue
		}
		stored, err := StoredStatus(s)
		if err != nil {
			t.Fatalf("StoredStatus(%s): %v — an occupying state with no stored form cannot be rendered into SQL", s, err)
		}
		tokens = append(tokens, stored)
	}
	if len(tokens) == 0 {
		t.Fatal("no canonical status occupies a slot; OccupiesSlot() and the state machine disagree")
	}
	sort.Strings(tokens)
	return tokens
}

// TestBookingSlotExclusionPredicateMatchesOccupiesSlot is AC 3: the SQL
// status list and Status.OccupiesSlot() cannot drift.
//
// It compares the two representations as SETS in both directions, so a
// status added to either side alone fails:
//   - a state OccupiesSlot() claims that the SQL list omits;
//   - a token the SQL list carries that OccupiesSlot() does not claim.
//
// It then pins the surrounding clause — GiST, the per-provider equality
// term, the half-open tstzrange overlap term, and the NOT DEFERRABLE
// posture — because a predicate that renders but is structurally wrong
// (an inclusive upper bound, a missing `provider_id` term) would pass a
// status-set comparison alone.
func TestBookingSlotExclusionPredicateMatchesOccupiesSlot(t *testing.T) {
	ex := bookingsSlotExclusion(t)

	got := append([]string(nil), ex.StatusTokens...)
	sort.Strings(got)
	want := occupyingStoredTokens(t)

	if len(got) != len(want) {
		t.Errorf("SQL predicate carries %d status token(s) %v; OccupiesSlot() claims %d %v — a status was added to one side only",
			len(got), got, len(want), want)
	}
	for i := range got {
		if i < len(want) && got[i] != want[i] {
			t.Errorf("SQL predicate status list %v does not match OccupiesSlot() %v", got, want)
			break
		}
	}

	clause := ex.ConstraintClause()
	for _, want := range []string{
		`ADD CONSTRAINT "bookings_slot_no_overlap"`,
		"EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&)",
		"WHERE (status IN ('pending', 'held', 'confirmed'))",
	} {
		if !strings.Contains(clause, want) {
			t.Errorf("rendered constraint missing %q — got:\n%s", want, clause)
		}
	}

	// NOT DEFERRABLE (ADR-007 §M6): immediate checking is the decision, and
	// a future ALTER that adds DEFERRABLE must fail here rather than move
	// the error to COMMIT silently.
	if strings.Contains(strings.ToUpper(clause), "DEFERRABLE") {
		t.Errorf("constraint is deferrable; ADR-007 §M6 requires immediate per-statement checking — got:\n%s", clause)
	}

	// Half-open [): a third bound argument or an inclusive upper bound
	// would make back-to-back slots mutually exclusive.
	if strings.Contains(clause, "]") {
		t.Errorf("tstzrange must stay [)-canonical so adjacent slots do not collide — got:\n%s", clause)
	}
	if strings.Count(clause, "(") != strings.Count(clause, ")") {
		t.Errorf("unbalanced parentheses in rendered constraint:\n%s", clause)
	}
}

// TestBookingSlotExclusionIsNotDeferrable names the NOT DEFERRABLE
// decision separately so a reviewer searching for it finds a test with
// that name rather than a clause in a larger assertion.
func TestBookingSlotExclusionIsNotDeferrable(t *testing.T) {
	ex := bookingsSlotExclusion(t)
	if strings.Contains(strings.ToUpper(ex.Clause()), "DEFERRABLE") {
		t.Errorf("exclusion clause must not be DEFERRABLE (ADR-007 §M6) — got:\n%s", ex.Clause())
	}
}

// TestBookingSlotExclusionMigrationCarriesTheClause is the migration half
// of the TKT-149 single-source pattern: the 000030 SQL must carry the
// descriptor's rendering VERBATIM, so the template shape
// (tenant_template.bookings, which every future tenant is cloned from)
// and the runtime shape (every schema EnsureTenantSchema materialises)
// cannot drift from each other or from the Go source.
//
// It also pins the btree_gist install and the rollback, because the
// constraint cannot exist without the operator class and a rollback that
// does not drop what the up added is not a rollback.
func TestBookingSlotExclusionMigrationCarriesTheClause(t *testing.T) {
	ex := bookingsSlotExclusion(t)
	up, down := readSlotExclusionMigrations(t)

	if !strings.Contains(up, ex.ConstraintClause()) {
		t.Errorf("000030 up.sql does not carry the Go-rendered constraint clause verbatim.\nwant substring: %s", ex.ConstraintClause())
	}
	for _, ext := range models.BookingSlotExclusionExtensions {
		want := "CREATE EXTENSION IF NOT EXISTS \"" + ext + "\""
		if !strings.Contains(up, want) {
			t.Errorf("000030 up.sql missing %q — the operator class must exist before the EXCLUDE is created", want)
		}
	}
	for _, want := range []string{
		"ALTER TABLE tenant_template.bookings",
		"000030_bookings_slot_exclusion",
		"TKT-213",
		"WHY",
		// Fail loudly on pre-existing overlapping rows: no data-changing
		// statement may appear in a migration whose purpose is to prove the
		// table holds no such rows.
		"FAIL LOUDLY, NO REMEDIATION SQL",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("000030 up.sql missing %q", want)
		}
	}
	for _, line := range strings.Split(up, "\n") {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if strings.HasPrefix(upper, "UPDATE ") || strings.HasPrefix(upper, "DELETE FROM ") {
			t.Errorf("000030 up.sql must not modify booking rows (line %q); remediation is an explicit operator action", strings.TrimSpace(line))
		}
	}
	if !strings.Contains(down, `DROP CONSTRAINT IF EXISTS "bookings_slot_no_overlap"`) {
		t.Errorf("000030 down.sql missing the matching DROP CONSTRAINT")
	}
	if !strings.Contains(down, "btree_gist IS DELIBERATELY LEFT INSTALLED") {
		t.Error("000030 down.sql must state why btree_gist is not dropped (extensions are per-database, not owned by one constraint)")
	}
	for _, line := range strings.Split(down, "\n") {
		if strings.Contains(strings.ToUpper(line), "DROP EXTENSION") {
			t.Errorf("000030 down.sql must not uninstall the shared extension (line %q)", strings.TrimSpace(line))
		}
	}
}

// TestBookingSlotExclusionStatusTokensAreLowercaseStoredForms pins the
// representation, not just the set: bookings.status is free TEXT that the
// repository writes lowercase, so an UPPER_SNAKE token would never match a
// row and the partial predicate would enforce nothing while remaining
// present and introspectable — the inert-constraint failure mode.
func TestBookingSlotExclusionStatusTokensAreLowercaseStoredForms(t *testing.T) {
	ex := bookingsSlotExclusion(t)
	for _, token := range ex.StatusTokens {
		if token != strings.ToLower(token) {
			t.Errorf("status token %q is not lowercase; storedVocabulary (status.go:178-187) renders the stored form lowercase", token)
		}
		if _, err := CanonicalStatus(token); err != nil {
			t.Errorf("status token %q does not round-trip through the stored vocabulary: %v", token, err)
		}
	}
}

// readSlotExclusionMigrations loads the 000030 up/down SQL.
func readSlotExclusionMigrations(t *testing.T) (up, down string) {
	t.Helper()
	upBytes, err := os.ReadFile(filepath.Join(slotExclusionMigrationsDir, "000030_bookings_slot_exclusion.up.sql"))
	if err != nil {
		t.Fatalf("read 000030 up.sql: %v", err)
	}
	downBytes, err := os.ReadFile(filepath.Join(slotExclusionMigrationsDir, "000030_bookings_slot_exclusion.down.sql"))
	if err != nil {
		t.Fatalf("read 000030 down.sql: %v", err)
	}
	return string(upBytes), string(downBytes)
}
