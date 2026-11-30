package availability

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
)

const maxOpaqueIDLen = 256

var allowedQueryKeys = map[string]struct{}{
	"provider_id": {},
	"start_date":  {},
	"end_date":    {},
	"cursor":      {},
	"page_size":   {},
}

// ParseQueryInput enforces the exact GET query allowlist before any
// provider lookup or counter increment. It preserves duplicate/case/
// percent-encoded key probes instead of collapsing them through a map.
func ParseQueryInput(rawQuery string, body []byte) (QueryRequest, *APIError) {
	if len(body) != 0 {
		return QueryRequest{}, newAPIError(422, "UNKNOWN_PARAM", "GET request body is not allowed")
	}

	values := make(map[string]string)
	if rawQuery != "" {
		for _, segment := range strings.Split(rawQuery, "&") {
			if segment == "" {
				return QueryRequest{}, unknownParam("empty query segment")
			}
			rawKey, rawValue, _ := strings.Cut(segment, "=")
			// A percent escape in a key is rejected even when it decodes
			// to an allowlisted name. This prevents a second spelling of
			// cursor/provider_id from bypassing the exact-key contract.
			if strings.Contains(rawKey, "%") {
				return QueryRequest{}, unknownParam("percent-encoded query key")
			}
			key, err := url.QueryUnescape(rawKey)
			if err != nil || key == "" {
				return QueryRequest{}, unknownParam("invalid query key")
			}
			if _, ok := allowedQueryKeys[key]; !ok {
				return QueryRequest{}, unknownParam("unknown query parameter")
			}
			if _, exists := values[key]; exists {
				return QueryRequest{}, unknownParam("duplicate query parameter")
			}
			value, err := url.QueryUnescape(rawValue)
			if err != nil {
				return QueryRequest{}, unknownParam("invalid query value")
			}
			values[key] = value
		}
	}

	providerID := values["provider_id"]
	if !validSingleProviderID(providerID) {
		return QueryRequest{}, newAPIError(422, "PROVIDER_REQUIRED", "exactly one provider_id is required")
	}
	if err := validateOpaqueID(providerID); err != nil {
		return QueryRequest{}, unknownParam("invalid provider_id")
	}

	startDate, ok := values["start_date"]
	if !ok || startDate == "" {
		return QueryRequest{}, newAPIError(422, "INVALID_DATE", "start_date is required")
	}
	endDate, ok := values["end_date"]
	if !ok || endDate == "" {
		return QueryRequest{}, newAPIError(422, "INVALID_DATE", "end_date is required")
	}

	pageSize := DefaultPageSize
	pageSizeSet := false
	pageSizeError := ""
	if rawPageSize, present := values["page_size"]; present {
		pageSizeSet = true
		parsed, err := strconv.Atoi(rawPageSize)
		if err != nil || parsed <= 0 {
			// A positive decimal that does not fit int is an
			// over-limit value, not a syntax/type refusal. Preserve
			// the P2 contract even when the attacker sends thousands
			// of digits instead of a normal 101.
			if errors.Is(err, strconv.ErrRange) && positiveDecimal(rawPageSize) {
				pageSize = MaxPageSize + 1
				pageSizeError = "PAGE_TOO_LARGE"
			} else {
				pageSize = 0
				pageSizeError = "INVALID_PAGE_SIZE"
			}
		} else if parsed > MaxPageSize {
			// Preserve the parsed value in the request so the service
			// can evaluate P1/P6 first (NT-Q12 precedence) before it
			// emits PAGE_TOO_LARGE.
			pageSize = parsed
			pageSizeError = "PAGE_TOO_LARGE"
		} else {
			pageSize = parsed
		}
	}

	cursor, cursorSet := values["cursor"]
	request := QueryRequest{
		ProviderID:    providerID,
		StartDate:     startDate,
		EndDate:       endDate,
		Cursor:        cursor,
		CursorSet:     cursorSet,
		PageSize:      pageSize,
		PageSizeSet:   pageSizeSet,
		PageSizeError: pageSizeError,
	}
	if pageSizeError != "" {
		message := "page_size must be a positive integer"
		if pageSizeError == "PAGE_TOO_LARGE" {
			message = "page_size exceeds the maximum"
		}
		return request, newAPIError(422, pageSizeError, message)
	}
	return request, nil
}

