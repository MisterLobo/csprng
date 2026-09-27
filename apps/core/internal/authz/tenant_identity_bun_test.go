package authz

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Production adapter gates (TKT-141 Slice 2): the tenant identity
// store's SQL shape + hermetic fail-closed paths on the fake driver.
//
// The two properties these tests exist to pin:
//
//  1. SCHEMA SCOPE. Every identity statement names a TENANT table
//     (unqualified, resolved by the tenant-scoped handle's search_path)
//     and NEVER a shared identity table (public.users /
//     public.memberships / public.opaque_records). A shared table in
//     this file would mean a channeled request could read across the
//     isolation boundary — the disclosure + dual-authority class
//     ADR-025:111/:35 forbid. The platform-global pending table is the
//     ONE deliberate exception and is addressed explicitly.
//  2. FAIL CLOSED. A store that is not wired, or a tenant handle that
//     cannot be opened, denies LOUD (ErrTenancyUnavailable) instead of
//     reading something else.
//  3. THE ROLE AUTHORITY. An invite-accept ceremony carries NO role —
//     it is bound from the invite row inside the store — so the accept
//     branches must not run the self-serve role gate, while the
//     self-serve gate itself must stay intact (F1, fixed 2026-09-27:
//     both accept branches denied every legitimate invite with
//     ErrInvalidRole, and the in-memory fake stayed green because it
//     binds the row's role before validating).
//
// Full round-trips need live Postgres: tenant_identity_bun_integration_test.go
// runs both accept branches against a scratch UTF8 database, because the
// hermetic fakes are exactly what hid F1. The hermetic semantics are
// otherwise pinned by tenant_identity_test.go against the in-memory
// store, which satisfies the same interfaces (the conformance vars
// below fail the build on drift).

func TestBunTenantIdentityStoreConformance(t *testing.T) {
	var _ TenantIdentityStore = (*BunTenantIdentityStore)(nil)
	var _ PendingAdminInviteStore = (*BunTenantIdentityStore)(nil)
	// The shared-regime repository also carries the channel capability,
	// so the exchange path holds one repo object across both regimes.
	var _ TenantIdentityStore = (*BunMembershipRepository)(nil)
	var _ TenantIdentityStore = (*InMemoryMembershipRepository)(nil)
}

func TestBunTenantIdentityStoreConstructorPanicsOnNil(t *testing.T) {
	cases := map[string]func(){
		"nil db":     func() { _ = NewBunTenantIdentityStore(nil, func(string) (*bun.DB, error) { return nil, nil }) },
		"nil opener": func() { _ = NewBunTenantIdentityStore(newFakeBunDB(t), nil) },
	}
	for name, fn := range cases {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("NewBunTenantIdentityStore(%s) must panic", name)
				}
			}()
			fn()
		}()
	}
}

