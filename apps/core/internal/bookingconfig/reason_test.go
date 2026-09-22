package bookingconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var ntOwnerP1 = ReasonOwner{ProviderID: "P1", OrgID: ntOrgA, Kid: ntKidA, ResourceID: "availability_overrides/ovr_001"}

// --- NT-D: reader-set (reason exclusion proof) ---

func TestNTD1ConsumerFeedScan(t *testing.T) {
	// An override WITH reason, rendered for a consumer feed → 200-shape
	// with zero hits for `"reason"` at any depth (fail on hit).
	secret := "provider-private handover note"
	priv := ShapeOverride(Override{
		ID: "ovr_001", ProviderID: "P1",
		StartDate: "2026-10-05", EndDate: "2026-10-09",
		Timezone: "Asia/Singapore", IsBlocking: true, Reason: &secret,
	}, true)
	nested := map[string]any{
		"entry": priv,
		"slots": []any{map[string]any{"override": priv}},
	}
	feed := ShapeFeedForConsumer([]map[string]any{nested})
	raw, err := MarshalFeed(feed)
	if err != nil {
		t.Fatalf("marshal feed: %v", err)
	}
	if strings.Contains(string(raw), `"reason"`) {
		t.Fatalf("NT-D1: consumer feed carries \"reason\" key: %s", raw)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("NT-D1: consumer feed leaks reason bytes")
	}

	// The committed consumer fixture must likewise scan clean — this is
	// the TKT-145 §2 executable proof (zero hits required).
	fixture, err := os.ReadFile(filepath.Join("testdata", "consumer_availability_feed.json"))
	if err != nil {
		t.Fatalf("read consumer fixture: %v", err)
	}
	if strings.Contains(string(fixture), `"reason"`) {
		t.Fatalf("NT-D1: consumer_availability_feed.json contains \"reason\"")
	}
}

func TestNTD2ConsumerDirectOverrideRead(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeReasonRead(ntC1, ntOwnerP1)
	expectDeny(t, "NT-D2 C1 GET override with reason", d, sink, 403, true)
	if d.Denial != nil {
		// The denial audit must carry NO reason bytes.
		raw, _ := json.Marshal(d.Denial)
		if strings.Contains(string(raw), "handover") {
			t.Fatalf("NT-D2: denial audit leaks reason bytes: %s", raw)
		}
	}
}

func TestNTD3ProviderOtherOverrideRead(t *testing.T) {
	sink := &RecordingSink{}
	d := AuthorizeReasonRead(ntP2, ntOwnerP1)
	expectDeny(t, "NT-D3 P2 GET P1 override", d, sink, 403, true)
}

func TestNTD4PrivilegedEscapingRoundTrip(t *testing.T) {
	// reason = <script>" + unicode → privileged read 200, "reason"
	// present, JSON-parsed value equals stored value exactly.
	stored := "<script>alert(\"x\")</script> — 交接事项 ✓"
	sanitized, err := SanitizeReason(stored)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	owner := ntOwnerP1
	for _, c := range []Caller{ntAdminA, ntP1} {
		d := AuthorizeReasonRead(c, owner)
		if !d.Allow || d.Status != 200 {
			t.Fatalf("NT-D4: read by %q got %s, want allow", c.Role, describe(d))
		}
		m := ShapeOverride(Override{
			ID: "ovr_001", ProviderID: "P1",
			StartDate: "2026-10-05", EndDate: "2026-10-09",
			Timezone: "Asia/Singapore", IsBlocking: true, Reason: &sanitized,
		}, true)
		v, present := m["reason"]
		if !present {
			t.Fatalf("NT-D4: privileged shape omits reason for %q", c.Role)
		}
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var back map[string]any
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatalf("re-parse: %v", err)
		}
		if back["reason"] != sanitized || v != sanitized {
			t.Fatalf("NT-D4: round-trip mismatch: stored=%q parsed=%v", sanitized, back["reason"])
		}
	}
}

func TestNTD5PlatformReadOnly(t *testing.T) {
	sink := &RecordingSink{}
	// Same-kid platform read → 200 WITH reason (audit-logged read).
	d := AuthorizeReasonRead(ntPlat, ntOwnerP1)
	if !d.Allow || d.Status != 200 || !d.AuditRead {
		t.Fatalf("NT-D5: PLAT same-kid read got allow=%v status=%d auditRead=%v, want 200 + audit-logged",
			d.Allow, d.Status, d.AuditRead)
	}
	EmitDenial(sink, d) // allow → must not emit
	if sink.Count() != 0 {
		t.Fatalf("NT-D5: allow emitted a denial audit")
	}
	// Cross-kid platform GET → 403 + audit (no break-glass read path).
	xkid := ntOwnerP1
	xkid.Kid = ntKidB
	dx := AuthorizeReasonRead(ntPlat, xkid)
	expectDeny(t, "NT-D5 PLAT cross-kid GET", dx, sink, 403, true)
}

// --- Reader-set allow/deny cells beyond NT-D ---

