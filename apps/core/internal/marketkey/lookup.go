// Package marketkey owns the one production lookup of a tenant's Transit-
// wrapped restricted key cell (tenant_<slug>.market_wrapped_api_key;
// TKT-316r/316y). It is shared by the market-mint consumer and the tenant
// MoR consumer-payment resolver so both read the SAME carrier with the SAME
// grammar and refusal discipline. It performs no derivation, no caching,
// no unwrap and no second query — one bare-table statement per lookup.
package marketkey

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

// LookupTimeout bounds the lookup read end to end.
const LookupTimeout = 5 * time.Second

// Lookup is the production-shaped wrapped-key seam. The DSN is bound in the
// caller's closure, never minted inside a request and never returned.
type Lookup func(ctx context.Context, binding mint.TenantBinding) ([]byte, uint32, error)

// NewLookup binds one DSN to the lookup closure. An empty DSN yields a
// closure that refuses at first use — a construction-time refusal inside
// the closure, so an unwired process stays fail-closed without dialing.
func NewLookup(dsn string) Lookup {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return func(_ context.Context, _ mint.TenantBinding) ([]byte, uint32, error) {
			return nil, 0, errors.New("wrapped market-key lookup refused: DATABASE_URL is empty — no custody path")
		}
	}
	return func(ctx context.Context, binding mint.TenantBinding) ([]byte, uint32, error) {
		return LookupWrappedKey(ctx, trimmed, binding)
	}
}

// wrapKidVersionPattern pins the wrap_kid grammar shape with the version
// capture group; the tid segment is bound byte-exact per call.
const wrapKidVersionPattern = `^tenant/(%s)/kek/market/v([1-9][0-9]{0,6})$`

// PatternFor compiles the grammar with the binding's tenant id quoted, so
// the tid segment is compared byte-for-byte by the regex engine.
func PatternFor(tid string) (*regexp.Regexp, error) {
	quoted := regexp.QuoteMeta(tid)
	if _, err := uuid.Parse(tid); err != nil {
		return nil, fmt.Errorf("wrapped market-key lookup refused: binding tenant id is not a canonical uuid: %w", err)
	}
	re, err := regexp.Compile(fmt.Sprintf(wrapKidVersionPattern, quoted))
	if err != nil {
		return nil, fmt.Errorf("wrapped market-key lookup refused: kid pattern does not compile: %w", err)
	}
	return re, nil
}

// LookupWrappedKey performs the one-statement read and returns the
// max-version cell, or refuses. kid and ct bytes never appear in any
// returned error string.
func LookupWrappedKey(ctx context.Context, dsn string, binding mint.TenantBinding) ([]byte, uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	schema := "tenant_" + binding.Slug
	db, err := models.NewSchemaScopedDB(dsn, schema)
	if err != nil {
		return nil, 0, fmt.Errorf("wrapped market-key lookup refused: open tenant handle: %w", err)
	}
	defer func() { _ = db.Close() }()
	re, err := PatternFor(binding.TenantID)
	if err != nil {
		return nil, 0, fmt.Errorf("wrapped market-key lookup refused: %w", err)
	}
	var rows []struct {
		CT      []byte `bun:"ct"`
		WrapKid string `bun:"wrap_kid"`
	}
	if err := db.NewRaw(`SELECT ct, wrap_kid FROM market_wrapped_api_key WHERE tid = ?`, binding.TenantID).Scan(ctx, &rows); err != nil {
		return nil, 0, fmt.Errorf("wrapped market-key lookup failed (transient): %w", err)
	}
	if len(rows) == 0 {
		return nil, 0, fmt.Errorf("wrapped market-key lookup refused (zero rows) for tenant %s: %w",
			binding.TenantID, payments.ErrMarketUnwrapRefused)
	}
	bestVersion := uint64(0)
	var bestCT []byte
	for _, row := range rows {
		m := re.FindStringSubmatch(row.WrapKid)
		if m == nil {
			return nil, 0, fmt.Errorf("wrapped market-key lookup refused: wrap_kid outside the pinned grammar or tid mismatch for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		if len(row.CT) == 0 {
			return nil, 0, fmt.Errorf("wrapped market-key lookup refused: empty ciphertext for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		v, err := strconv.ParseUint(m[2], 10, 32)
		if err != nil {
			return nil, 0, fmt.Errorf("wrapped market-key lookup refused: unparsable version for tenant %s: %w",
				binding.TenantID, payments.ErrMarketUnwrapRefused)
		}
		if v > bestVersion {
			bestVersion = v
			bestCT = row.CT
		}
	}
	return append([]byte(nil), bestCT...), uint32(bestVersion), nil
}
