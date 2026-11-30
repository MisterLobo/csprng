package policy

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// --- AC8 ---

func TestPredicateClauseShape(t *testing.T) {
	if !strings.Contains(PredicateClause, "verification_status = 'verified'") {
		t.Fatalf("clause must name verification_status: %q", PredicateClause)
	}
	if strings.Contains(PredicateClause, "tenant_id") {
		t.Fatalf("clause must contain no tenant_id term: %q", PredicateClause)
	}
	if strings.Contains(strings.ToLower(PredicateClause), "join") {
		t.Fatalf("clause must join nothing: %q", PredicateClause)
	}
	if strings.Contains(PredicateClause, "$") {
		t.Fatalf("clause must bind no argument: %q", PredicateClause)
	}
}

func TestReadPathsHoldATenantHandleBeforeTheClauseIsEvaluated(t *testing.T) {
	tenant := uuid.New()
	foreign := uuid.New()
	handle := TenantHandle{TenantID: tenant}
	if err := RequireTenantHandle(handle, tenant); err != nil {
		t.Fatalf("caller's own handle must be accepted: %v", err)
	}
	if err := RequireTenantHandle(handle, foreign); err == nil {
		t.Fatal("a handle whose tenancy is not the caller's must be refused, not read")
	}
}
