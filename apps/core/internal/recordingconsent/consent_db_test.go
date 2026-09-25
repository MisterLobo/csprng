package recordingconsent

// TKT-180 interim — the DB-side fail-closed guarantees.
//
// Two things are proved here without a live database:
//
//  1. TRANSPORT/PARSE FAILURE DENIES. AuthorizePlayback must return
//     Allow=false on every error path — nil DB, driver error, no row.
//     The fake driver below stands in for a database that is down or
//     returns nothing; it records nothing and speaks no protocol, so a
//     passing test cannot be an artifact of a real DB behaving well.
//
//  2. THE 24h WINDOW IS ENFORCED ON THE DB CLOCK. The grant and sweep
//     statements are pinned by exact SQL text: they must carry now() and
//     must NOT carry any caller-supplied timestamp, because a skewed
//     caller clock must never be able to widen its own grant window.
//     This is asserted on the rendered query (AppendQuery) rather than by
//     executing, so the property is checked deterministically without a
//     database clock to wait on.
//
//  3. "LATEST PROMPT WINS" IS A TOTAL ORDER (security finding F1). The
//     lookup is pinned to order by consent_seq, the DB-owned per-insert
//     sequence — never by created_at, which is the transaction timestamp
//     and therefore ties between two prompts written in one transaction.
//     A tied {granted, declined} pair resolved by created_at could return
//     the granted row and ALLOW. The gate's fail-closed backstop for a
//     pair that shares a consent_seq (unreachable through the writer, the
//     column is UNIQUE) is pinned here too: deny, never pick one.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/models"
)

// fakeDBErr is the transport failure the fake driver injects. Tests set
// it before opening; the mutex guards against a stray concurrent open.
//
// fakeDBRows is how many rows the driver returns, and fakeDBGarbage makes
// the single returned row unscanable into the model (an integer in the
// consent_status column) so the parse-failure path is reachable without a
// real database.
//
// fakeDBImages injects explicit row images (one []driver.Value per row,
// shaped like consentRowColumns) for the insert-order tests: a real
// database is the only thing that can reproduce a duplicate pair, so the
// gate's two-row handling is driven through the fake instead. When it is
// nil the driver falls back to the fakeDBRows/fakeDBGarbage behaviour.
var (
	fakeDBMu      sync.Mutex
	fakeDBErr     error
	fakeDBRows    int
	fakeDBGarbage string
	fakeDBImages  [][]driver.Value
)

// fakeConsentDriver is a witness-only database/sql driver (same approach
// as internal/db/fakedriver_test.go): it never dials anything, so
// openFakeDB performs no network I/O and no test can silently depend on a
// reachable database.
type fakeConsentDriver struct{}

type fakeConsentConn struct{}

type fakeConsentRows struct {
	remaining int
	garbage   string
	images    [][]driver.Value
	index     int
}

func (fakeConsentDriver) Open(string) (driver.Conn, error) { return &fakeConsentConn{}, nil }

func init() { sql.Register("recordingconsenttest", fakeConsentDriver{}) }

func (c *fakeConsentConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("fake: Prepare is not supported")
}
func (c *fakeConsentConn) Close() error { return nil }
func (c *fakeConsentConn) Begin() (driver.Tx, error) {
	return nil, errors.New("fake: Begin is not supported")
}

func (c *fakeConsentConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	fakeDBMu.Lock()
	dbErr, rows, garbage, images := fakeDBErr, fakeDBRows, fakeDBGarbage, fakeDBImages
	fakeDBMu.Unlock()
	if dbErr != nil {
		return nil, dbErr
	}
	if len(images) > 0 {
		return &fakeConsentRows{images: images}, nil
	}
	return &fakeConsentRows{remaining: rows, garbage: garbage}, nil
}

func (c *fakeConsentConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	fakeDBMu.Lock()
	dbErr := fakeDBErr
	fakeDBMu.Unlock()
	if dbErr != nil {
		return nil, dbErr
	}
	return driver.RowsAffected(0), nil
}