// ValidateWindow applies P5 then P6/P1 in the provider's local calendar.
// Dates form a half-open [start_date,end_date) interval. A fully past
// request is allowed after clamping and produces an empty result.
func ValidateWindow(req QueryRequest, providerTimezone string, now time.Time) (ValidatedQuery, *APIError) {
	loc, err := loadLocation(providerTimezone)
	if err != nil {
		return ValidatedQuery{}, &APIError{
			Status:  500,
			Code:    "PROVIDER_TIMEZONE_INVALID",
			Message: "provider timezone is unavailable",
			Cause:   err,
		}
	}
	start, err := parseCalendarDate(req.StartDate, loc)
	if err != nil {
		return ValidatedQuery{}, newAPIError(422, "INVALID_DATE", "start_date must be a calendar date")
	}
	end, err := parseCalendarDate(req.EndDate, loc)
	if err != nil {
		return ValidatedQuery{}, newAPIError(422, "INVALID_DATE", "end_date must be a calendar date")
	}

	nowLocal := now.In(loc)
	today := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	adjusted := false
	if start.Before(today) {
		start = today
		adjusted = true
	}

	// P5 deliberately precedes P6. The future ceiling is evaluated on
	// the provider-local calendar date, not UTC and not a timestamp
	// rounded to 24 hours.
	maxEnd := today.AddDate(0, 0, MaxWindowDays)
	if end.After(maxEnd) {
		return ValidatedQuery{}, newAPIError(422, "WINDOW_TOO_WIDE", "requested window exceeds the future ceiling")
	}

	// A past end is a valid empty-history query only when clamping moved
	// the start past it. A future start with an earlier end is malformed.
	if end.Before(start) {
		originalStartPast := adjusted
		if !originalStartPast || !end.Before(today) {
			return ValidatedQuery{}, newAPIError(422, "INVALID_WINDOW", "end_date must not precede start_date")
		}
	}

	startDay := calendarDateUTC(start)
	endDay := calendarDateUTC(end)
	if endDay.Sub(startDay) > MaxWindowDays*24*time.Hour {
		return ValidatedQuery{}, newAPIError(422, "WINDOW_TOO_WIDE", "requested window exceeds 30 days")
	}
	if req.PageSizeError != "" {
		message := "page_size exceeds the maximum"
		if req.PageSizeError == "INVALID_PAGE_SIZE" {
			message = "page_size must be a positive integer"
		}
		return ValidatedQuery{}, newAPIError(422, req.PageSizeError, message)
	}
	if req.PageSize < 1 || req.PageSize > MaxPageSize {
		return ValidatedQuery{}, newAPIError(422, "PAGE_TOO_LARGE", "page_size exceeds the maximum")
	}

	return ValidatedQuery{
		ProviderID:     req.ProviderID,
		Start:          start,
		End:            end,
		StartDate:      start.Format("2006-01-02"),
		EndDate:        end.Format("2006-01-02"),
		PageSize:       req.PageSize,
		WindowAdjusted: adjusted,
	}, nil
}

func unknownParam(message string) *APIError {
	return newAPIError(422, "UNKNOWN_PARAM", message)
}

func positiveDecimal(value string) bool {
	if strings.HasPrefix(value, "+") {
		value = strings.TrimPrefix(value, "+")
	}
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validSingleProviderID(value string) bool {
	if value == "" || value == "*" || strings.Contains(value, ",") || strings.Contains(value, "[") || strings.Contains(value, "]") {
		return false
	}
	return true
}

func validateOpaqueID(value string) error {
	if value == "" || len(value) > maxOpaqueIDLen {
		return errInvalidOpaqueID
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return errInvalidOpaqueID
		}
	}
	return nil
}

// ParseEntityKey is the TKT-148 entity-key boundary rule for this
// endpoint's targets. A provider/block/override identifier arriving from the
// wire is a string; the canonical form is exactly the 8-4-4-4-12 lowercase
// hex UUID, and that typed value is what the database seam binds. Anything
// else is refused here, before a statement is built.
//
// Canonical-only is deliberate rather than lenient. uuid.Parse also accepts
// uppercase, braces, urn:uuid:, and unhyphenated spellings; PostgreSQL's
// uuid input accepts them too, so a lenient parse would match a row and then
// return the canonical text, which the service's provider-identity
// cross-check (`provider.ID == req.ProviderID`) cannot match — an input
// spelling would become an availability 503. Refusing the non-canonical
// spelling makes the input contract explicit and keeps the returned value and
// the requested value byte-identical.
//
// Domain, response JSON, and cursor payloads remain strings; this converts
// the target at the boundary, it does not change the wire shape.
func ParseEntityKey(value string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(value)
	if err != nil || parsed.String() != value {
		return uuid.Nil, errInvalidEntityKey
	}
	return parsed, nil
}

