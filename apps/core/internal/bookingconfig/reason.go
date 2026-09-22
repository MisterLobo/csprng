package bookingconfig

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxReasonRunes is the TKT-145 §2 max-length rule: 500 Unicode scalar
// values. Exceeding writes → 422 + denial audit. The bound keeps
// audit/log rows bounded while fitting vacation/handover notes.
const MaxReasonRunes = 500

// SanitizeReason enforces the TKT-145 §2 stored encoding at write:
// UTF-8 (invalid input rejected, never lossy-replaced — silent mutation
// would hide probe bytes), NFC-normalized, control characters except
// '\n' and '\t' stripped. It does NOT enforce length — callers use
// CheckReasonLength (or ReasonPtr, which does both) so the 422 reason
// code distinguishes "reason-too-long" from "reason-invalid".
func SanitizeReason(s string) (string, error) {
	if !utf8.ValidString(s) {
		return "", fmt.Errorf("bookingconfig: reason is not valid UTF-8")
	}
	nfc := norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(nfc))
	for _, r := range nfc {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			// Strip all other C0/C1 controls + DEL.
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

// CheckReasonLength enforces the 500-scalar rule on the SANITIZED value
// (normalize first: NFC can change scalar count, so the stored length is
// what must fit). Overlong input is a 422 + denial audit at the caller.
func CheckReasonLength(sanitized string) error {
	if utf8.RuneCountInString(sanitized) > MaxReasonRunes {
		return fmt.Errorf("bookingconfig: reason exceeds %d characters", MaxReasonRunes)
	}
	return nil
}

// ReasonPtr maps a write-body reason to its stored form: NULL = no reason
// (absent), never an empty-string sentinel. Empty/whitespace-only input
// yields (nil, nil); otherwise the sanitized value with the length rule
// applied. A non-nil error means reject atomically (422 + denial audit).
func ReasonPtr(s string) (*string, error) {
	if s == "" {
		return nil, nil
	}
	sanitized, err := SanitizeReason(s)
	if err != nil {
		return nil, err
	}
	if err := CheckReasonLength(sanitized); err != nil {
		return nil, err
	}
	if sanitized == "" {
		// Input was only stripped controls — no reason to store.
		return nil, nil
	}
	return &sanitized, nil
}

// ReasonOwner is the server-resolved ownership of an override row.
type ReasonOwner struct {
	ProviderID string // owning provider_id
	OrgID      string // owning org (providers.org_id join result)
	Kid        string // tenant schema the row lives in
	ResourceID string // override id (denial-audit correlator)
}

// AuthorizeReasonRead enforces the TKT-145 §2 reader set for DIRECT reads
// of an override carrying reason:
//
//   - ALLOW: owning provider (provider_id == caller); org:admin of the
//     same org (same kid + providers.org_id join); platform:admin
//     same-kid read-only (Decision.AuditRead set so the caller
//     audit-logs the read; cross-kid platform reads are 403 — no
//     break-glass procedure exists).
//   - DENY (403 + denial audit): all consumers (ADR-007 §1.3:91 "not
//     exposed to consumers"); all provider-other callers (reason is
//     provider-private even inside one org); org-admin of another org.
//   - Unauthenticated → 401, no denial audit.
//
// Denied LIST/FEED reads never reach this function per item — the feed
// shaper OMITS the key instead (ShapeFeedForConsumer), so consumer
// payloads never carry the field at any depth.
func AuthorizeReasonRead(c Caller, o ReasonOwner) Decision {
	if !c.Authenticated {
		return Decision{Allow: false, Status: 401, Reason: "unauthenticated"}
	}
	if o.Kid == "" || c.Kid != o.Kid {
		return denyReason(c, o, "cross-tenant")
	}
	if !c.Role.IsValid() {
		return denyReason(c, o, "role-denied")
	}
	switch c.Role {
	case RolePlatformAdmin:
		// Same-kid read-only, audit-logged (NT-D5 first half). The
		// caller performs the audit-logged read; AuditRead flags it.
		return Decision{Allow: true, Status: 200, Reason: "ok", AuditRead: true}
	case RoleOrgAdmin:
		if c.OrgID != "" && c.OrgID == o.OrgID {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		return denyReason(c, o, "org-mismatch")
	case RoleProvider:
		if c.ProviderID != "" && c.ProviderID == o.ProviderID {
			return Decision{Allow: true, Status: 200, Reason: "ok"}
		}
		return denyReason(c, o, "not-owning-party")
	case RoleConsumer:
		return denyReason(c, o, "role-denied")
	}
	return denyReason(c, o, "role-denied")
}

// denyReason builds a 403 reason-read Decision + denial audit. The action
// name differs from write denials so emitters (TKT-150) can distinguish
// read vs write denials; the audit carries NO reason bytes.
func denyReason(c Caller, o ReasonOwner, reason string) Decision {
	return Decision{
		Allow:  false,
		Status: 403,
		Reason: reason,
		Denial: &DenialEvent{
			Action:       "booking_config.reason_read.denied",
			ActorID:      c.UserID,
			Role:         string(c.Role),
			ResourceType: "booking_config.availability_overrides",
			ResourceID:   o.ResourceID,
			Reason:       reason,
			Status:       403,
			Kid:          c.Kid,
		},
	}
}

// Override is the serializable view of an availability_overrides row used
// by the response shapers. Reason nil = no reason (absent in storage).
type Override struct {
	ID         string
	ProviderID string
	StartDate  string
	EndDate    string
	StartLocal *string
	EndLocal   *string
	Timezone   string
	IsBlocking bool
	Reason     *string // sanitized stored value (nil = absent)
}

// ShapeOverride renders one override for a reader. privileged=true
// returns "reason": string|null (round-trips <script>, quotes, unicode
// via standard JSON escaping — NT-D4). privileged=false OMITS the reason
// key entirely — absence provable by key scan, not by null check (NT-D1).
func ShapeOverride(o Override, privileged bool) map[string]any {
	m := map[string]any{
		"id":          o.ID,
		"provider_id": o.ProviderID,
		"start_date":  o.StartDate,
		"end_date":    o.EndDate,
		"timezone":    o.Timezone,
		"is_blocking": o.IsBlocking,
	}
	if o.StartLocal != nil {
		m["start_local"] = *o.StartLocal
	} else {
		m["start_local"] = nil
	}
	if o.EndLocal != nil {
		m["end_local"] = *o.EndLocal
	} else {
		m["end_local"] = nil
	}
	if privileged {
		if o.Reason != nil {
			m["reason"] = *o.Reason
		} else {
			m["reason"] = nil
		}
	}
	return m
}

// ShapeFeedForConsumer renders feed entries safe for consumers: every
// entry is deep-stripped of the "reason" key at ANY depth (not nulled),
// so consumer payloads never carry the field. Use for availability feeds
// covering overrides WITH reason (NT-D1: 200 + zero hits for `"reason"`).
func ShapeFeedForConsumer(entries []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		stripped, _ := StripReasonDeep(e).(map[string]any)
		if stripped == nil {
			stripped = map[string]any{}
		}
		out = append(out, stripped)
	}
	return out
}

// StripReasonDeep removes every "reason" key from maps at any depth
// (slices recursed). It never mutates its input — shaping allocates, so
// privileged in-memory rows cannot leak through aliasing.
func StripReasonDeep(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if k == "reason" {
				continue
			}
			out[k] = StripReasonDeep(val)
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for _, val := range t {
			out = append(out, StripReasonDeep(val))
		}
		return out
	default:
		return v
	}
}

// MarshalFeed serializes feed entries to JSON (standard escaping).
func MarshalFeed(entries []map[string]any) ([]byte, error) {
	return json.Marshal(entries)
}
