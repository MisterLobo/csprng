package authz

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/csprng/core/internal/models"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Provider long-term keypair provisioning seam (TKT-051o; write
// path landed by TKT-051r).
//
// The store path resolves the caller's own provider row from the
// validated claim (`claims.Subject`) only — no request field selects a
// row, so a caller can never name another provider's row. The
// production lookup is the real Bun lookup below on
// providers.user_id (TKT-125p linkage, landed); the executing UPDATE
// is BunProviderKeysWriter.UpdateProviderLongTermKeys (TKT-051r).
// ResolveProviderRowForStore is the single decision point both the
// handler and the tests exercise, and a nil lookup reads as
// linkage-absent (fail closed, never a match).
//
// ProviderRowLookup resolves the provider-row ids a subject owns.
// The production wiring is BunProviderRowLookup (real Bun query on
// providers.user_id, over the tenant handle). Tests inject fakes
// returning [], [id], [id, id], or ErrProviderLinkageAbsent to cover
// all four refusal codes.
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
// A nil lookup is linkage-absent: a handler that fails to build the
// production Bun lookup reaches only ErrProviderLinkageAbsent. No
// UPDATE happens in this function — the executing write is
// BunProviderKeysWriter (TKT-051r), invoked by the handler only on
// success here.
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

// BunProviderRowLookup is the production ProviderRowLookup (TKT-051r):
// it resolves the provider-row ids a subject owns from
// `providers.user_id` (the TKT-125p linkage column) on a tenant-scoped
// *bun.DB. DB's search_path IS the tenant boundary, so the query can
// only ever see the caller's own tenant. A nil DB reads as
// linkage-absent; a malformed subject (not a UUID) resolves to no
// rows, never to an error that could be mistaken for linkage state.
type BunProviderRowLookup struct {
	DB *bun.DB
}

// ProviderIDsForUser returns the ids of provider rows whose
// providers.user_id equals userID.
func (l *BunProviderRowLookup) ProviderIDsForUser(ctx context.Context, userID string) ([]string, error) {
	if l == nil || l.DB == nil {
		return nil, ErrProviderLinkageAbsent
	}
	uid, err := uuid.Parse(strings.TrimSpace(userID))
	if err != nil {
		return []string{}, nil
	}
	var rows []uuid.UUID
	if err := l.DB.NewSelect().
		Model((*models.Provider)(nil)).
		Column("id").
		Where("user_id = ?", uid).
		Scan(ctx, &rows); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return []string{}, nil
		}
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.String())
	}
	return ids, nil
}

// ProviderKeyRowSnapshot is the four provider long-term blobs as
// stored on one providers row, re-read before a write for the
// idempotency guard (TKT-051r lead B finding). The handler compares
// this snapshot against the incoming material before writing.
type ProviderKeyRowSnapshot struct {
	Pubkey              []byte
	WrappedPrivkey      []byte
	WrappedPrivkeyNonce []byte
	KEKSalt             []byte
}

// ProviderKeyRowReader re-reads the four stored blobs for one
// resolved provider row. ErrProviderRowNotFound means the resolved
// row no longer exists; the handler maps it onto the generic miss.
// Tests inject a fake seeded with the row the guard must see.
type ProviderKeyRowReader interface {
	ProviderKeyRow(ctx context.Context, providerID uuid.UUID) (ProviderKeyRowSnapshot, error)
}

// ProviderKeyMaterialProvisioned reports whether all four stored
// blobs count as provisioned key material: exact 32/48/12/32
// lengths. The column default '[]' (two bytes) and any other
// length are NOT provisioned, so a first write onto a seeded row
// is allowed; only a fully provisioned row engages the guard.
func ProviderKeyMaterialProvisioned(pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt []byte) bool {
	return len(pubkey) == 32 && len(wrappedPrivkey) == 48 && len(wrappedPrivkeyNonce) == 12 && len(kekSalt) == 32
}

