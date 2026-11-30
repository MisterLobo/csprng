package availability

import (
	"testing"

	"github.com/csprng/core/internal/models"
)

func TestAvailabilityBlockValidationRejectsEndBeforeStart(t *testing.T) {
	err := ValidateBlock(Block{
		DayOfWeek:  1, StartLocal: "10:00", EndLocal: "09:00",
		Timezone: "UTC",
	}, 30)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestAvailabilityBlockValidationRejectsBadDayOrTimezone(t *testing.T) {
	if err := ValidateBlock(Block{DayOfWeek: 7, StartLocal: "09:00", EndLocal: "10:00", Timezone: "UTC"}, 30); err == nil {
		t.Fatal("bad day accepted")
	}
	if err := ValidateBlock(Block{DayOfWeek: 0, StartLocal: "09:00", EndLocal: "10:00", Timezone: "Not/AZone"}, 30); err == nil {
		t.Fatal("bad tz accepted")
	}
	// landed convention Monday=0 .. Sunday=6
	for _, d := range []int{0, 6} {
		if err := ValidateBlock(Block{DayOfWeek: d, StartLocal: "09:00", EndLocal: "10:00", Timezone: "UTC"}, 30); err != nil {
			t.Fatalf("valid day %d rejected: %v", d, err)
		}
	}
}

func TestAvailabilityBlockValidationRejectsSlotDurationNotDividingWindow(t *testing.T) {
	err := ValidateBlock(Block{
		DayOfWeek: 1, StartLocal: "09:00", EndLocal: "10:00",
		Timezone: "UTC",
	}, 45)
	if err == nil {
		t.Fatal("expected error")
	}
	// models shape
	mb := models.AvailabilityBlock{DayOfWeek: 1, StartLocal: "09:00", EndLocal: "10:00", Timezone: "UTC"}
	if err := ValidateAvailabilityBlock(mb, 45); err == nil {
		t.Fatal("expected error models")
	}
}