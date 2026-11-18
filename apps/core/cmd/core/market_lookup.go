package main

// Production wrapped-key lookup for the market mint consumer (TKT-316y,
// R3). The lookup resolves one tenant's Transit-wrapped restricted
// market key — the opaque ciphertext plus the kek version {n} — from
// the at-rest carrier the wrap ceremony writes
// (tenant_<slug>.market_wrapped_api_key; TKT-316r). It is the one
// production path behind the marketWrappedKeyLookup seam; it performs
// no derivation, no caching, and no second query — one bare-table
// statement per lookup, nothing else.
//
// Placement: a sibling of mint_consumer.go, wired once at the
// composition site, so the wiring file keeps its shape (env gate,
// startDecision, marketPort) and the custody read carries its own
// tests.
//
// Contract (R3 of TKT-316y; binding):
//   - one handle, bound once, for the read: models.NewSchemaScopedDB
//     (dsn, "tenant_"+slug) — the schema rides the startup-message
//     search_path, never a per-row string built into the SQL;
//   - one bare-table statement:
//     SELECT ct, wrap_kid FROM market_wrapped_api_key WHERE tid = ?
//     (the `?` placeholder is the Bun NewRaw convention);
//   - the binding's tid is bound verbatim (binding.TenantID, a string);
//     wrapKidPatternFor proves it is a canonical uuid before the handle
//     opens (parse failure refuses before any dial); the pg tid = ?
//     comparison casts the literal to uuid;
//   - the read rides a 5 s context.WithTimeout at this seam;
//   - wrap_kid is matched against the pinned grammar with the tid
//     segment byte-equal to the binding's canonical tenant id
//     (the pattern is built from regexp.QuoteMeta(binding.TenantID),
//     so byte-equality is enforced by the regex engine — one
//     comparison path, no second normalization to drift);
//   - the max v{n} wins; zero rows ⇒ refusal; ANY row whose wrap_kid
//     mismatches the grammar/tid pin ⇒ refusal (never skip-and-compare);
//   - ct empty on any row ⇒ refusal; ct bytes live in memory only —
//     never logged, never traced, never wrapped into an error string;
//   - the handle is CLOSED on every path (defer);
//   - refusal errors wrap payments.ErrMarketUnwrapRefused so the port
//     records verdict "unwrap-refused"; no plaintext is ever produced
//     on a refusal path.
import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/mint"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/payments"
)

// marketWrappedKeyLookupTimeout bounds the lookup read end to end.
const marketWrappedKeyLookupTimeout = 5 * time.Second

// newMarketWrappedKeyLookup builds the production lookup. An empty
// (or whitespace-only) DSN refuses at build: the returned closure
// always refuses — a construction-time refusal inside the closure,
// so a wiring that never configures DATABASE_URL stays fail-closed
// without growing the atom set (missingUnwrapAtoms stays exactly
// {lookup, OPENBAO_ADDR, OPENBAO_TOKEN}; the refusal surfaces at the
// lookup's own first use, where HandleMint maps it to NO-VERDICT).
func newMarketWrappedKeyLookup(dsn string) marketWrappedKeyLookup {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return nil, 0, errors.New("market mint: wrapped market-key lookup refused: DATABASE_URL is empty — no custody path")
		}
	}
	return func(ctx context.Context, binding mint.TenantBinding) ([]byte, uint32, error) {
		return lookupWrappedMarketKey(ctx, trimmed, binding)
	}
}

// wrapKidVersionPattern pins the wrap_kid grammar shape with the
// version capture group; the tid segment is bound byte-exact per call
// (see wrapKidPatternFor).
const wrapKidVersionPattern = `^tenant/(%s)/kek/market/v([1-9][0-9]{0,6})$`

func wrapKidPatternFor(tid string) (*regexp.Regexp, error) {
	quoted := regexp.QuoteMeta(tid)
	if _, err := uuid.Parse(tid); err != nil {
		return nil, fmt.Errorf("market mint: wrapped market-key lookup refused: binding tenant id is not a canonical uuid: %w", err)
	}
	re, err := regexp.Compile(fmt.Sprintf(wrapKidVersionPattern, quoted))
	if err != nil {
		return nil, fmt.Errorf("market mint: wrapped market-key lookup refused: kid pattern does not compile: %w", err)
	}
	return re, nil
}

// lookupWrappedMarketKey performs the one-statement read and returns
// the max-version cell, or refuses. kid and ct bytes never appear in
// any returned error string.
func lookupWrappedMarketKey(ctx context.Context, dsn string, binding mint.TenantBinding) ([]byte, uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, marketWrappedKeyLookupTimeout)
	defer cancel()
	schema := "tenant_" + binding.Slug
	db, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused: open tenant handle: %w", err)
	}
	defer func() { _ = db.Close() }()
	re, err := wrapKidPatternFor(binding.TenantID)
	if err != nil {
		return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused: %w", err)
	}
	// binding.TenantID is proven a canonical uuid by wrapKidPatternFor's
	// compile; bind it verbatim — pg casts the literal to uuid in the
	// tid = ? comparison. One parse, one compare, on every path.
	var rows []struct {
		CT      []byte `bun:"ct"`
		WrapKid string `bun:"wrap_kid"`
	}
	if err := db.NewRaw(`SELECT ct, wrap_kid FROM market_wrapped_api_key WHERE tid = ?`, binding.TenantID).Scan(ctx, &rows); err != nil {
		return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup failed (transient): %w", err)
	}
	if len(rows) == 0 {
		// No cell has ever been pasted for this tenant — a deterministic
		// refusal, never a mint.
		return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused (zero rows) for tenant %s: %w",
			binding.TenantID, payments.ErrMarketUnwrapRefused)
	}
	bestVersion := uint64(0)
	var bestCT []byte
	for _, row := range rows {
		m := re.FindStringSubmatch(row.WrapKid)
		if m == nil {
			// Any grammar/tid mismatch refuses the whole lookup —
			// never skip-and-compare.
			return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused: wrap_kid outside the pinned grammar or tid mismatch for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		if len(row.CT) == 0 {
			return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused: empty ciphertext for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		v, err := strconv.ParseUint(m[2], 10, 32)
		if err != nil {
			// Unreachable: the grammar admits at most 7 digits.
			return nil, 0, fmt.Errorf("market mint: wrapped market-key lookup refused: unparsable version for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		if v > bestVersion {
			bestVersion = v
			bestCT = row.CT
		}
	}
	// The max v{n} wins; the winning ct is returned in memory only.
	return append([]byte(nil), bestCT...), uint32(bestVersion), nil
}
