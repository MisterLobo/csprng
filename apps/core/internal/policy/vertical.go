package policy

import "strings"

// Vertical is the closed vertical vocabulary (TKT-103g, ADR-038 D6a).
// Every stored tenants.industry value is one of these canonical keys.
type Vertical string

const (
	VerticalGeneral     Vertical = "general"
	VerticalTutoring    Vertical = "tutoring"
	VerticalCoaching    Vertical = "coaching"
	VerticalConsulting  Vertical = "consulting"
	VerticalRecruiting  Vertical = "recruiting"
	VerticalHealthcare  Vertical = "healthcare"
	VerticalLegal       Vertical = "legal"
	VerticalCounselling Vertical = "counselling"
)

// DefaultVertical is the platform's own default: a NON-EMPTY-list vertical
// (ADR-038 onboarding-default rule — the platform may not choose an
// empty-list vertical for every new tenancy). Published by the catalogue
// endpoint as default_vertical; the onboarding form reads that field.
const DefaultVertical Vertical = VerticalGeneral

// EvidenceRequirement is one typed proof item a vertical demands.
type EvidenceRequirement struct {
	Key     string
	Label   string
	Expires bool
}

// RequirementListKey is the catalogue key of a shipped named list.
type RequirementListKey string

const (
	ListNone                   RequirementListKey = "none"
	ListBusiness               RequirementListKey = "business"
	ListProfessionalCredential RequirementListKey = "professional_credential"
	ListProfessionalLicense    RequirementListKey = "professional_license"
	ListLegalAdmission         RequirementListKey = "legal_admission"
)

// NamedList is one shipped named requirement list with its strictness tier.
type NamedList struct {
	Key          RequirementListKey
	Label        string
	Strictness   int
	Requirements []EvidenceRequirement
}

var businessList = []EvidenceRequirement{
	{Key: "business_registration", Label: "Business registration number"},
	{Key: "registering_authority", Label: "Registering authority"},
	{Key: "registered_practitioner_name", Label: "Practitioner name as registered"},
}

var healthcareList = []EvidenceRequirement{
	{Key: "license_number", Label: "Professional license number"},
	{Key: "certification_body", Label: "Issuing certification body"},
	{Key: "license_expiry", Label: "License expiry date", Expires: true},
}

var legalList = []EvidenceRequirement{
	{Key: "license_number", Label: "Bar admission / license number"},
	{Key: "certification_body", Label: "Issuing bar authority"},
	{Key: "license_expiry", Label: "Admission expiry date", Expires: true},
}

var counsellingList = []EvidenceRequirement{
	{Key: "credential_type", Label: "Credential type (licence, registration or certification)"},
	{Key: "credential_number", Label: "Credential number"},
	{Key: "credential_body", Label: "Issuing body"},
}

var namedLists = map[RequirementListKey]NamedList{
	ListNone:                   {Key: ListNone, Label: "None", Strictness: 0, Requirements: nil},
	ListBusiness:               {Key: ListBusiness, Label: "Business", Strictness: 1, Requirements: businessList},
	ListProfessionalCredential: {Key: ListProfessionalCredential, Label: "Professional credential", Strictness: 2, Requirements: counsellingList},
	ListProfessionalLicense:    {Key: ListProfessionalLicense, Label: "Professional license", Strictness: 3, Requirements: healthcareList},
	ListLegalAdmission:         {Key: ListLegalAdmission, Label: "Legal admission", Strictness: 3, Requirements: legalList},
}

type verticalEntry struct {
	vertical    Vertical
	label       string
	listKey     RequirementListKey
	consequence string
}

var catalogueEntries = []verticalEntry{
	{VerticalGeneral, "General / other services", ListBusiness, "A provider must place business registration proof before a tenancy administrator reviews the provider."},
	{VerticalTutoring, "Tutoring & lessons", ListNone, "No proof is required; providers are not reviewed by a tenancy administrator."},
	{VerticalCoaching, "Coaching & mentoring", ListNone, "No proof is required; providers are not reviewed by a tenancy administrator."},
	{VerticalConsulting, "Consulting", ListNone, "No proof is required; providers are not reviewed by a tenancy administrator."},
	{VerticalRecruiting, "Recruiting", ListNone, "No proof is required; providers are not reviewed by a tenancy administrator."},
	{VerticalHealthcare, "Healthcare", ListProfessionalLicense, "A provider must place professional license proof before a tenancy administrator reviews the provider."},
	{VerticalLegal, "Legal", ListLegalAdmission, "A provider must place bar admission proof before a tenancy administrator reviews the provider."},
	{VerticalCounselling, "Counselling", ListProfessionalCredential, "A provider must place credential proof before a tenancy administrator reviews the provider."},
}

var verticalLabels = map[Vertical]string{}

var retiredAliases = map[string]Vertical{
	"other":                   VerticalGeneral,
	"fitness":                 VerticalGeneral,
	"beauty/wellness/spa":     VerticalGeneral,
	"real estate":             VerticalGeneral,
	"finance/wealth advisory": VerticalGeneral,
	"accounting/tax advisory": VerticalGeneral,
	"government/civic":        VerticalGeneral,
	"veterinary/pet services": VerticalGeneral,
	"language learning":       VerticalTutoring,
	"music tutoring":          VerticalTutoring,
	"hr/career coaching":      VerticalCoaching,
}

