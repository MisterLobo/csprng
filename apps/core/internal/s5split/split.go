package s5split

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
)

// VaultSubPrefix marks P4 dead-tenant rows (TKT-141:474): no code path
// mints this shape, so every such row with a dangling tenant is a
// legacy row the split owns outright.
const VaultSubPrefix = "vault:v1:"

// Audit actions emitted into tenant.audit_log by the split.
const (
	AuditActionHumanConfirmed  = "s5.split.human_confirmed"
	AuditActionSeedDoublePurge = "s5.split.seed_double_deleted"
)

// SQL fragments. Named columns only (house rule: never SELECT *);
// public-schema qualified because the platform handle's search_path is
// the default schema, and the split path must never depend on ambient
// search_path state.
const (
	sqlLedger000027 = `SELECT count(*) FROM public.schema_migrations WHERE name LIKE '000027%'`

	sqlTenantBoundUserID = `SELECT count(*) FROM public.opaque_records WHERE tenant_id IS NOT NULL AND user_id IS NOT NULL`

	sqlVenuePosture = `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`

	sqlActiveB1 = `SELECT count(*) FROM public.b1_admins WHERE user_id = ? AND revoked_at IS NULL`

	sqlMembershipsForUser = `SELECT user_id, tenant_id, role FROM public.memberships WHERE user_id = ?`

	sqlOpaqueBySub = `SELECT sub, tenant_id FROM public.opaque_records WHERE sub = ?`

	// sqlAnchorIDByLookup is the Email→AnchorID binding read. It
	// reads public.users through the SAME handle and with the SAME
	// lookup key the enrollment directory uses, so the split resolves
	// the anchor the ceremony will resolve — never a parallel guess at
	// the blind-index tag. public.users carries no RLS policy (000011
	// covers memberships, invitations and opaque_records only), so the
	// read is unscoped by design and sees every anchor row.
	sqlAnchorIDByLookup = `SELECT id FROM public.users WHERE email_lookup = ?`

	// sqlTenantLiveStatus reads the tenant's frozen status (000006
	// journey CHECK). Live means exactly 'active': channel resolution
	// denies every other status, so no ceremony can ever target a
	// non-active tenant and its rows are dead for split purposes even
	// when the row itself still exists (on chain-built venues the
	// 000005 FK makes truly-dangling tenant_ids uninsertable — dev's
	// dangling vault rows are an AutoMigrate-without-FK artifact —
	// so dead is decided by servability, not by row absence).
	sqlTenantLiveStatus = `SELECT status FROM public.tenants WHERE id = ?`

	sqlDeleteOpaqueBySub = `DELETE FROM public.opaque_records WHERE sub = ?`

	sqlDeleteMembershipsForUser = `DELETE FROM public.memberships WHERE user_id = ?`
)

// TenancySplit is one (person, tenancy) re-registration: the tenant
// slug to enroll into and the FRESH verifier envelope for that
// tenancy. The bytes arrive as input — the procedure never mints
// credentials; in production they come from the human's fresh ceremony
// via the campaign, in rehearsal from the fixture.
type TenancySplit struct {
	Slug     string
	Verifier []byte
}

// PersonSplit is one human's split: the anchor that stays (AnchorID,
// retained for routing + SMTP) plus the legacy shared rows that go
// (LegacySubs) plus the tenancies to enroll freshly.
//
// Email and AnchorID are ONE fact with two spellings, not two
// independent inputs: the ceremony resolves the human by email while
// the B1 check and the legacy-grant delete key off AnchorID, so a plan
// whose two halves disagree would enroll one human and delete another's
// grants. bindAnchors resolves the email against the anchor row and
// refuses on any disagreement BEFORE the run writes, and the ceremony is
// then handed the bound id through boundAnchorDirectory, which cannot
// create a row at all.
type PersonSplit struct {
	Email      string
	AnchorID   uuid.UUID
	LegacySubs []string
	Tenancies  []TenancySplit
}

// Plan is the split run's explicit inventory. Every row the procedure
// deletes is named here — the procedure discovers nothing by LIKE
// sweep and invents no scope. Empty plans are refused: a run naming
// nothing proves nothing (the vacuous-green lesson).
//
// SCOPE DISCIPLINE: public.memberships carries strict tenant isolation
// with no B1 bypass (000011), so every membership statement runs
// inside the tenant scope it touches. MachineScopes names the tenants
// the machine pass sweeps (campaign-owned tenant order — a public
// channel enumeration, never a human-to-tenancies map); the human pass
// scopes by each person's plan tenancies. A legacy membership in a
// tenant no plan names is left for the campaign's closing census
// (218c), never silently discovered.
type Plan struct {
	RunID string
	// MachineScopes: tenant ids the machine pass sweeps. Required
	// whenever the machine lists below are non-empty.
	MachineScopes []uuid.UUID
	// VaultPurgeSubs (P4): dead-tenant vault:v1 subs, deleted outright.
	VaultPurgeSubs []string
	// SeedDoubleSubs (P3): synthetic seed-email verifier subs, deleted
	// outright with no ceremony.
	SeedDoubleSubs []string
	// SeedDoubleUserIDs (P3): synthetic anchors whose
	// public.memberships rows are deleted outright.
	SeedDoubleUserIDs []uuid.UUID
	// Splits (P1+P2): human splits, ceremony per tenancy.
	Splits []PersonSplit
}