var errInvalidOpaqueID = &opaqueIDError{}

type opaqueIDError struct{}

func (*opaqueIDError) Error() string { return "invalid opaque identifier" }

var errInvalidEntityKey = &entityKeyError{}

type entityKeyError struct{}

func (*entityKeyError) Error() string { return "invalid entity key" }

// ValidateBlock validates a weekly availability block against the
// landed model rules (ADR-007 §1.3): day domain 0..6 (Monday=0),
// end_local strictly after start_local, a valid IANA timezone, and a
// slot duration that exactly divides the block window.
func ValidateBlock(b Block, slotDurationMinutes int) error {
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil || strings.TrimSpace(b.Timezone) == "" {
		return fmt.Errorf("availability: invalid timezone %q", b.Timezone)
	}
	_ = loc
	if b.DayOfWeek < 0 || b.DayOfWeek > 6 {
		return fmt.Errorf("availability: invalid day_of_week %d", b.DayOfWeek)
	}
	start, err := parseTimeOfDay(b.StartLocal)
	if err != nil {
		return fmt.Errorf("availability: invalid start_local %q", b.StartLocal)
	}
	end, err := parseTimeOfDay(b.EndLocal)
	if err != nil {
		return fmt.Errorf("availability: invalid end_local %q", b.EndLocal)
	}
	if !end.After(start) {
		return fmt.Errorf("availability: end must be after start")
	}
	if slotDurationMinutes <= 0 {
		return fmt.Errorf("availability: slot duration must be positive")
	}
	window := int(end.Sub(start).Minutes())
	if window%slotDurationMinutes != 0 {
		return fmt.Errorf("availability: slot duration does not divide window")
	}
	return nil
}

// ValidateAvailabilityBlock validates a models.AvailabilityBlock.
func ValidateAvailabilityBlock(b models.AvailabilityBlock, slotDurationMinutes int) error {
	return ValidateBlock(Block{
		DayOfWeek:  int(b.DayOfWeek),
		StartLocal: b.StartLocal,
		EndLocal:   b.EndLocal,
		Timezone:   b.Timezone,
	}, slotDurationMinutes)
}

func loadLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.UTC, nil
	}
	return time.LoadLocation(name)
}

// ErrCrossTenantWrite is returned when a write is attempted against a
// resource owned by another tenant. The denial is auditable by callers.
var ErrCrossTenantWrite = errors.New("availability: cross-tenant write denied")

// CheckWriteScope enforces tenant-scoped writes: a mismatch between the
// caller's tenant and the resource's tenant is a denied, auditable write.
func CheckWriteScope(callerTenant, resourceTenant string) error {
	if callerTenant == "" || resourceTenant == "" || callerTenant != resourceTenant {
		return ErrCrossTenantWrite
	}
	return nil
}

func parseTimeOfDay(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if len(value) == 5 {
		value += ":00"
	}
	if len(value) != 8 {
		return time.Time{}, errors.New("invalid time of day")
	}
	t, err := time.Parse("15:04:05", value)
	if err != nil {
		return time.Time{}, err
	}
	return t, nil
}

func parseCalendarDate(value string, loc *time.Location) (time.Time, error) {
	if len(value) != len("2006-01-02") || value[4] != '-' || value[7] != '-' {
		return time.Time{}, errInvalidCalendarDate
	}
	parsed, err := time.ParseInLocation("2006-01-02", value, loc)
	if err != nil || parsed.Format("2006-01-02") != value {
		return time.Time{}, errInvalidCalendarDate
	}
	return parsed, nil
}

func calendarDateUTC(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

var errInvalidCalendarDate = &calendarDateError{}

type calendarDateError struct{}

func (*calendarDateError) Error() string { return "invalid calendar date" }
