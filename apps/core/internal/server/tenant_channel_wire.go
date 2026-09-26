package server

import (
	"context"
	"errors"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// TKT-191 (TKT-141 S3a) — the tenant channel on the wire.
//
// The transport carries the tenant channel as the OPAQUE tenant id
// (`tenant_id` on auth.v1.ExchangeAssertionRequest and
// signal.v1.GetRecordRequest). This file is the ONE place that turns
// that request field into the already-resolved context
// `authz.WithTenantChannel` carries, so both identity surfaces apply one
// rule instead of each re-deciding it.
//
// # THE NO-BEHAVIOR-CHANGE CONTRACT, IN CODE
//
// An absent or empty field is not an error and not a hint: it is the
// channel-less regime, resolved server-side exactly as it was before the
// field existed (B1/operator's one shared login, the legacy
// single-scope rows). The empty branch below returns the context
// UNTOUCHED and performs no directory call at all, so a pre-TKT-191 peer
// pays nothing extra — no query, no new decision, no new response shape
// — and every existing flow is byte-identical. A pre-TKT-191 peer is
// simply a peer that never sets the field (proto3 default: absent).
//
// # WHAT IS TRUSTED, AND WHAT IS NOT
//
// The field is UNTRUSTED ROUTING INPUT. It names WHICH tenant, never
// WHAT schema: the channel's Slug and Schema come from the directory
// ROW (authz.ResolveTenantChannelByID reads the row's own slug and
// schema_name and runs the TKT-141 F3 cross-check against the naming
// rule, denying on disagreement), so nothing the caller sent decides the
// isolation boundary. Presenting a tenant id therefore cannot name a
// schema, cannot be pointed at an inactive tenant, and cannot enumerate
// one: unknown and inactive collapse onto the single generic denial
// inside the directory seam.
//
// # FAIL CLOSED, NEVER FALL BACK
//
// A present-but-unresolvable channel returns an error and the caller
// MUST deny. It must never proceed channel-less: a request that named a
// tenant falling back to the shared/global regime is the cross-regime
// fallback ADR-025:111 bans (two stores holding one identity) and the
// disclosure channel that a channel-miss consulting global rows opens.
//
// The error is deliberately UNWRAPPED and opaque (errChannelUnusable):
// each surface maps it to its own single generic denial, so the caller
// cannot tell "malformed", "unknown tenant", "inactive tenant",
// "directory without the id door", "directory outage" and "row disagrees
// with the naming rule" apart — a tenant-existence oracle if it could.
var errChannelUnusable = errors.New("server: tenant channel unusable")

// resolveRequestChannel applies the request's tenant channel to ctx.
//
// Returns the context to use for the rest of the request, and an error
// (errChannelUnusable) when a presented channel cannot become a
// channel — the caller denies with its own generic error. A nil
// `tenants` directory is only a problem for a PRESENTED channel: the
// channel-less branch never consults it, so an unwired directory costs
// nothing until a peer starts presenting channels (and then it fails
// closed rather than serving the wrong regime).
func resolveRequestChannel(ctx context.Context, tenants authz.TenantDirectory, raw string) (context.Context, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		// The channel-less regime. Deliberately before every guard:
		// zero directory calls, zero new behavior, byte-identical to
		// the pre-TKT-191 path (TKT-191's no-behavior-change contract).
		return ctx, nil
	}
	if tenants == nil {
		return nil, errChannelUnusable
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, errChannelUnusable
	}
	ch, err := authz.ResolveTenantChannelByID(ctx, tenants, id)
	if err != nil {
		return nil, errChannelUnusable
	}
	// First non-test production caller of WithTenantChannel (TKT-141 S2
	// follow-up 1): the channel is decided ONCE per request, here, and
	// every downstream reader (DeriveTenancy, ResolveRecord) reads it
	// from the context instead of re-deriving a regime per call site.
	return authz.WithTenantChannel(ctx, ch), nil
}

// logChannelDenied warns about a presented-but-unusable channel.
//
// The presented id is logged (it is a routing hint the caller already
// holds, not credential material — the same thing the tenant interceptor
// logs for the slug) and the CAUSE is deliberately not: distinguishing
// "unknown tenant" from "unknown credential" in the logs is fine, but
// the log must not become the place where a schema guess is confirmed.
func logChannelDenied(rpc, presented string) {
	authLogWarn(rpc+": presented tenant channel is unusable — denying",
		zap.String("tenant_id", presented),
		zap.String("outcome", "invalid"))
}