// consentRowColumns mirrors the RecordingArtifact column order so a
// non-empty row exercises the real scan path. consent_seq is last because
// it is the last field of the struct (and the last column 000023 adds).
var consentRowColumns = []string{
	"id", "session_id", "participant_sub", "consent_status",
	"consented_at", "consent_expires_at", "created_at", "updated_at",
	"consent_seq",
}

// consentSeqColumn is the index of consent_seq in consentRowColumns.
const consentSeqColumn = 8

func (r *fakeConsentRows) Columns() []string { return consentRowColumns }
func (r *fakeConsentRows) Close() error      { return nil }

func (r *fakeConsentRows) Next(dest []driver.Value) error {
	// Explicit row images (insert-order tests): hand the values over
	// verbatim so the test controls the stored statuses and the
	// consent_seq values the gate is supposed to order by.
	if len(r.images) > 0 {
		if r.index >= len(r.images) {
			return io.EOF
		}
		image := r.images[r.index]
		r.index++
		if len(image) != len(dest) {
			return errors.New("fake: injected row image does not match the column list")
		}
		copy(dest, image)
		return nil
	}
	if r.remaining <= 0 {
		return io.EOF
	}
	r.remaining--
	if r.garbage == "" {
		return io.EOF
	}
	// One row carrying a value the model cannot represent, so the
	// scan fails. The caller picks the corruption via fakeDBGarbage.
	for i := range dest {
		dest[i] = nil
	}
	if r.garbage == "status" && len(dest) > 3 {
		// A non-text value in consent_status: database/sql coerces it to
		// a string, yielding a status string that is in the CHECK's
		// vocabulary nowhere.
		dest[3] = int64(1)
	}
	if r.garbage == "id" && len(dest) > 0 {
		// A malformed UUID in the primary key column: no conversion
		// exists, so the scan itself errors.
		dest[0] = "not-a-uuid"
	}
	// consent_seq is NOT NULL in the stored shape; a nil there would
	// fail the scan and mask the cell under test, so it carries a
	// value like a real row's.
	dest[consentSeqColumn] = int64(1)
	return nil
}

// openFakeDB returns a Bun handle over the fake driver with the injected
// error/row count, resetting the injection first. Never dials.
func openFakeDB(t *testing.T, dbErr error, rows int) *bun.DB {
	t.Helper()
	return openFakeDBRows(t, dbErr, rows, "")
}

// openFakeDBRows is openFakeDB with control over the corruption of the
// returned row ("", "status", or "id").
func openFakeDBRows(t *testing.T, dbErr error, rows int, garbage string) *bun.DB {
	t.Helper()
	fakeDBMu.Lock()
	fakeDBErr, fakeDBRows, fakeDBGarbage, fakeDBImages = dbErr, rows, garbage, nil
	fakeDBMu.Unlock()
	return openInjectedFakeDB(t)
}

// openFakeImages returns a Bun handle whose lookup returns exactly the
// given row images (see consentRowImage), newest first as the query
// promises. Never dials.
func openFakeImages(t *testing.T, images ...[]driver.Value) *bun.DB {
	t.Helper()
	fakeDBMu.Lock()
	fakeDBErr, fakeDBRows, fakeDBGarbage, fakeDBImages = nil, 0, "", images
	fakeDBMu.Unlock()
	return openInjectedFakeDB(t)
}

