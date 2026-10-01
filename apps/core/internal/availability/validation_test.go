package availability

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseQueryInputPinsAllowlistAndBodyRejection(t *testing.T) {
	t.Run("legal exact keys", func(t *testing.T) {
		got, apiErr := ParseQueryInput("provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&page_size=50&cursor=abc", nil)
		if apiErr != nil {
			t.Fatalf("legal query rejected: %+v", apiErr)
		}
		if got.ProviderID != "P1" || got.StartDate != "2026-09-25" || got.EndDate != "2026-09-26" || got.PageSize != 50 || !got.CursorSet {
			t.Fatalf("unexpected parsed request: %+v", got)
		}
	})

	for name, raw := range map[string]string{
		"unknown":          "provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&offset=1",
		"case variant":     "provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&Cursor=x",
		"duplicate":        "provider_id=P1&provider_id=P2&start_date=2026-09-25&end_date=2026-09-26",
		"percent key":      "provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&%63ursor=x",
		"empty segment":    "provider_id=P1&&start_date=2026-09-25&end_date=2026-09-26",
		"bad escape value": "provider_id=P1&start_date=%ZZ&end_date=2026-09-26",
	} {
		t.Run(name, func(t *testing.T) {
			_, apiErr := ParseQueryInput(raw, nil)
			if apiErr == nil || apiErr.Status != 422 || apiErr.Code != "UNKNOWN_PARAM" {
				t.Fatalf("got %+v, want 422 UNKNOWN_PARAM", apiErr)
			}
		})
	}

	for _, body := range [][]byte{[]byte(`{"provider_id":"P2"}`), []byte(" "), []byte("x")} {
		_, apiErr := ParseQueryInput("provider_id=P1&start_date=2026-09-25&end_date=2026-09-26", body)
		if apiErr == nil || apiErr.Status != 422 || apiErr.Code != "UNKNOWN_PARAM" {
			t.Fatalf("body %q: got %+v, want body rejection", body, apiErr)
		}
	}

	for _, provider := range []string{"", "*", "P1,P2"} {
		raw := "provider_id=" + provider + "&start_date=2026-09-25&end_date=2026-09-26"
		_, apiErr := ParseQueryInput(raw, nil)
		if apiErr == nil || apiErr.Status != 422 || apiErr.Code != "PROVIDER_REQUIRED" {
			t.Fatalf("provider %q: got %+v, want PROVIDER_REQUIRED", provider, apiErr)
		}
	}
	_, apiErr := ParseQueryInput("provider_ids[]=P1&start_date=2026-09-25&end_date=2026-09-26", nil)
	if apiErr == nil || apiErr.Code != "UNKNOWN_PARAM" {
		t.Fatalf("list key: got %+v, want UNKNOWN_PARAM", apiErr)
	}

	for _, size := range []string{"0", "-1", "abc", "101", "10000"} {
		raw := "provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&page_size=" + size
		_, apiErr := ParseQueryInput(raw, nil)
		if apiErr == nil || apiErr.Status != 422 {
			t.Fatalf("page_size %q: got %+v, want 422", size, apiErr)
		}
	}

	_, apiErr = ParseQueryInput("provider_id=P1&start_date=2026-09-25&end_date=2026-09-26&page_size=999999999999999999999999999999", nil)
	if apiErr == nil || apiErr.Code != "PAGE_TOO_LARGE" {
		t.Fatalf("overflowing page_size: got %+v, want PAGE_TOO_LARGE", apiErr)
	}
}

func TestNTQ21DivergentP5ThenP6Fixture(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	// The raw interval is 40 days, so a refuse-first implementation would
	// reject it. P5 clamps the start to today first, leaving a legal
	// 20-day window; this fixture therefore discriminates the pinned
	// evaluation order rather than merely repeating the same rejection.
	req := QueryRequest{
		ProviderID: "P1",
		StartDate:  "2026-09-05", // 20 days before today
		EndDate:    "2026-10-15", // today + 20 days
		PageSize:   50,
	}
	got, apiErr := ValidateWindow(req, "UTC", now)
	if apiErr != nil {
		t.Fatalf("divergent P5/P6 fixture rejected: %+v", apiErr)
	}
	if got.StartDate != "2026-09-25" || got.EndDate != "2026-10-15" || !got.WindowAdjusted {
		t.Fatalf("divergent P5/P6 fixture = %+v, want clamped 20-day window", got)
	}
	if got.End.Sub(got.Start) != 20*24*time.Hour {
		t.Fatalf("clamped window length=%s, want 20 days", got.End.Sub(got.Start))
	}
}

