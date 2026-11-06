package policy

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// PermissionClass scopes a B2 override act. The class follows the tier of
// the list IN FORCE before the override (ADR-038 D6b), never the name.
type PermissionClass string

const (
	PermissionClassGeneralEvidence   PermissionClass = "general_evidence"
	PermissionClassRegulatedEvidence PermissionClass = "regulated_evidence"
)

var (
	// ErrInsufficientPermissionClass denies a relaxation/swap without the
	// class implied by the tier in force. Fail-closed.
	ErrInsufficientPermissionClass = errors.New("policy: override requires the permission class implied by the tier in force")
	// ErrUnparseableActor denies an actor not of the pinned form b2:<uuid>.
	ErrUnparseableActor = errors.New("policy: actor must be of the form b2:<tenancy-uuid>")
	// ErrActorNotBound denies an actor whose tenancy is not the tenancy
	// named in the override key.
	ErrActorNotBound = errors.New("policy: actor is not bound to the tenancy named in the override key")
	// ErrUnknownRequirementList denies a selection naming a list outside
	// the five shipped named lists.
	ErrUnknownRequirementList = errors.New("policy: requirement list is not one of the shipped named lists")
	// ErrRelaxationOntoEmpty denies a relaxation landing on the empty tier.
	ErrRelaxationOntoEmpty = errors.New("policy: relaxation onto the empty requirement list is refused")
	// ErrInterimRefusal is the interim refusal while the sweep has not
	// landed (AC13). Deleted with the sweep (AC10).
	ErrInterimRefusal = errors.New("policy: resolved list change refused while the interim refusal is in force")
)

// InterimRefusalInForce is true until the sweep lands. It is the flip
// point AC10 deletes (AC13) — see TestInterimRefusalIsDeletedWithTheSweep.
var InterimRefusalInForce = true

// OverrideUnreachableFromRequests records the interim rule: until the grant
// procedure exists, SetOverride must not be reachable from any request path.
// No HTTP handler in this module calls SetOverride (AC5b).
const OverrideUnreachableFromRequests = true

// RequirementSet is one resolved requirement list plus who set it.
type RequirementSet struct {
	Vertical     Vertical
	Requirements []EvidenceRequirement
	SetBy        string
	Class        PermissionClass
	SetAt        time.Time
	// ListKey is the named-list key this set was derived from.
	ListKey RequirementListKey
	// TenantID is set on overrides (the tenancy the override belongs to).
	TenantID uuid.UUID
}

// AuditEntry records one precedence act.
type AuditEntry struct {
	At       time.Time
	Actor    string
	Class    PermissionClass
	Vertical Vertical
	Action   string
	PrevLen  int
	NextLen  int
	// ListKeyBefore/After name the named lists before/after the act.
	ListKeyBefore RequirementListKey
	ListKeyAfter  RequirementListKey
	TenantID      uuid.UUID
}

// OverrideKey is the composite (tenancy, vertical) override key.
type OverrideKey struct {
	TenantID uuid.UUID
	Vertical Vertical
}

// Override is one persisted override row, as the caller supplies it to
// HydrateOverrides.
type Override struct {
	Key     OverrideKey
	ListKey RequirementListKey
	Actor   string
	At      time.Time
}

// Engine resolves B1-set defaults vs B2 overrides. ONE engine holds the
// global Defaults plus Overrides keyed (tenancy, vertical).
type Engine struct {
	mu        sync.RWMutex
	Defaults  map[Vertical]RequirementSet
	Overrides map[OverrideKey]RequirementSet
	Audit     []AuditEntry
	Now       func() time.Time
}

func (e *Engine) clock() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

// ClassForRequirements is the class implied by a list's own tier:
// general_evidence for non-credential-bearing, regulated_evidence for
// credential-bearing.
func ClassForRequirements(reqs []EvidenceRequirement) PermissionClass {
	if IsCredentialBearing(reqs) {
		return PermissionClassRegulatedEvidence
	}
	return PermissionClassGeneralEvidence
}

// strictnessOf derives the tier of a resolved set.
func strictnessOf(rs RequirementSet) int {
	if rs.ListKey != "" {
		if s, ok := Strictness(rs.ListKey); ok {
			return s
		}
	}
	// Fall back to key-set shape for sets built without a ListKey.
	switch {
	case len(rs.Requirements) == 0:
		return 0
	case IsCredentialBearing(rs.Requirements):
		return 3
	default:
		return 1
	}
}

// setFromList builds a RequirementSet derived from the catalogue list key.
func (e *Engine) setFromList(v Vertical, key RequirementListKey, setBy string, tenantID uuid.UUID) RequirementSet {
	l, _ := NamedRequirementList(key)
	return RequirementSet{
		Vertical:     v,
		Requirements: append([]EvidenceRequirement(nil), l.Requirements...),
		SetBy:        setBy,
		Class:        ClassForRequirements(l.Requirements),
		SetAt:        e.clock(),
		ListKey:      key,
		TenantID:     tenantID,
	}
}

// SetDefault records a B1 platform default for v. The recorded class is
// the class implied by the list's own tier.
func (e *Engine) SetDefault(v Vertical, reqs []EvidenceRequirement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Defaults == nil {
		e.Defaults = map[Vertical]RequirementSet{}
	}
	cp := append([]EvidenceRequirement(nil), reqs...)
	cls := ClassForRequirements(cp)
	e.Defaults[v] = RequirementSet{Vertical: v, Requirements: cp, SetBy: "b1", Class: cls, SetAt: e.clock(), ListKey: ListKeyForVertical(v)}
	e.Audit = append(e.Audit, AuditEntry{At: e.clock(), Actor: "b1", Class: cls, Vertical: v, Action: "set_default", NextLen: len(cp)})
}

