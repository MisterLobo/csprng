package models

import "testing"

// TestPublicModelsIncludesIdempotency is a structural guard: the
// idempotency-record model must show up in PublicModels() so
// AutoMigrate against the public default schema covers it in the
// same AutoMigrate call. If a future change to PublicModels()
// accidentally drops it, this test fails loudly (TKT-176; the
// TKT-084 model landed without registration, so AutoMigrate-managed
// DBs never created public.idempotency_records).
func TestPublicModelsIncludesIdempotency(t *testing.T) {
	publicSet := make(map[string]bool)
	for _, m := range PublicModels() {
		publicSet[typeNameOf(m)] = true
	}
	if !publicSet["IdempotencyRecordBun"] {
		t.Errorf("PublicModels() missing %q — AutoMigrate would skip the table", "IdempotencyRecordBun")
	}
}