// ProviderKeyMaterialEqual reports whether the stored snapshot
// equals the incoming material blob-for-blob.
func ProviderKeyMaterialEqual(stored ProviderKeyRowSnapshot, pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt []byte) bool {
	return bytes.Equal(stored.Pubkey, pubkey) &&
		bytes.Equal(stored.WrappedPrivkey, wrappedPrivkey) &&
		bytes.Equal(stored.WrappedPrivkeyNonce, wrappedPrivkeyNonce) &&
		bytes.Equal(stored.KEKSalt, kekSalt)
}

// BunProviderKeyRowReader is the production ProviderKeyRowReader:
// it selects the four blobs for the resolved row id on the tenant
// handle. Explicit column list (never SELECT *).
type BunProviderKeyRowReader struct {
	DB *bun.DB
}

// ProviderKeyRow re-reads the four stored blobs for providerID.
func (r *BunProviderKeyRowReader) ProviderKeyRow(ctx context.Context, providerID uuid.UUID) (ProviderKeyRowSnapshot, error) {
	if r == nil || r.DB == nil {
		return ProviderKeyRowSnapshot{}, ErrTenancyUnavailable
	}
	if providerID == uuid.Nil {
		return ProviderKeyRowSnapshot{}, ErrEnrollmentInvalid
	}
	var row models.Provider
	if err := r.DB.NewSelect().Model(&row).
		Column("pubkey", "wrapped_privkey", "wrapped_privkey_nonce", "kek_salt").
		Where("id = ?", providerID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ProviderKeyRowSnapshot{}, ErrProviderRowNotFound
		}
		return ProviderKeyRowSnapshot{}, err
	}
	return ProviderKeyRowSnapshot{
		Pubkey:              append([]byte(nil), row.Pubkey...),
		WrappedPrivkey:      append([]byte(nil), row.WrappedPrivkey...),
		WrappedPrivkeyNonce: append([]byte(nil), row.WrappedPrivkeyNonce...),
		KEKSalt:             append([]byte(nil), row.KEKSalt...),
	}, nil
}

// ProviderKeysWriter is the executing-write seam (TKT-051r). It
// writes the four provider long-term blobs onto exactly one provider
// row and reports rows affected. The server handler calls it only
// after authz.ResolveProviderRowForStore has resolved the row id
// from the caller's own providers.user_id, so the write predicate
// (WHERE id = ?) is by construction the caller's own row. Tests
// inject a counted fake (updateCallCount incremented on every
// invocation) so the fail-closed no-write assertions observe the
// actual write path, never an orphan counter.
type ProviderKeysWriter interface {
	UpdateProviderLongTermKeys(ctx context.Context, providerID uuid.UUID, pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt []byte) (int64, error)
}

// BunProviderKeysWriter is the production ProviderKeysWriter: the
// executing UPDATE providers SET pubkey, wrapped_privkey,
// wrapped_privkey_nonce, kek_salt WHERE id = ? (all four blobs,
// pinned) through the Bun model.
type BunProviderKeysWriter struct {
	DB *bun.DB
}

// UpdateProviderLongTermKeys executes the four-blob UPDATE.
func (w *BunProviderKeysWriter) UpdateProviderLongTermKeys(ctx context.Context, providerID uuid.UUID, pubkey, wrappedPrivkey, wrappedPrivkeyNonce, kekSalt []byte) (int64, error) {
	if w == nil || w.DB == nil {
		return 0, ErrTenancyUnavailable
	}
	if providerID == uuid.Nil {
		return 0, ErrEnrollmentInvalid
	}
	res, err := w.DB.NewUpdate().Model((*models.Provider)(nil)).
		Set("pubkey = ?", pubkey).
		Set("wrapped_privkey = ?", wrappedPrivkey).
		Set("wrapped_privkey_nonce = ?", wrappedPrivkeyNonce).
		Set("kek_salt = ?", kekSalt).
		Where("id = ?", providerID).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