func TestReasonReadMatrix(t *testing.T) {
	sink := &RecordingSink{}
	// Owner provider + same-org admin → allow.
	for _, c := range []Caller{ntP1, ntAdminA} {
		if d := AuthorizeReasonRead(c, ntOwnerP1); !d.Allow {
			t.Fatalf("read by %q: got %s, want allow", c.Role, describe(d))
		}
	}
	// Consumer, provider-other, other-org admin, anon, unknown role → deny.
	otherOrg := ntOwnerP1
	otherOrg.OrgID = ntOrgB
	denies := []struct {
		name string
		c    Caller
		o    ReasonOwner
		code int
	}{
		{"consumer", ntC1, ntOwnerP1, 403},
		{"provider-other", ntP2, ntOwnerP1, 403},
		{"other-org admin", ntAdminB, ntOwnerP1, 403},
		{"same-org admin wrong org row", ntAdminA, otherOrg, 403},
		{"anon", ntAnon, ntOwnerP1, 401},
		{"ghost", Caller{Authenticated: true, Role: Role("ghost"), UserID: "u_g", Kid: ntKidA}, ntOwnerP1, 403},
		{"cross-kid admin", ntAdminA, ReasonOwner{ProviderID: "P1", OrgID: ntOrgA, Kid: ntKidB}, 403},
	}
	for _, tc := range denies {
		d := AuthorizeReasonRead(tc.c, tc.o)
		expectDeny(t, tc.name, d, sink, tc.code, tc.code != 401)
	}
}

// --- Fixture pair (TKT-145 §2): consumer key-absent vs privileged key-present ---

func TestReasonFixtures(t *testing.T) {
	consumerRaw, err := os.ReadFile(filepath.Join("testdata", "consumer_availability_feed.json"))
	if err != nil {
		t.Fatalf("read consumer fixture: %v", err)
	}
	var consumerFeed []map[string]any
	if err := json.Unmarshal(consumerRaw, &consumerFeed); err != nil {
		t.Fatalf("parse consumer fixture: %v", err)
	}
	if len(consumerFeed) == 0 {
		t.Fatalf("consumer fixture is empty")
	}
	for i, entry := range consumerFeed {
		if hasKeyDeep(entry, "reason") {
			t.Fatalf("consumer fixture entry %d contains reason key", i)
		}
	}

	privRaw, err := os.ReadFile(filepath.Join("testdata", "privileged_override_read.json"))
	if err != nil {
		t.Fatalf("read privileged fixture: %v", err)
	}
	var priv map[string]any
	if err := json.Unmarshal(privRaw, &priv); err != nil {
		t.Fatalf("parse privileged fixture: %v", err)
	}
	v, ok := priv["reason"]
	if !ok {
		t.Fatalf("privileged fixture omits reason key")
	}
	s, ok := v.(string)
	if !ok || s == "" {
		t.Fatalf("privileged fixture reason is not a non-empty string: %v", v)
	}
	// Same override id in both fixtures (the pair proves one row, two shapes).
	if priv["id"] != consumerFeed[0]["id"] {
		t.Fatalf("fixture pair id mismatch: %v vs %v", priv["id"], consumerFeed[0]["id"])
	}
}

// hasKeyDeep reports whether key occurs in a decoded-JSON value at any depth.
func hasKeyDeep(v any, key string) bool {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if k == key {
				return true
			}
			if hasKeyDeep(val, key) {
				return true
			}
		}
	case []any:
		for _, val := range t {
			if hasKeyDeep(val, key) {
				return true
			}
		}
	}
	return false
}

// --- Stored-encoding unit tests (TKT-145 §2) ---

func TestSanitizeReason(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"keeps newline+tab", "line1\nline2\ttab", "line1\nline2\ttab"},
		{"strips controls", "a\x00b\x1bc\x7fd", "abcd"},
		{"strips CR", "a\rb", "ab"},
		{"NFC composes", "é", "é"}, // "e" + U+0301 (2 scalars) → U+00E9 (1 scalar)
		{"script passthrough", `<script>alert("x")</script>`, `<script>alert("x")</script>`},
		{"unicode passthrough", "交接事项 ✓", "交接事项 ✓"},
	}
	for _, tc := range cases {
		got, err := SanitizeReason(tc.in)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if _, err := SanitizeReason("\xff\xfe invalid"); err == nil {
		t.Fatalf("invalid UTF-8 must be rejected, not replaced")
	}
}

func TestReasonPtrNullSemantics(t *testing.T) {
	if p, err := ReasonPtr(""); err != nil || p != nil {
		t.Fatalf("empty reason must map to NULL, got %v, %v", p, err)
	}
	p, err := ReasonPtr("handover note")
	if err != nil || p == nil || *p != "handover note" {
		t.Fatalf("non-empty reason must round-trip, got %v, %v", p, err)
	}
	// 500 scalars OK, 501 rejected.
	ok500 := strings.Repeat("é", 500) // multibyte: scalar count, not byte count
	if _, err := ReasonPtr(ok500); err != nil {
		t.Fatalf("500-scalar reason must be accepted: %v", err)
	}
	if _, err := ReasonPtr(strings.Repeat("x", 501)); err == nil {
		t.Fatalf("501-char reason must be rejected")
	}
	// Controls-only input sanitizes to empty → NULL (never "" sentinel).
	p, err = ReasonPtr("\x00\x1b")
	if err != nil || p != nil {
		t.Fatalf("controls-only reason must map to NULL, got %v, %v", p, err)
	}
}

func TestShapeOverrideNullVsOmit(t *testing.T) {
	base := Override{ID: "ovr_001", ProviderID: "P1", StartDate: "2026-10-05",
		EndDate: "2026-10-09", Timezone: "UTC", Reason: nil}
	priv := ShapeOverride(base, true)
	if v, ok := priv["reason"]; !ok || v != nil {
		t.Fatalf("privileged nil-reason must be explicit null, got %v, present=%v", v, ok)
	}
	cons := ShapeOverride(base, false)
	if _, ok := cons["reason"]; ok {
		t.Fatalf("consumer shape must OMIT the reason key, not null it")
	}
}
