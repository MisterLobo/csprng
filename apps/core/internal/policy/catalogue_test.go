package policy

import (
	"encoding/json"
	"strings"
	"testing"
)

// --- AC1: the catalogue exists as data, with the ruled contents ---

func TestVerticalCatalogueHasEightVerticals(t *testing.T) {
	keys := VerticalKeys()
	want := []Vertical{VerticalGeneral, VerticalTutoring, VerticalCoaching, VerticalConsulting, VerticalRecruiting, VerticalHealthcare, VerticalLegal, VerticalCounselling}
	if len(keys) != 8 {
		t.Fatalf("want eight canonical keys, got %v", keys)
	}
	for i, w := range want {
		if keys[i] != w {
			t.Fatalf("key %d = %q, want %q (all: %v)", i, keys[i], w, keys)
		}
	}
	// tutoring ships with an EMPTY list only together with the default
	// change: the default is a non-empty-list vertical.
	if len(Requirements(VerticalTutoring)) != 0 {
		t.Fatalf("tutoring must be the empty list, got %+v", Requirements(VerticalTutoring))
	}
	if len(Requirements(DefaultVertical)) == 0 {
		t.Fatalf("DefaultVertical (%q) must carry a non-empty list", DefaultVertical)
	}
}

func TestCatalogueRequirementListsMatchTheRuling(t *testing.T) {
	want := map[Vertical][]string{
		VerticalGeneral:     {"business_registration", "registering_authority", "registered_practitioner_name"},
		VerticalTutoring:    {},
		VerticalCoaching:    {},
		VerticalConsulting:  {},
		VerticalRecruiting:  {},
		VerticalHealthcare:  {"license_number", "certification_body", "license_expiry"},
		VerticalLegal:       {"license_number", "certification_body", "license_expiry"},
		VerticalCounselling: {"credential_type", "credential_number", "credential_body"},
	}
	for v, ks := range want {
		got := Requirements(v)
		if len(got) != len(ks) {
			t.Fatalf("%s: want keys %v, got %+v", v, ks, got)
		}
		for i, k := range ks {
			if got[i].Key != k {
				t.Fatalf("%s req %d = %q, want %q", v, i, got[i].Key, k)
			}
			if got[i].Label == "" {
				t.Fatalf("%s req %d missing label", v, i)
			}
		}
	}
	// Exact labels for the healthcare and legal lists.
	hl := Requirements(VerticalHealthcare)
	if hl[0].Label != "Professional license number" || hl[1].Label != "Issuing certification body" || hl[2].Label != "License expiry date" {
		t.Fatalf("healthcare labels = %+v", hl)
	}
	ll := Requirements(VerticalLegal)
	if ll[0].Label != "Bar admission / license number" || ll[1].Label != "Issuing bar authority" || ll[2].Label != "Admission expiry date" {
		t.Fatalf("legal labels = %+v", ll)
	}
}

func TestCatalogueHasFiveNamedLists(t *testing.T) {
	lists := NamedLists()
	if len(lists) != 5 {
		t.Fatalf("want five shipped named lists, got %d", len(lists))
	}
	tiers := map[RequirementListKey]int{}
	for _, l := range lists {
		tiers[l.Key] = l.Strictness
	}
	want := map[RequirementListKey]int{
		ListNone:                   0,
		ListBusiness:               1,
		ListProfessionalCredential: 2,
		ListProfessionalLicense:    3,
		ListLegalAdmission:         3,
	}
	for k, tier := range want {
		if tiers[k] != tier {
			t.Fatalf("list %q tier = %d, want %d", k, tiers[k], tier)
		}
	}
}

// --- AC1b: the default change is one atomic unit ---

