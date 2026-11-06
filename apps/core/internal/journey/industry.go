package journey

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// ValidIndustryKeys are the eight canonical keys; the write path rejects
// anything outside them (naming them) and stores only a canonical key.
func ValidIndustryKeys() []policy.Vertical {
	return policy.VerticalKeys()
}

// CanonicaliseIndustry maps a canonical key or retired alias to its
// canonical key. The empty value is substituted with the platform default.
func CanonicaliseIndustry(raw string) (string, error) {
	if raw == "" {
		return string(policy.DefaultVertical), nil
	}
	v, ok := policy.ParseVertical(raw)
	if !ok {
		return "", fmt.Errorf("industry %q is not valid; valid keys are: %s", raw, policy.ValidKeysString())
	}
	return string(v), nil
}

// PolicyChangeAudit is the tenancy-level audit record for a declaration
// or requirement-list change (actor, vertical/list before and after,
// permission class, timestamp).
type PolicyChangeAudit struct {
	At            time.Time
	Actor         string
	Class         policy.PermissionClass
	TenantID      uuid.UUID
	Action        string
	VerticalBefore string
	VerticalAfter  string
	ListBefore    string
	ListAfter     string
}

// TenancyAuditSink receives audit records (the caller persists to the
// tenancy's audit log; the engine caller's slice is the in-memory seam).
type TenancyAuditSink struct {
	Rows []PolicyChangeAudit
}

func (s *TenancyAuditSink) Record(r PolicyChangeAudit) {
	if s == nil {
		return
	}
	s.Rows = append(s.Rows, r)
}

// CheckIndustryChange validates a tenants.industry WRITE (door 3):
// actor binding is the bound session (authorizeRow); this gate applies
// the tier in force ordering, the empty-tier rule and the interim refusal.
// current "" is a FIRST declaration (permitted). class is the caller's
// self-asserted parameter.
func CheckIndustryChange(currentRaw, newRaw, actor string, class policy.PermissionClass, tenantID uuid.UUID, sink *TenancyAuditSink) (string, error) {
	record := func(action string, before, after string) {
		sink.Record(PolicyChangeAudit{At: time.Now().UTC(), Actor: actor, Class: class, TenantID: tenantID, Action: action, VerticalBefore: before, VerticalAfter: after})
	}
	canon, err := CanonicaliseIndustry(newRaw)
	if err != nil {
		record("industry_change_denied_unknown", currentRaw, newRaw)
		return "", err
	}
	if currentRaw == "" {
		return canon, nil
	}
	cur, _ := policy.ParseVertical(currentRaw)
	next, _ := policy.ParseVertical(canon)
	if cur == next {
		return canon, nil
	}
	if policy.InterimRefusalInForce {
		record("industry_change_refused_interim", currentRaw, canon)
		return "", policy.ErrInterimRefusal
	}
	prevKey := policy.ListKeyForVertical(cur)
	nextKey := policy.ListKeyForVertical(next)
	prevTier, _ := policy.Strictness(prevKey)
	nextTier, _ := policy.Strictness(nextKey)
	prevList, _ := policy.NamedRequirementList(prevKey)
	if nextTier < prevTier {
		if nextTier == 0 {
			record("industry_relaxation_onto_empty_denied", currentRaw, canon)
			return "", policy.ErrRelaxationOntoEmpty
		}
		if class != policy.ClassForRequirements(prevList.Requirements) {
			record("industry_change_denied_class_gate", currentRaw, canon)
			return "", policy.ErrInsufficientPermissionClass
		}
	} else if nextTier == prevTier {
		if class != policy.ClassForRequirements(prevList.Requirements) {
			record("industry_change_denied_class_gate", currentRaw, canon)
			return "", policy.ErrInsufficientPermissionClass
		}
	}
	record("industry_changed", currentRaw, canon)
	return canon, nil
}

// SetRequirementList is the tenants.requirement_list writer (door 2):
// the shipped list only, no relaxation onto the empty tier, the class
// gate by the tier in force, and the interim refusal. NULL/empty newKey
// means "no selected list" (never "the empty list").
func SetRequirementList(currentKey, newKey, actor string, class policy.PermissionClass, tenantID uuid.UUID, vertical policy.Vertical, sink *TenancyAuditSink) (string, error) {
	record := func(action string, before, after string) {
		sink.Record(PolicyChangeAudit{At: time.Now().UTC(), Actor: actor, Class: class, TenantID: tenantID, Action: action, ListBefore: before, ListAfter: after})
	}
	if newKey == "" {
		record("requirement_list_cleared", currentKey, "")
		return "", nil
	}
	if _, ok := policy.NamedRequirementList(policy.RequirementListKey(newKey)); !ok {
		record("requirement_list_denied_unknown", currentKey, newKey)
		return "", policy.ErrUnknownRequirementList
	}
	// In-force key: current selected, else the catalogue entry's list.
	inForce := policy.RequirementListKey(currentKey)
	if inForce == "" {
		inForce = policy.ListKeyForVertical(vertical)
	}
	if policy.InterimRefusalInForce {
		record("requirement_list_refused_interim", currentKey, newKey)
		return "", policy.ErrInterimRefusal
	}
	prevTier, _ := policy.Strictness(inForce)
	targetTier, _ := policy.Strictness(policy.RequirementListKey(newKey))
	prevList, _ := policy.NamedRequirementList(inForce)
	if targetTier < prevTier {
		if targetTier == 0 {
			record("requirement_list_relaxation_onto_empty_denied", currentKey, newKey)
			return "", policy.ErrRelaxationOntoEmpty
		}
		if class != policy.ClassForRequirements(prevList.Requirements) {
			record("requirement_list_denied_class_gate", currentKey, newKey)
			return "", policy.ErrInsufficientPermissionClass
		}
	} else if targetTier == prevTier && inForce != policy.RequirementListKey(newKey) {
		if class != policy.ClassForRequirements(prevList.Requirements) {
			record("requirement_list_denied_class_gate", currentKey, newKey)
			return "", policy.ErrInsufficientPermissionClass
		}
	}
	record("requirement_list_changed", currentKey, newKey)
	return newKey, nil
}
