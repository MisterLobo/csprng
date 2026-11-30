package availability

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// GenerateSlots derives the query-time slot view from the bounded block
// and override inputs. It does not cache, persist, or expose stable slot
// IDs. The algorithm follows ADR-007 §1.2 while keeping dates in the
// provider/calendar timezone and using half-open windows.
func GenerateSlots(schedule Schedule, start, end time.Time) ([]Slot, error) {
	if schedule.Provider.ID == "" {
		return nil, fmt.Errorf("availability: provider id is required")
	}
	if schedule.Provider.Timezone == "" {
		schedule.Provider.Timezone = "UTC"
	}
	providerLoc, err := loadLocation(schedule.Provider.Timezone)
	if err != nil {
		return nil, fmt.Errorf("availability: provider timezone: %w", err)
	}
	duration := schedule.Provider.SlotDurationMinutes
	if duration <= 0 {
		duration = 60
	}
	if duration > 480 {
		return nil, fmt.Errorf("availability: slot duration exceeds 480 minutes")
	}

	startDay := calendarDateUTC(start)
	endDay := calendarDateUTC(end)
	if !endDay.After(startDay) {
		return []Slot{}, nil
	}

	byDate := make(map[string][]Override)
	for _, override := range schedule.Overrides {
		for date := override.StartDate; date <= override.EndDate; {
			byDate[date] = append(byDate[date], override)
			next := nextDateString(date)
			if next == date {
				break
			}
			date = next
		}
	}

	generated := make(map[string]Slot)
	for date := startDay.Format("2006-01-02"); date < endDay.Format("2006-01-02"); date = nextDateString(date) {
		overrides := byDate[date]
		blocked := false
		extras := make([]Override, 0, len(overrides))
		for _, override := range overrides {
			if override.IsBlocking {
				blocked = true
				break
			}
			extras = append(extras, override)
		}
		if blocked {
			continue
		}

		dateTime, parseErr := time.ParseInLocation("2006-01-02", date, providerLoc)
		if parseErr != nil {
			return nil, fmt.Errorf("availability: parse schedule date: %w", parseErr)
		}
		weekday := (int(dateTime.Weekday()) + 6) % 7 // model: Monday=0
		for _, block := range schedule.Blocks {
			if !block.IsActive || block.DayOfWeek != weekday {
				continue
			}
			blockLoc := providerLoc
			if block.Timezone != "" {
				blockLoc, err = loadLocation(block.Timezone)
				if err != nil {
					return nil, fmt.Errorf("availability: block timezone: %w", err)
				}
			}
			startAt, endAt, err := localWindow(date, block.StartLocal, block.EndLocal, blockLoc)
			if err != nil {
				return nil, fmt.Errorf("availability: block %q: %w", block.Name, err)
			}
			addGeneratedSlots(generated, schedule.Provider.ID, startAt, endAt,
				time.Duration(duration)*time.Minute, time.Duration(block.BufferMinutes)*time.Minute,
				block.Name, false, nil)
		}

		for _, override := range extras {
			overrideLoc := providerLoc
			if override.Timezone != "" {
				overrideLoc, err = loadLocation(override.Timezone)
				if err != nil {
					return nil, fmt.Errorf("availability: override timezone: %w", err)
				}
			}
			var startAt, endAt time.Time
			if override.StartLocal == nil && override.EndLocal == nil {
				startAt = time.Date(dateTime.Year(), dateTime.Month(), dateTime.Day(), 0, 0, 0, 0, overrideLoc)
				endAt = startAt.AddDate(0, 0, 1)
			} else {
				startAt, endAt, err = localWindowWithOptional(date, override.StartLocal, override.EndLocal, overrideLoc)
				if err != nil {
					return nil, fmt.Errorf("availability: override %s: %w", override.ID, err)
				}
			}
			addGeneratedSlots(generated, schedule.Provider.ID, startAt, endAt,
				time.Duration(duration)*time.Minute, 0, "", false, override.Reason)
		}
	}

	slots := make([]Slot, 0, len(generated))
	for _, slot := range generated {
		slot.Status = "bookable"
		slot.Bookable = true
		for _, booking := range schedule.Bookings {
			if bookingInactive(booking.Status) {
				continue
			}
			if booking.ProviderID != "" && booking.ProviderID != slot.ProviderID {
				continue
			}
			if slot.Start.Before(booking.End) && booking.Start.Before(slot.End) {
				slot.Bookable = false
				slot.Status = booking.Status
				if slot.Status == "" {
					slot.Status = "booked"
				}
				slot.HoldID = booking.HoldID
				break
			}
		}
		if slot.Start.Before(start) {
			continue
		}
		if !slot.Start.Before(end) {
			// The query window is half-open: a slot beginning at the
			// exclusive end is not served. A slot may legitimately end
			// after the boundary when it straddles midnight.
			continue
		}
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool {
		if slots[i].Start.Equal(slots[j].Start) {
			return slots[i].End.Before(slots[j].End)
		}
		return slots[i].Start.Before(slots[j].Start)
	})
	return slots, nil
}