func TestDefaultVerticalIsPublishedByTheCatalogue(t *testing.T) {
	p := CatalogueEndpointPayload()
	if p.DefaultVertical != DefaultVertical {
		t.Fatalf("payload default_vertical = %q, want %q", p.DefaultVertical, DefaultVertical)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["default_vertical"] != string(DefaultVertical) {
		t.Fatalf("payload must carry default_vertical = %q, got %v", DefaultVertical, m["default_vertical"])
	}
}

// --- AC2: the fail-opens are closed ---

func TestIsRegulatedAgreesWithRequirementsOnUnknown(t *testing.T) {
	for _, v := range []Vertical{Vertical("nope"), Vertical(""), Vertical("Tutoring"), VerticalGeneral, VerticalHealthcare} {
		if IsRegulated(v) != (len(Requirements(v)) > 0) {
			t.Fatalf("IsRegulated(%q) disagrees with Requirements", v)
		}
	}
}

func TestEmptyVerticalIsNotRecognised(t *testing.T) {
	if v, ok := ParseVertical(""); ok {
		t.Fatalf("empty must not resolve, got %q", v)
	}
	if _, ok := ParseVertical("   "); ok {
		t.Fatal("whitespace-only must not resolve")
	}
}

func TestUnmappableResolvesGenericProof(t *testing.T) {
	got := Requirements(Vertical("nope"))
	want := []string{"business_registration", "registering_authority", "registered_practitioner_name"}
	if len(got) != len(want) {
		t.Fatalf("fallback = %+v, want %v", got, want)
	}
	for i, k := range want {
		if got[i].Key != k {
			t.Fatalf("fallback req %d = %q, want %q (must not be the licence triple)", i, got[i].Key, k)
		}
	}
}

// --- AC3: the Expires rule ---

func TestAtMostOneExpiringRequirementPerList(t *testing.T) {
	for _, v := range VerticalKeys() {
		count := 0
		for _, r := range Requirements(v) {
			if r.Expires {
				count++
				if r.Key != "license_expiry" {
					t.Fatalf("%s: only license_expiry may expire, got %q", v, r.Key)
				}
			}
		}
		if count > 1 {
			t.Fatalf("%s: %d expiring requirements, want at most one", v, count)
		}
	}
	for _, v := range []Vertical{VerticalGeneral, VerticalCounselling} {
		for _, r := range Requirements(v) {
			if r.Expires {
				t.Fatalf("%s must mark none as expiring", v)
			}
		}
	}
	for _, l := range NamedLists() {
		count := 0
		for _, r := range l.Requirements {
			if r.Expires {
				count++
			}
		}
		if count > 1 {
			t.Fatalf("list %q: %d expiring, want at most one", l.Key, count)
		}
	}
}

// --- AC9: the catalogue endpoint serves the tenant-facing list ---

func TestCatalogueEndpointServesKeysLabelsAndConsequences(t *testing.T) {
	p := CatalogueEndpointPayload()
	if len(p.Verticals) != 8 {
		t.Fatalf("payload must serve eight verticals, got %d", len(p.Verticals))
	}
	for _, e := range p.Verticals {
		if e.Key == "" || e.Label == "" || e.Consequence == "" {
			t.Fatalf("entry must carry key, label and a non-empty consequence: %+v", e)
		}
		if !strings.Contains(e.Consequence, ".") {
			t.Fatalf("consequence must be a sentence: %q", e.Consequence)
		}
		if Label(e.Key) != e.Label {
			t.Fatalf("label for %q = %q, want %q", e.Key, e.Label, Label(e.Key))
		}
	}
	if p.DefaultVertical != DefaultVertical {
		t.Fatalf("payload default_vertical = %q", p.DefaultVertical)
	}
}

// --- AC12c: the two remaining enforcement bars ---

func TestRecordedClassFollowsTheListTier(t *testing.T) {
	eng := &Engine{}
	eng.SetDefault(VerticalGeneral, Requirements(VerticalGeneral))
	if got := eng.Defaults[VerticalGeneral].Class; got != PermissionClassGeneralEvidence {
		t.Fatalf("general (non-credential-bearing) recorded class = %q, want general_evidence", got)
	}
	eng.SetDefault(VerticalHealthcare, Requirements(VerticalHealthcare))
	if got := eng.Defaults[VerticalHealthcare].Class; got != PermissionClassRegulatedEvidence {
		t.Fatalf("healthcare (credential-bearing) recorded class = %q, want regulated_evidence", got)
	}
	// Resolve's builtin records the class of the list's own tier too.
	rs, _ := (&Engine{}).Resolve(OverrideKey{Vertical: VerticalLegal}, "")
	if rs.Class != PermissionClassRegulatedEvidence {
		t.Fatalf("builtin legal recorded class = %q", rs.Class)
	}
	rs2, _ := (&Engine{}).Resolve(OverrideKey{Vertical: VerticalTutoring}, "")
	if rs2.Class != PermissionClassGeneralEvidence {
		t.Fatalf("builtin tutoring recorded class = %q, want general_evidence", rs2.Class)
	}
}

func TestCatalogueChangeDoesNotEditAShippedList(t *testing.T) {
	// The catalogue's one-change path ADDS a list; it never edits a
	// shipped list's requirement set. The served lists are copies, so a
	// caller cannot mutate the shipped table.
	before, _ := NamedRequirementList(ListProfessionalLicense)
	pool := NamedLists()
	pool[3].Requirements[0].Key = "MUTATED"
	pool[3].Requirements = append(pool[3].Requirements, EvidenceRequirement{Key: "injected", Label: "injected"})
	after, _ := NamedRequirementList(ListProfessionalLicense)
	if after.Requirements[0].Key != before.Requirements[0].Key || len(after.Requirements) != len(before.Requirements) {
		t.Fatalf("shipped list mutated through a copy: %+v", after.Requirements)
	}
	got := Requirements(VerticalHealthcare)
	got[0].Key = "MUTATED"
	if Requirements(VerticalHealthcare)[0].Key == "MUTATED" {
		t.Fatal("catalogue copy must be defensive")
	}
}

// --- AC14: industry_source never appears in the catalogue payload ---

func TestIndustrySourceIsNotPartOfTheCataloguePayload(t *testing.T) {
	p := CatalogueEndpointPayload()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "industry_source") {
		t.Fatalf("catalogue payload must not carry industry_source: %s", b)
	}
}