// audit appends a tenancy-level audit entry (caller holds the write lock).
func (e *Engine) audit(actor string, class PermissionClass, key OverrideKey, action string, prev, next RequirementSet) {
	e.Audit = append(e.Audit, AuditEntry{
		At: e.clock(), Actor: actor, Class: class, Vertical: key.Vertical, Action: action,
		PrevLen: len(prev.Requirements), NextLen: len(next.Requirements),
		ListKeyBefore: prev.ListKey, ListKeyAfter: next.ListKey, TenantID: key.TenantID,
	})
}

// resolveLocked is the lock-free resolve; the caller holds at least the
// read lock. The bool is the override HIT signal: false = override MISS
// (caller should hydrate, then re-resolve). Resolve never hydrates.
func (e *Engine) resolveLocked(key OverrideKey, selected RequirementListKey) (RequirementSet, bool) {
	if o, ok := e.Overrides[key]; ok {
		return o, true
	}
	if d, ok := e.Defaults[key.Vertical]; ok {
		_ = d // rung 1 missed; fall through to selected/catalogue
	}
	if selected != "" {
		if _, ok := NamedRequirementList(selected); ok {
			return e.setFromList(key.Vertical, selected, "tenant_selected", key.TenantID), false
		}
	}
	if d, ok := e.Defaults[key.Vertical]; ok {
		return d, false
	}
	return e.setFromList(key.Vertical, ListKeyForVertical(key.Vertical), "b1:builtin", key.TenantID), false
}

// Resolve returns the effective requirement set for (tenancy, vertical):
// (1) the engine override, (2) the tenancy's selected list, (3) the
// catalogue entry for the declared vertical. Pure: reads no store.
func (e *Engine) Resolve(key OverrideKey, selected RequirementListKey) (RequirementSet, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.resolveLocked(key, selected)
}

// HydrateOverrides rehydrates the shared Overrides map from the RESOLVING
// TENANCY's own override store (one schema-scoped read). It takes the
// WRITE lock. The caller drives resolve -> miss -> hydrate -> re-resolve.
func (e *Engine) HydrateOverrides(tenantID uuid.UUID, rows []Override) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Overrides == nil {
		e.Overrides = map[OverrideKey]RequirementSet{}
	}
	for _, r := range rows {
		if r.Key.TenantID != tenantID {
			continue
		}
		if _, ok := NamedRequirementList(r.ListKey); !ok {
			continue
		}
		e.Overrides[r.Key] = e.setFromList(r.Key.Vertical, r.ListKey, r.Actor, tenantID)
	}
}

// SetOverride writes Overrides[key] with the requirement set DERIVED from
// the named list key (never caller-supplied). Rules, in order:
// interim refusal (AC13), pinned actor form, actor bound to key.TenantID,
// shipped list only, no relaxation onto the empty tier, class gate on
// relaxation/swap by the tier IN FORCE. Every refusal is audited.
func (e *Engine) SetOverride(actor string, class PermissionClass, key OverrideKey, selected RequirementListKey, list RequirementListKey) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	prev, _ := e.resolveLocked(key, selected)

	if InterimRefusalInForce {
		e.audit(actor, class, key, "override_refused_interim", prev, prev)
		return ErrInterimRefusal
	}
	parsed, ok := ParseActor(actor)
	if !ok {
		e.audit(actor, class, key, "override_denied_unparseable_actor", prev, prev)
		return ErrUnparseableActor
	}
	if parsed != key.TenantID {
		e.audit(actor, class, key, "override_denied_foreign_actor", prev, prev)
		return ErrActorNotBound
	}
	target, ok := NamedRequirementList(list)
	if !ok {
		e.audit(actor, class, key, "override_denied_unknown_list", prev, prev)
		return ErrUnknownRequirementList
	}
	prevTier := strictnessOf(prev)
	targetTier := target.Strictness

	if targetTier < prevTier {
		// Relaxation.
		if targetTier == 0 {
			e.audit(actor, class, key, "override_denied_relaxation_onto_empty", prev, prev)
			return ErrRelaxationOntoEmpty
		}
		if class != ClassForRequirements(prev.Requirements) {
			e.audit(actor, class, key, "override_denied_class_gate", prev, prev)
			return ErrInsufficientPermissionClass
		}
	} else if targetTier == prevTier && prev.ListKey != list {
		// Swap: same tier, different list — the tier IN FORCE governs.
		if class != ClassForRequirements(prev.Requirements) {
			e.audit(actor, class, key, "override_denied_class_gate", prev, prev)
			return ErrInsufficientPermissionClass
		}
	}
	// Tightening needs no class.

	if e.Overrides == nil {
		e.Overrides = map[OverrideKey]RequirementSet{}
	}
	next := e.setFromList(key.Vertical, list, actor, key.TenantID)
	e.Overrides[key] = next
	e.audit(actor, class, key, "set_override", prev, next)
	return nil
}

// ParseActor parses the pinned actor format "b2:" + tenancy uuid.
func ParseActor(actor string) (uuid.UUID, bool) {
	s, ok := strings.CutPrefix(actor, "b2:")
	if !ok {
		return uuid.UUID{}, false
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, false
	}
	return u, true
}

// AuditActions returns the audit action names in order (test seam).
func (e *Engine) AuditActions() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]string, 0, len(e.Audit))
	for _, a := range e.Audit {
		out = append(out, a.Action)
	}
	return out
}