func addGeneratedSlots(out map[string]Slot, providerID string, start, end time.Time, duration, buffer time.Duration, name string, blocking bool, reason *string) {
	if !end.After(start) || duration <= 0 {
		return
	}
	cursor := start
	for cursor.Add(duration).Before(end) || cursor.Add(duration).Equal(end) {
		slotEnd := cursor.Add(duration)
		key := cursor.UTC().Format(time.RFC3339Nano)
		if _, exists := out[key]; !exists {
			out[key] = Slot{
				ProviderID: providerID,
				Start:      cursor,
				End:        slotEnd,
				Name:       name,
				IsBlocking: blocking,
				Reason:     cloneStringPtr(reason),
			}
		}
		cursor = slotEnd.Add(buffer)
	}
}

func localWindow(date, startLocal, endLocal string, loc *time.Location) (time.Time, time.Time, error) {
	startAt, err := parseLocalClock(date, startLocal, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	endAt, err := parseLocalClock(date, endLocal, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return startAt, endAt, nil
}

func localWindowWithOptional(date string, startLocal, endLocal *string, loc *time.Location) (time.Time, time.Time, error) {
	if startLocal == nil || endLocal == nil {
		startAt, err := time.ParseInLocation("2006-01-02", date, loc)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return startAt, startAt.AddDate(0, 0, 1), nil
	}
	return localWindow(date, *startLocal, *endLocal, loc)
}

func parseLocalClock(date, value string, loc *time.Location) (time.Time, error) {
	dateTime, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return time.Time{}, err
	}
	clock := strings.TrimSpace(value)
	if len(clock) == 5 {
		clock += ":00"
	}
	if len(clock) != 8 || clock[2] != ':' || clock[5] != ':' {
		return time.Time{}, fmt.Errorf("invalid local time %q", value)
	}
	hour, err := strconv.Atoi(clock[:2])
	if err != nil || hour < 0 || hour > 23 {
		return time.Time{}, fmt.Errorf("invalid local time %q", value)
	}
	minute, err := strconv.Atoi(clock[3:5])
	if err != nil || minute < 0 || minute > 59 {
		return time.Time{}, fmt.Errorf("invalid local time %q", value)
	}
	second, err := strconv.Atoi(clock[6:])
	if err != nil || second < 0 || second > 59 {
		return time.Time{}, fmt.Errorf("invalid local time %q", value)
	}
	return time.Date(dateTime.Year(), dateTime.Month(), dateTime.Day(), hour, minute, second, 0, loc), nil
}

func nextDateString(date string) string {
	parsed, err := time.ParseInLocation("2006-01-02", date, time.UTC)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, 1).Format("2006-01-02")
}

// BookingMarkerInactive reports whether a booking marker row's status
// belongs to the inactive classes (cancelled, expired, released, …) that
// do NOT hold a slot. It is the exported delegate of this package's
// single status classifier (bookingInactive): a consumer outside this
// package — the production slot checker in the wiring layer per ADR-039
// D20 — must read the SAME status list instead of carrying a copy that
// would drift from the query view. TKT-302.
func BookingMarkerInactive(status string) bool {
	return bookingInactive(status)
}

func bookingInactive(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "cancelled", "canceled", "expired", "released", "rejected", "no-show", "no_show":
		return true
	default:
		return false
	}
}

func cloneStringPtr(value *string) *string {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}
