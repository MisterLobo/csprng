package authz

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Email-identity → UUID-subject resolution (TKT-100).
//
// Defect background: web forms identify by email (the login form
// binds the raw Email input as the OPAQUE `sub`, and records enroll
// email-keyed under `opaque_records.sub`), while DeriveTenancy
// hard-required `uuid.Parse(sub)` — so every email-identified user
// authenticated at the PAKE layer yet denied at exchange/mint time.
// This file resolves the email identity to the platform UUID at the
// exchange/mint boundary, keeping the email UX on the forms and
// UUIDs in tokens/memberships.
//
// Placement (single point): resolveSubjectUID is called by
// DeriveTenancy (mint.go) and MintForAssertion (signal_envelope.go).
// Both callers therefore see the same canonical UID from one lookup:
// ResolveRecord inherits the fix through DeriveTenancy (its tenant
// gate and dummy discipline are untouched), and MintForAssertion
// mints the resolved UUID (never the raw email) so tokens stay
// UUID-shaped for GetMemberships downstream. No caller passes the
// raw assertion subject to MintCoreJWT anymore.
//
// The OPAQUE record key scheme is UNCHANGED: record store lookups
// stay byte-exact (the PAKE identifier must match enrollment
// exactly); only the users-table identity lookup folds case.

// ErrUserNotFound is returned by MembershipRepository
// implementations when no user row exists for the presented email.
// resolveSubjectUID maps it onto ErrNoTenancy (the dummy path —
// indistinguishable from an unknown UUID subject), never onto the
// wire: handlers collapse ErrNoTenancy to found=false / the generic
// denial, so no email oracle exists. Any other lookup error maps
// onto ErrTenancyUnavailable (fail-closed, never "unknown user").
var ErrUserNotFound = errors.New("authz: user not found")

// NormalizeEmail canonicalises a human-presented email sub for the
// users-table lookup: trim surrounding whitespace, lowercase all of
// it.
//
// Rule rationale (recorded per TKT-100: the rule must match
// enrollment): no layer upstream normalizes today — the web login
// form binds the raw field value, the gateway performs no email
// folding, and Signal treats `sub` as opaque bytes — so enrollment
// stores the raw form string as the OPAQUE record key and the record
// lookup MUST stay byte-exact. Only this identity resolution folds
// case, and both repository implementations apply the same fold
// (InMemory keys SeedUser rows by NormalizeEmail; the Bun lookup
// compares LOWER(email) = LOWER($1)), so legacy mixed-case users
// rows still resolve instead of flapping per typed case.
//
// Deliberately NOT folded: plus-addressing (user+tag@x and user@x
// are distinct delivery identities — stripping the tag would merge
// distinct users), dots, or internationalised domain mapping (out
// of scope; the fold must stay identical on both impls, and
// strings.ToLower is the shared primitive).
//
// Residual CLOSED by TKT-102: the enrollment unit (enrollment.go)
// stores NormalizeEmail(email) as the OPAQUE record key, and
// ResolveRecord folds email-shaped ("@"-containing) subs identically
// at lookup (records.go lookupKey) — so enrollment and login keys
// agree case-insensitively and the mixed-case fork cannot occur for
// unit-written rows. Pre-unit legacy rows keyed under non-normalized
// forms need re-enrollment (none observed — TKT-101 evidence shows
// uniformly lowercase keys).
func NormalizeEmail(sub string) string {
	return strings.ToLower(strings.TrimSpace(sub))
}

// resolveSubjectUID maps the validated assertion/record subject to
// the platform user UUID every downstream lookup is keyed by.
//
//   - UUID-shaped subjects return as-is (zero behaviour change for
//     existing UUID-identified subjects, including the nil-repo
//     precedence below).
//   - Anything else is treated as an email identity and resolved
//     through MembershipRepository.LookupUserIDByEmail under the
//     NormalizeEmail rule. Unknown emails collapse onto ErrNoTenancy
//     (the dummy path — indistinguishable from an unknown UUID
//     subject or a failed login); lookup failures collapse onto
//     ErrTenancyUnavailable (fail-closed, never "unknown user").
//   - A nil repo with a non-UUID sub denies with ErrNoTenancy,
//     preserving DeriveTenancy's historical precedence (the UUID
//     parse error won over the nil-repo check before this branch
//     existed).
//   - A contract-violating (Nil, nil) lookup result is treated as a
//     miss (fail-closed: mint nothing on ambiguity).
func resolveSubjectUID(ctx context.Context, sub string, repo MembershipRepository) (uuid.UUID, error) {
	if uid, err := uuid.Parse(sub); err == nil {
		return uid, nil
	}
	if repo == nil {
		return uuid.Nil, fmt.Errorf("%w: sub is not a UUID", ErrNoTenancy)
	}
	email := NormalizeEmail(sub)
	if email == "" {
		return uuid.Nil, fmt.Errorf("%w: sub is not a UUID", ErrNoTenancy)
	}
	uid, err := repo.LookupUserIDByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return uuid.Nil, fmt.Errorf("%w: unknown email subject", ErrNoTenancy)
		}
		return uuid.Nil, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}
	if uid == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: unknown email subject", ErrNoTenancy)
	}
	return uid, nil
}
