// Package passport — the ephemeral first-admin passport substrate
// (TKT-316o; ADR-004b 2026-11-16 amendments, binding).
//
// Core holds the sole and direct database access (2026-11-18 user
// ruling: apps/ops has NO direct database access). apps/ops reaches
// this substrate exclusively through the mesh-internal PassportService
// (internal/server/passport_grpc.go); no other package under apps/ops
// (or apps/admin) touches these tables, and no other core package
// reaches them either — Postgres access lives HERE and nowhere else
// (the migrate/ chain owns schema; hand-DDL is never issued here).
//
// The substrate is the 000057 tenant-schema trio:
//
//	tenant_{slug}.first_admin_passports         — the durable passport record
//	tenant_{slug}.first_admin_passport_invites  — the successor-invite binding (hash-only)
//	tenant_{slug}.walk_positions                — the per-passport furthest-step carrier
//
// Tenancy is the schema: no tenant_id column, no RLS, no REVOKE (the
// 000025 posture). Every schema name is derived from a whitelist-validated
// slug and re-validated against the identifier whitelist before
// interpolation (schema-name whitelist
// ^tenant_[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$, slug whitelist
// ^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$ — the .NET NormalizeSlug/QIdent
// pair, ported 1:1).
//
// Custody rules (no ticket may widen these):
//   - No plaintext invite token is ever accepted here: every lookup is
//     by the token's base64url-no-pad SHA-256 hash, and only hashes are
//     stored.
//   - No passport payload, no invitee email, no token hash is ever
//     logged. Log lines carry the (validated) slug and row counts only.
//   - Expiry is authoritative AT READ, everywhere: liveness is
//     (invalidated_at IS NULL AND expires_at > now()) computed inside
//     every statement against the database clock — never a cached,
//     mirrored, or app-clock value.
//   - Errors are class-only: driver strings never reach a response or a
//     log line; a failure class is one static token.
package passport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/csprng/core/internal/models"
)

// Status mirrors the .NET PassportStoreStatus vocabulary 1:1. Zero
// value (StatusUnavailable) is never a success posture.
type Status int

const (
	StatusOK          Status = iota // the operation succeeded (Ok stays Ok)
	StatusUnavailable               // the durable store is unavailable — never an in-memory fallback
	StatusNotFound                  // unknown/expired/revoked/completed all collapse here — one generic denial
	StatusInvalidStep               // the step token is outside the closed walk vocabulary
)

// MaxSchemasProbed caps the tenant-schema enumeration for the resume
// probe. Beyond it the probe fails closed (and says so in the log).
const MaxSchemasProbed = 500