// TenancyOutcome is one confirmed tenancy: the fresh triple the
// ceremony materialized.
type TenancyOutcome struct {
	Slug         string
	TenantUserID uuid.UUID
	LoginID      string
	Role         string
	Created      bool
}

// PersonOutcome is one person's completed split.
type PersonOutcome struct {
	AnchorID       uuid.UUID
	Tenancies      []TenancyOutcome
	SkippedB1      bool
	TriplesCreated int
	LegacyDeleted  int
}

// Result is the run's structured report. TouchedRows counts legacy
// rows deleted plus tenant triples created — audit writes are
// change-driven (no-op steps write none), so a second run reports
// zero. VaultPurged names the dead-tenant rows deleted without a
// tenant-local entry (no live tenant exists to own one); the census,
// not a log row, is their evidence.
type Result struct {
	RunID                 string
	VaultPurged           []string
	SeedVerifiersPurged   int
	SeedMembershipsPurged int
	Persons               []PersonOutcome
	TriplesCreated        int
	LegacyRowsDeleted     int
	TouchedRows           int
}

// Deps wires the procedure. Platform is the GUC-carrying
// (operator-scope) handle for public tables; OpenTenant opens
// per-schema handles for tenant writes; Users/Tenants/Ident are the
// production Bun seams the existing ceremony runs on; Signer signs
// audit entries (rehearsal: ephemeral audit.NewSigner keypair;
// production: the tenant audit key behind the same seam).
type Deps struct {
	Platform   *bun.DB
	OpenTenant authz.TenantDBOpener
	Users      *authz.BunUserDirectory
	Tenants    *authz.BunTenantDirectory
	Ident      *authz.BunTenantIdentityStore
	Signer     audit.Signer
	Now        func() time.Time
}