func openInjectedFakeDB(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("recordingconsenttest", "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// consentRowImage builds one row image shaped like consentRowColumns. It
// is how a hermetic test states "the database holds these two rows for
// one (session, participant) pair" without a database: status, the grant
// timestamp and the insert sequence are the only cells the ordering
// tests care about; createdAt is shared by the pair to reproduce the F1
// tie (created_at is the transaction timestamp).
func consentRowImage(id string, status string, consentedAt *time.Time, consentSeq int64, createdAt time.Time) []driver.Value {
	var granted any
	if consentedAt != nil {
		granted = *consentedAt
	}
	return []driver.Value{
		id,
		"11111111-1111-1111-1111-111111111111",
		"sub-abc",
		status,
		granted,
		grantedAt,
		createdAt,
		createdAt,
		consentSeq,
	}
}

// TestAuthorizePlaybackDeniesOnTransportError is the fail-closed proof
// for the DB read path: when the database cannot answer, the gate must
// deny AND surface the error. It must never return Allow=true on an
// unreadable consent state, and it must never return a nil error that a
// caller could mistake for "no consent needed".
func TestAuthorizePlaybackDeniesOnTransportError(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("fake: connection refused")
	db := openFakeDB(t, boom, 0)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if verdict.Allow {
		t.Error("AuthorizePlayback allowed playback on a transport error — fail-closed violated")
	}
	if err == nil {
		t.Error("AuthorizePlayback returned nil error on a transport error — the caller cannot distinguish a failure from a decision")
	}
	if !errors.Is(err, boom) {
		t.Errorf("AuthorizePlayback error = %v, want it to wrap the transport error", err)
	}
	if verdict.Reason == "" {
		t.Error("denied verdict has an empty reason")
	}
}

// TestAuthorizePlaybackDeniesOnNoRow pins the unknown-consent cell of the
// matrix: no row at all is the normal state before any prompt is issued.
// It denies with a machine-readable reason and NO error — unknown is
// denied, not errored, so a caller does not retry-loop on a state that is
// simply "never asked".
func TestAuthorizePlaybackDeniesOnNoRow(t *testing.T) {
	ctx := context.Background()
	db := openFakeDB(t, nil, 0)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if verdict.Allow {
		t.Error("AuthorizePlayback allowed playback with no consent row — default-deny violated")
	}
	if err != nil {
		t.Errorf("no-row case must deny without an error, got %v", err)
	}
	if verdict.Reason != ReasonDeniedMissing {
		t.Errorf("Reason = %q, want %q", verdict.Reason, ReasonDeniedMissing)
	}
}

// TestAuthorizePlaybackDeniesOnParseError covers a row that cannot be
// scanned into the model: still deny, and still surface the error, because
// an unreadable consent state is not an absent one.
func TestAuthorizePlaybackDeniesOnParseError(t *testing.T) {
	ctx := context.Background()
	db := openFakeDBRows(t, nil, 1, "id")

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if verdict.Allow {
		t.Error("AuthorizePlayback allowed playback on an unparseable row — fail-closed violated")
	}
	if err == nil {
		t.Error("AuthorizePlayback returned nil error on an unparseable row")
	}
	if verdict.Reason == "" {
		t.Error("denied verdict has an empty reason")
	}
}

// TestAuthorizePlaybackDeniesOnUnrecognisedStoredStatus pins the corrupt-
// data cell: a row whose consent_status scans to a string outside the
// CHECK vocabulary (here an integer coerced to "1") must deny as an
// unknown status, not as anything resembling consent. The stored CHECK
// makes this state unreachable through the writer; this test proves that
// if it ever appears anyway — a hand-edited row, a restored dump, a
// future writer bug — the gate still refuses it.
func TestAuthorizePlaybackDeniesOnUnrecognisedStoredStatus(t *testing.T) {
	ctx := context.Background()
	db := openFakeDBRows(t, nil, 1, "status")

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if err != nil {
		t.Fatalf("AuthorizePlayback: %v", err)
	}
	if verdict.Allow {
		t.Error("AuthorizePlayback allowed playback for a status outside the CHECK vocabulary")
	}
	if verdict.Reason != ReasonDeniedUnknown {
		t.Errorf("Reason = %q, want %q", verdict.Reason, ReasonDeniedUnknown)
	}
}

// TestAuthorizePlaybackNilDBDenies pins the unusable-DB guard: a nil
// handle is a programming error, and it must deny rather than panic or
// defer to some ambient default.
func TestAuthorizePlaybackNilDBDenies(t *testing.T) {
	verdict, err := AuthorizePlayback(context.Background(), nil, uuid.New(), "sub-abc", grantedAt)
	if verdict.Allow {
		t.Error("AuthorizePlayback allowed playback with a nil DB")
	}
	if err == nil {
		t.Error("AuthorizePlayback(nil DB) returned nil error")
	}
}

// TestAuthorizePlaybackUnaddressableInputDenies pins that an empty
// (session, participant) pair denies with the missing reason rather than
// issuing a lookup that could match another participant's consent.
func TestAuthorizePlaybackUnaddressableInputDenies(t *testing.T) {
	ctx := context.Background()
	db := openFakeDB(t, nil, 0)
	for _, tc := range []struct {
		name        string
		sessionID   uuid.UUID
		participant string
	}{
		{"zero session id", uuid.Nil, "sub-abc"},
		{"empty participant sub", uuid.New(), ""},
		{"both empty", uuid.Nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verdict, err := AuthorizePlayback(ctx, db, tc.sessionID, tc.participant, grantedAt)
			if verdict.Allow {
				t.Error("allowed an unaddressable lookup")
			}
			if err != nil {
				t.Errorf("unaddressable input should deny without error, got %v", err)
			}
			if verdict.Reason != ReasonDeniedMissing {
				t.Errorf("Reason = %q, want %q", verdict.Reason, ReasonDeniedMissing)
			}
		})
	}
}

// TestWriterNilDBGuards pins the same fail-closed rule on every mutating
// entry point: a nil DB or a zero identity is refused, never attempted.
func TestWriterNilDBGuards(t *testing.T) {
	ctx := context.Background()
	db := openFakeDB(t, nil, 0)

	if _, err := CreatePrompt(ctx, nil, uuid.New(), "sub-abc", promptAt); err == nil {
		t.Error("CreatePrompt(nil DB) returned no error")
	}
	if _, err := CreatePrompt(ctx, db, uuid.Nil, "sub-abc", promptAt); err == nil {
		t.Error("CreatePrompt(zero session id) returned no error")
	}
	if _, err := CreatePrompt(ctx, db, uuid.New(), "", promptAt); err == nil {
		t.Error("CreatePrompt(empty participant) returned no error")
	}
	// A zero prompt time must not be stored as an open-ended window.
	if _, err := CreatePrompt(ctx, db, uuid.New(), "sub-abc", time.Time{}); err == nil {
		t.Error("CreatePrompt(zero promptedAt) returned no error — an open-ended consent window is storable")
	}
	if _, err := ApplyDecision(ctx, nil, uuid.New(), models.RecordingConsentGranted); err == nil {
		t.Error("ApplyDecision(nil DB) returned no error")
	}
	if _, err := ApplyDecision(ctx, db, uuid.Nil, models.RecordingConsentGranted); err == nil {
		t.Error("ApplyDecision(zero id) returned no error")
	}
	if _, err := SweepExpired(ctx, nil); err == nil {
		t.Error("SweepExpired(nil DB) returned no error")
	}
}

// TestWritersDenyOnTransportError pins that the mutating paths surface a
// transport failure as an error rather than reporting success — a grant
// that silently "succeeded" against a dead database would let a caller
// believe consent exists when it does not.
func TestWritersDenyOnTransportError(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("fake: connection refused")
	db := openFakeDB(t, boom, 0)

	if _, err := SweepExpired(ctx, db); err == nil {
		t.Error("SweepExpired returned no error on a transport failure")
	}
	// CreatePrompt's first statement is the load in ApplyDecision; both
	// must error rather than report a moved row.
	if _, err := ApplyDecision(ctx, db, uuid.New(), models.RecordingConsentGranted); err == nil {
		t.Error("ApplyDecision returned no error on a transport failure")
	}
}

// TestGrantUsesDBClockNotCallerTime is the 24h-enforcement proof. The
// grant UPDATE must gate on the database clock inside the statement, and
// must carry no caller timestamp at all — otherwise a caller with a
// skewed clock could grant itself a wider window than 24h.
//
// The no-widening assertions are the detection floor (K6). A predicate
// that merely CONTAINS "consent_expires_at > now()" is not enough: a
// mutation that widens the guard to `> now() - interval '1 second'`
// keeps that substring and every such assertion green, while the
// statement now admits a window one second wider than ADR-001(c)
// allows. So this test forbids any arithmetic on the DB clock and any
// interval literal anywhere in the grant statement: a widening of any
// width — 1ms, 1s, 1h — changes the text and fails here, with no
// database and no waiting.
func TestGrantUsesDBClockNotCallerTime(t *testing.T) {
	db := openFakeDB(t, nil, 0)
	sql := renderUpdate(t, db, grantUnexpiredQuery(db, uuid.New()))

	if !strings.Contains(sql, "consent_expires_at > now()") {
		t.Errorf("grant statement must gate expiry on the DB clock, got:\n%s", sql)
	}
	if !strings.Contains(sql, "consented_at = now()") {
		t.Errorf("grant statement must stamp consent on the DB clock, got:\n%s", sql)
	}
	// Compare-and-swap: a concurrent terminal move must not be overwritten.
	if !strings.Contains(sql, "consent_status = 'pending'") {
		t.Errorf("grant statement must CAS on the pending status, got:\n%s", sql)
	}
	for _, forbidden := range []string{
		"consent_expires_at > $", "consented_at = $", // caller-supplied timestamps
		"now() -", "now() +", "now() *", "now() /", // any widening/narrowing of the DB clock
		"interval", "INTERVAL", // an interval literal is a widening with extra steps
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("grant statement contains %q — the 24h window must run on the bare DB clock with no arithmetic (a widening of any width must fail here):\n%s", forbidden, sql)
		}
	}
	// It must set the terminal-allow status.
	if !strings.Contains(sql, "consent_status = 'granted'") {
		t.Errorf("grant statement must set consent_status = granted, got:\n%s", sql)
	}
}

