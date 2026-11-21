package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// TKT-191: the ID-keyed channel door (the transport carries the opaque
// tenant id; the channel is built from the directory ROW).
//
// The properties pinned here are the ones the transport's trust level
// rests on: the row decides slug and schema, the naming-rule
// cross-check still runs (F3), unknown and inactive stay
// indistinguishable, and a directory that cannot answer fails CLOSED
// rather than degrading into the shared regime.

func testChannelDir(t *testing.T, slug string, active bool) (*InMemoryTenantDirectory, uuid.UUID) {
	t.Helper()
	d := NewInMemoryTenantDirectory()
	id := uuid.New()
	d.SeedTenant(slug, id, active)
	return d, id
}

// The happy path, and the load-bearing assertion of the whole design:
// every field of the returned channel comes from the ROW, so nothing the
// caller sent can influence the boundary but which row is opened.
func TestResolveTenantChannelByIDUsesTheRowNotTheRequest(t *testing.T) {
	d, id := testChannelDir(t, "acme", true)
	ch, err := ResolveTenantChannelByID(context.Background(), d, id)
	if err != nil {
		t.Fatalf("ResolveTenantChannelByID: %v", err)
	}
	if ch.TenantID != id {
		t.Errorf("TenantID = %s, want the resolved row id %s", ch.TenantID, id)
	}
	if ch.Slug != "acme" || ch.Schema != "tenant_acme" {
		t.Errorf("channel = %+v, want the row's own slug + schema", ch)
	}
	if ch.ScopeKey() != ch.Schema {
		t.Errorf("ScopeKey = %q, want the schema boundary", ch.ScopeKey())
	}
	// The slug door and the id door must produce the SAME channel for
	// the same row — one rule, two doors, not two rules.
	bySlug, err := ResolveTenantChannel(context.Background(), d, "acme")
	if err != nil {
		t.Fatalf("ResolveTenantChannel: %v", err)
	}
	if bySlug != ch {
		t.Errorf("id-keyed channel %+v != slug-keyed channel %+v; the two doors must agree", ch, bySlug)
	}
}

// Unknown and inactive collapse onto ONE denial, so presenting a tenant
// id is not a tenant-existence oracle (the property the wire comment
// promises).
func TestResolveTenantChannelByIDDenialsAreIndistinguishable(t *testing.T) {
	active, activeID := testChannelDir(t, "acme", true)
	_, inactiveID := testChannelDir(t, "suspended-co", false)

	cases := map[string]struct {
		dir authzDir
		id  uuid.UUID
	}{
		"unknown id":    {dir: active, id: uuid.New()},
		"inactive row":  {dir: active, id: inactiveID},
		"nil uuid":      {dir: active, id: uuid.Nil},
		"nil directory": {dir: nil, id: activeID},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ResolveTenantChannelByID(context.Background(), tc.dir, tc.id)
			if tc.dir == nil {
				// A missing seam is a misconfiguration, never "unknown
				// tenant": it must not read as a routing denial.
				if !errors.Is(err, ErrEnrollmentUnavailable) {
					t.Fatalf("nil directory: want unavailable, got %v", err)
				}
				return
			}
			if !errors.Is(err, ErrEnrollmentDenied) {
				t.Fatalf("%s: want the single generic denial, got %v", name, err)
			}
			if errors.Is(err, ErrEnrollmentUnavailable) {
				t.Fatalf("%s: a routing miss must not read as an outage (oracle)", name)
			}
		})
	}
}

// authzDir is the seam parameter type alias used by the table above; it
// exists so a nil directory is expressible in the table.
type authzDir = TenantDirectory

// A directory WITHOUT the optional id door fails closed as a
// misconfiguration — never a channel-less fall-through, which is the
// cross-regime fallback ADR-025:111 bans.
type slugOnlyDirectory struct{ inner TenantDirectory }

func (s slugOnlyDirectory) ResolveTenant(ctx context.Context, slug string, statuses ...string) (TenantResolution, error) {
	return s.inner.ResolveTenant(ctx, slug, statuses...)
}