func (d Deps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

// ErrPreflightRefused marks the fail-closed refusal: the target is not
// a post-demotion venue, so the run stops before any write.
var ErrPreflightRefused = fmt.Errorf("s5split: preflight refused")

// ErrAnchorBindingRefused marks the fail-closed Email↔AnchorID
// binding refusal: the plan's email and its anchor id do not name one
// existing human (mismatch), or name no anchor at all (miss). Both stop
// the run before any write.
var ErrAnchorBindingRefused = fmt.Errorf("s5split: anchor binding refused")

// Preflight asserts the P5 boundary on the target BEFORE any write:
// the 000027 ledger row is present, the demotion erasure holds (zero
// tenant-bound user_id), and the venue role cannot bypass RLS. Any
// violation refuses with no write issued.
func Preflight(ctx context.Context, db bun.IDB) error {
	var nLedger int
	if err := db.QueryRowContext(ctx, sqlLedger000027).Scan(&nLedger); err != nil {
		return fmt.Errorf("%w: read 000027 ledger row: %v", ErrPreflightRefused, err)
	}
	if nLedger == 0 {
		return fmt.Errorf("%w: 000027 demotion-erasure migration is not applied on this target", ErrPreflightRefused)
	}
	var nBound int
	if err := db.QueryRowContext(ctx, sqlTenantBoundUserID).Scan(&nBound); err != nil {
		return fmt.Errorf("%w: read tenant-bound user_id census: %v", ErrPreflightRefused, err)
	}
	if nBound != 0 {
		return fmt.Errorf("%w: %d tenant-bound opaque_records rows still carry user_id (demotion erasure does not hold)", ErrPreflightRefused, nBound)
	}
	var isSuper, canBypass bool
	if err := db.QueryRowContext(ctx, sqlVenuePosture).Scan(&isSuper, &canBypass); err != nil {
		return fmt.Errorf("%w: read venue role posture: %v", ErrPreflightRefused, err)
	}
	if isSuper || canBypass {
		return fmt.Errorf("%w: venue role is superuser or BYPASSRLS — RLS would be inert and the run unscoped", ErrPreflightRefused)
	}
	return nil
}

// validatePlan is the pure (DB-free) input gate: every named value is
// shaped before the run touches the venue.
func validatePlan(p Plan) error {
	if strings.TrimSpace(p.RunID) == "" {
		return fmt.Errorf("s5split: plan run id is empty")
	}
	if len(p.VaultPurgeSubs)+len(p.SeedDoubleSubs)+len(p.SeedDoubleUserIDs)+len(p.Splits) == 0 {
		return fmt.Errorf("s5split: plan names nothing — refusing a vacuous run")
	}
	if len(p.VaultPurgeSubs)+len(p.SeedDoubleSubs)+len(p.SeedDoubleUserIDs) > 0 && len(p.MachineScopes) == 0 {
		return fmt.Errorf("s5split: machine lists are non-empty but no machine scopes are named")
	}
	for _, id := range p.MachineScopes {
		if id == uuid.Nil {
			return fmt.Errorf("s5split: machine scope id is nil")
		}
	}
	seen := map[string]bool{}
	for _, sub := range p.VaultPurgeSubs {
		if !strings.HasPrefix(sub, VaultSubPrefix) {
			return fmt.Errorf("s5split: vault purge sub %q lacks the %q prefix", sub, VaultSubPrefix)
		}
		if seen[sub] {
			return fmt.Errorf("s5split: duplicate sub %q in plan", sub)
		}
		seen[sub] = true
	}
	for _, sub := range p.SeedDoubleSubs {
		if strings.TrimSpace(sub) == "" {
			return fmt.Errorf("s5split: seed-double sub is empty")
		}
		if seen[sub] {
			return fmt.Errorf("s5split: duplicate sub %q in plan", sub)
		}
		seen[sub] = true
	}
	for _, id := range p.SeedDoubleUserIDs {
		if id == uuid.Nil {
			return fmt.Errorf("s5split: seed-double user id is nil")
		}
	}
	for i, s := range p.Splits {
		if s.AnchorID == uuid.Nil {
			return fmt.Errorf("s5split: person %d has nil anchor id", i)
		}
		if authz.NormalizeEmail(s.Email) != s.Email || s.Email == "" {
			return fmt.Errorf("s5split: person %d email %q is not normalized", i, s.Email)
		}
		if len(s.LegacySubs) == 0 {
			return fmt.Errorf("s5split: person %d names no legacy subs", i)
		}
		if len(s.Tenancies) == 0 {
			return fmt.Errorf("s5split: person %d names no tenancies", i)
		}
		for _, sub := range s.LegacySubs {
			if strings.TrimSpace(sub) == "" {
				return fmt.Errorf("s5split: person %d names an empty legacy sub", i)
			}
			if seen[sub] {
				return fmt.Errorf("s5split: duplicate sub %q in plan", sub)
			}
			seen[sub] = true
		}
		for j, t := range s.Tenancies {
			if strings.TrimSpace(t.Slug) == "" {
				return fmt.Errorf("s5split: person %d tenancy %d has empty slug", i, j)
			}
			if len(t.Verifier) == 0 || len(t.Verifier) > authz.MaxOpaqueRecordBytes {
				return fmt.Errorf("s5split: person %d tenancy %d verifier has illegal length %d", i, j, len(t.Verifier))
			}
		}
	}
	// The run id reaches EVERY tenant-local audit row, so it is the one
	// operator-chosen label the split publishes to all tenancies at
	// once. It stays a label: a run id that embeds a sub, an anchor id,
	// an email or a tenancy would plant the exact correlator ADR-025
	// section 8 forbids into every participating tenant's log, and the
	// rehearsal would stay green because the value would be the one it
	// was handed.
	if leak := runIDLeak(p); leak != "" {
		return fmt.Errorf("s5split: plan run id %q embeds %q — a run id is a label and never carries a sub, an anchor id, an email or a tenancy", p.RunID, leak)
	}
	return nil
}

// runIDLeak returns the first plan-named value the run id embeds:
// legacy subs (vault, seed double, per person), anchor and seed-double
// user ids, person emails, tenancy slugs and swept tenant ids. Every
// one of those is an identifier the split exists to disconnect, and the
// run id is stamped into every tenant's audit_log.
func runIDLeak(p Plan) string {
	values := make([]string, 0, len(p.VaultPurgeSubs)+len(p.SeedDoubleSubs))
	values = append(values, p.VaultPurgeSubs...)
	values = append(values, p.SeedDoubleSubs...)
	for _, s := range p.Splits {
		values = append(values, s.LegacySubs...)
		values = append(values, s.Email, s.AnchorID.String())
		for _, t := range s.Tenancies {
			values = append(values, t.Slug)
		}
	}
	for _, id := range p.SeedDoubleUserIDs {
		values = append(values, id.String())
	}
	for _, id := range p.MachineScopes {
		values = append(values, id.String())
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		if strings.Contains(p.RunID, v) {
			return v
		}
	}
	return ""
}

// Run executes the plan: preflight, anchor binding, machine pass (P4
// then P3), human pass (P1+P2 per person, ceremony per tenancy).
// Fail-closed throughout: the first error aborts the run with completed
// persons left complete (re-runs converge) and unstarted persons
// untouched.
func Run(ctx context.Context, d Deps, p Plan) (*Result, error) {
	if err := validatePlan(p); err != nil {
		return nil, err
	}
	if d.Platform == nil || d.OpenTenant == nil || d.Users == nil || d.Tenants == nil || d.Ident == nil || d.Signer == nil {
		return nil, fmt.Errorf("s5split: missing procedure seam")
	}
	// Fail-closed preflight FIRST — no 000027 ledger row means no
	// write of any kind follows.
	if err := Preflight(ctx, d.Platform); err != nil {
		return nil, err
	}
	// Anchor binding second, still before ANY write: the plan's Email
	// must resolve to the plan's AnchorID and to an anchor that already
	// exists. A mismatch here would otherwise enroll one human into the
	// plan's tenancies and delete a different human's legacy grants
	// (irreversible, and a lockout of the human actually targeted); a
	// miss would have the ceremony mint an anchor nobody consented to,
	// carrying an un-keyed plaintext email into the routing table.
	bindings, err := bindAnchors(ctx, d, p)
	if err != nil {
		return nil, err
	}
	res := &Result{RunID: p.RunID}
	if err := runMachinePass(ctx, d, p, res); err != nil {
		return nil, err
	}
	for _, s := range p.Splits {
		out, err := runPersonSplit(ctx, d, p.RunID, bindings, s)
		if err != nil {
			return nil, err
		}
		res.Persons = append(res.Persons, *out)
		res.TriplesCreated += out.TriplesCreated
		res.LegacyRowsDeleted += out.LegacyDeleted
	}
	res.TouchedRows = res.LegacyRowsDeleted + res.TriplesCreated
	return res, nil
}

// boundAnchor is one person's resolved binding: the anchor row the
// plan's email names, plus the lookup key that row actually carries
// (the blind-index tag when one is wired, the folded email when the
// venue is pre-dual-write). Resolving it ONCE and handing the value to
// the ceremony keeps the split and the ceremony on one key derivation.
type boundAnchor struct {
	ID    uuid.UUID
	Email string
	Tag   string
}

// bindAnchors resolves every person the plan names to an EXISTING
// anchor row and refuses unless the resolved row IS the plan's
// AnchorID. Two refusals, both fail-closed and both before any write:
// a MISMATCH (the email belongs to another human) and a MISS (no anchor
// row exists — the split binds identities to humans that already have
// one and never mints an anchor, because a minted anchor is an identity
// no human consented to and, with the ceremony's deliberately minimal
// EnrollmentDeps, lands in public.users.email_lookup as a plaintext
// contact in the routing table).
//
// A corrupt multi-row fold is refused too, mirroring the directory's
// own fail-closed rule: two anchors claiming one email is a state the
// ceremony would refuse as well, and the split must not pick one.
func bindAnchors(ctx context.Context, d Deps, p Plan) (map[string]boundAnchor, error) {
	out := make(map[string]boundAnchor, len(p.Splits))
	for i, s := range p.Splits {
		id, tag, err := resolveAnchorByEmail(ctx, d.Users, s.Email)
		if err != nil {
			return nil, fmt.Errorf("%w: person %d: %v", ErrAnchorBindingRefused, i, err)
		}
		if id != s.AnchorID {
			return nil, fmt.Errorf("%w: person %d email %q resolves to anchor %s, but the plan names anchor %s", ErrAnchorBindingRefused, i, s.Email, id, s.AnchorID)
		}
		out[authz.NormalizeEmail(s.Email)] = boundAnchor{ID: id, Email: authz.NormalizeEmail(s.Email), Tag: tag}
	}
	return out, nil
}

// resolveAnchorByEmail reads the anchor row for a normalized email
// through the enrollment directory's OWN handle, keyed exactly the way
// that directory keys its lookup (tag when a BlindIndexer is wired, the
// folded email when it is not) — the same order and the same
// empty-tag rule as enrollment_bun.go, so the split resolves the anchor
// the ceremony will resolve instead of a parallel guess at the tag.
func resolveAnchorByEmail(ctx context.Context, users *authz.BunUserDirectory, email string) (uuid.UUID, string, error) {
	if users == nil || users.DB == nil {
		return uuid.Nil, "", fmt.Errorf("user directory has no handle")
	}
	tag := email
	if users.BlindIndex != nil {
		t, err := users.BlindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return uuid.Nil, "", fmt.Errorf("blind index lookup: %v", err)
		}
		if t == "" {
			return uuid.Nil, "", fmt.Errorf("blind index returned an empty lookup key")
		}
		tag = t
	}
	var rows []struct {
		ID uuid.UUID `bun:"id"`
	}
	if err := users.DB.NewRaw(sqlAnchorIDByLookup, tag).Scan(ctx, &rows); err != nil {
		return uuid.Nil, "", fmt.Errorf("read anchor row: %v", err)
	}
	switch len(rows) {
	case 1:
		if rows[0].ID == uuid.Nil {
			return uuid.Nil, "", fmt.Errorf("anchor row carries a nil id")
		}
		return rows[0].ID, tag, nil
	case 0:
		return uuid.Nil, "", fmt.Errorf("no anchor row exists for this email — the split binds existing anchors and never creates one")
	default:
		return uuid.Nil, "", fmt.Errorf("%d anchor rows share this email — refusing to pick one", len(rows))
	}
}

