package graph

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
)

// QueryPriorBookings returns the count of prior bookings between a consumer and provider.
// This is the first openCypher query pattern from the ticket.
func QueryPriorBookings(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: $1, tenant_id: $2})
			      -[:BOOKED {tenant_id: $2}]-> (b:Booking {tenant_id: $2})
			      <-[:PROVIDED {tenant_id: $2}]- (p:Provider {provider_id: $3, tenant_id: $2})
			RETURN count(b) AS prior_bookings
		$$) as (prior_bookings agtype)
	`, graphName)

	var result int
	err := db.QueryRowContext(ctx, query, consumerID, tenantID, providerID).Scan(&result)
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
// Rating aggregate (TKT-106d build correction): `rating` lives on the
// ATTENDED EDGE (schema.go EdgeAttended properties), while the Session
// vertex carries only session_id, tenant_id, ended_at — so the average
// aggregates the bound edge variable, never a vertex property.
func QuerySessionStats(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string) (*SessionStats, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: $1, tenant_id: $2})
			      -[a:ATTENDED {tenant_id: $2}]-> (s:Session {tenant_id: $2})
			      <-[:HOSTED {tenant_id: $2}]- (p:Provider {provider_id: $3, tenant_id: $2})
			RETURN max(s.ended_at) AS last_session, avg(a.rating) AS avg_rating
		$$) as (last_session agtype, avg_rating agtype)
	`, graphName)

	var lastSession string
	var avgRating float64
	err := db.QueryRowContext(ctx, query, consumerID, tenantID, providerID).Scan(&lastSession, &avgRating)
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
// Org columns (TKT-106d build correction): Org carries only org_id and
// tenant_id (schema.go VertexLabels) — there is no name property — so
// preference matching resolves against o.org_id. The list-comprehension
// re-binds its own scope, so its vertices and edge carry the same
// tenant_id predicates as every other read.
func QueryPreferenceMatches(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string) ([]string, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: $1, tenant_id: $2})
			      -[:HAS_PREFERENCE {tenant_id: $2}]-> (pref:Preference {tenant_id: $2})
			MATCH (p:Provider {provider_id: $3, tenant_id: $2})
			      -[:BELONGS_TO {tenant_id: $2}]-> (org:Org {tenant_id: $2})
			WHERE pref.category = 'language' AND pref.value IN [(p2:Provider {provider_id: $3, tenant_id: $2})-[:BELONGS_TO {tenant_id: $2}]->(o:Org {tenant_id: $2}) | o.org_id]
			RETURN collect(pref.value) AS matched_preferences
		$$) as (matched_preferences agtype)
	`, graphName)

	var result []string
	err := db.QueryRowContext(ctx, query, consumerID, tenantID, providerID).Scan(&result)
	if err != nil {
		return nil, fmt.Errorf("query preference matches: %w", err)
	}

	return result, nil
}

// QueryOrgOverlap returns the count of shared org memberships between a consumer and provider.
// This is the fourth openCypher query pattern from the ticket.
func QueryOrgOverlap(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: $1, tenant_id: $2})
			      -[:MEMBER_OF {tenant_id: $2}]-> (org:Org {tenant_id: $2})
			      <-[:BELONGS_TO {tenant_id: $2}]- (p:Provider {provider_id: $3, tenant_id: $2})
			RETURN count(org) AS org_overlap
		$$) as (org_overlap agtype)
	`, graphName)

	var result int
	err := db.QueryRowContext(ctx, query, consumerID, tenantID, providerID).Scan(&result)
	if err != nil {
		return 0, fmt.Errorf("query org overlap: %w", err)
	}

	return result, nil
}

// QueryFlagCount returns the number of flags between a consumer and provider.
// This is the fifth openCypher query pattern from the ticket (safety check).
func QueryFlagCount(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string) (int, error) {
	graphName := GraphName(tenantID)

	query := fmt.Sprintf(`
		SELECT * FROM cypher('%s', $$
			MATCH (c:Consumer {consumer_id: $1, tenant_id: $2})
			      -[:FLAGGED {tenant_id: $2}]-> (p:Provider {provider_id: $3, tenant_id: $2})
			RETURN count(p) AS flag_count
		$$) as (flag_count agtype)
	`, graphName)

	var result int
	err := db.QueryRowContext(ctx, query, consumerID, tenantID, providerID).Scan(&result)
	if err != nil {
		return 0, fmt.Errorf("query flag count: %w", err)
	}

	return result, nil
}