// TestSweepUsesDBClockNotCallerTime pins the same property on the timeout
// sweeper: it flips pending rows at/past the deadline using the DB clock,
// and matches with <= (at the deadline instant the row is expired — the
// same boundary DecidePlayback applies).
func TestSweepUsesDBClockNotCallerTime(t *testing.T) {
	db := openFakeDB(t, nil, 0)
	sql := renderUpdate(t, db, sweepExpiredQuery(db))

	if !strings.Contains(sql, "consent_expires_at <= now()") {
		t.Errorf("sweep statement must use the DB clock with <=, got:\n%s", sql)
	}
	if !strings.Contains(sql, "consent_status = 'pending'") {
		t.Errorf("sweep must only touch pending rows, got:\n%s", sql)
	}
	if !strings.Contains(sql, "consent_status = 'declined'") {
		t.Errorf("sweep must resolve timeout as declined (default-deny), got:\n%s", sql)
	}
	for _, forbidden := range []string{
		"consent_expires_at <= $", "consent_expires_at < now()", // caller clock / flipped boundary
		"now() -", "now() +", "interval", // any arithmetic on the DB clock
	} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("sweep statement must not use %q (boundary, caller clock, or a widened window), got:\n%s", forbidden, sql)
		}
	}
}

// TestTerminalMoveIsCAS pins that a decline/withdraw only lands on a row
// still holding the observed status — a lost update must surface as zero
// rows, not as a silent overwrite of someone else's decision.
func TestTerminalMoveIsCAS(t *testing.T) {
	db := openFakeDB(t, nil, 0)
	id := uuid.New()
	from := models.RecordingConsentPending
	to := models.RecordingConsentWithdrawn
	sql := renderUpdate(t, db, moveStatusQuery(db, id, from, to))

	if !strings.Contains(sql, "consent_status = 'withdrawn'") {
		t.Errorf("move statement must set the target status, got:\n%s", sql)
	}
	if !strings.Contains(sql, "WHERE") || !strings.Contains(sql, "consent_status = 'pending'") {
		t.Errorf("move statement must CAS on the observed status, got:\n%s", sql)
	}
	// The expire helper is the same CAS with declined as the target.
	expireSQL := renderUpdate(t, db, expirePendingQuery(db, id))
	if !strings.Contains(expireSQL, "consent_status = 'declined'") {
		t.Errorf("expire statement must resolve to declined, got:\n%s", expireSQL)
	}
	if !strings.Contains(expireSQL, "consent_status = 'pending'") {
		t.Errorf("expire statement must CAS on pending, got:\n%s", expireSQL)
	}
}