// TestBunTenantIdentitySQLShapes pins the schema scope of every
// statement: tenant tables unqualified, the platform-global pending
// table explicitly qualified, and no shared identity table anywhere.
func TestBunTenantIdentitySQLShapes(t *testing.T) {
	db := newFakeBunDB(t)
	render := func(raw string, args ...any) string {
		t.Helper()
		buf, err := db.NewRaw(raw, args...).AppendQuery(db.QueryGen(), nil)
		if err != nil {
			t.Fatalf("AppendQuery: %v", err)
		}
		return strings.ToLower(string(buf))
	}

	// Statements that must touch ONLY tenant identity tables.
	tenantOnly := map[string]string{
		"select ident by sub":      render(selectTenantIdentBySubSQL, "sub_01"),
		"select ident by user":     render(selectTenantIdentByUserSQL, uuid.New()),
		"insert tenant user":       render(insertTenantUserSQL, uuid.New(), "Alice"),
		"insert tenant ident":      render(insertTenantIdentSQL, "sub_01", uuid.New(), []byte("rec")),
		"insert tenant membership": render(insertTenantMembershipSQL, uuid.New(), "c.consumer"),
		"select tenant roles":      render(selectTenantRolesSQL, uuid.New()),
		"select tenant invitation": render(selectTenantInvitationSQL, "tok"),
		"mark invitation accepted": render(markTenantInvitationSQL, uuid.New(), uuid.New()),
	}
	for name, sql := range tenantOnly {
		for _, banned := range []string{"public.users", "public.memberships", "public.opaque_records", "public.invitations", "public."} {
			if strings.Contains(sql, banned) {
				t.Errorf("%s reaches a shared table (%q):\n%s", name, banned, sql)
			}
		}
		// The tables it must name.
	}

	// The specific table/shape expectations, per statement.
	for _, want := range []string{"from ident", "where sub = "} {
		if !strings.Contains(tenantOnly["select ident by sub"], want) {
			t.Errorf("ident-by-sub SQL missing %q:\n%s", want, tenantOnly["select ident by sub"])
		}
	}
	if !strings.Contains(tenantOnly["select ident by user"], "where user_id = ") {
		t.Errorf("ident-by-user SQL must key on user_id:\n%s", tenantOnly["select ident by user"])
	}
	if !strings.Contains(tenantOnly["insert tenant user"], "into users") ||
		!strings.Contains(tenantOnly["insert tenant user"], "on conflict (id) do nothing") {
		t.Errorf("tenant user insert shape:\n%s", tenantOnly["insert tenant user"])
	}
	if !strings.Contains(tenantOnly["insert tenant ident"], "into ident") ||
		!strings.Contains(tenantOnly["insert tenant ident"], "on conflict (sub) do nothing") {
		t.Errorf("tenant ident insert must be conflict-tolerant on the login id:\n%s", tenantOnly["insert tenant ident"])
	}
	// The membership upsert mirrors AssignRole's re-grant semantics.
	if !strings.Contains(tenantOnly["insert tenant membership"], "on conflict (user_id, role) do update") ||
		!strings.Contains(tenantOnly["insert tenant membership"], "set revoked_at = null") {
		t.Errorf("tenant membership upsert shape:\n%s", tenantOnly["insert tenant membership"])
	}
	// Revoked grants are invisible, and the order is deterministic.
	if !strings.Contains(tenantOnly["select tenant roles"], "revoked_at is null") ||
		!strings.Contains(tenantOnly["select tenant roles"], "order by role") {
		t.Errorf("tenant roles read shape:\n%s", tenantOnly["select tenant roles"])
	}
	// The invite lookup locks the row (no double-spend).
	if !strings.Contains(tenantOnly["select tenant invitation"], "for update") {
		t.Errorf("tenant invitation lookup must lock the row:\n%s", tenantOnly["select tenant invitation"])
	}
	if !strings.Contains(tenantOnly["mark invitation accepted"], "set accepted_at = now()") {
		t.Errorf("invitation accept-mark shape:\n%s", tenantOnly["mark invitation accepted"])
	}

	// The platform-global pending statements: explicitly qualified, and
	// they are the ONLY statements in this file allowed to say public.
	pending := map[string]string{
		"peek pending":    render(selectPendingAdminInviteSQL, "tok"),
		"lock pending":    render(selectPendingAdminInviteForUpdateSQL, "tok"),
		"insert pending":  render(insertPendingAdminInviteSQL, uuid.New(), "acme", "a@example.com", nil, nil, "b2.org_admin", "tok", "2026-01-01T00:00:00Z", nil),
		"destroy pending": render(deletePendingAdminInviteSQL, uuid.New(), "tok"),
	}
	for name, sql := range pending {
		if !strings.Contains(sql, "public.pending_admin_invites") {
			t.Errorf("%s must address the pending table explicitly:\n%s", name, sql)
		}
	}
	if !strings.Contains(pending["lock pending"], "for update") {
		t.Errorf("the authoritative pending read must lock the row:\n%s", pending["lock pending"])
	}
	// Consume-and-destroy: the delete carries the row id AND the token.
	if !strings.Contains(pending["destroy pending"], "where id = ") ||
		!strings.Contains(pending["destroy pending"], "and token = ") {
		t.Errorf("pending destroy must be id+token scoped:\n%s", pending["destroy pending"])
	}
	// The insert returns the row (the issuance door reports the
	// populated row) and writes no identity column.
	if !strings.Contains(pending["insert pending"], "returning") {
		t.Errorf("pending insert must RETURNING the row:\n%s", pending["insert pending"])
	}
	for _, banned := range []string{"user_id", "accepted_at", "accepted_by", "sub"} {
		if strings.Contains(pending["insert pending"], banned) {
			t.Errorf("pending insert must carry no identity/consumed column %q:\n%s", banned, pending["insert pending"])
		}
	}
}