// boundAnchorDirectory is the UserDirectory the ceremony sees. It
// serves the ids bindAnchors resolved and refuses anything else, and it
// never creates: the production directory is not reachable through it
// for GetOrCreateUser, so a mid-split email that resolves to nobody
// cannot mint an anchor, and one that resolves to a different human
// cannot substitute that human. The optional TKT-127/128 fill seams
// stay delegated so a production wiring with a BlindIndexer still
// converges its tag and ciphertext on the bound anchor.
type boundAnchorDirectory struct {
	inner  *authz.BunUserDirectory
	bound  map[string]boundAnchor
	tenant string // tenancy slug being enrolled; operator-facing error only
}

func (b boundAnchorDirectory) GetOrCreateUser(ctx context.Context, email string) (authz.User, bool, error) {
	key := authz.NormalizeEmail(email)
	a, ok := b.bound[key]
	if !ok {
		return authz.User{}, false, fmt.Errorf("%w: ceremony asked to bind an anchor this plan never resolved (%s)", ErrAnchorBindingRefused, b.tenant)
	}
	return authz.User{ID: a.ID, Email: a.Email, EmailLookup: a.Tag}, false, nil
}

func (b boundAnchorDirectory) SetEmailLookup(ctx context.Context, userID uuid.UUID, tag string) error {
	return b.inner.SetEmailLookup(ctx, userID, tag)
}