func TestValidateWindowProviderTimezoneAndP5P6Order(t *testing.T) {
	now := time.Date(2026, 9, 25, 7, 0, 0, 0, time.UTC) // 00:00 in Los Angeles.
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	req := QueryRequest{ProviderID: "P1", StartDate: "2026-09-24", EndDate: "2026-10-26", PageSize: 50}
	got, apiErr := ValidateWindow(req, "America/Los_Angeles", now)
	if apiErr == nil || apiErr.Code != "WINDOW_TOO_WIDE" {
		t.Fatalf("P5-then-P6 result = %+v, want WINDOW_TOO_WIDE", apiErr)
	}

	req.EndDate = "2026-10-25"
	got, apiErr = ValidateWindow(req, "America/Los_Angeles", now)
	if apiErr != nil {
		t.Fatalf("legal clamped window rejected: %+v", apiErr)
	}
	if got.StartDate != "2026-09-25" || got.EndDate != "2026-10-25" || !got.WindowAdjusted {
		t.Fatalf("P5 adjustment = %+v, want provider-local today", got)
	}
	if got.Start.Location().String() != loc.String() {
		t.Fatalf("start location = %v, want %v", got.Start.Location(), loc)
	}

	// A fully historical request clamps and remains a successful empty
	// query rather than leaking past slots.
	past, apiErr := ValidateWindow(QueryRequest{ProviderID: "P1", StartDate: "2026-09-01", EndDate: "2026-09-02", PageSize: 50}, "America/Los_Angeles", now)
	if apiErr != nil || past.StartDate != "2026-09-25" || !past.WindowAdjusted {
		t.Fatalf("past clamp = %+v, err=%v", past, apiErr)
	}

	// UTC and provider-local calendars differ at this instant: the
	// provider-local date is authoritative.
	tokyo, apiErr := ValidateWindow(QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 50}, "Asia/Tokyo", time.Date(2026, 9, 24, 15, 30, 0, 0, time.UTC))
	if apiErr != nil || tokyo.WindowAdjusted || tokyo.StartDate != "2026-09-25" {
		t.Fatalf("provider-tz boundary = %+v, err=%v", tokyo, apiErr)
	}
}

func TestCursorCodecRoundTripTamperAndBinding(t *testing.T) {
	codec, err := NewCursorCodec([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	payload := CursorPayload{Version: 1, Kid: "kid-A", ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-10-25", PageSize: 50, Offset: 100}
	raw, err := codec.Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > cursorMaxLength || !strings.HasPrefix(raw, "v1.") {
		t.Fatalf("unexpected cursor %q", raw)
	}
	got, err := codec.Decode(raw)
	if err != nil || got != payload {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	if _, err := codec.Decode("forged"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("forged cursor error = %v, want ErrInvalidCursor", err)
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[1] != codec.CurrentKeyID() {
		t.Fatalf("cursor envelope=%q, want v1 + authenticated key id", raw)
	}
	envelope, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(envelope) == 0 {
		t.Fatalf("decode cursor envelope: %v", err)
	}
	// Flip ciphertext bytes, not a random textual substring. Decode must
	// authenticate the envelope before exposing any plaintext fields.
	envelope[len(envelope)-1] ^= 1
	tamperedCiphertext := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(envelope)
	if _, err := codec.Decode(tamperedCiphertext); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("tampered ciphertext error=%v, want ErrInvalidCursor", err)
	}
	if got.Matches("kid-B", "P1", payload.StartDate, payload.EndDate, payload.PageSize) {
		t.Fatal("cursor must not bind across tenants")
	}
	if _, err := NewCursorCodec([]byte("short")); err == nil {
		t.Fatal("short cursor secret must be rejected")
	}
}

func TestCursorCodecRotationUsesBoundedKeyOverlap(t *testing.T) {
	oldSecret := []byte("old-0123456789abcdef-0123456789")
	newSecret := []byte("new-0123456789abcdef-0123456789")
	oldCodec, err := NewCursorCodecWithKeyRing("old-key", oldSecret, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := CursorPayload{Version: 1, Kid: "kid-A", ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-10-25", PageSize: 50, Offset: 100}
	oldCursor, err := oldCodec.Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := NewCursorCodecWithKeyRing("new-key", newSecret, map[string][]byte{"old-key": oldSecret})
	if err != nil {
		t.Fatal(err)
	}
	got, err := rotated.Decode(oldCursor)
	if err != nil || got != payload {
		t.Fatalf("bounded overlap decode=%+v, err=%v", got, err)
	}
	newCursor, err := rotated.Encode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oldCodec.Decode(newCursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("old codec accepted new key cursor: %v", err)
	}
	if _, err := NewCursorCodecWithKeyRing("too-many", newSecret, map[string][]byte{
		"a": []byte("aaaaaaaaaaaaaaaa"),
		"b": []byte("bbbbbbbbbbbbbbbb"),
		"c": []byte("cccccccccccccccc"),
	}); err == nil {
		t.Fatal("unbounded cursor key overlap must be rejected")
	}
}

func TestValidateWindowRejectsMalformedDatesAndRanges(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		req  QueryRequest
		code string
	}{
		{"bad start", QueryRequest{ProviderID: "P1", StartDate: "2026-02-30", EndDate: "2026-03-01", PageSize: 50}, "INVALID_DATE"},
		{"bad end", QueryRequest{ProviderID: "P1", StartDate: "2026-02-28", EndDate: "2026-03-01x", PageSize: 50}, "INVALID_DATE"},
		{"future reversed", QueryRequest{ProviderID: "P1", StartDate: "2026-09-27", EndDate: "2026-09-26", PageSize: 50}, "INVALID_WINDOW"},
		{"page", QueryRequest{ProviderID: "P1", StartDate: "2026-09-25", EndDate: "2026-09-26", PageSize: 101}, "PAGE_TOO_LARGE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, apiErr := ValidateWindow(tc.req, "UTC", now)
			if apiErr == nil || apiErr.Code != tc.code {
				t.Fatalf("got %+v, want %s", apiErr, tc.code)
			}
		})
	}
}
