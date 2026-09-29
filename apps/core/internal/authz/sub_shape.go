package authz

// TKT-141 F2 (2026-09-27): the SHARED (legacy) record authority runs
// on a POSITIVE ALLOWLIST of sub shapes. SUPERSEDED AS THE F2
// ACCEPTANCE BAR, RETAINED AS DEFENCE IN DEPTH — read this header
// with that in mind.
//
// LAYER ORDER (supervisor's adjudication of the CONFLICTED F2 row,
// which is not a rewrite of it): the PRIMARY F2 fix is the
// TENANCY-REASON rule in internal/server/record_grpc.go — a
// `tenant_id IS NULL` write requires a POSITIVELY established B1
// tenancy, and a bare ErrNoTenancy is a refusal (ruling 4 of 4,
// security DRI). This allowlist is the second layer and is kept: it
// fails closer (before the store, the limiters and the derivation),
// and it holds even if a future derivation handed a tenant-local sub
// a positive tenancy, which no sub-shape rule can prevent and no
// reason rule is asked to.
//
// THE DEFECT THIS FILE WAS WRITTEN AGAINST (history, now closed at
// the reason layer too)
//
// `RecordGRPCServer.PutRecord` (record_grpc.go) USED TO treat
// `authz.ErrNoTenancy` from the membership derivation as "this
// identity has no tenant — a B1 platform record", left `TenantID`
// nil, and wrote the verifier into the SHARED `public.opaque_records`
// table. Under ADR-025 that inference is only sound for subs the
// shared regime can justify, and a tenant-local `sub` is not one: it
// is 43 base64url characters, it has no `@`, it is not a UUID, and it
// lives in `tenant_{slug}.ident`, NOT in `public.memberships`. So the
// membership lookup missed, `ErrNoTenancy` was returned, and the C-side
// verifier became a SECOND AUTHORITY for a credential the tenant
// table already owns — the dual-authority class ADR-025:111 bans
// ("how the next auth bypass breeds").
//
// The chain is verified in both directions (TKT-141 F2 row): the
// `!ok` branch of `EnrollmentRecordServer.PutRecord`
// (enrollment_wiring.go) delegates to `s.inner.PutRecord` for exactly
// those non-email-shaped subs, and the gRPC surface then performs the
// tenant-less write. The bug was INERT while the transport carried no
// channel field, because a tenant-local sub could not reach the
// record path; it becomes REACHABLE the moment S3 starts presenting
// tenant-local subs there. Hence a fail-closed allowlist NOW, as S3's
// precondition.
//
// WHY AN ALLOWLIST AND NOT TENANT-LOCAL DETECTION
//
// The obvious alternative — "reject a sub that resolves to a tenant
// identity" — is not implementable at this boundary and would be
// unsafe if it were. A tenant-local sub is UNPROBEABLE without the
// tenant channel: the only table holding it is the tenant's own, and
// the channel does not exist on this surface yet (S2 follow-up 1;
// S3 owns it). A probe would have to guess which tenant schema to
// open, which is both a fan-out over every tenant (a cross-tenant
// timing oracle) and a read of tenant tables from a shared-regime
// request — the cross-regime confusion ADR-025:108 forbids. So this
// file does the only thing that can be done soundly here: SHRINK the
// legacy path to the shapes it can justify and fail everything else
// closed.
//
// WHAT THE ALLOWLIST IS
//
// Two shapes, and nothing else:
//
//   - EMAIL-SHAPED — the TKT-100/TKT-102 discriminator ("@" in the
//     subject). This is the C-side enrollment identity, and it is the
//     SAME predicate the enrollment wrapper routes on, so the gate can
//     never be stricter or looser than the routing decision.
//   - CANONICAL UUID — the B1/ops + legacy shared-row identity space
//     (subject.go's `resolveSubjectUID` parses a UUID sub straight
//     through, and every membership row is keyed by it).
//
// A fresh tenant-local `sub` is NEITHER, so it is a hard reject. That
// is deliberate and it is the fail-closed direction: until S3 adds the
// channel, a tenant-local sub must not reach the shared writer, and
// denying it is indistinguishable from any other rejected sub (one
// generic error, no tenancy-state disclosure).
//
// KNOWN, RECORDED CONSEQUENCE: a tenant-local sub is a hard reject at
// this surface until S3's channel-scoped path exists. That is not a
// regression of a working flow — S2 already recorded that a fresh
// C-side enrollment cannot complete a PAKE login until S3's
// channel-scoped verifier read, so no working C-side login depended
// on this writer in the first place.
//
// NOT GATED HERE, ON PURPOSE: the record STORE (records.go
// `PutRecord`) keeps its existing bounds check, and the read surface
// (`GetRecord`) keeps its own shape gate. The store is shared with the
// legacy flows this file does not own, and the READ writes nothing —
// the dual-authority hazard is a WRITE. S3 re-decides the read.

