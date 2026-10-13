package policy

import (
	"errors"
	"time"
)

// PermissionClass scopes a B2 override act. Relaxing a regulated evidence
// requirement is a DIFFERENT permission from relaxing a non-regulated one
// (TKT-103 sovereignty row 2026-10-05): one flag would silently grant the
// licensed-practice claim this ticket cannot settle, and the audit could not
// distinguish the two acts.
type PermissionClass string

const (
	// PermissionClassGeneralEvidence relaxes non-regulated requirements only.
	PermissionClassGeneralEvidence PermissionClass = "general_evidence"
	// PermissionClassRegulatedEvidence relaxes regulated requirements.
	PermissionClassRegulatedEvidence PermissionClass = "regulated_evidence"
)

// ErrInsufficientPermissionClass denies a B2 override that relaxes a
// regulated vertical without the regulated class. Fail-closed.
var ErrInsufficientPermissionClass = errors.New("policy: override requires regulated_evidence permission class")

// RequirementSet is one resolved requirement list plus who set it. SetBy is
// "b1" for platform defaults or "b2:<tenant-id>" for tenant overrides — the
// who-set-it record (AC4). This is the precedence-engine requirement
// config, a separate entity from per-membership verification state per the
// database-lead ruling (verified_by on the row answers who verified THIS
// provider; this answers who set WHICH requirement at WHICH class).
type RequirementSet struct {
	Vertical     Vertical
	Requirements []EvidenceRequirement
	SetBy        string
	Class        PermissionClass
	SetAt        time.Time
}

// AuditEntry records one precedence act so the audit can distinguish a
// regulated relaxation from a non-regulated one by Class.
type AuditEntry struct {
	At       time.Time
	Actor    string
	Class    PermissionClass
	Vertical Vertical
	Action   string
	PrevLen  int
	NextLen  int
}

// Engine resolves B1-set defaults vs B2 overrides. Pure data resolution,
// no I/O; Now is injectable for tests.
type Engine struct {
	Defaults  map[Vertical]RequirementSet
	Overrides map[Vertical]RequirementSet
	Audit     []AuditEntry
	Now       func() time.Time
}

func (e *Engine) clock() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

// SetDefault records a B1 platform default for v.
func (e *Engine) SetDefault(v Vertical, reqs []EvidenceRequirement) {
	if e.Defaults == nil {
		e.Defaults = map[Vertical]RequirementSet{}
	}
	cp := append([]EvidenceRequirement(nil), reqs...)
	e.Defaults[v] = RequirementSet{Vertical: v, Requirements: cp, SetBy: "b1", Class: PermissionClassRegulatedEvidence, SetAt: e.clock()}
	e.Audit = append(e.Audit, AuditEntry{At: e.clock(), Actor: "b1", Class: PermissionClassRegulatedEvidence, Vertical: v, Action: "set_default", NextLen: len(cp)})
}

// SetOverride records a B2 tenant-admin override for v in tenant scope.
// actor must read "b2:<tenant-id>". A regulated vertical demands the
// regulated class; anything else fails closed with
// ErrInsufficientPermissionClass and records the denial in the audit.
func (e *Engine) SetOverride(actor string, class PermissionClass, v Vertical, reqs []EvidenceRequirement) error {
	if IsRegulated(v) && class != PermissionClassRegulatedEvidence {
		e.Audit = append(e.Audit, AuditEntry{At: e.clock(), Actor: actor, Class: class, Vertical: v, Action: "override_denied", PrevLen: len(e.Resolve(v).Requirements), NextLen: len(reqs)})
		return ErrInsufficientPermissionClass
	}
	if e.Overrides == nil {
		e.Overrides = map[Vertical]RequirementSet{}
	}
	prev := e.Resolve(v)
	cp := append([]EvidenceRequirement(nil), reqs...)
	e.Overrides[v] = RequirementSet{Vertical: v, Requirements: cp, SetBy: actor, Class: class, SetAt: e.clock()}
	e.Audit = append(e.Audit, AuditEntry{At: e.clock(), Actor: actor, Class: class, Vertical: v, Action: "set_override", PrevLen: len(prev.Requirements), NextLen: len(cp)})
	return nil
}

// Resolve returns the effective requirement set for v: the B2 override when
// present, else the B1 default, else the vertical vocabulary table itself.
func (e *Engine) Resolve(v Vertical) RequirementSet {
	if o, ok := e.Overrides[v]; ok {
		return o
	}
	if d, ok := e.Defaults[v]; ok {
		return d
	}
	return RequirementSet{Vertical: v, Requirements: Requirements(v), SetBy: "b1:builtin", Class: PermissionClassRegulatedEvidence, SetAt: e.clock()}
}
