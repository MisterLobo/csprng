package authz

import (
	"context"
	"errors"
	"testing"
)

// TestProviderPubkeyProvisioned pins the one-time check: a stored
// providers.pubkey counts as provisioned only at exactly 32 bytes.
// The column default '[]' (two bytes) and 31/33-byte values are not
// provisioned, so the provisioning path never skips a seeded row.
func TestProviderPubkeyProvisioned(t *testing.T) {
	cases := []struct {
		name   string
		pubkey []byte
		want   bool
	}{
		{"EmptyDefault", []byte("[]"), false},
		{"Nil", nil, false},
		{"31Bytes", make([]byte, 31), false},
		{"33Bytes", make([]byte, 33), false},
		{"32Bytes", make([]byte, 32), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProviderPubkeyProvisioned(tc.pubkey); got != tc.want {
				t.Fatalf("ProviderPubkeyProvisioned(%d bytes) = %v, want %v", len(tc.pubkey), got, tc.want)
			}
		})
	}
}

// fakeProviderRowLookup is the ResolveProviderRowForStore test double:
// it returns the seeded ids (or the seeded error) and never touches a
// database, so the role decision is the only variable under test.
type fakeProviderRowLookup struct {
	ids []string
	err error
}

func (f *fakeProviderRowLookup) ProviderIDsForUser(_ context.Context, _ string) ([]string, error) {
	return f.ids, f.err
}

// TestResolveProviderRowForStoreRoles pins the role gate (TKT-345):
// a provider-SIDE grant resolves the caller's own row, and only a
// provider-side grant does. The wizard-enrolled population holds
// `c.independent` (RoleIndependent), not `c.provider` (RoleProvider)
// — the fetch surface and the enrollment party-row writer both already
// treat the two as provider-side — so a literal RoleProvider gate
// refused every wizard provisioning call with PermissionDenied.
func TestResolveProviderRowForStoreRoles(t *testing.T) {
	const subject = "5467e91f-ec89-d822-321e-384c70db2354"
	const rowID = "e825d879-09c3-43f9-b00a-01762370271c"

	cases := []struct {
		name    string
		roles   []Role
		lookup  ProviderRowLookup
		wantID  string
		wantErr error
	}{
		{
			name:   "ProviderRoleResolves",
			roles:  []Role{RoleProvider},
			lookup: &fakeProviderRowLookup{ids: []string{rowID}},
			wantID: rowID,
		},
		{
			name:   "IndependentRoleResolves",
			roles:  []Role{RoleIndependent},
			lookup: &fakeProviderRowLookup{ids: []string{rowID}},
			wantID: rowID,
		},
		{
			name:   "ConsumerAndProviderResolves",
			roles:  []Role{RoleConsumer, RoleProvider},
			lookup: &fakeProviderRowLookup{ids: []string{rowID}},
			wantID: rowID,
		},
		{
			name:   "ConsumerAndIndependentResolves",
			roles:  []Role{RoleConsumer, RoleIndependent},
			lookup: &fakeProviderRowLookup{ids: []string{rowID}},
			wantID: rowID,
		},
		{
			name:    "ConsumerOnlyRefused",
			roles:   []Role{RoleConsumer},
			lookup:  &fakeProviderRowLookup{ids: []string{rowID}},
			wantErr: ErrProviderRoleRequired,
		},
		{
			name:    "OrgAdminOnlyRefused",
			roles:   []Role{RoleOrgAdmin},
			lookup:  &fakeProviderRowLookup{ids: []string{rowID}},
			wantErr: ErrProviderRoleRequired,
		},
		{
			name:    "UnknownRoleOnlyRefused",
			roles:   []Role{Role("c.not-a-role")},
			lookup:  &fakeProviderRowLookup{ids: []string{rowID}},
			wantErr: ErrProviderRoleRequired,
		},
		{
			name:    "NoRolesRefused",
			roles:   nil,
			lookup:  &fakeProviderRowLookup{ids: []string{rowID}},
			wantErr: ErrProviderRoleRequired,
		},
		{
			name:    "NilLookupIsLinkageAbsent",
			roles:   []Role{RoleIndependent},
			lookup:  nil,
			wantErr: ErrProviderLinkageAbsent,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveProviderRowForStore(context.Background(), subject, tc.roles, tc.lookup)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ResolveProviderRowForStore() error = %v, want %v", err, tc.wantErr)
				}
				if got != "" {
					t.Fatalf("ResolveProviderRowForStore() id = %q on a refusal, want empty", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveProviderRowForStore() unexpected error = %v", err)
			}
			if got != tc.wantID {
				t.Fatalf("ResolveProviderRowForStore() id = %q, want %q", got, tc.wantID)
			}
		})
	}
}

// TestResolveProviderRowForStoreRowShape pins the row-shape half of the
// seam (unchanged by TKT-345): zero ids and more than one id both read
// as the generic miss, never a pick.
func TestResolveProviderRowForStoreRowShape(t *testing.T) {
	const subject = "5467e91f-ec89-d822-321e-384c70db2354"
	roles := []Role{RoleIndependent}

	if _, err := ResolveProviderRowForStore(context.Background(), subject, roles, &fakeProviderRowLookup{ids: nil}); !errors.Is(err, ErrProviderRowNotFound) {
		t.Fatalf("zero ids: error = %v, want %v", err, ErrProviderRowNotFound)
	}
	if _, err := ResolveProviderRowForStore(context.Background(), subject, roles, &fakeProviderRowLookup{ids: []string{"a", "b"}}); !errors.Is(err, ErrProviderRowNotFound) {
		t.Fatalf("multiple ids: error = %v, want %v", err, ErrProviderRowNotFound)
	}
	if _, err := ResolveProviderRowForStore(context.Background(), subject, roles, &fakeProviderRowLookup{err: ErrProviderLinkageAbsent}); !errors.Is(err, ErrProviderLinkageAbsent) {
		t.Fatalf("lookup error: error = %v, want %v", err, ErrProviderLinkageAbsent)
	}
}