// TestPlaybackLookupIsLatestWins pins the lookup shape: scoped to one
// (session, participant) pair, newest row first BY THE INSERT SEQUENCE,
// two rows back. Latest-governs is the default-deny direction — a
// re-issued prompt (pending) supersedes an older grant, so a stale grant
// cannot outlive a fresh prompt.
//
// The order key is consent_seq, not created_at (F1): created_at defaults
// to now(), the transaction timestamp, so two prompts for the same pair
// written in one transaction tie to the microsecond and the winner of a
// tied {granted, declined} pair would be whichever row the plan returned
// first — a fail-open on the playback gate. consent_seq is a DB-owned
// per-insert sequence, so it is strictly increasing and the order is
// total. LIMIT 2 (not 1) is what makes a tied insert order visible to the
// gate, which fails closed on it instead of taking the first row.
func TestPlaybackLookupIsLatestWins(t *testing.T) {
	db := openFakeDB(t, nil, 0)
	sessionID, sub := uuid.New(), "sub-abc"
	sql := renderLookup(t, db, sessionID, sub)
	if !strings.Contains(sql, "recording_artifacts") {
		t.Errorf("lookup must name the consent table, got:\n%s", sql)
	}
	if !strings.Contains(sql, `ORDER BY "consent_seq" DESC`) {
		t.Errorf("lookup must order by the insert sequence (latest governs), got:\n%s", sql)
	}
	// The F1 regression guard: created_at must not be an ORDER BY key. It
	// is the transaction timestamp, so it ties inside a transaction. (It
	// is still SELECTed — it is part of the stored shape — so the check
	// is scoped to the ORDER BY tail.)
	_, orderBy, ok := strings.Cut(sql, "ORDER BY ")
	if !ok {
		t.Fatalf("lookup has no ORDER BY clause, got:\n%s", sql)
	}
	if strings.Contains(orderBy, "created_at") {
		t.Errorf("lookup must not order by created_at (transaction timestamp, ties within a transaction — F1), got:\n%s", sql)
	}
	if !strings.Contains(sql, "LIMIT 2") {
		t.Errorf("lookup must LIMIT 2 so a tied insert order is visible, got:\n%s", sql)
	}
	for _, want := range []string{"session_id", "participant_sub"} {
		if !strings.Contains(sql, want) {
			t.Errorf("lookup must scope by %s, got:\n%s", want, sql)
		}
	}
	// Only the participant's own row is ever a candidate: the lookup is
	// scoped by BOTH keys, so a grant can never satisfy another
	// participant's playback check.
	if !strings.Contains(sql, "AND") {
		t.Errorf("lookup must AND both scoping predicates, got:\n%s", sql)
	}
	// The order key must not be a caller-supplied value: the pair is the
	// only thing that comes in as a parameter.
	if strings.Contains(sql, "ORDER BY $") || strings.Contains(sql, "ORDER BY ?") {
		t.Errorf("order key must be a column, not a bound value, got:\n%s", sql)
	}
}

