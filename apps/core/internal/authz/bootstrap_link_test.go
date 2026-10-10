package authz

// TKT-125n: subject-to-userID linkage store guards.
//
// The write path runs once per founder seed and the read path once per
// caller-identity call; both are venue-exercised end to end by the
// server-package identity tests (TestReadCallerIdentityLiveVenue /
// TestReadCallerIdentityDenied). This file pins the boundary shapes
// that need no database: misuse is infra-shaped, a blank subject is a
// miss, and the SQL itself carries the store contract (idempotent
// insert, single-column read, no tenancy predicate, no stored
// correlator).

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// TestWriteBootstrapSubjectLinkGuards pins the writer's closed-failure
// shape: misuse (no handle, no subject, no user id) is infra-shaped
// (ErrTenancyUnavailable) — never a silent success, and never a shape
// a caller could read as "linked".
func TestWriteBootstrapSubjectLinkGuards(t *testing.T) {
	ctx := context.Background()

	require.ErrorIs(t,
		WriteBootstrapSubjectLink(ctx, nil, "sub", uuid.New()),
		ErrTenancyUnavailable,
		"a nil tenant handle must fail loud, not deny and not no-op")
	require.ErrorIs(t,
		WriteBootstrapSubjectLink(ctx, &bun.DB{}, "   ", uuid.New()),
		ErrTenancyUnavailable,
		"a blank subject is caller misuse, never a row")
	require.ErrorIs(t,
		WriteBootstrapSubjectLink(ctx, &bun.DB{}, "sub", uuid.Nil),
		ErrTenancyUnavailable,
		"a nil user id is caller misuse, never a row")
}

// TestReadBootstrapSubjectLinkGuards pins the reader's boundary: a
// blank subject is a miss (ErrTenantIdentityNotFound — the handler
// maps it onto the generic denial), while a missing handle is
// infra-shaped (ErrTenancyUnavailable): a read that could not run
// must fail loud, never read as "not linked".
func TestReadBootstrapSubjectLinkGuards(t *testing.T) {
	ctx := context.Background()

	_, err := ReadBootstrapSubjectLink(ctx, nil, "sub")
	require.ErrorIs(t, err, ErrTenancyUnavailable)

	_, err = ReadBootstrapSubjectLink(ctx, &bun.DB{}, "  ")
	require.ErrorIs(t, err, ErrTenantIdentityNotFound)
}

// TestBootstrapSubjectLinkSQLShape pins the store contract the venue
// tests exercise: the write converges on the subject key (a re-run
// seed is a no-op, never a rebind), the read selects exactly the user
// id for one subject, and no statement carries a tenancy predicate
// (the tenant search_path IS the namespace), a stored correlator
// (email/anchor/tag), or an unbounded projection.
func TestBootstrapSubjectLinkSQLShape(t *testing.T) {
	require.Contains(t, insertBootstrapSubjectLinkSQL,
		"ON CONFLICT (subject) DO NOTHING",
		"a re-run seed for the same subject must converge, never error")
	require.Contains(t, insertBootstrapSubjectLinkSQL,
		"bootstrap_subject_links")

	read := strings.ToLower(selectBootstrapSubjectLinkSQL)
	require.Contains(t, read, "select user_id")
	require.Contains(t, read, "where subject = ?")
	for _, forbidden := range []string{
		"tenant_id", // the schema is the boundary — no tenant predicate
		"email",     // a stored email would be a cross-tenant correlator
		"anchor",
		"tag",
		"select *",
	} {
		require.NotContains(t, read, forbidden,
			"the linkage read must carry no %s", forbidden)
	}
}

// TestReadBootstrapSubjectLinkMissIsNotInfra keeps the two error
// classes disjoint: a lookup miss (sql.ErrNoRows translated to
// ErrTenantIdentityNotFound) must never be wrapped as
// ErrTenancyUnavailable, or the handler's branch would turn every
// unlinked subject into a 503 instead of the generic denial.
func TestReadBootstrapSubjectLinkMissIsNotInfra(t *testing.T) {
	require.False(t, errors.Is(ErrTenantIdentityNotFound, ErrTenancyUnavailable))
	require.False(t, errors.Is(ErrTenancyUnavailable, ErrTenantIdentityNotFound))
}