func (b boundAnchorDirectory) SetEncryptedEmail(ctx context.Context, userID uuid.UUID, ciphertext string) error {
	return b.inner.SetEncryptedEmail(ctx, userID, ciphertext)
}

// Compile-time conformance: the binding must satisfy the same seams the
// production directory does, or a wired BlindIndexer would fail the
// ceremony closed at the tag fill instead of at the binding.
var (
	_ authz.UserDirectory        = boundAnchorDirectory{}
	_ authz.UserLookupWriter     = boundAnchorDirectory{}
	_ authz.EncryptedEmailWriter = boundAnchorDirectory{}
)

// setScope pins the transaction's tenant scope (strict-RLS tables
// only see this tenant's rows afterwards). It MUST run inside a
// transaction: SET LOCAL has no effect outside one, so a scopeless
// call would silently widen back to the handle default. The id is a
// typed UUID rendered by String — never raw input — so interpolation
// is safe.
func setScope(ctx context.Context, tx bun.Tx, id uuid.UUID) error {
	if _, err := tx.NewRaw(`SET LOCAL app.current_tenant = '` + id.String() + `'`).Exec(ctx); err != nil {
		return fmt.Errorf("s5split: set tenant scope: %v", err)
	}
	return nil
}

// runMachinePass deletes P4 vault rows then P3 seed doubles. Absent
// named rows are no-ops (idempotent re-runs converge); a named vault
// row on a LIVE tenant refuses the run (scope the design never granted
// — a live-tenant vault row needs a decision, not a silent delete).
//
// Verifier deletes ride the operator handle (the opaque policy exempts
// b1); membership deletes ride one transaction with a SET LOCAL per
// swept scope (strict isolation, no bypass). Audit entries are emitted
// BEFORE each delete with exactly-once dedup on (action, resource):
// emit-first makes a crash between audit and delete converge on
// re-run (the delete replays, the entry does not duplicate), and
// delete-first would leave a crash window with rows gone and no entry.
func runMachinePass(ctx context.Context, d Deps, p Plan, res *Result) error {
	for _, sub := range p.VaultPurgeSubs {
		var tenantID *uuid.UUID
		n, err := opaqueSubTenant(ctx, d.Platform, sub, &tenantID)
		if err != nil {
			return err
		}
		if n == 0 {
			continue // already purged — idempotent no-op
		}
		if tenantID != nil && tenantLive(ctx, d.Platform, *tenantID) {
			return fmt.Errorf("s5split: vault sub %q references live tenant %s — refusing (P4 owns dead-tenant rows only)", sub, (*tenantID).String())
		}
		// No tenant-local entry: no live tenant exists to own one, and
		// placing a dead row's record in any live tenant's log would
		// fabricate the tenancy relationship section 8 forbids. The
		// run result (VaultPurged) plus the zero-rows census is the
		// evidence for these rows.
		if err := deleteOpaqueSub(ctx, d.Platform, sub); err != nil {
			return err
		}
		res.VaultPurged = append(res.VaultPurged, sub)
		res.LegacyRowsDeleted++
	}
	for i, sub := range p.SeedDoubleSubs {
		tenantID, found, err := opaqueSubTenantID(ctx, d.Platform, sub)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if tenantID != nil && tenantLive(ctx, d.Platform, *tenantID) {
			ch, err := tenantChannelForSchema(ctx, d, *tenantID)
			if err != nil {
				return err
			}
			if err := emitAuditOnce(ctx, d, ch.Schema, auditFields{
				Action:       AuditActionSeedDoublePurge,
				ActorType:    "service",
				ActorID:      "s5-split-procedure",
				ResourceType: "opaque_record",
				ResourceID:   machineResource("seed-verifier", i, 0),
				RunID:        p.RunID,
			}); err != nil {
				return err
			}
		}
		if err := deleteOpaqueSub(ctx, d.Platform, sub); err != nil {
			return err
		}
		res.SeedVerifiersPurged++
		res.LegacyRowsDeleted++
	}
	tx, err := d.Platform.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("s5split: begin machine membership transaction: %v", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	for ui, id := range p.SeedDoubleUserIDs {
		for si, scope := range p.MachineScopes {
			if err := setScope(ctx, tx, scope); err != nil {
				return err
			}
			tenants, err := membershipTenants(ctx, tx, id)
			if err != nil {
				return err
			}
			if len(tenants) == 0 {
				continue
			}
			ch, err := tenantChannelForSchema(ctx, d, scope)
			if err != nil {
				return err
			}
			if err := emitAuditOnce(ctx, d, ch.Schema, auditFields{
				Action:       AuditActionSeedDoublePurge,
				ActorType:    "service",
				ActorID:      "s5-split-procedure",
				ResourceType: "membership",
				ResourceID:   machineResource("seed-membership", ui, si),
				RunID:        p.RunID,
			}); err != nil {
				return err
			}
			var deleted int
			if deleted, err = deleteMembershipsForUserCount(ctx, tx, id); err != nil {
				return err
			}
			res.SeedMembershipsPurged += deleted
			res.LegacyRowsDeleted += deleted
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("s5split: commit machine membership transaction: %v", err)
	}
	committed = true
	return nil
}

// tenantChannelForSchema resolves the channel for a live tenant id via
// the directory's id-keyed door, so the schema on the channel is the
// row's own schema (F3), never a recomputation.
func tenantChannelForSchema(ctx context.Context, d Deps, id uuid.UUID) (authz.TenantChannel, error) {
	byID, ok := interface{}(d.Tenants).(authz.TenantIDDirectory)
	if !ok || byID == nil {
		return authz.TenantChannel{}, fmt.Errorf("s5split: tenant directory cannot resolve a tenant id")
	}
	row, err := byID.ResolveTenantByID(ctx, id)
	if err != nil {
		return authz.TenantChannel{}, fmt.Errorf("s5split: resolve tenant by id: %v", err)
	}
	ch, err := authz.ResolveTenantChannelByID(ctx, d.Tenants, row.ID)
	if err != nil {
		return authz.TenantChannel{}, fmt.Errorf("s5split: resolve channel by id: %v", err)
	}
	return ch, nil
}

// runPersonSplit splits one human: B1 anchors skip (shared regime
// retained); every other anchor enrolls freshly per tenancy through
// the EXISTING ceremony, confirms servability per tenancy, then retires
// its legacy shared rows while the anchor row stays.
//
// bindings is the run's fail-closed Email↔AnchorID resolution (built by
// bindAnchors before any write). The ceremony is handed the bound id
// through boundAnchorDirectory, and the resolved anchor is asserted
// again against the plan's — so the human who is enrolled and the human
// whose grants are retired are provably the same one, at three points:
// the pre-run binding, the directory that cannot substitute, and the
// outcome's own UserID.
func runPersonSplit(ctx context.Context, d Deps, runID string, bindings map[string]boundAnchor, s PersonSplit) (*PersonOutcome, error) {
	out := &PersonOutcome{AnchorID: s.AnchorID}
	var isB1 int
	if err := d.Platform.QueryRowContext(ctx, sqlActiveB1, s.AnchorID).Scan(&isB1); err != nil {
		return nil, fmt.Errorf("s5split: read b1_admins for anchor: %v", err)
	}
	if isB1 != 0 {
		out.SkippedB1 = true
		return out, nil
	}
	key := authz.NormalizeEmail(s.Email)
	bound, ok := bindings[key]
	if !ok {
		return nil, fmt.Errorf("%w: anchor %s was never bound", ErrAnchorBindingRefused, s.AnchorID)
	}
	if bound.ID != s.AnchorID {
		return nil, fmt.Errorf("%w: anchor %s is bound to %s, plan names %s", ErrAnchorBindingRefused, s.AnchorID, bound.ID, s.AnchorID)
	}
	// Per tenancy: drive the existing registration ceremony, then
	// confirm the new triple serves a channel login (identity resolves
	// with an active grant AND the channel-scoped verifier read serves
	// the enrolled bytes). No legacy row is touched until every
	// tenancy confirms.
	type confirmed struct {
		ch    authz.TenantChannel
		ident authz.TenantIdentity
	}
	var done []confirmed
	var tenancies []TenancyOutcome
	for _, t := range s.Tenancies {
		ch, err := authz.ResolveTenantChannel(ctx, d.Tenants, t.Slug)
		if err != nil {
			return nil, fmt.Errorf("s5split: resolve channel for slug: %v", err)
		}
		// EnrollmentDeps stays minimal ON PURPOSE: the ceremony is
		// handed only the stores it must write. The anchor already
		// exists (it was just bound) and already carries its own
		// blind-index tag and ciphertext from the surface that created
		// it, so the split never recomputes them — and with no
		// BlindIndexer on this call there is no path here that could
		// write an un-keyed email_lookup value into the anchor row.
		enrolled, err := authz.Enroll(ctx, authz.EnrollmentDeps{
			Users:       boundAnchorDirectory{inner: d.Users, bound: bindings, tenant: t.Slug},
			Tenants:     d.Tenants,
			TenantIdent: d.Ident,
		}, authz.EnrollmentRequest{
			Email:    s.Email,
			Audience: authz.AudienceConsumer,
			AppSlug:  t.Slug,
			Record:   append([]byte(nil), t.Verifier...),
		})
		if err != nil {
			return nil, fmt.Errorf("s5split: ceremony: %v", err)
		}
		if enrolled.UserID != s.AnchorID {
			return nil, fmt.Errorf("%w: ceremony resolved anchor %s, plan names %s", ErrAnchorBindingRefused, enrolled.UserID, s.AnchorID)
		}
		ident, err := d.Ident.LookupIdentity(authz.WithTenantChannel(ctx, ch), ch, enrolled.LoginID)
		if err != nil {
			return nil, fmt.Errorf("s5split: confirm identity for fresh sub: %v", err)
		}
		if len(ident.Roles) == 0 {
			return nil, fmt.Errorf("s5split: fresh triple carries no active grant")
		}
		served, err := d.Ident.GetTenantVerifier(authz.WithTenantChannel(ctx, ch), ch, enrolled.LoginID)
		if err != nil {
			return nil, fmt.Errorf("s5split: confirm verifier for fresh sub: %v", err)
		}
		if !bytes.Equal(served, t.Verifier) {
			return nil, fmt.Errorf("s5split: served verifier bytes differ from the enrolled ceremony's")
		}
		done = append(done, confirmed{ch: ch, ident: ident})
		tenancies = append(tenancies, TenancyOutcome{
			Slug:         t.Slug,
			TenantUserID: ident.UserID,
			LoginID:      ident.LoginID,
			Role:         string(authz.RoleConsumer),
			Created:      enrolled.Created,
		})
	}
	// All tenancies confirmed: emit the tenant-local audit entries
	// FIRST (exactly-once on (action, resource) — emit-first makes a
	// crash between audit and delete converge on re-run instead of
	// leaving rows gone with no entry), then retire the legacy shared
	// rows. The anchor row itself is RETAINED (routing + SMTP only).
	for _, c := range done {
		if err := emitAuditOnce(ctx, d, c.ch.Schema, auditFields{
			Action:       AuditActionHumanConfirmed,
			ActorType:    "user",
			ActorID:      c.ident.UserID.String(),
			ResourceType: "tenant_identity",
			ResourceID:   c.ident.LoginID,
			RunID:        runID,
		}); err != nil {
			return nil, err
		}
	}
	legacyDeleted := 0
	for _, sub := range s.LegacySubs {
		n, err := opaqueSubExists(ctx, d.Platform, sub)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if err := deleteOpaqueSub(ctx, d.Platform, sub); err != nil {
			return nil, err
		}
		legacyDeleted++
	}
	// Legacy C-side grants retire only when the anchor holds no other
	// claim to shared rows: a B1 anchor never reaches here (skipped
	// above), so every public.memberships row for this anchor is a
	// legacy grant. Deletes ride one transaction with a SET LOCAL per
	// plan tenancy (strict isolation, no bypass — the plan, not a
	// discovery read, names the scopes).
	ptx, err := d.Platform.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("s5split: begin person membership transaction: %v", err)
	}
	pcommitted := false
	defer func() {
		if !pcommitted {
			_ = ptx.Rollback()
		}
	}()
	for _, c := range done {
		if err := setScope(ctx, ptx, c.ch.TenantID); err != nil {
			return nil, err
		}
		n, err := deleteMembershipsForUserCount(ctx, ptx, s.AnchorID)
		if err != nil {
			return nil, err
		}
		legacyDeleted += n
	}
	if err := ptx.Commit(); err != nil {
		return nil, fmt.Errorf("s5split: commit person membership transaction: %v", err)
	}
	pcommitted = true
	out.LegacyDeleted = legacyDeleted
	for _, t := range tenancies {
		if t.Created {
			out.TriplesCreated++
		}
	}
	out.Tenancies = tenancies
	return out, nil
}

// auditFields is one tenant-local audit entry. Actor and resource are
// this tenant's own values; metadata carries the run id and role only:
// no legacy sub, no anchor id, no tenancy count (a count would leak
// how many tenancies the human holds into a tenant-local log).
type auditFields struct {
	Action       string
	ActorType    string
	ActorID      string
	ResourceType string
	ResourceID   string
	RunID        string
}

// machineResource renders the dedup-stable resource id for one
// machine-pass audit entry: plan-kind plus plan positions. No sub, no
// anchor, no email — positions are stable across re-runs (the plan is
// the same input), so a replayed emission converges instead of
// duplicating.
func machineResource(kind string, a, b int) string {
	return "s5split:machine:" + kind + ":" + itoa(a) + ":" + itoa(b)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// emitAuditOnce signs and inserts one tenant.audit_log row into the
// named schema, exactly once per (action, resource_id): the INSERT
// selects WHERE NOT EXISTS, so a replayed emission (crash-retry,
// idempotent re-run) converges instead of duplicating. The audit
// proves the deletion event, not the run attempt — first writer wins
// and keeps its run id. No outbox row is written: relay pickup is ops
// topology outside S5 scope; the audit_log row is the evidence.
func emitAuditOnce(ctx context.Context, d Deps, schema string, f auditFields) error {
	h, err := d.OpenTenant(schema)
	if err != nil {
		return fmt.Errorf("s5split: open tenant handle for audit: %v", err)
	}
	defer func() { _ = h.Close() }()
	// Microsecond truncation: timestamptz stores micros, so the stored
	// instant must equal the signed instant or later verification
	// reconstructs different bytes.
	now := d.clock().UTC().Truncate(time.Microsecond)
	// Sign the metadata as POSTGRES renders it, not as we spelled it:
	// jsonb normalizes key order and spacing (`{"role": "c.consumer",
	// "run_id": "x"}`), so signing our own spelling would leave stored
	// entries unverifiable — a verifier re-deriving the canonical bytes
	// from the row could never reproduce them. Reading the normalized
	// text back out of the engine makes the row self-verifying.
	var metadata string
	if err := h.NewRaw(`SELECT (?::jsonb)::text`, AuditMetadata(f.RunID)).Scan(ctx, &metadata); err != nil {
		return fmt.Errorf("s5split: normalize audit metadata: %v", err)
	}
	canonical := CanonicalEntry(f.Action, f.ActorType, f.ActorID, f.ResourceType, f.ResourceID, now, metadata)
	sig, err := d.Signer.Sign(canonical)
	if err != nil {
		return fmt.Errorf("s5split: sign audit entry: %v", err)
	}
	const insertOnce = `INSERT INTO audit_log (id, occurred_at, version, action, actor_type, actor_id, resource_type, resource_id, outcome, metadata, signature, signer_kid) SELECT ?, ?, '1', ?, ?, ?, ?, ?, 'success', ?::jsonb, ?, ? WHERE NOT EXISTS (SELECT 1 FROM audit_log WHERE action = ? AND resource_id = ?)`
	if _, err := h.NewRaw(insertOnce,
		uuid.New(), now,
		f.Action, f.ActorType, f.ActorID, f.ResourceType, f.ResourceID,
		metadata, sig, d.Signer.KID(),
		f.Action, f.ResourceID,
	).Exec(ctx); err != nil {
		return fmt.Errorf("s5split: insert tenant audit entry: %v", err)
	}
	return nil
}

// CanonicalEntry renders the exact bytes the audit signer signs for
// one entry. Exported so the rehearsal suite can re-derive the bytes
// and verify stored signatures against the signer's public key. The
// instant is normalized to UTC inside, so a verifier re-deriving it
// from a timestamptz read back in any session zone reproduces the same
// bytes; metadata MUST be the engine-normalized text (see
// emitAuditOnce) for the same reason.
func CanonicalEntry(action, actorType, actorID, resourceType, resourceID string, now time.Time, metadata string) []byte {
	return []byte(action + "|" + actorType + "|" + actorID + "|" + resourceType + "|" + resourceID + "|success|" + now.UTC().Format(time.RFC3339Nano) + "|" + metadata)
}

// AuditMetadata renders the entry metadata document (run id + role
// only) as the JSON to STORE. Exported for the same verification
// reason as CanonicalEntry. The engine normalizes it on insert; the
// signature covers the normalized form.
func AuditMetadata(runID string) string {
	return `{"run_id":` + strconvQuote(runID) + `,"role":"c.consumer"}`
}

// strconvQuote renders a JSON string literal for run ids the procedure
// itself generated (run ids are operator-chosen labels, never subs).
func strconvQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// --- small read/delete helpers (named columns, single-row scope) ---

func opaqueSubTenantID(ctx context.Context, db bun.IDB, sub string) (*uuid.UUID, bool, error) {
	var tenantID *uuid.UUID
	n, err := opaqueSubTenant(ctx, db, sub, &tenantID)
	if err != nil {
		return nil, false, err
	}
	return tenantID, n != 0, nil
}

// membershipTenants lists the tenant ids holding grants for one anchor.
// Read AFTER that anchor's tenancies confirm, to retire the rows —
// never as a discovery step (the plan, not this read, names tenancies).
func membershipTenants(ctx context.Context, db bun.IDB, id uuid.UUID) ([]uuid.UUID, error) {
	var rows []struct {
		UserID   uuid.UUID `bun:"user_id"`
		TenantID uuid.UUID `bun:"tenant_id"`
		Role     string    `bun:"role"`
	}
	if err := db.NewRaw(sqlMembershipsForUser, id).Scan(ctx, &rows); err != nil {
		return nil, fmt.Errorf("s5split: read memberships rows: %v", err)
	}
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, r := range rows {
		if !seen[r.TenantID] {
			seen[r.TenantID] = true
			out = append(out, r.TenantID)
		}
	}
	return out, nil
}
func opaqueSubTenant(ctx context.Context, db bun.IDB, sub string, tenantID **uuid.UUID) (int, error) {
	var rows []struct {
		Sub      string     `bun:"sub"`
		TenantID *uuid.UUID `bun:"tenant_id"`
	}
	if err := db.NewRaw(sqlOpaqueBySub, sub).Scan(ctx, &rows); err != nil {
		return 0, fmt.Errorf("s5split: read opaque row: %v", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	*tenantID = rows[0].TenantID
	return len(rows), nil
}

func opaqueSubExists(ctx context.Context, db bun.IDB, sub string) (int, error) {
	var tenantID *uuid.UUID
	return opaqueSubTenant(ctx, db, sub, &tenantID)
}

func tenantLive(ctx context.Context, db bun.IDB, id uuid.UUID) bool {
	var rows []struct {
		Status string `bun:"status"`
	}
	if err := db.NewRaw(sqlTenantLiveStatus, id).Scan(ctx, &rows); err != nil {
		return false
	}
	return len(rows) == 1 && rows[0].Status == "active"
}

func deleteOpaqueSub(ctx context.Context, db bun.IDB, sub string) error {
	if _, err := db.NewRaw(sqlDeleteOpaqueBySub, sub).Exec(ctx); err != nil {
		return fmt.Errorf("s5split: delete opaque row: %v", err)
	}
	return nil
}

func deleteMembershipsForUserCount(ctx context.Context, db bun.IDB, id uuid.UUID) (int, error) {
	res, err := db.NewRaw(sqlDeleteMembershipsForUser, id).Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("s5split: delete memberships rows: %v", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