// TestPlaybackLookupEscapesParticipantSub pins that the participant sub is
// carried as a value, never spliced into the statement: a breakout attempt
// stays inside its quoted literal (the quote is doubled) and the trailing
// ORDER BY / LIMIT clauses survive intact. A subscription-shaped sub cannot
// widen the lookup to another participant's row.
func TestPlaybackLookupEscapesParticipantSub(t *testing.T) {
	db := openFakeDB(t, nil, 0)
	hostile := "x' OR '1'='1"
	sql := renderLookup(t, db, uuid.New(), hostile)
	if !strings.Contains(sql, "'x'' OR ''1''=''1'") {
		t.Errorf("hostile participant sub must be escaped inside its literal, got:\n%s", sql)
	}
	if !strings.Contains(sql, `ORDER BY "consent_seq" DESC LIMIT 2`) {
		t.Errorf("statement skeleton must survive a hostile sub (no breakout), got:\n%s", sql)
	}
	// The tautology must not become a live predicate: the raw hostile
	// value never appears verbatim (it is escaped), so nothing the caller
	// controls can terminate the literal and append its own predicate.
	if strings.Contains(sql, hostile) {
		t.Errorf("hostile sub appeared unescaped in the statement:\n%s", sql)
	}
}

// TestAuthorizePlaybackTiedCreatedAtTakesDeterministicLatest is the F1
// regression, hermetic half: the pair ties on created_at (as two prompts
// written in one transaction do) and the gate must resolve on consent_seq
// alone. The two sub-cases are mirror images, and the pair's answer must
// be the LATER insert in both — never "whichever row came back first":
//   - older grant + newer decline → deny (the F1 fail-open: a stale
//     grant must not survive a newer decline)
//   - older decline + newer grant → allow (a later grant is a real
//     decision and must not be swallowed by the older decline)
func TestAuthorizePlaybackTiedCreatedAtTakesDeterministicLatest(t *testing.T) {
	ctx := context.Background()
	tiedCreatedAt := promptAt

	t.Run("older grant plus newer decline denies", func(t *testing.T) {
		db := openFakeImages(t,
			// Newest first, as ORDER BY consent_seq DESC returns them.
			consentRowImage("22222222-2222-2222-2222-222222222222", models.RecordingConsentDeclined, nil, 9, tiedCreatedAt),
			consentRowImage("11111111-1111-1111-1111-111111111111", models.RecordingConsentGranted, &grantedAt, 8, tiedCreatedAt),
		)
		verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
		if err != nil {
			t.Fatalf("AuthorizePlayback: %v", err)
		}
		if verdict.Allow {
			t.Error("tied created_at resolved to the older grant — a stale grant survived a newer decline (F1 fail-open)")
		}
		if verdict.Reason != ReasonDeniedDeclined {
			t.Errorf("Reason = %q, want %q", verdict.Reason, ReasonDeniedDeclined)
		}
	})

	t.Run("older decline plus newer grant allows", func(t *testing.T) {
		db := openFakeImages(t,
			consentRowImage("22222222-2222-2222-2222-222222222222", models.RecordingConsentGranted, &grantedAt, 9, tiedCreatedAt),
			consentRowImage("11111111-1111-1111-1111-111111111111", models.RecordingConsentDeclined, nil, 8, tiedCreatedAt),
		)
		verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
		if err != nil {
			t.Fatalf("AuthorizePlayback: %v", err)
		}
		if !verdict.Allow || verdict.Reason != ReasonGranted {
			t.Errorf("verdict = %+v, want allow/%s — the latest insert governs, not the oldest", verdict, ReasonGranted)
		}
	})
}