// TestBunTenantIdentityFailClosed pins the loud-failure discipline: an
// unwired store, an unopenable tenant handle, and an empty result set
// all fail closed — and NEVER as a silent success on a fallback.
func TestBunTenantIdentityFailClosed(t *testing.T) {
	ctx := context.Background()
	ch := TenantChannel{Slug: "acme", TenantID: uuid.New(), Schema: ChannelSchemaName("acme")}
	ceremony := TenantEnrollment{
		Channel: ch, UserID: uuid.New(), LoginID: "sub-1", Role: RoleConsumer,
		Record: []byte("r"), BoundEmail: "a@example.com",
	}

	// Nil store / nil delegate.
	var nilStore *BunTenantIdentityStore
	if _, err := nilStore.LookupIdentity(ctx, ch, "sub-1"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("nil store: want Unavailable, got %v", err)
	}
	unwired := &BunTenantIdentityStore{DB: newFakeBunDB(t)}
	if _, err := unwired.LookupIdentity(ctx, ch, "sub-1"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired store: want Unavailable, got %v", err)
	}
	if _, _, err := unwired.EnsureIdentity(ctx, ceremony); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired ceremony: want Unavailable, got %v", err)
	}
	if _, err := unwired.AcceptTenantInvitation(ctx, ch, "tok", ceremony, time.Time{}); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired accept: want Unavailable, got %v", err)
	}
	if _, err := unwired.AcceptPendingAdminInvite(ctx, ch, "tok", ceremony, time.Time{}); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired pending accept: want Unavailable, got %v", err)
	}

	// A tenant handle that cannot be opened is an outage, not a denial.
	openerFails := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) {
		return nil, errors.New("dial failed")
	})
	if _, err := openerFails.LookupIdentity(ctx, ch, "sub-1"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("opener failure: want Unavailable, got %v", err)
	}
	nilHandle := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) {
		return nil, nil
	})
	if _, err := nilHandle.LookupIdentity(ctx, ch, "sub-1"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("nil handle: want Unavailable, got %v", err)
	}

	// No channel: a typed wiring error, not a silent read.
	handleDB := newFakeBunDB(t)
	store := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) { return handleDB, nil })
	if _, err := store.LookupIdentity(ctx, TenantChannel{}, "sub-1"); !errors.Is(err, ErrNoTenantChannel) {
		t.Errorf("no channel: want ErrNoTenantChannel, got %v", err)
	}
	// Empty identifier: the tenant-local miss (no query, no oracle).
	if _, err := store.LookupIdentity(ctx, ch, ""); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("empty login id: want not-found, got %v", err)
	}
	// The fake driver returns no rows: an unknown identifier is the
	// tenant-local miss, not an outage.
	if _, err := store.LookupIdentity(ctx, ch, "sub-unknown"); !errors.Is(err, ErrTenantIdentityNotFound) {
		t.Errorf("unknown login id: want not-found, got %v", err)
	}
	// A missing pending table surfaces as an outage on the public read,
	// and the accept branches deny on the typed invitation errors.
	if _, err := store.PeekPendingAdminInvite(ctx, ""); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("empty pending token: want not-found, got %v", err)
	}
	if _, err := store.AcceptTenantInvitation(ctx, ch, "   ", ceremony, time.Time{}); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("empty invite token: want not-found, got %v", err)
	}

	// Shape gates run BEFORE any handle is opened (so a malformed
	// ceremony never touches the database).
	badRole := ceremony
	badRole.Role = RoleB1PlatformAdmin
	if _, _, err := store.EnsureIdentity(ctx, badRole); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("B1 role must never ride a tenant ceremony, got %v", err)
	}
	noRecord := ceremony
	noRecord.Record = nil
	if _, _, err := store.EnsureIdentity(ctx, noRecord); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("empty record: want Invalid, got %v", err)
	}
	noID := ceremony
	noID.UserID = uuid.Nil
	if _, _, err := store.EnsureIdentity(ctx, noID); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("no identity id: want Invalid, got %v", err)
	}
}

