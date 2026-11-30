package availability

import (
	"testing"
)

func TestCrossTenantProfileAndAvailabilityWriteDenied(t *testing.T) {
	if err := CheckWriteScope("tenant-a", "tenant-b"); err == nil {
		t.Fatal("expected denial")
	}
	if err := CheckWriteScope("tenant-a", "tenant-a"); err != nil {
		t.Fatalf("same tenant denied: %v", err)
	}
}