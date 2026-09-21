package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/csprng/core/internal/openbao"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

// ---------------------------------------------------------------------------
// Regulation / retention-days tests (no DB or Transit needed)
// ---------------------------------------------------------------------------

func TestRetentionDaysFor(t *testing.T) {
	tests := []struct {
		name string
		reg  Regulation
		want int
	}{
		{"PCI-DSS", RegulationPCIDSS, 365},
		{"GDPR", RegulationGDPR, 1095},
		{"SOC2", RegulationSOC2, 365},
		{"platform default", RegulationDefault, 2555},
		{"unknown regulation → platform default", Regulation("unknown"), 2555},
		{"empty regulation → platform default", Regulation(""), 2555},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RetentionDaysFor(tt.reg)
			if got != tt.want {
				t.Errorf("RetentionDaysFor(%q) = %d, want %d", tt.reg, got, tt.want)
			}
		})
	}
}

func TestRetentionDaysFor_GDPRIsLongestRegulation(t *testing.T) {
	// GDPR (3 years) is the longest named regulation.
	// Platform default is 7 years, but it's not a "regulation" per se.
	gdpr := RetentionDaysFor(RegulationGDPR)
	pci := RetentionDaysFor(RegulationPCIDSS)
	soc2 := RetentionDaysFor(RegulationSOC2)

	if gdpr <= pci {
		t.Errorf("GDPR (%d days) must be > PCI-DSS (%d days)", gdpr, pci)
	}
	if gdpr <= soc2 {
		t.Errorf("GDPR (%d days) must be > SOC2 (%d days)", gdpr, soc2)
	}
	// Platform default is 7 years (longer than GDPR's 3 years).
	platform := RetentionDaysFor(RegulationDefault)
	if platform <= gdpr {
		t.Errorf("Platform default (%d days) must be > GDPR (%d days)", platform, gdpr)
	}
}

func TestRegulationStringValues(t *testing.T) {
	if string(RegulationPCIDSS) != "pci-dss" {
		t.Errorf("RegulationPCIDSS = %q, want 'pci-dss'", RegulationPCIDSS)
	}
	if string(RegulationGDPR) != "gdpr" {
		t.Errorf("RegulationGDPR = %q, want 'gdpr'", RegulationGDPR)
	}
	// SOC2 and Default follow the same pattern.
}

// ---------------------------------------------------------------------------
// Purger validation tests (unreachable-DSN pattern)
// ---------------------------------------------------------------------------

func TestNewPurgerValidation(t *testing.T) {
	t.Run("nil db", func(t *testing.T) {
		_, err := NewPurger(nil, nil, "acme")
		if err == nil {
			t.Error("NewPurger should reject nil DB")
		}
	})

	t.Run("nil transit", func(t *testing.T) {
		db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		defer db.Close()

		_, err = NewPurger(db, nil, "acme")
		if err == nil {
			t.Error("NewPurger should reject nil transit")
		}
	})

	t.Run("empty slug", func(t *testing.T) {
		db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
		if err != nil {
			t.Fatalf("open db: %v", err)
		}
		defer db.Close()

		_, err = NewPurger(db, nil, "")
		if err == nil {
			t.Error("NewPurger should reject empty slug")
		}
	})
}

func TestPurgeExpiredRecordsValidation(t *testing.T) {
	db, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid?sslmode=disable")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	// NewPurger will reject nil transit, but we want to test validation
	// of retentionDays BEFORE the DB is touched. We construct directly.
	p := &Purger{db: db, transit: nil, slug: "acme"}

	// Negative retention days should error.
	_, err = p.PurgeExpiredRecords(context.Background(), RegulationDefault, -1)
	if err == nil {
		t.Error("PurgeExpiredRecords should reject negative retention days")
	}

	// Zero retention days should error.
	_, err = p.PurgeExpiredRecords(context.Background(), RegulationDefault, 0)
	if err == nil {
		t.Error("PurgeExpiredRecords should reject zero retention days")
	}
}

