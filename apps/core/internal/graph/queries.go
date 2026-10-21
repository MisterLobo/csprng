package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/uptrace/bun"
)

// cypherLit quotes a Go string as a Cypher string literal, matching the
// escaping used by the product formatValue helper for strings. Values are
// inlined directly into the Cypher query string because bun cannot
// interpolate placeholders inside PostgreSQL dollar-quoted strings ($$ ... $$):
// bun converts `?` to `$N`, but `$N` inside a dollar-quoted string is a
// literal character, not a bind parameter.
func cypherLit(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "\\'") + "'"
}

// QueryPriorBookings returns the count of prior bookings between a consumer and provider.
// This is the first openCypher query pattern from the ticket.
//
// tenantSlug is the tenant ROW's slug (TKT-291) — never the tenant's
// UUID. It names the per-tenant AGE graph AND is the value every
// tenant_id predicate below carries, because that is the value the
// projection stamps (cmd/sync writes tenant_id: <slug>). A predicate
// carrying a different value than the stamp is a silent zero-match.
func QueryPriorBookings(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantSlug)

	// Inline values as Cypher literals — no SQL parameters cross the driver.
	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[:BOOKED {tenant_id: %s}]-> (b:Booking {tenant_id: %s})
			      <-[:PROVIDED {tenant_id: %s}]- (p:Provider {provider_id: %s, tenant_id: %s})
			RETURN count(b) AS prior_bookings
		$$) as (prior_bookings agtype)
	`, graphName,
		cypherLit(consumerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(providerID), cypherLit(tenantSlug))

	var result int
	err := db.QueryRowContext(ctx, query).Scan(&result)
	if err != nil {
		return 0, fmt.Errorf("query prior bookings: %w", err)
	}

	return result, nil
}

// SessionStats holds the result of the session recency + average rating query.
type SessionStats struct {
	LastSession string
	AvgRating   float64
}

// QuerySessionStats returns the last session date and average rating for a consumer-provider pair.
// This is the second openCypher query pattern from the ticket.
//
// tenantSlug is the tenant ROW's slug (TKT-291), never its UUID — see
// QueryPriorBookings for why the predicate value must equal the
// projection's stamp.
//
// Rating aggregate (TKT-106d build correction): `rating` lives on the
// ATTENDED EDGE (schema.go EdgeAttended properties), while the Session
// vertex carries only session_id, tenant_id, ended_at — so the average
// aggregates the bound edge variable, never a vertex property.
func QuerySessionStats(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (*SessionStats, error) {
	graphName := GraphName(tenantSlug)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[a:ATTENDED {tenant_id: %s}]-> (s:Session {tenant_id: %s})
			      <-[:HOSTED {tenant_id: %s}]- (p:Provider {provider_id: %s, tenant_id: %s})
			RETURN max(s.ended_at) AS last_session, avg(a.rating) AS avg_rating
		$$) as (last_session agtype, avg_rating agtype)
	`, graphName,
		cypherLit(consumerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(providerID), cypherLit(tenantSlug))

	var lastSession string
	var avgRating float64
	err := db.QueryRowContext(ctx, query).Scan(&lastSession, &avgRating)
	if err != nil {
		return nil, fmt.Errorf("query session stats: %w", err)
	}

	return &SessionStats{
		LastSession: lastSession,
		AvgRating:   avgRating,
	}, nil
}

// QueryPreferenceMatches returns the list of matched preferences between a consumer and provider.
// This is the third openCypher query pattern from the ticket.
//
// tenantSlug is the tenant ROW's slug (TKT-291), never its UUID — see
// QueryPriorBookings for why the predicate value must equal the
// projection's stamp.
//
// Org columns (TKT-106d build correction): Org carries only org_id and
// tenant_id (schema.go VertexLabels) — there is no name property — so
// preference matching resolves against o.org_id. The list-comprehension
// re-binds its own scope, so its vertices and edge carry the same
// tenant_id predicates as every other read.
func QueryPreferenceMatches(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) ([]string, error) {
	graphName := GraphName(tenantSlug)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[:HAS_PREFERENCE {tenant_id: %s}]-> (pref:Preference {tenant_id: %s})
			MATCH (p:Provider {provider_id: %s, tenant_id: %s})
			      -[:BELONGS_TO {tenant_id: %s}]-> (org:Org {tenant_id: %s})
			WHERE pref.category = 'language' AND pref.value IN [(p2:Provider {provider_id: %s, tenant_id: %s})-[:BELONGS_TO {tenant_id: %s}]->(o:Org {tenant_id: %s}) | o.org_id]
			RETURN collect(pref.value) AS matched_preferences
		$$) as (matched_preferences agtype)
	`, graphName,
		cypherLit(consumerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug),
		cypherLit(providerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug),
		cypherLit(providerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug))

	var result []string
	err := db.QueryRowContext(ctx, query).Scan(&result)
	if err != nil {
		return nil, fmt.Errorf("query preference matches: %w", err)
	}

	return result, nil
}

// QueryOrgOverlap returns the count of shared org memberships between a consumer and provider.
// This is the fourth openCypher query pattern from the ticket.
//
// tenantSlug is the tenant ROW's slug (TKT-291), never its UUID — see
// QueryPriorBookings for why the predicate value must equal the
// projection's stamp.
func QueryOrgOverlap(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantSlug)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[:MEMBER_OF {tenant_id: %s}]-> (org:Org {tenant_id: %s})
			      <-[:BELONGS_TO {tenant_id: %s}]- (p:Provider {provider_id: %s, tenant_id: %s})
			RETURN count(org) AS org_overlap
		$$) as (org_overlap agtype)
	`, graphName,
		cypherLit(consumerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(providerID), cypherLit(tenantSlug))

	var result int
	err := db.QueryRowContext(ctx, query).Scan(&result)
	if err != nil {
		return 0, fmt.Errorf("query org overlap: %w", err)
	}

	return result, nil
}

// QueryFlagCount returns the number of flags between a consumer and provider.
// This is the fifth openCypher query pattern from the ticket (safety check).
//
// tenantSlug is the tenant ROW's slug (TKT-291), never its UUID — see
// QueryPriorBookings for why the predicate value must equal the
// projection's stamp.
func QueryFlagCount(ctx context.Context, db *bun.DB, tenantSlug, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantSlug)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: %s, tenant_id: %s})
			      -[:FLAGGED {tenant_id: %s}]-> (p:Provider {provider_id: %s, tenant_id: %s})
			RETURN count(p) AS flag_count
		$$) as (flag_count agtype)
	`, graphName,
		cypherLit(consumerID), cypherLit(tenantSlug),
		cypherLit(tenantSlug), cypherLit(providerID), cypherLit(tenantSlug))

	var result int
	err := db.QueryRowContext(ctx, query).Scan(&result)
	if err != nil {
		return 0, fmt.Errorf("query flag count: %w", err)
	}

	return result, nil
}
