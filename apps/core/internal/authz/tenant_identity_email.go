package authz

// TKT-202 (implementation): an EMAIL identity must be findable in its
// tenant, without the client ever holding a tenant-local identifier.
//
// THE SHAPE OF THE FIX. The ceremony mints a fresh 43-char tenant-local
// login identifier and stores it as `tenant_{slug}.ident.sub`. That value
// is the channeled read's lookup key — but nothing delivers it to the
// client, and the web client presents an EMAIL. So the read could not
// find what the write produced.
//
// The obvious repair (hand the identifier to the browser) is NOT taken,
// and deliberately so. ADR-025:47 states the C-side login start point as
// "email + tenant context, no global lookup", and ADR-025:29/:67 make the
// tenant-local `sub` a per-ceremony secret that is never recycled. A
// proto field carrying it would be a new credential-shaped value crossing
// the wire to a browser, on a contract (`PutRecordResponse`) that today
// has zero fields — a protocol change to a security surface, for a
// resolution the server can do entirely on its own.
//
// The resolution, all server-side:
//
//	email --HMAC--> tag --sha(tenant_id, tag)--> tenant_{slug}.ident.user_id
//	      (canonical; the anchor row is NOT consulted)
//	      on sha miss ONLY: tag --anchor public.users.id--> v5 derive
//	      --> tenant_{slug}.ident (legacy rows, retired by TKT-347c)
//
// The anchor is consulted for ROUTING ONLY on the legacy fallback, never
// for the verifier. The stored anchor↔tenant link still does not exist:
// `DeriveTenantUserID` is a one-way v5 UUID over (anchor id, channel
// scope), computed on demand
// and persisted nowhere (TKT-141 S1 — and the recomputability residual is
// recorded at `DeriveTenantUserID`). This is exactly the routing role
// ADR-025:75 gives `public.users`, and the "no global lookup" clause is
// satisfied because the VERIFIER — the thing a global lookup would
// return — is only ever read from the tenant's own table.
//
// The OPAQUE ceremony is untouched: it is password-only on both sides
// (`startOpaqueLogin(password)`), so the `sub` was always just a record
// lookup key and never an input bound into the KSF. That is what makes
// re-keying the lookup legitimate rather than a break.

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// BlindIndexProvider exposes a repository's HMAC capability to the
// resolution helpers below, which take a MembershipRepository rather than
// widening it.
//
// It is a separate narrow capability — the pii.go interface pattern —
// precisely because widening MembershipRepository would couple every
// future implementation (and every test double) to the Transit seam. A
// repository that cannot HMAC fails the email branch CLOSED
// (ErrRecordStoreUnavailable); it never falls back to a plaintext email
// lookup, which would defeat the cutover the read switch declares.
type BlindIndexProvider interface {
	BlindIndexer() BlindIndexer
}