func init() {
	for _, e := range catalogueEntries {
		verticalLabels[e.vertical] = e.label
	}
}

// VerticalKeys returns the eight canonical keys in canonical order.
func VerticalKeys() []Vertical {
	out := make([]Vertical, 0, len(catalogueEntries))
	for _, e := range catalogueEntries {
		out = append(out, e.vertical)
	}
	return out
}

// Label returns the tenant-facing label for v.
func Label(v Vertical) string {
	if l, ok := verticalLabels[v]; ok {
		return l
	}
	return string(v)
}

// Consequence returns the one-sentence consequence for v.
func Consequence(v Vertical) string {
	for _, e := range catalogueEntries {
		if e.vertical == v {
			return e.consequence
		}
	}
	return ""
}

// ListKeyForVertical returns the named-list key of v's catalogue entry.
// An unknown vertical floors to the generic-proof list (business).
func ListKeyForVertical(v Vertical) RequirementListKey {
	for _, e := range catalogueEntries {
		if e.vertical == v {
			return e.listKey
		}
	}
	return ListBusiness
}

// NamedRequirementList looks up a shipped named list by key.
func NamedRequirementList(k RequirementListKey) (NamedList, bool) {
	l, ok := namedLists[k]
	if !ok {
		return NamedList{}, false
	}
	out := NamedList{Key: l.Key, Label: l.Label, Strictness: l.Strictness}
	out.Requirements = append([]EvidenceRequirement(nil), l.Requirements...)
	return out, true
}

// NamedLists returns the five shipped lists.
func NamedLists() []NamedList {
	keys := []RequirementListKey{ListNone, ListBusiness, ListProfessionalCredential, ListProfessionalLicense, ListLegalAdmission}
	out := make([]NamedList, 0, len(keys))
	for _, k := range keys {
		l, _ := NamedRequirementList(k)
		out = append(out, l)
	}
	return out
}

// Strictness returns the tier of a named list key.
func Strictness(k RequirementListKey) (int, bool) {
	l, ok := namedLists[k]
	return l.Strictness, ok
}

// IsCredentialBearing enumerates the credential keys (ADR-038 D6b).
func IsCredentialBearing(reqs []EvidenceRequirement) bool {
	for _, r := range reqs {
		switch r.Key {
		case "license_number", "license_expiry", "certification_body", "credential_type", "credential_number", "credential_body":
			return true
		}
	}
	return false
}

// Requirements returns the catalogue requirement list for v. An unknown
// vertical returns the generic-proof fallback (fail-closed).
func Requirements(v Vertical) []EvidenceRequirement {
	l, _ := NamedRequirementList(ListKeyForVertical(v))
	return append([]EvidenceRequirement(nil), l.Requirements...)
}

// IsRegulated is derived from the effective requirement list, so it agrees
// with Requirements on the unknown case. IsRegulated(general) is TRUE:
// general carries the generic-proof triple.
func IsRegulated(v Vertical) bool {
	return len(Requirements(v)) > 0
}

// ParseVertical canonicalises free text onto the closed vocabulary.
// Step (i): trimmed, case-folded canonical keys. Step (ii): the alias map.
// The empty value is NOT a recognised vertical.
func ParseVertical(industry string) (v Vertical, ok bool) {
	trimmed := strings.TrimSpace(industry)
	if trimmed == "" {
		return "", false
	}
	lower := strings.ToLower(trimmed)
	for _, e := range catalogueEntries {
		if string(e.vertical) == lower {
			return e.vertical, true
		}
	}
	if alias, ok := retiredAliases[lower]; ok {
		return alias, true
	}
	return "", false
}

// ValidKeysString names the valid keys for rejection messages.
func ValidKeysString() string {
	keys := make([]string, 0, len(catalogueEntries))
	for _, e := range catalogueEntries {
		keys = append(keys, string(e.vertical))
	}
	return strings.Join(keys, ", ")
}

// CatalogueEntry is the tenant-facing catalogue row served by the endpoint.
type CatalogueEntry struct {
	Key           Vertical              `json:"key"`
	Label         string                `json:"label"`
	Requirements  []EvidenceRequirement `json:"requirements"`
	Strictness    int                   `json:"strictness"`
	Consequence   string                `json:"consequence"`
}

// CataloguePayload is the read-only catalogue endpoint payload.
type CataloguePayload struct {
	Verticals       []CatalogueEntry `json:"verticals"`
	DefaultVertical Vertical         `json:"default_vertical"`
}

// CatalogueEndpointPayload builds the endpoint payload. It never carries
// industry_source (AC14).
func CatalogueEndpointPayload() CataloguePayload {
	entries := make([]CatalogueEntry, 0, len(catalogueEntries))
	for _, e := range catalogueEntries {
		l, _ := NamedRequirementList(e.listKey)
		reqs := append([]EvidenceRequirement(nil), l.Requirements...)
		entries = append(entries, CatalogueEntry{Key: e.vertical, Label: e.label, Requirements: reqs, Strictness: l.Strictness, Consequence: e.consequence})
	}
	return CataloguePayload{Verticals: entries, DefaultVertical: DefaultVertical}
}
