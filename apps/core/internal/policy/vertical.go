package policy

import "strings"

// Vertical is the provider vertical vocabulary. It is GREENFIELD: no
// Vertical or Industry vocabulary exists anywhere in internal/ (measured at
// TKT-103a filing), and tenants.industry remains free-text tenant profile
// (models tenants_bun.go) — this enum never keys a join and never branches
// one. ParseVertical maps that free text onto the enum best-effort;
// unknown text fails closed onto the default regulated set (see
// Requirements).
type Vertical string

const (
	// VerticalGeneral is the unregulated vertical: no evidence required,
	// self-attestation suffices, verification is not a gate.
	VerticalGeneral Vertical = "general"
	// VerticalHealthcare is a regulated vertical: licensure proof required.
	VerticalHealthcare Vertical = "healthcare"
	// VerticalLegal is a regulated vertical: bar/licensure proof required.
	VerticalLegal Vertical = "legal"
)

// EvidenceRequirement is one typed proof item a vertical demands. Typed,
// never boolean: the audit must answer what proof was required, who set the
// requirement, and when it lapses (TKT-103 decision row 2026-10-05).
type EvidenceRequirement struct {
	// Key is the stable machine key, e.g. "license_number".
	Key string
	// Label is the human-readable name shown on the review surface.
	Label string
	// Expires reports whether proof under this requirement lapses and must
	// be re-verified (drives verification_expires_at).
	Expires bool
}

// verticalRequirements is the requirement vocabulary AS DATA. "Regulated"
// is read off this table (non-empty list), never a branch the engine takes
// (TKT-103 uniform-onboarding row 2026-10-05).
var verticalRequirements = map[Vertical][]EvidenceRequirement{
	VerticalGeneral: nil,
	VerticalHealthcare: {
		{Key: "license_number", Label: "Professional license number", Expires: true},
		{Key: "certification_body", Label: "Issuing certification body"},
		{Key: "license_expiry", Label: "License expiry date", Expires: true},
	},
	VerticalLegal: {
		{Key: "license_number", Label: "Bar admission / license number", Expires: true},
		{Key: "certification_body", Label: "Issuing bar authority"},
		{Key: "license_expiry", Label: "Admission expiry date", Expires: true},
	},
}

// defaultRegulated is the fail-closed fallback for unparseable industry
// text: unknown proof requirements must not silently pass.
var defaultRegulated = []EvidenceRequirement{
	{Key: "license_number", Label: "Professional license number", Expires: true},
	{Key: "certification_body", Label: "Issuing certification body"},
	{Key: "license_expiry", Label: "License expiry date", Expires: true},
}

// Requirements returns the typed evidence requirements for v. A regulated
// vertical returns a non-empty list; the unregulated vertical returns an
// empty list. An unknown vertical returns the default regulated set
// (fail-closed). The returned slice is a copy; callers cannot mutate the
// table.
func Requirements(v Vertical) []EvidenceRequirement {
	reqs, ok := verticalRequirements[v]
	if !ok {
		reqs = defaultRegulated
	}
	out := make([]EvidenceRequirement, len(reqs))
	copy(out, reqs)
	return out
}

// IsRegulated reports whether v demands evidence. It is derived from the
// data table (non-empty requirements), not from a per-vertical flag —
// there is no compliance_locked-style boolean anywhere in this package.
func IsRegulated(v Vertical) bool {
	return len(verticalRequirements[v]) > 0
}

// ParseVertical maps free-text tenant industry profile (tenants.industry)
// onto the enum. ok=false means unrecognized; callers must then use
// Requirements on the zero value (fail-closed default), never silently
// treat the provider as unregulated.
func ParseVertical(industry string) (v Vertical, ok bool) {
	switch strings.ToLower(strings.TrimSpace(industry)) {
	case "general", "unregulated", "":
		return VerticalGeneral, true
	case "healthcare", "health", "medical":
		return VerticalHealthcare, true
	case "legal", "law":
		return VerticalLegal, true
	default:
		return "", false
	}
}