// TestAuthorizePlaybackDeniesOnAmbiguousInsertOrder pins the fail-closed
// backstop for the one state consent_seq cannot order: two rows sharing
// the value. The writer cannot produce it (the column is UNIQUE, DB-assigned),
// but if a duplicate ever appears — hand-written SQL, a restored dump — the
// gate must NOT take one of the rows, because a granted row among the tied
// set is exactly the fail-open F1 describes. Deny, and say why.
func TestAuthorizePlaybackDeniesOnAmbiguousInsertOrder(t *testing.T) {
	ctx := context.Background()
	tiedCreatedAt := promptAt
	db := openFakeImages(t,
		consentRowImage("22222222-2222-2222-2222-222222222222", models.RecordingConsentGranted, &grantedAt, 7, tiedCreatedAt),
		consentRowImage("11111111-1111-1111-1111-111111111111", models.RecordingConsentDeclined, nil, 7, tiedCreatedAt),
	)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if err != nil {
		t.Fatalf("AuthorizePlayback: %v", err)
	}
	if verdict.Allow {
		t.Fatal("gate resolved an unorderable pair and allowed playback — a tied insert order must deny")
	}
	if verdict.Reason != ReasonDeniedAmbiguous {
		t.Errorf("Reason = %q, want %q", verdict.Reason, ReasonDeniedAmbiguous)
	}
	// A denial for ambiguity is a decision, not a failure: the caller
	// must not retry-loop on a state that is only resolvable by a writer.
	if !strings.Contains(verdict.Reason, "ambiguous") {
		t.Errorf("ambiguity denial reason must name the ambiguity, got %q", verdict.Reason)
	}
}

