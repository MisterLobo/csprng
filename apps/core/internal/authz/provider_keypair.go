package authz

import (
	"context"
	"errors"
)

// Provider long-term keypair provisioning refusal seam (TKT-051o).
//
// The store path resolves the caller's own provider row from the
// validated claim (`claims.Subject`) only — no request field selects a
// row, so a caller can never name another provider's row. Until the
// provider-row ownership linkage lands (TKT-125p), the production
// lookup is a stub that refuses without any database query; the
// executing UPDATE is TKT-051r's. ResolveProviderRowForStore is the
// single decision point both the handler and the tests exercise, and
// a nil lookup reads as linkage-absent (fail closed, never a match).

// ProviderRowLookup resolves the provider-row ids a subject owns.
// The production wiring is the stub below (ErrProviderLinkageAbsent,
// no query); TKT-051r replaces it with the real Bun lookup. Tests
// inject fakes returning [], [id], [id, id], or
// ErrProviderLinkageAbsent to cover all four refusal codes.
type ProviderRowLookup interface {
	ProviderIDsForUser(ctx context.Context, userID string) ([]string, error)
}

// Sentinel refusals for the provider store path. The handler maps
// each to exactly one gRPC code; none reveals which condition
// matched (no row-existence oracle — multiple rows read exactly like
// no row).
var (
	// ErrProviderRoleRequired: the caller holds no provider role.
	// Handler: generic PermissionDenied.
	ErrProviderRoleRequired = errors.New("provider role required")
	// ErrProviderRowNotFound: no row — or more than one row — for
	// the subject. Handler: NotFound, "not found" (the
	// fetchWrappedKeysMiss shape).
	ErrProviderRowNotFound = errors.New("not found")
	// ErrProviderLinkageAbsent: the providers.user_id ownership
	// linkage is not deployed. Handler: Unimplemented with the
	// named deployment message.
	ErrProviderLinkageAbsent = errors.New("provider row ownership linkage not deployed")
)

// ResolveProviderRowForStore resolves the single provider row a
// subject may store key material onto.
//
// Semantics:
//   - no role with RoleProvider in roles → ErrProviderRoleRequired;
//   - lookup returns ErrProviderLinkageAbsent → that error;
//   - zero ids → ErrProviderRowNotFound;
//   - exactly one id → that id;
//   - more than one id → ErrProviderRowNotFound (same generic miss,
//     never a pick).
//
// A nil lookup is linkage-absent: the production wiring (nil
// override on AuthGRPCServer) reaches only ErrProviderLinkageAbsent,
// and NoRow/MultipleRows are reachable only through an injected
// fake or a direct call here. No database query and no UPDATE happen
// in this function — the executing write is TKT-051r's.
func ResolveProviderRowForStore(ctx context.Context, subject string, roles []Role, lookup ProviderRowLookup) (string, error) {
	hasProvider := false
	for _, r := range roles {
		if r == RoleProvider {
			hasProvider = true
			break
		}
	}
	if !hasProvider {
		return "", ErrProviderRoleRequired
	}
	if lookup == nil {
		return "", ErrProviderLinkageAbsent
	}
	ids, err := lookup.ProviderIDsForUser(ctx, subject)
	if err != nil {
		return "", err
	}
	if len(ids) != 1 {
		return "", ErrProviderRowNotFound
	}
	return ids[0], nil
}

// ProviderPubkeyProvisioned reports whether a stored providers.pubkey
// counts as provisioned: only an exact 32-byte X25519 public key.
// The column default `'[]'` is two bytes, not empty, so a non-empty
// check would treat every seeded provider as provisioned; the
// two-byte default, and any 31/33-byte value, are NOT provisioned.
func ProviderPubkeyProvisioned(pubkey []byte) bool {
	return len(pubkey) == 32
}