var (
	schemaNamePattern = regexp.MustCompile(`^tenant_[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
	slugPattern       = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
)

// Binding is the resume/refresh/mint exchange shape. Internal only —
// never serialized onto any wire shape verbatim beyond the fields the
// PassportService response carries.
type Binding struct {
	PassportID        uuid.UUID
	Role              string
	TenantSlug        string
	TenantID          string
	InviteeEmail      string
	ExpiresAt         time.Time
	FurthestStepIndex int32
	Step              string
	CreatedVia        string
}

// MintRequest mirrors the .NET PassportMintRequest 1:1. All fields are
// server-established at the edge (never caller-claimed). InviteExpiresAt
// is the invite's own expiry — the passport's inherited TTL source.
type MintRequest struct {
	TenantSlug      string
	TenantID        string
	Role            string
	InviteeEmail    string
	InviteTokenHash string
	CreatedVia      string
	InviteExpiresAt time.Time
}

// Disposition vocabulary — byte-identical to the .NET backing.
const (
	dispositionMinted      = "minted"
	dispositionResumed     = "resumed"
	dispositionUnavailable = "unavailable"
	dispositionExpired     = "expired"
)

// Store is the Postgres substrate handle. The zero configuration is
// fail-closed: a nil *sql.DB behind a Store yields StatusUnavailable on
// every seam (never an in-memory fallback — M-Record-Side ruling).
type Store struct {
	db     *sql.DB
	logger *zap.Logger
}

// NewStore builds the substrate over a shared pool (serverDB in the
// composed server). A nil pool is legal — every seam fails closed.
func NewStore(db *sql.DB, logger *zap.Logger) *Store {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Store{db: db, logger: logger}
}

func validSlug(slug string) bool {
	return slug != "" && len(slug) <= 64 && slugPattern.MatchString(slug)
}

// QIdent quotes a server-validated schema identifier (double quotes,
// embedded quotes doubled). Callers pass only whitelist-matched names.
func QIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// failureClass maps an error onto a static class token — never the
// driver string.
func failureClass(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "context"
	case errors.Is(err, sql.ErrNoRows):
		return "no_row"
	default:
		return "driver"
	}
}

// uuidArrayLiteral renders a uuid slice as a Postgres array literal
// ({u1,u2,…}) for ANY($n::uuid[]) parameters. UUID strings carry no
// quotes or commas; the literal is constructed, never caller input.
func uuidArrayLiteral(ids []uuid.UUID) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id.String())
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// filterPassportSchemas re-validates information_schema names against
// the identifier whitelist and enforces the enumeration cap. overCap is
// true when the valid-schema set exceeds MaxSchemasProbed — the caller
// fails closed.
func filterPassportSchemas(names []string) (valid []string, overCap bool) {
	valid = make([]string, 0, len(names))
	for _, name := range names {
		if schemaNamePattern.MatchString(name) {
			valid = append(valid, name)
		}
	}
	return valid, len(valid) > MaxSchemasProbed
}

// MintOrJoin is the accept-ceremony seam: dedups by (tenant schema,
// invitee binding). A still-valid passport for the same invitee joins
// (TTL refreshed + the presented hash bound, ON CONFLICT DO NOTHING,
// position untouched); otherwise a new passport is minted, inheriting
// the invite's own TTL. Never both; never a duplicate live passport.
func (s *Store) MintOrJoin(ctx context.Context, req MintRequest) (Status, *Binding, string) {
	if s.db == nil {
		s.logger.Error("passport mint/join failed: the substrate is unavailable")
		return StatusUnavailable, nil, dispositionUnavailable
	}
	if !validSlug(req.TenantSlug) {
		s.logger.Error("passport mint refused: tenant slug failed the identifier whitelist")
		return StatusUnavailable, nil, dispositionUnavailable
	}
	schema := "tenant_" + req.TenantSlug
	if !schemaNamePattern.MatchString(schema) {
		s.logger.Error("passport mint refused: schema name failed the identifier whitelist")
		return StatusUnavailable, nil, dispositionUnavailable
	}
	if req.CreatedVia != "first_admin_accept" {
		s.logger.Error("passport mint refused: created_via is outside the closed set")
		return StatusUnavailable, nil, dispositionUnavailable
	}
	if strings.TrimSpace(req.InviteTokenHash) == "" || strings.TrimSpace(req.InviteeEmail) == "" || strings.TrimSpace(req.Role) == "" {
		s.logger.Error("passport mint refused: a required field is empty")
		return StatusUnavailable, nil, dispositionUnavailable
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.logger.Error("passport mint/join failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil, dispositionUnavailable
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	// Dedup serialization: one live passport per (schema, invitee_email),
	// enforced by an xact-scoped advisory lock hashed on the schema +
	// email pair — never on the email alone across tenants. The re-read
	// inside the lock closes the mint/mint race.
	if _, err := tx.ExecContext(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
		schema+":"+req.InviteeEmail); err != nil {
		s.logger.Error("passport mint/join lock failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil, dispositionUnavailable
	}

	q := QIdent(schema)
	var liveID uuid.UUID
	var liveExpiry time.Time
	liveErr := tx.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT id, expires_at
		  FROM %s.first_admin_passports
		 WHERE invitee_email = $1
		   AND invalidated_at IS NULL
		   AND expires_at > now()
		 ORDER BY created_at ASC
		 LIMIT 1`, q), req.InviteeEmail).Scan(&liveID, &liveExpiry)

	switch {
	case liveErr == nil:
	case errors.Is(liveErr, sql.ErrNoRows):
		// no live passport — a fresh mint follows
	default:
		s.logger.Error("passport mint/join re-read failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(liveErr)))
		return StatusUnavailable, nil, dispositionUnavailable
	}

	if liveErr == nil {
		// Successor invite for the same invitee joins the SAME passport
		// (ADR-004b resume amendment): the TTL is refreshed (an authentic
		// accept is a walk act), the new hash is bound, the position is
		// untouched. Never a parallel session, never a position reset.
		var newExpiry time.Time
		if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
			UPDATE %s.first_admin_passports
			   SET last_accessed_at = now(),
			       refreshed_at     = now(),
			       expires_at       = now() + make_interval(secs => lifetime_seconds)
			 WHERE id = $1
			RETURNING expires_at`, q), liveID).Scan(&newExpiry); err != nil {
			s.logger.Error("passport successor refresh failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, nil, dispositionUnavailable
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO %s.first_admin_passport_invites (passport_id, invite_token_hash, created_at)
			VALUES ($1, $2, now())
			ON CONFLICT (passport_id, invite_token_hash) DO NOTHING`, q),
			liveID, req.InviteTokenHash); err != nil {
			s.logger.Error("passport successor binding failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, nil, dispositionUnavailable
		}
		index, step := readPosition(ctx, tx, q, liveID)
		if err := tx.Commit(); err != nil {
			s.logger.Error("passport mint/join commit failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, nil, dispositionUnavailable
		}
		committed = true
		return StatusOK,
			&Binding{PassportID: liveID, Role: req.Role, TenantSlug: req.TenantSlug, TenantID: req.TenantID,
				InviteeEmail: req.InviteeEmail, ExpiresAt: newExpiry,
				FurthestStepIndex: index, Step: step, CreatedVia: req.CreatedVia},
			dispositionResumed
	}

	// Fresh mint: TTL inherited from the invite's own lifetime,
	// snapshotted as lifetime_seconds. An invite already at/past its own
	// expiry mints nothing (revoked means revoked; expired means expired).
	lifetimeSeconds := int32(time.Until(req.InviteExpiresAt).Seconds())
	if lifetimeSeconds < 1 {
		s.logger.Error("passport mint refused: the invite's own TTL is already spent", zap.String("tenant", req.TenantSlug))
		return StatusNotFound, nil, dispositionExpired
	}
	var newID uuid.UUID
	var expires time.Time
	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		INSERT INTO %s.first_admin_passports
			(invite_token_hash, invitee_email, role, tenant_slug, created_via,
			 lifetime_seconds, expires_at, refreshed_at, last_accessed_at, created_at)
		VALUES ($1, $2, $3, $4, 'first_admin_accept',
				$5::double precision, now() + make_interval(secs => $5::double precision), now(), now(), now())
		RETURNING id, expires_at`, q),
		req.InviteTokenHash, req.InviteeEmail, req.Role, req.TenantSlug, lifetimeSeconds).Scan(&newID, &expires); err != nil {
		s.logger.Error("passport mint failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil, dispositionUnavailable
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO %s.first_admin_passport_invites (passport_id, invite_token_hash, created_at)
		VALUES ($1, $2, now())`, q),
		newID, req.InviteTokenHash); err != nil {
		s.logger.Error("passport mint binding failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil, dispositionUnavailable
	}
	if err := tx.Commit(); err != nil {
		s.logger.Error("passport mint commit failed", zap.String("tenant", req.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil, dispositionUnavailable
	}
	committed = true
	return StatusOK,
		&Binding{PassportID: newID, Role: req.Role, TenantSlug: req.TenantSlug, TenantID: req.TenantID,
			InviteeEmail: req.InviteeEmail, ExpiresAt: expires, FurthestStepIndex: 0, Step: "",
			CreatedVia: req.CreatedVia},
		dispositionMinted
}

// readPosition reads (index, step) of a passport's walk position inside
// the mint transaction. (0, "") when no position row exists.
func readPosition(ctx context.Context, tx *sql.Tx, q string, passportID uuid.UUID) (int32, string) {
	var index int32
	var step string
	err := tx.QueryRowContext(ctx, fmt.Sprintf(
		`SELECT furthest_step_index, step FROM %s.walk_positions WHERE passport_id = $1`, q),
		passportID).Scan(&index, &step)
	if err != nil {
		return 0, ""
	}
	return index, step
}

// FindLive resolves a presented token hash to a LIVE passport (invalidated_at
// IS NULL AND expires_at > now()) through ANY tenant schema. The caller may
// know no tenant. Zero hits — unknown, expired, revoked, and completed all
// collapse onto StatusNotFound (one generic denial class; no oracle). More
// than one hit is a binding that can never exist; fail closed StatusUnavailable.
func (s *Store) FindLive(ctx context.Context, inviteTokenHash string) (Status, *Binding) {
	if s.db == nil {
		s.logger.Error("passport resume read failed: the substrate is unavailable")
		return StatusUnavailable, nil
	}
	if strings.TrimSpace(inviteTokenHash) == "" {
		return StatusNotFound, nil
	}
	schemas, overCap, err := s.listPassportSchemas(ctx)
	if err != nil {
		s.logger.Error("passport resume probe failed: schema enumeration refused", zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil
	}
	if overCap {
		s.logger.Error("passport resume probe refused: tenant schema count exceeds the pinned cap",
			zap.Int("cap", MaxSchemasProbed))
		return StatusUnavailable, nil
	}
	if len(schemas) == 0 {
		return StatusNotFound, nil
	}

	// One round trip: UNION ALL over the enumerated schemas, identifiers
	// interpolated from the already-validated information_schema result
	// (never caller-supplied). LIMIT 2 detects an impossible
	// double-binding (a hash bound to two passports anywhere) and fails
	// closed rather than guess.
	probes := make([]string, 0, len(schemas))
	for _, schema := range schemas {
		q := QIdent(schema)
		probes = append(probes, fmt.Sprintf(`
			SELECT '%s' AS schema_name, p.id, p.role, p.tenant_slug, p.expires_at,
			       p.invitee_email, p.created_via,
			       COALESCE(w.furthest_step_index, 0), w.step
			  FROM %s.first_admin_passport_invites i
			  JOIN %s.first_admin_passports p ON p.id = i.passport_id
			  LEFT JOIN %s.walk_positions w ON w.passport_id = p.id
			 WHERE i.invite_token_hash = $1
			   AND p.invalidated_at IS NULL
			   AND p.expires_at > now()`, schema, q, q, q))
	}
	query := "SELECT * FROM (" + strings.Join(probes, " UNION ALL ") + ") AS bound ORDER BY 1 LIMIT 2"
	rows, err := s.db.QueryContext(ctx, query, inviteTokenHash)
	if err != nil {
		s.logger.Error("passport resume read failed", zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil
	}
	defer func() { _ = rows.Close() }()
	var hits []*Binding
	var slugs []string
	for rows.Next() {
		var (
			b            Binding
			schemaName   string
			step         sql.NullString
		)
		if err := rows.Scan(&schemaName, &b.PassportID, &b.Role, &b.TenantSlug, &b.ExpiresAt,
			&b.InviteeEmail, &b.CreatedVia, &b.FurthestStepIndex, &step); err != nil {
			s.logger.Error("passport resume read failed", zap.String("failure", failureClass(err)))
			return StatusUnavailable, nil
		}
		b.Step = step.String
		hits = append(hits, &b)
		slugs = append(slugs, b.TenantSlug)
	}
	if err := rows.Err(); err != nil {
		s.logger.Error("passport resume read failed", zap.String("failure", failureClass(err)))
		return StatusUnavailable, nil
	}
	if len(hits) != 1 {
		// Zero hits: unknown/expired/revoked/completed — one generic
		// denial class. More than one: a binding that can never exist;
		// fail closed, never guess.
		if len(hits) > 1 {
			s.logger.Error("passport resume probe found a multi-schema binding for one token hash — failing closed")
			return StatusUnavailable, nil
		}
		return StatusNotFound, nil
	}
	only := hits[0]

	// Tenant id resolution: the passport row deliberately carries no
	// tenant_id (the schema is the boundary), but a resumed session must
	// bind the same tid the accept minted (the D3 assertion rides it).
	// public.tenants is the shared registry — reading it by slug reveals
	// nothing about any other tenant.
	var tenantID string
	err = s.db.QueryRowContext(ctx,
		`SELECT id::text FROM public.tenants WHERE slug = $1 LIMIT 1`, only.TenantSlug).Scan(&tenantID)
	if err != nil {
		s.logger.Error("passport resume read failed closed: the bound tenant does not resolve for the binding's slug",
			zap.String("tenant", only.TenantSlug), zap.String("failure", failureClass(err)))
		return StatusNotFound, nil
	}
	only.TenantID = tenantID
	return StatusOK, only
}

// listPassportSchemas enumerates tenant schemas carrying the passport
// substrate. Internal information_schema read; every name re-validated
// against the identifier whitelist. overCap marks the enumerated
// candidate set beyond MaxSchemasProbed.
func (s *Store) listPassportSchemas(ctx context.Context) ([]string, bool, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT table_schema
		  FROM information_schema.tables
		 WHERE table_name = 'first_admin_passport_invites'
		   AND table_schema LIKE 'tenant\_%'
		 ORDER BY table_schema`)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var candidate string
		if err := rows.Scan(&candidate); err != nil {
			return nil, false, err
		}
		names = append(names, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	valid, overCap := filterPassportSchemas(names)
	return valid, overCap, nil
}

// Refresh slides the TTL of a live passport (EVERY authentic wizard
// render refreshes — M-Refresh-Binding ruling). Single parameterized
// UPDATE (no read-then-write), plus — when step is non-nil — the
// forward-only walk-position upsert; same transaction. Failure never
// returns a silent success.
func (s *Store) Refresh(ctx context.Context, passportID uuid.UUID, tenantSlug string, step *string) (Status, time.Time) {
	if step != nil && models.FirstAdminPassportWalkStepIndex(*step) == 0 {
		return StatusInvalidStep, time.Time{}
	}
	if s.db == nil {
		s.logger.Error("passport refresh failed: the substrate is unavailable")
		return StatusUnavailable, time.Time{}
	}
	if !validSlug(tenantSlug) {
		s.logger.Error("passport refresh refused: tenant slug failed the identifier whitelist")
		return StatusUnavailable, time.Time{}
	}
	schema := "tenant_" + tenantSlug
	if !schemaNamePattern.MatchString(schema) {
		s.logger.Error("passport refresh refused: schema name failed the identifier whitelist")
		return StatusUnavailable, time.Time{}
	}
	q := QIdent(schema)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.logger.Error("passport refresh failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, time.Time{}
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	var newExpiry time.Time
	err = tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE %s.first_admin_passports
		   SET last_accessed_at = now(),
		       refreshed_at     = now(),
		       expires_at       = now() + make_interval(secs => lifetime_seconds)
		 WHERE id = $1
		   AND invalidated_at IS NULL
		   AND expires_at > now()
		RETURNING expires_at`, q), passportID).Scan(&newExpiry)
	if errors.Is(err, sql.ErrNoRows) {
		return StatusNotFound, time.Time{}
	}
	if err != nil {
		s.logger.Error("passport refresh failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, time.Time{}
	}
	if step != nil {
		index := models.FirstAdminPassportWalkStepIndex(*step)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
			INSERT INTO %s.walk_positions
				(passport_id, furthest_step_index, step, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (passport_id) DO UPDATE SET
				furthest_step_index = GREATEST(walk_positions.furthest_step_index, EXCLUDED.furthest_step_index),
				step = CASE WHEN EXCLUDED.furthest_step_index >= walk_positions.furthest_step_index
							 THEN EXCLUDED.step ELSE walk_positions.step END,
				updated_at = CASE WHEN EXCLUDED.furthest_step_index >= walk_positions.furthest_step_index
								   THEN now() ELSE walk_positions.updated_at END`, q),
			passportID, index, *step); err != nil {
			s.logger.Error("passport refresh position upsert failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, time.Time{}
		}
	}
	if err := tx.Commit(); err != nil {
		s.logger.Error("passport refresh commit failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, time.Time{}
	}
	committed = true
	return StatusOK, newExpiry
}

// Invalidate tombstones every live passport in the addressed tenant
// schema by record-id (invalidated_at/invalidated_reason), destroys its
// walk positions and successor binding rows, in one transaction. Works
// when there is nothing to tombstone (count 0, StatusOK — the /complete
// edge tolerates that). reason is closed: {completed, revoked}.
func (s *Store) Invalidate(ctx context.Context, tenantSlug string, reason string) (Status, int) {
	if s.db == nil {
		s.logger.Error("passport invalidation failed: the substrate is unavailable")
		return StatusUnavailable, 0
	}
	if !validSlug(tenantSlug) {
		s.logger.Error("passport invalidation refused: tenant slug failed the identifier whitelist")
		return StatusUnavailable, 0
	}
	if reason != "completed" && reason != "revoked" {
		// The logged reason is truncated to a whitelisted length — never
		// a caller-controlled payload in full.
		truncated := reason
		if len(truncated) > 16 {
			truncated = truncated[:16]
		}
		s.logger.Error("passport invalidation refused: reason is outside the closed set", zap.String("reason", truncated))
		return StatusUnavailable, 0
	}
	schema := "tenant_" + tenantSlug
	if !schemaNamePattern.MatchString(schema) {
		s.logger.Error("passport invalidation refused: schema name failed the identifier whitelist")
		return StatusUnavailable, 0
	}
	q := QIdent(schema)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.logger.Error("passport invalidation failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	ids := []uuid.UUID{}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(
		`SELECT id FROM %s.first_admin_passports WHERE invalidated_at IS NULL`, q))
	if err != nil {
		s.logger.Error("passport invalidation select failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			s.logger.Error("passport invalidation select failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, 0
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		s.logger.Error("passport invalidation select failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	_ = rows.Close()

	if len(ids) == 0 {
		if err := tx.Commit(); err != nil {
			s.logger.Error("passport invalidation commit failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, 0
		}
		committed = true
		return StatusOK, 0
	}

	var tombstoned int
	updateRows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		UPDATE %s.first_admin_passports
		   SET invalidated_at = now(), invalidated_reason = $1
		 WHERE id = ANY($2::uuid[])
		RETURNING id`, q), reason, uuidArrayLiteral(ids))
	if err != nil {
		s.logger.Error("passport invalidation tombstone failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	for updateRows.Next() {
		var id uuid.UUID
		if err := updateRows.Scan(&id); err != nil {
			_ = updateRows.Close()
			s.logger.Error("passport invalidation tombstone failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
			return StatusUnavailable, 0
		}
		tombstoned++
	}
	if err := updateRows.Err(); err != nil {
		_ = updateRows.Close()
		s.logger.Error("passport invalidation tombstone failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	_ = updateRows.Close()
	if tombstoned != len(ids) {
		s.logger.Error("passport invalidation tombstoned row count does not match the selected live set",
			zap.String("tenant", tenantSlug))
		return StatusUnavailable, 0
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM %s.walk_positions WHERE passport_id = ANY($1::uuid[])`, q), uuidArrayLiteral(ids)); err != nil {
		s.logger.Error("passport invalidation walk-position destroy failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(
		`DELETE FROM %s.first_admin_passport_invites WHERE passport_id = ANY($1::uuid[])`, q), uuidArrayLiteral(ids)); err != nil {
		s.logger.Error("passport invalidation binding destroy failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	if err := tx.Commit(); err != nil {
		s.logger.Error("passport invalidation commit failed", zap.String("tenant", tenantSlug), zap.String("failure", failureClass(err)))
		return StatusUnavailable, 0
	}
	committed = true
	s.logger.Info("passport invalidated", zap.String("tenant", tenantSlug), zap.Int("count", tombstoned), zap.String("reason", reason))
	return StatusOK, tombstoned
}