// TestBunPendingAdminInviteShapeGates pins the issuance door's own
// gates: a B1 role and an unbound row never become a pending invite.
func TestBunPendingAdminInviteShapeGates(t *testing.T) {
	ctx := context.Background()
	store := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) {
		return newFakeBunDB(t), nil
	})
	cases := map[string]PendingAdminInvite{
		"no email": {TenantSlug: "acme", Role: RoleOrgAdmin, Token: "t"},
		"no token": {TenantSlug: "acme", Email: "a@example.com", Role: RoleOrgAdmin},
		"no slug":  {Email: "a@example.com", Role: RoleOrgAdmin, Token: "t"},
		"b1 role":  {TenantSlug: "acme", Email: "a@example.com", Role: RoleB1PlatformAdmin, Token: "t"},
		"bad role": {TenantSlug: "acme", Email: "a@example.com", Role: Role("no.such.role"), Token: "t"},
	}
	for name, inv := range cases {
		if _, err := store.CreatePendingAdminInvite(ctx, inv); err == nil {
			t.Errorf("%s: want a typed error, got nil", name)
		} else if errors.Is(err, ErrEnrollmentDenied) {
			t.Errorf("%s: issuance must not read as an enrollment denial, got %v", name, err)
		}
	}
	// An unwired store fails closed.
	unwired := &BunTenantIdentityStore{}
	if _, err := unwired.CreatePendingAdminInvite(ctx, PendingAdminInvite{}); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired issuance: want Unavailable, got %v", err)
	}
	if _, err := unwired.PeekPendingAdminInvite(ctx, "t"); !errors.Is(err, ErrTenancyUnavailable) {
		t.Errorf("unwired peek: want Unavailable, got %v", err)
	}
}

// TestBunTenantAcceptBranchesDoNotValidateTheRequestRole is the F1
// regression pin (TKT-141 S2 fix round, 2026-09-27).
//
// The defect: `validateTenantCeremony` ran FIRST in both accept
// branches and rejected `!req.Role.IsValid()` — but an invite-accept
// ceremony has NO role by design (prepTenantCeremony sets none, and
// Enroll's org-provider branch leaves the role variable zero) because
// the role is bound from the invite ROW inside the store. Production
// therefore denied every org-member-provider and every invite accept
// with ErrInvalidRole -> ErrEnrollmentDenied -> Unauthenticated, while
// the in-memory fake stayed green (it binds the row's role before it
// validates). The org-member door of ADR-025 §3 was dead.
//
// The pin is on the ORDER, which is what a role-free ceremony can
// observe: the accept branches must get as far as the invite lookup, so
// a miss surfaces as the typed invitation error and never as a role
// error. The fake driver returns an empty result set, so "reached the
// lookup" is observable without a database.
func TestBunTenantAcceptBranchesDoNotValidateTheRequestRole(t *testing.T) {
	ctx := context.Background()
	ch := TenantChannel{Slug: "acme", TenantID: uuid.New(), Schema: ChannelSchemaName("acme")}
	// The ceremony exactly as the accept paths assemble it: derived
	// id, fresh login id, verifier bytes, bound email, NO role.
	roleFree := func() TenantEnrollment {
		return TenantEnrollment{
			Channel: ch, UserID: uuid.New(), LoginID: "sub-1",
			Record: []byte("record"), BoundEmail: "a@example.com",
		}
	}
	// A FRESH handle per open: withTenantHandle owns the handle it
	// opens and closes it when the operation returns.
	store := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) {
		return newFakeBunDB(t), nil
	})

	if _, err := store.AcceptTenantInvitation(ctx, ch, "tok", roleFree(), time.Time{}); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("tenant-bound accept of a role-free ceremony: want the invitation miss (role bound from the row), got %v", err)
	}
	if _, err := store.AcceptPendingAdminInvite(ctx, ch, "tok", roleFree(), time.Time{}); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("B1 first-admin accept of a role-free ceremony: want the invitation miss, got %v", err)
	}

	// The fix must NOT have weakened the self-serve gate: a role-free
	// ceremony through EnsureIdentity still denies on the role, and a
	// B1 role still never rides a tenant ceremony.
	if _, _, err := store.EnsureIdentity(ctx, roleFree()); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("self-serve ceremony with no role: want ErrInvalidRole, got %v", err)
	}
	b1 := roleFree()
	b1.Role = RoleB1PlatformAdmin
	if _, _, err := store.EnsureIdentity(ctx, b1); !errors.Is(err, ErrInvalidRole) {
		t.Errorf("self-serve ceremony with a B1 role: want ErrInvalidRole, got %v", err)
	}
	// The accept branches keep their shape gate (a malformed ceremony
	// is a request error, not an invitation one).
	noRecord := roleFree()
	noRecord.Record = nil
	if _, err := store.AcceptTenantInvitation(ctx, ch, "tok", noRecord, time.Time{}); !errors.Is(err, ErrEnrollmentInvalid) {
		t.Errorf("role-free accept with no verifier envelope: want Invalid, got %v", err)
	}
}

