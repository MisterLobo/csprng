package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/csprng/core/internal/db"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-396: the public provider read must accept a tenant resolved by the
// dev-only CSPRNG_DEFAULT_APP_SLUG interceptor when the wire tenant_id is
// empty, and fail closed when neither source is available. These tests are
// hermetic: a fake database/sql driver answers the two raw SELECTs the
// handler issues, so no Postgres venue is required.

const (
	providerFixtureID     = "11111111-1111-4111-8111-111111111111"
	providerFixtureTenant = "22222222-2222-4222-8222-222222222222"
	providerOtherTenant   = "33333333-3333-4333-8333-333333333333"
	providerFixtureName   = "Dr. Ada"
	providerFixtureSlot   = int64(45)
)

// --- fake SQL driver (established pattern: providerjourney/accept_redemption_test.go) ---

// bun inlines `?` arguments into the SQL text and hands the driver zero bound
// parameters. A literal `$N` therefore reaches pgx unbound and fails with
// "expected N arguments, got 0" (the TKT-155g live 502). The fake mirrors that
// fail-closed behavior so the old query shape cannot pass silently.
var providerPositionalParam = regexp.MustCompile(`\$[0-9]+`)

type providerFakeDriver struct{}

func (providerFakeDriver) Open(string) (driver.Conn, error) {
	return providerFakeConn{}, nil
}
func (providerFakeDriver) Connect(context.Context) (driver.Conn, error) {
	return providerFakeConn{}, nil
}
func (d providerFakeDriver) Driver() driver.Driver { return d }

type providerFakeConn struct{}

func (providerFakeConn) Prepare(query string) (driver.Stmt, error) {
	if param := providerPositionalParam.FindString(query); param != "" {
		return nil, fmt.Errorf("provider fake: expected arguments for %s, got 0", param)
	}
	return providerFakeStmt{query: query}, nil
}
func (providerFakeConn) Close() error              { return nil }
func (providerFakeConn) Begin() (driver.Tx, error) { return providerFakeTx{}, nil }

type providerFakeTx struct{}

func (providerFakeTx) Commit() error   { return nil }
func (providerFakeTx) Rollback() error { return nil }

type providerFakeStmt struct{ query string }

func (providerFakeStmt) Close() error  { return nil }
func (providerFakeStmt) NumInput() int { return -1 }
func (providerFakeStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("provider fake: unexpected Exec")
}
func (s providerFakeStmt) Query([]driver.Value) (driver.Rows, error) {
	switch {
	case strings.Contains(s.query, "FROM providers"):
		return &providerFakeRows{
			cols: []string{"display_name"},
			row:  []driver.Value{providerFixtureName},
		}, nil
	case strings.Contains(s.query, "FROM provider_settings"):
		return &providerFakeRows{
			cols: []string{"slot_duration_minutes"},
			row:  []driver.Value{providerFixtureSlot},
		}, nil
	default:
		return nil, fmt.Errorf("provider fake: unexpected query: %s", s.query)
	}
}

type providerFakeRows struct {
	cols []string
	row  []driver.Value
	done bool
}

func (r *providerFakeRows) Columns() []string { return r.cols }
func (r *providerFakeRows) Close() error      { return nil }
func (r *providerFakeRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	copy(dest, r.row)
	r.done = true
	return nil
}

// newProviderTestServer returns a server whose opener records every tenant
// ID it is handed and hands back a hermetic bun.DB.
func newProviderTestServer() (*ProviderReadGRPCServer, *[]string) {
	opened := &[]string{}
	srv := &ProviderReadGRPCServer{
		TenantDBOpener: func(tenantID string) (*bun.DB, error) {
			*opened = append(*opened, tenantID)
			return bun.NewDB(sql.OpenDB(providerFakeDriver{}), pgdialect.New()), nil
		},
	}
	return srv, opened
}

// TestProviderPublicDevDefaultSlugTenant: empty wire tenant_id + a
// default-slug tenant context (db.WithTenantContext, as attached by
// NewTenantContextInterceptor) returns the projected profile, and the
// derived tenant UUID is what reaches the tenant DB opener.
func TestProviderPublicDevDefaultSlugTenant(t *testing.T) {
	srv, opened := newProviderTestServer()
	ctx := db.WithTenantContext(
		context.Background(),
		uuid.MustParse(providerFixtureTenant),
		false,
	)

	out, err := srv.GetPublicProviderProfile(ctx, &providerv1.GetPublicProviderProfileRequest{
		ProviderId: providerFixtureID,
		// TenantId intentionally empty.
	})

	require.NoError(t, err)
	require.Equal(t, providerFixtureID, out.ProviderId)
	require.Equal(t, providerFixtureName, out.DisplayName)
	require.Equal(t, int32(providerFixtureSlot), out.SlotDurationMinutes)
	require.Equal(t, []string{providerFixtureTenant}, *opened,
		"opener must receive the tenant UUID derived from the interceptor context")
}

// TestProviderPublicNoTenantFailsClosed: with no default slug (no context)
// and no wire tenant_id, the handler fails closed with INVALID_ARGUMENT
// before opening any tenant DB handle.
func TestProviderPublicNoTenantFailsClosed(t *testing.T) {
	srv, opened := newProviderTestServer()

	_, err := srv.GetPublicProviderProfile(
		context.Background(),
		&providerv1.GetPublicProviderProfileRequest{ProviderId: providerFixtureID},
	)

	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Empty(t, *opened, "no tenant DB handle may be opened without a tenant")
}

// TestProviderPublicPresentTenantUnchanged: an explicit wire tenant_id is
// authoritative and is forwarded unchanged, even when a different tenant
// is present in the context (the production subdomain path).
func TestProviderPublicPresentTenantUnchanged(t *testing.T) {
	srv, opened := newProviderTestServer()
	ctx := db.WithTenantContext(
		context.Background(),
		uuid.MustParse(providerOtherTenant),
		false,
	)

	_, err := srv.GetPublicProviderProfile(ctx, &providerv1.GetPublicProviderProfileRequest{
		ProviderId: providerFixtureID,
		TenantId:   providerFixtureTenant,
	})

	require.NoError(t, err)
	require.Equal(t, []string{providerFixtureTenant}, *opened,
		"explicit tenant_id must win over the context tenant")
}

// TestPublicProviderReadQueryUsesBunPlaceholders pins the TKT-155g live-502
// fix: both raw SELECTs must leave their value to bun's `?` formatter. With
// the old `$1` form the fake rejects the unbound parameter (as pgx does), so
// this case fails before either projection is returned.
func TestPublicProviderReadQueryUsesBunPlaceholders(t *testing.T) {
	srv, _ := newProviderTestServer()

	out, err := srv.GetPublicProviderProfile(
		context.Background(),
		&providerv1.GetPublicProviderProfileRequest{
			ProviderId: providerFixtureID,
			TenantId:   providerFixtureTenant,
		},
	)

	require.NoError(t, err)
	require.Equal(t, providerFixtureID, out.ProviderId)
	require.Equal(t, providerFixtureName, out.DisplayName,
		"provider SELECT must bind its id through bun's ? placeholder")
	require.Equal(t, int32(providerFixtureSlot), out.SlotDurationMinutes,
		"settings SELECT must bind its provider_id through bun's ? placeholder")
}