// TestAuthorizePlaybackAmbiguityIsAdjacentOnly pins the boundary of the
// ambiguity check: it is the two NEWEST rows that must not tie. An older
// duplicate sitting below the latest row is harmless — the latest row is
// still a total order relative to the rest — so the gate must use the
// stored value and not deny. (Uniqueness makes both states unreachable
// through the writer; the check is the backstop, and an over-broad
// backstop would deny pairs whose latest row is perfectly ordered.)
func TestAuthorizePlaybackAmbiguityIsAdjacentOnly(t *testing.T) {
	ctx := context.Background()
	tiedCreatedAt := promptAt
	db := openFakeImages(t,
		consentRowImage("33333333-3333-3333-3333-333333333333", models.RecordingConsentGranted, &grantedAt, 9, tiedCreatedAt),
		consentRowImage("22222222-2222-2222-2222-222222222222", models.RecordingConsentDeclined, nil, 8, tiedCreatedAt),
	)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if err != nil {
		t.Fatalf("AuthorizePlayback: %v", err)
	}
	if !verdict.Allow || verdict.Reason != ReasonGranted {
		t.Errorf("verdict = %+v, want allow/%s — the newest row is strictly ordered, so the pair is decidable", verdict, ReasonGranted)
	}
}

// TestAuthorizePlaybackSingleRowIgnoresAmbiguityGuard pins that the
// one-row-per-pair case (every pair that was never re-prompted) is
// unaffected by the two-row guard: no second row means nothing to be
// ambiguous with, so a grant allows as before.
func TestAuthorizePlaybackSingleRowIgnoresAmbiguityGuard(t *testing.T) {
	ctx := context.Background()
	db := openFakeImages(t,
		consentRowImage("11111111-1111-1111-1111-111111111111", models.RecordingConsentGranted, &grantedAt, 3, promptAt),
	)

	verdict, err := AuthorizePlayback(ctx, db, uuid.New(), "sub-abc", grantedAt)
	if err != nil {
		t.Fatalf("AuthorizePlayback: %v", err)
	}
	if !verdict.Allow || verdict.Reason != ReasonGranted {
		t.Errorf("verdict = %+v, want allow/%s for a lone granted row", verdict, ReasonGranted)
	}
}

// renderLookup renders the playback lookup to SQL text for assertion.
func renderLookup(t *testing.T, db *bun.DB, sessionID uuid.UUID, sub string) string {
	t.Helper()
	buf, err := authorizePlaybackQuery(db, sessionID, sub).AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	return string(buf)
}

// renderUpdate renders a Bun UPDATE to SQL text for assertion.
func renderUpdate(t *testing.T, db *bun.DB, q *bun.UpdateQuery) string {
	t.Helper()
	buf, err := q.AppendQuery(db.QueryGen(), nil)
	if err != nil {
		t.Fatalf("AppendQuery: %v", err)
	}
	return string(buf)
}