func TestResolveTenantChannelByIDFailsClosedWithoutTheIDDoor(t *testing.T) {
	d, id := testChannelDir(t, "acme", true)
	_, err := ResolveTenantChannelByID(context.Background(), slugOnlyDirectory{inner: d}, id)
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("a directory without the id door must fail closed, got %v", err)
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("a missing seam must not masquerade as a routing denial: %v", err)
	}
}

// F3, on the id door: the row's stored schema_name is the authority and
// a disagreement with the naming rule is a configuration fault, never a
// user verdict. Seeded with a hand-edited schema_name.
func TestResolveTenantChannelByIDDeniesSchemaMismatch(t *testing.T) {
	d := NewInMemoryTenantDirectory()
	id := uuid.New()
	d.SeedTenantRow("acme", id, true, "tenant_somewhere_else")

	_, err := ResolveTenantChannelByID(context.Background(), d, id)
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("divergent schema_name: want unavailable (config fault), got %v", err)
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("a config fault must not tell a legitimate admin she may not enroll: %v", err)
	}
}

// Defence in depth: a seam that answers a DIFFERENT row than the one
// asked for must not produce a channel. The channel's TenantID is what
// the minted token will carry, so a mismatch here is an isolation break.
type lyingDirectory struct{ inner *InMemoryTenantDirectory }

func (l lyingDirectory) ResolveTenant(ctx context.Context, slug string, statuses ...string) (TenantResolution, error) {
	return l.inner.ResolveTenant(ctx, slug, statuses...)
}

func (lyingDirectory) ResolveTenantByID(context.Context, uuid.UUID) (TenantResolution, error) {
	return TenantResolution{
		ID:         uuid.New(),
		Slug:       "acme",
		SchemaName: "tenant_acme",
	}, nil
}

func TestResolveTenantChannelByIDRejectsARowThatIsNotTheRequestedOne(t *testing.T) {
	d, _ := testChannelDir(t, "acme", true)
	_, err := ResolveTenantChannelByID(context.Background(), lyingDirectory{inner: d}, uuid.New())
	if !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("a directory answering another row must fail closed, got %v", err)
	}
}

// The seam's own contract, pinned on the fake the server tests use: it
// reports the ROW's slug and schema and gates on active status, so the
// resolver's cross-check is falsifiable hermetically (same discipline as
// SeedTenantRow on the slug door).
func TestInMemoryTenantDirectoryIDDoor(t *testing.T) {
	d := NewInMemoryTenantDirectory()
	id := uuid.New()
	d.SeedTenantRow("acme", id, false, "tenant_acme")
	if _, err := d.ResolveTenantByID(context.Background(), id); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("inactive row: want denied, got %v", err)
	}
	if _, err := d.ResolveTenantByID(context.Background(), uuid.New()); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("unknown id: want denied, got %v", err)
	}
	if _, err := d.ResolveTenantByID(context.Background(), uuid.Nil); !errors.Is(err, ErrEnrollmentDenied) {
		t.Fatalf("nil uuid: want denied, got %v", err)
	}
	d.FailAll(errors.New("directory down"))
	if _, err := d.ResolveTenantByID(context.Background(), id); errors.Is(err, ErrEnrollmentDenied) || err == nil {
		t.Fatalf("outage: want fail-closed non-denial, got %v", err)
	}
	d2, activeID := testChannelDir(t, "acme", true)
	row, err := d2.ResolveTenantByID(context.Background(), activeID)
	if err != nil {
		t.Fatalf("active row: %v", err)
	}
	if row.ID != activeID || row.Slug != "acme" || row.SchemaName != "tenant_acme" {
		t.Fatalf("row = %+v, want the row's own id + slug + schema", row)
	}
	var nilDir *InMemoryTenantDirectory
	if _, err := nilDir.ResolveTenantByID(context.Background(), activeID); !errors.Is(err, ErrEnrollmentUnavailable) {
		t.Fatalf("nil fake: want unavailable, got %v", err)
	}
}