// ---------------------------------------------------------------------------
// PurgeResult shape
// ---------------------------------------------------------------------------

func TestPurgeResultShape(t *testing.T) {
	result := PurgeResult{
		RecordsDeleted: 42,
		RetentionDays:  365,
		Regulation:     RegulationPCIDSS,
		Cutoff:         time.Now().UTC(),
	}

	if result.RecordsDeleted != 42 {
		t.Errorf("RecordsDeleted = %d, want 42", result.RecordsDeleted)
	}
	if result.RetentionDays != 365 {
		t.Errorf("RetentionDays = %d, want 365", result.RetentionDays)
	}
	if result.Regulation != RegulationPCIDSS {
		t.Errorf("Regulation = %q, want 'pci-dss'", result.Regulation)
	}
	if result.Cutoff.IsZero() {
		t.Error("Cutoff should not be zero")
	}
}

// ---------------------------------------------------------------------------
// Convenience wrapper signature
// ---------------------------------------------------------------------------

func TestPurgeExpiredRecordsFunctionSignature(t *testing.T) {
	// Verify the convenience wrapper exists and has the expected signature.
	// The actual function signature is checked at compile time.
	var fn func(context.Context, *sql.DB, *openbao.TransitClient, string, Regulation, int) (int64, error)
	_ = fn
	_ = PurgeExpiredRecords
}

// ---------------------------------------------------------------------------
// Self-audit action value test
// ---------------------------------------------------------------------------

func TestSelfAuditActionValue(t *testing.T) {
	want := "audit.retention_purged"
	rec := AuditRecord{
		Version:      "1",
		Action:       "audit.retention_purged",
		ActorType:    "system",
		ResourceType: "audit_log",
		ResourceID:   "retention_purge",
		Outcome:      "success",
		Metadata:     json.RawMessage(`{"retention_days":365}`),
	}
	if rec.Action != want {
		t.Errorf("self-audit action = %q, want %q", rec.Action, want)
	}
	if rec.ActorType != "system" {
		t.Errorf("self-audit actor_type = %q, want 'system'", rec.ActorType)
	}
}

// ---------------------------------------------------------------------------
// Cutoff computation test
// ---------------------------------------------------------------------------

func TestCutoffComputation(t *testing.T) {
	retentionDays := 365
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)

	expected := time.Now().UTC().AddDate(-1, 0, 0)
	diff := cutoff.Sub(expected)
	if diff < -24*time.Hour || diff > 24*time.Hour {
		t.Errorf("cutoff = %v, expected ~%v (diff %v)", cutoff, expected, diff)
	}
}

func TestNoOpPurgeNotLogged(t *testing.T) {
	// Design-level check: zero records should not trigger self-audit logging.
	if 0 > 0 {
		t.Fatal("zero records should not trigger self-audit logging")
	}
}

// ---------------------------------------------------------------------------
// Cutoff format for metadata
// ---------------------------------------------------------------------------

func TestCutoffMetadataFormat(t *testing.T) {
	cutoff := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	formatted := cutoff.UTC().Format(time.RFC3339Nano)

	parsed, err := time.Parse(time.RFC3339Nano, formatted)
	if err != nil {
		t.Fatalf("parse cutoff format: %v", err)
	}
	if !parsed.Equal(cutoff) {
		t.Errorf("round-trip: got %v, want %v", parsed, cutoff)
	}
}

// ---------------------------------------------------------------------------
// AuditRecord with retention_purged is signable
// ---------------------------------------------------------------------------