// TestBunTenantStoreCannotReachTheSharedWriters is the F12 gate: a
// channeled path must have no way to invoke the shared-regime writers.
//
// The tenant ceremony writes grants with its OWN insert
// (insertTenantMembershipSQL) inside the tenant schema, and it must
// never reach AssignRole (public.memberships) or AcceptInvitation
// (public.invitations): either would put a channeled write in the
// shared regime, which is both the cross-regime confusion ADR-025:108
// forbids and a second authority for one grant. The gate is
// STRUCTURAL — the adapter neither implements those seams nor holds a
// field that could — so a future "just call the repo" convenience
// cannot be added without failing this test.
func TestBunTenantStoreCannotReachTheSharedWriters(t *testing.T) {
	store := NewBunTenantIdentityStore(newFakeBunDB(t), func(string) (*bun.DB, error) {
		return newFakeBunDB(t), nil
	})
	var asAny any = store
	if _, ok := asAny.(MembershipRepository); ok {
		t.Error("BunTenantIdentityStore must not implement MembershipRepository: a channeled path must not reach AssignRole/RevokeRole")
	}
	if _, ok := asAny.(InviteDirectory); ok {
		t.Error("BunTenantIdentityStore must not implement InviteDirectory: a channeled path must not reach the shared ConsumeInvite")
	}
	if _, ok := asAny.(OpaqueRecordStore); ok {
		t.Error("BunTenantIdentityStore must not implement OpaqueRecordStore: a channeled path must not reach public.opaque_records")
	}
	if _, ok := asAny.(UserIDRecordStore); ok {
		t.Error("BunTenantIdentityStore must not implement UserIDRecordStore: a channeled path must not reach public.opaque_records by user_id")
	}
	membershipRepo := reflect.TypeOf((*MembershipRepository)(nil)).Elem()
	inviteDir := reflect.TypeOf((*InviteDirectory)(nil)).Elem()
	opaqueStore := reflect.TypeOf((*OpaqueRecordStore)(nil)).Elem()
	userIDStore := reflect.TypeOf((*UserIDRecordStore)(nil)).Elem()
	seams := []reflect.Type{membershipRepo, inviteDir, opaqueStore, userIDStore}
	st := reflect.TypeOf(*store)
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		for _, seam := range seams {
			// Equality catches an interface-typed field; Implements
			// catches a concrete-typed field (e.g.
			// *BunOpaqueRecordRepository) whose type satisfies the
			// seam without naming it.
			if f.Type == seam || f.Type.Implements(seam) {
				t.Errorf("field %s.%s holds shared-regime seam %s: a channeled path must have no way to call it", st.Name(), f.Name, seam.Name())
			}
		}
	}
}