// TenantIdentityForEmailInChannel resolves an email identity to its
// tenant-local identity inside ONE channel, and returns that identity
// with its ACTIVE roles.
//
// Resolution is sha-first: email → blind tag → sha(tenant, tag) → ident.
// The anchor is NOT read on that branch. Only an ErrTenantIdentityNotFound
// from the sha read opens the v5 legacy fallback (anchor → v5 derive →
// ident) for rows written before sha became canonical. The shared resolver
// serves BOTH login legs — ResolveRecordEmailInChannel and
// TenantIdentityInChannel — so neither can drift into a second policy.
//
// The role list is not incidental: it is the tenancy gate. An `ident` row
// whose membership was revoked resolves to a known identifier with no
// grant, which is the same "no tenancy to mint" case a membership-less
// shared-regime subject produces — so a revoked or never-granted identity
// is indistinguishable here from an unknown one.
//
// Every miss and every failure collapses onto ErrTenantIdentityNotFound
// EXCEPT a transport failure, which is ErrTenancyUnavailable. That split
// is load-bearing: an outage must fail closed as UNAVAILABLE rather than
// masquerade as an unknown subject, exactly as `resolveRecordInChannel`
// does.
func TenantIdentityForEmailInChannel(ctx context.Context, ch TenantChannel, email string, indexer BlindIndexer, repo MembershipRepository) (TenantIdentity, error) {
	if ch.IsZero() {
		return TenantIdentity{}, ErrNoTenantChannel
	}
	if email == "" {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	store, ok := repo.(TenantIdentityStore)
	if !ok || store == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository lacks tenant identity lookup", ErrTenancyUnavailable)
	}
	if indexer == nil {
		return TenantIdentity{}, fmt.Errorf("%w: no blind index capability for email resolution", ErrTenancyUnavailable)
	}
	tagRepo, ok := repo.(BlindIndexUserResolver)
	if !ok {
		return TenantIdentity{}, fmt.Errorf("%w: repository lacks blind-index lookup", ErrTenancyUnavailable)
	}

	// Step 1 — the email becomes an opaque tag. The plaintext email is
	// never used as a query value past this line.
	tag, err := indexer.BlindIndexEmailLookup(ctx, NormalizeEmail(email))
	if err != nil {
		return TenantIdentity{}, fmt.Errorf("%w: blind index hmac: %v", ErrTenancyUnavailable, err)
	}
	if tag == "" {
		return TenantIdentity{}, fmt.Errorf("%w: blind index returned empty tag", ErrTenancyUnavailable)
	}

	// Step 2 — CANONICAL sha branch. The opaque tag plus this tenant is
	// the whole key: THE ANCHOR ROW IS NOT CONSULTED. Rows written with
	// the sha derivation (auto-release, TKT-396) resolve here directly,
	// even when no anchor row exists at all.
	shaID := DeriveAutoReleaseUserID(ch.TenantID.String(), tag)
	ident, err := store.LookupIdentityByUserID(ctx, ch, shaID)
	switch {
	case err == nil:
		if len(ident.Roles) == 0 {
			// A revoked/never-granted sha identity is a total miss. Only
			// a sha-side NOT-FOUND opens the legacy fallback, so this
			// denial stays byte-identical to every other miss.
			return TenantIdentity{}, ErrTenantIdentityNotFound
		}
		ident.TenantID = ch.TenantID
		return ident, nil
	case errors.Is(err, ErrTenantIdentityNotFound):
		// The sha key is absent: the v5 fallback below serves only
		// pre-existing rows. No anchor was read on the success path.
	default:
		return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}

	// Step 3 — LEGACY v5 fallback, entered ONLY on a sha-side not-found.
	// The anchor is looked up exactly ONCE, for routing only (ADR-025 §6).
	anchorID, err := tagRepo.LookupUserIDByBlindIndex(ctx, tag)
	switch {
	case err == nil:
	case errors.Is(err, ErrUserNotFound):
		return TenantIdentity{}, ErrTenantIdentityNotFound
	default:
		return TenantIdentity{}, fmt.Errorf("%w: anchor lookup: %v", ErrTenancyUnavailable, err)
	}
	if anchorID == uuid.Nil {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}

	// Step 4 — one-way v5 derivation to this tenant's user id, then the
	// identity inside the tenant only. The derivation is the boundary:
	// the same human in another tenant derives a DIFFERENT id, so a
	// lookup here cannot see them.
	tenantUserID, err := DeriveTenantUserID(anchorID, ch)
	if err != nil {
		return TenantIdentity{}, err
	}
	ident, err = store.LookupIdentityByUserID(ctx, ch, tenantUserID)
	switch {
	case err == nil:
		// Fall through to the single grant gate below: a known anchor
		// with no identity in THIS tenant is the ordinary state for a
		// B1 operator or a human who has not joined, and must read
		// exactly like a wholly unknown email (no membership oracle).
	case errors.Is(err, ErrTenantIdentityNotFound):
		return TenantIdentity{}, ErrTenantIdentityNotFound
	default:
		return TenantIdentity{}, fmt.Errorf("%w: %v", ErrTenancyUnavailable, err)
	}
	if len(ident.Roles) == 0 {
		// A known identifier with no active grant: no tenancy, and the
		// same denial a membership-less subject gets.
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	ident.TenantID = ch.TenantID
	return ident, nil
}

// ResolveRecordEmailInChannel serves the OPAQUE verifier for an email
// identity out of the channel's OWN `ident` table.
//
// It never references OpaqueRecordStore. That is the whole point: a
// C-side verifier lives in exactly one place, and a read that reached
// anywhere else would either answer "does this human exist elsewhere"
// (the disclosure class ADR-025:35 forbids) or create a second authority
// for one credential (ADR-025:111). A repository without the tenant
// identity capability fails closed UNAVAILABLE — never a fall-through to
// the shared table.
//
// The verifier bytes themselves are read through `GetTenantVerifier` —
// the SAME capability, and the same grant-agnostic by-loginID read, that
// the sub-keyed channeled path uses. Email resolution only decides WHICH
// identity to read; it does not introduce a second way to read one. That
// keeps a single implementation and a single set of pins behind "the
// channeled verifier read", instead of a second implementation that
// could drift from the first.
//
// A miss returns the indistinguishable dummy (found=false, no bytes, no
// tenant) at constant-time cost, matching `resolveRecordInChannel`, so
// unknown-sub timing tracks known-sub by construction.
func ResolveRecordEmailInChannel(ctx context.Context, ch TenantChannel, email string, indexer BlindIndexer, repo MembershipRepository) (*RecordResolution, error) {
	start := time.Now()

	ident, err := TenantIdentityForEmailInChannel(ctx, ch, email, indexer, repo)
	found := false
	switch {
	case err == nil:
		found = true
	case errors.Is(err, ErrTenantIdentityNotFound):
		// The dummy path below.
	case errors.Is(err, ErrNoTenantChannel):
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, err)
	default:
		// ErrTenancyUnavailable and anything else: an outage or a wiring
		// bug must fail LOUD. Reporting it as an unknown subject would
		// turn a fixable deployment fault into a silent, permanent
		// login failure that looks exactly like a wrong password.
		return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, err)
	}

	var served []byte
	if found {
		reader, ok := repo.(TenantVerifierReader)
		if !ok || reader == nil {
			return nil, fmt.Errorf("%w: repository lacks the tenant verifier read", ErrRecordStoreUnavailable)
		}
		verifier, vErr := reader.GetTenantVerifier(ctx, ch, ident.LoginID)
		switch {
		case vErr == nil:
			served = verifier
		case errors.Is(vErr, ErrTenantIdentityNotFound):
			// The identity resolved but its verifier row did not. Treated
			// as a miss, not an error: a ceremony that wrote `ident` and
			// `memberships` without a verifier must read as "no
			// credential here", never as an outage.
			found = false
		default:
			return nil, fmt.Errorf("%w: %v", ErrRecordStoreUnavailable, vErr)
		}
	}

	if !found {
		// Dummy path: the same constant-time cost discipline as
		// resolveRecordInChannel, so an unknown email's timing tracks a
		// known one by construction. The compare is against itself —
		// its purpose is cost, not a decision.
		dummy := make([]byte, DummyRecordLen)
		for i := range dummy {
			dummy[i] = byte(i * 31)
		}
		if subtle.ConstantTimeCompare(dummy, dummy) != 1 {
			return nil, fmt.Errorf("%w: dummy compare failed", ErrRecordStoreUnavailable)
		}
	}

	out := &RecordResolution{
		Tenant:  "",
		IsB1:    false,
		Found:   found,
		Outcome: RecordNotFound,
		Elapsed: time.Since(start),
	}
	if found {
		out.Outcome = RecordFound
		out.Tenant = ident.TenantID.String()
		out.Record = append([]byte(nil), served...)
	}
	return out, nil
}
