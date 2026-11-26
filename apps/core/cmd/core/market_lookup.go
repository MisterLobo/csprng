package main

// Production wrapped-key lookup for the market mint consumer (TKT-316y,
// R3). The reusable implementation now lives in internal/marketkey so the
// tenant MoR consumer-payment resolver reads the SAME carrier with the SAME
// grammar and refusal discipline (TKT-402). This file keeps the composition
// seam shape used by the mint wiring: one DSN bound once, no derivation, no
// caching, no second query — one bare-table statement per lookup.
//
// Contract (unchanged): a canonical tenant id is required, the tenant schema
// is `tenant_<slug>`, wrap_kid must match
// `tenant/<tid>/kek/market/v{n}` byte-exact, the max v{n} wins, ANY grammar
// mismatch or empty ciphertext refuses, and zero rows refuse with
// payments.ErrMarketUnwrapRefused. Ciphertext bytes are never logged.
import "github.com/csprng/core/internal/marketkey"

// newMarketWrappedKeyLookup binds the DSN into the shared production lookup.
// The marketWrappedKeyLookup seam type itself is declared in mint_consumer.go.
func newMarketWrappedKeyLookup(dsn string) marketWrappedKeyLookup {
	return marketWrappedKeyLookup(marketkey.NewLookup(dsn))
}