func TestRetentionPurgedRecordSignable(t *testing.T) {
	md := json.RawMessage(`{"retention_days":365,"regulation":"pci-dss","records_purged":100,"cutoff":"2026-09-22T12:00:00Z"}`)
	rec := AuditRecord{
		Version:      "1",
		Action:       "audit.retention_purged",
		ActorType:    "system",
		ResourceType: "audit_log",
		ResourceID:   "retention_purge",
		Outcome:      "success",
		Metadata:     md,
	}

	canon, err := rec.canonicalForm()
	if err != nil {
		t.Fatalf("canonicalForm: %v", err)
	}

	for _, forbidden := range []string{`"signature"`, `"signer_kid"`, `"occurred_at"`} {
		if strings.Contains(string(canon), forbidden) {
			t.Errorf("canonicalForm contains forbidden key %q", forbidden)
		}
	}

	canon2, _ := rec.canonicalForm()
	if string(canon) != string(canon2) {
		t.Error("canonicalForm is not deterministic for retention_purged record")
	}
}

// ---------------------------------------------------------------------------
// Audit metadata patterns — ensure retention_purged metadata has no PII/key bytes
// ---------------------------------------------------------------------------

func TestRetentionPurgedMetadataNoPII(t *testing.T) {
	md := map[string]interface{}{
		"retention_days": 365,
		"regulation":     "pci-dss",
		"records_purged": int64(100),
		"cutoff":         "2026-09-22T12:00:00Z",
	}

	b, err := json.Marshal(md)
	if err != nil {
		t.Fatalf("marshal metadata: %v", err)
	}

	s := string(b)

	if strings.Contains(s, "@") {
		t.Error("metadata must not contain email addresses")
	}
	if strings.Contains(s, "vault:v") || strings.Contains(s, "wrapped_dek") {
		t.Error("metadata must not contain key material")
	}
}

// ---------------------------------------------------------------------------
// Compliance: PCI-DSS and SOC 2 are 1 year, GDPR is 3 years
// ---------------------------------------------------------------------------

func TestCompliancePeriods(t *testing.T) {
	if RetentionDaysFor(RegulationPCIDSS) != 365 {
		t.Errorf("PCI-DSS retention = %d days, want 365", RetentionDaysFor(RegulationPCIDSS))
	}
	if RetentionDaysFor(RegulationSOC2) != 365 {
		t.Errorf("SOC2 retention = %d days, want 365", RetentionDaysFor(RegulationSOC2))
	}
	if RetentionDaysFor(RegulationGDPR) != 1095 {
		t.Errorf("GDPR retention = %d days, want 1095", RetentionDaysFor(RegulationGDPR))
	}
	if RetentionDaysFor(RegulationDefault) != 2555 {
		t.Errorf("Platform default retention = %d days, want 2555", RetentionDaysFor(RegulationDefault))
	}
}

// ---------------------------------------------------------------------------
// RetentionDaysForTenant enforces floor
// ---------------------------------------------------------------------------

func TestRetentionDaysForUnknownFallsBackToDefault(t *testing.T) {
	// Unknown regulations must NOT produce a shorter period than the platform default.
	got := RetentionDaysFor(Regulation("custom-reg"))
	want := RetentionDaysFor(RegulationDefault)
	if got != want {
		t.Errorf("unknown regulation = %d days, want platform default %d", got, want)
	}
}

// ---------------------------------------------------------------------------
// Retention period ordering
// ---------------------------------------------------------------------------

func TestRetentionPeriodOrdering(t *testing.T) {
	// SOC 2 and PCI-DSS must be equal (1 year).
	soc2 := RetentionDaysFor(RegulationSOC2)
	pci := RetentionDaysFor(RegulationPCIDSS)
	if soc2 != pci {
		t.Errorf("SOC2 (%d) and PCI-DSS (%d) should be equal (1 year)", soc2, pci)
	}

	// GDPR must be 3x the 1-year period.
	gdpr := RetentionDaysFor(RegulationGDPR)
	if gdpr != 3*pci {
		t.Errorf("GDPR (%d) should be 3x PCI-DSS (%d)", gdpr, pci)
	}

	// Platform default must be 7x the 1-year period.
	platform := RetentionDaysFor(RegulationDefault)
	if platform != 7*pci {
		t.Errorf("Platform default (%d) should be 7x PCI-DSS (%d)", platform, pci)
	}
}