import (
	"strings"

	"github.com/google/uuid"
)

// EmailShapedSub reports whether sub is email-shaped: the TKT-100 /
// TKT-102 discriminator, an "@" somewhere in the subject. It is the
// canonical definition in the package — the enrollment routing
// decision (server/enrollment_wiring.go) and the allowlist below both
// call THIS function, so the gate and the router can never disagree
// about which subs are email identities.
//
// Preconditions (empty, overlong) are NOT this function's business:
// callers that need the full admission rule ask
// SharedRegimeSubAllowlisted.
func EmailShapedSub(sub string) bool {
	return strings.Contains(sub, "@")
}

// SharedRegimeSubAllowlisted reports whether the SHARED record
// authority may act on sub at all: an email-shaped identity or a
// canonical UUID, within MaxSubLen.
//
// It was the F2 fix's single rule while the write arm still inferred
// B1 from an error's absence; the reason rule in
// internal/server/record_grpc.go is now the primary gate, and this is
// the second layer (see the file header). Both call sites are kept:
// the gRPC server Signal dials directly (the load-bearing layer, since
// gating only the same-process wrapper would be bypassable) and the
// enrollment wrapper's routing decision, so the shared writer cannot
// be reached with a sub this package cannot justify.
//
// False is a REJECTION, never a hint: callers deny with their existing
// generic invalid-request error. The predicate deliberately says
// nothing about WHY a sub is not allowlisted beyond its public shape,
// so it cannot become an oracle (a probe learns only that the sub is
// not a shape the shared regime serves — the same answer for a
// tenant-local sub, for garbage, and for an overlong subject).
func SharedRegimeSubAllowlisted(sub string) bool {
	if sub == "" || len(sub) > MaxSubLen {
		return false
	}
	if EmailShapedSub(sub) {
		return true
	}
	return isCanonicalUUIDSub(sub)
}

// isCanonicalUUIDSub reports whether sub is a UUID in its canonical
// RFC 4122 rendering (8-4-4-4-12), hex case-insensitive.
//
// "Canonical" is the point, not decoration. google/uuid's Parse also
// accepts the 32-character unhyphenated form, the brace-wrapped form
// and the `urn:uuid:` form; none of those is what any Core code path
// mints (`uuid.New().String()`, the seeder, and the CLI all render
// canonical), so accepting them would widen the allowlist for shapes
// no client produces. The canonical form is additionally the one
// `uuid.Parse`-keyed storage and every membership row are written in,
// so the rule and the stored vocabulary agree.
// CanonicalUUIDSub is the exported form of isCanonicalUUIDSub, for
// callers OUTSIDE this package that must make the SAME
// operator-vs-tenant-scoped distinction at a door (TKT-202: the
// enrollment GetRecord wrapper decides whether a channel-less read is a
// B1/operator subject — anchor-keyed and legitimately channel-less — or
// a C-side subject that needs a channel).
//
// It is exported rather than reimplemented at the call site precisely so
// the canonical-form rule stays in ONE place: `uuid.Parse` alone also
// accepts the 32-character unhyphenated form, the brace-wrapped form and
// the `urn:uuid:` form, none of which any Core code path mints, so a
// caller that reached for uuid.Parse directly would silently widen the
// operator set and misroute those subs. Exported for that reason, not as
// a general-purpose UUID test.
func CanonicalUUIDSub(sub string) bool {
	return isCanonicalUUIDSub(sub)
}

func isCanonicalUUIDSub(sub string) bool {
	uid, err := uuid.Parse(sub)
	if err != nil {
		return false
	}
	return len(sub) == 36 && strings.EqualFold(uid.String(), sub)
}
