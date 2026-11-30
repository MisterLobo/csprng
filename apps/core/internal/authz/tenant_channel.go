package authz

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// Tenant-channel resolution (TKT-141 Slice 2, ADR-025 §§4–5).
//
// WHAT THIS FILE IS FOR
//
// ADR-025 replaces platform-wide shared identity with per-tenant
// identity: the same human holds a SEPARATE identity, credential and
// `sub` in every tenant she joins, and B1/ops keeps the shared regime
// (ADR-025:29, :35). That makes tenancy undecidable from a bare
// subject: her tenancies are different identities in different
// schemas, so no server-side rule can pick one. Login therefore has to
// arrive with TENANT CONTEXT — the tenant channel — and the two
// entry regimes differ only in where the channel comes from:
//
//   - C-side enters THROUGH the channel (ADR-025:47: "C-side enters
//     via the tenant channel"): the tenant-branded app is the
//     channel, so no pick step exists.
//   - B2 MAY start global, then pick-tenant-then-authenticate with
//     generic errors and NO pre-auth tenancy listing (ADR-025:67):
//     the global door's landing surface is the channel picker — the
//     same public channel list a visitor browses — and the pick is
//     followed by the identical channel path. The difference is the
//     entry point, not a second authentication regime.
//   - B1/ops keeps ONE shared login spanning tenants (ADR-025:25):
//     operator requests carry NO channel and are served by the
//     shared-regime derivation (mint.go), never by this file.
//
// BARE-LOGIN LANDING (decided 2026-09-27, TKT-141 Decision log)
//
// A bare global login — a credential presented with no resolved
// channel — is a ROUTING step, never an authentication step. Two
// halves, both load-bearing:
//
//  1. The human lands on the channel picker. The picker enumerates
//     PUBLIC channels (marketplaces are public listings); it never
//     enumerates "the tenancies this email holds", which is the
//     forbidden pre-auth listing (ADR-025:67, :115). Structurally
//     there is no such listing to build: TenantChannelFrom is the only
//     way in, DeriveTenancy's channel-less branch denies rather than
//     serving a list, and no function in this package maps an email to
//     a set of tenants.
//  2. A credential presented without a channel is denied
//     INDISTINGUISHABLY (ErrNoTenancy, one message) and uniformly —
//     the deny must not vary with how many tenancies the subject
//     holds, because a deny/succeed differential keyed on "this email
//     holds ≥2 tenancies" would itself be the cross-tenant linkage
//     signal ADR-025:35 forbids. That uniformity is why the
//     channel-less derivation (mint.go) removed the
//     lexicographically-smallest-tenant pick instead of keeping it
//     for the single-scope case.
//
// REGIME DISPATCH IS STRUCTURAL
//
// A request that carries a channel reads ONLY tenant tables; a request
// that does not reads ONLY the shared/global tables. Neither falls
// back to the other. That is not a style preference: per-tenant
// identity means the two stores hold DISJOINT authorities, so a
// fallback would be a second authority for one verifier (ADR-025:111
// calls that class "how the next auth bypass breeds") AND a
// disclosure channel (a channel miss that consults global rows
// answers "does this human exist elsewhere"). The property is
// structural because the channel path's store seam
// (TenantIdentityStore, tenant_identity.go) exposes only
// tenant-scoped methods — the global tables are unreachable from it,
// not merely unused.

// TenantChannel is the server-resolved tenant channel a C-side or B2
// request arrives through: the routing hint the client presented, the
// tenant id the server resolved from it, and the tenant schema the
// resolution addresses.
//
// Slug outside / tid inside (the TKT-102 boundary rule): `Slug` is the
// client-presented routing hint (validated shape, existence + active
// status proven by TenantDirectory before the channel exists), while
// `TenantID` is the server-side authority returned by that resolution
// and is the value a session is minted against. UUIDs never cross the
// boundary in the other direction either — the client never names a
// TenantID.
//
// `Schema` is the tenant schema the channel addresses
// (`tenant_{slug}` for a tenant channel, `ind_{provider_id}` for the
// synthetic Independent scope). It is resolved with the channel and
// stored on it so no downstream reader re-derives a schema name from a
// slug: the naming rule lives in exactly two places (models.SchemaName
// and the Independent scope descriptor) and this type must not become
// a third.
//
// For a TENANT channel the value is the directory row's own
// `schema_name`, not a recomputation (TKT-141 F3):
// ResolveTenantChannel cross-checks the row against the naming rule
// and denies on any disagreement, so a channel's Schema is the one
// place the two are proven equal.
type TenantChannel struct {
	// Slug is the validated routing hint. For a tenant channel it is
	// the tenant slug; for an Independent enrollment it is the
	// synthetic scope name (`ind_p_…`).
	Slug string
	// TenantID is the server-resolved tenant id (public.tenants.id
	// for a tenant channel; the deterministic scope id for an
	// Independent enrollment).
	TenantID uuid.UUID
	// Schema is the tenant schema this channel addresses.
	Schema string
}

// IsZero reports whether the channel is unset. A zero channel is
// never a valid request state: callers either resolve one
// (ResolveTenantChannel) or carry none at all, and the none case is
// the shared/operator regime, not a broken channel.
func (c TenantChannel) IsZero() bool {
	return c.TenantID == uuid.Nil || c.Slug == "" || c.Schema == ""
}

// ScopeKey is the stable per-channel key used in identity-id
// derivation (tenant_identity.go). It is the SCHEMA, not the slug: the
// schema is the boundary (architecture.md:93), so two channels that
// address the same schema derive the same key, and the Independent
// scope (whose schema is `ind_p_…`) needs no special case.
func (c TenantChannel) ScopeKey() string {
	return c.Schema
}

type tenantChannelCtxKey struct{}

// WithTenantChannel returns a copy of ctx carrying ch. Entry layers
// call this once per request, after resolving the channel and BEFORE
// any tenancy derivation, so the regime is decided by the resolved
// context and not re-decided per call site.
//
// A zero channel is a no-op (returns ctx unchanged) so callers can
// write WithTenantChannel(ctx, maybeResolved(...)) without a guard —
// the same defensive shape as WithTenantContext.
func WithTenantChannel(ctx context.Context, ch TenantChannel) context.Context {
	if ch.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, tenantChannelCtxKey{}, ch)
}

// TenantChannelFrom returns the channel carried by ctx. ok is false
// when the request carries none — the shared/operator regime (B1/ops
// and the legacy single-scope rows S5 splits), never a C-side or B2
// tenancy, which is unrepresentable without a channel.
func TenantChannelFrom(ctx context.Context) (TenantChannel, bool) {
	if ctx == nil {
		return TenantChannel{}, false
	}
	ch, ok := ctx.Value(tenantChannelCtxKey{}).(TenantChannel)
	if !ok || ch.IsZero() {
		return TenantChannel{}, false
	}
	return ch, true
}

// ErrNoTenantChannel is returned by helpers that REQUIRE a channel
// (the C-side/B2 regime). It is deliberately a distinct typed error
// from ErrNoTenancy: "this entry point does not accept a channel-less
// request" is a caller/wiring bug, while ErrNoTenancy is a
// credential-or-identity outcome that must stay indistinguishable.
var ErrNoTenantChannel = errors.New("authz: request carries no tenant channel")

// ResolveTenantChannel turns a client routing hint into a
// server-resolved TenantChannel through the same TenantDirectory seam
// enrollment uses, so both doors apply ONE resolution rule: unknown
// slug, inactive slug, and lookup failure that means "no such servable
// tenant" all collapse onto ErrEnrollmentDenied with a single message
// (no tenant-enumeration oracle — the TKT-102 rule, still in force on
// the login door).
//
// The returned channel's TenantID is the resolved id; its Schema is
// the DIRECTORY ROW's own `schema_name`, cross-checked against the
// naming rule before the channel exists (TKT-141 F3 — see below), so
// an attacker-chosen slug can never name a schema that resolution did
// not prove exists.
//
// A nil directory fails closed as ErrEnrollmentUnavailable (a missing
// seam is a misconfiguration, never "unknown tenant").
func ResolveTenantChannel(ctx context.Context, tenants TenantDirectory, slug string, statuses ...string) (TenantChannel, error) {
	if tenants == nil {
		return TenantChannel{}, fmt.Errorf("%w: missing tenant directory", ErrEnrollmentUnavailable)
	}
	trimmed := strings.TrimSpace(slug)
	if err := validateEnrollmentSlug(trimmed); err != nil {
		// A malformed slug is PUBLIC-SHAPE knowledge (the routing
		// format is not secret), so ErrEnrollmentInvalid leaks nothing
		// and keeps the TKT-102 contract exact ("shape violations are
		// public, rejections are Invalid"). Handlers collapse both
		// Invalid and Denied onto the same wire response, so the login
		// door still cannot be used to probe slug shape separately
		// from existence.
		return TenantChannel{}, err
	}
	row, err := tenants.ResolveTenant(ctx, trimmed, statuses...)
	// TKT-316o: only the invite-accept path passes the canonical in-walk
	// set, so only that path emits core.accept.* here. The row's actual
	// status comes from the SAME read that decided servability — no second
	// lookup, and on a denial no row (hence no status) is disclosed, so
	// the no-oracle gate holds for the log too.
	if isInviteAcceptStatusSet(statuses) {
		rowStatus := row.Status
		if rowStatus == "" {
			rowStatus = "(not disclosed)"
		}
		acceptLogInfo("core.accept.resolve_row",
			zap.Strings("admitted_statuses", statuses),
			zap.String("row_status", rowStatus),
			zap.Bool("ok", err == nil),
			zap.String("error_class", acceptErrorClass(err)))
	}
	if err != nil {
		if errors.Is(err, ErrEnrollmentDenied) {
			return TenantChannel{}, ErrEnrollmentDenied
		}
		return TenantChannel{}, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
	}
	if row.ID == uuid.Nil {
		return TenantChannel{}, ErrEnrollmentDenied
	}
	// TKT-141 F3 — DENY ON MISMATCH, never trust the row's silence and
	// never trust the recomputed name over it. The schema IS the
	// isolation boundary (architecture.md:93), and this function used
	// to build it from the client-presented slug alone, while
	// public.tenants.schema_name — stored AND indexed
	// (000001_init.up.sql:32,41) — was never read by anything. The two
	// agreed by construction (one shared helper, pinned by
	// TestChannelSchemaNameMatchesModels), so a divergence had no
	// failing assertion anywhere: a hand-edited row, a legacy row, a
	// provisioning bug, or a slug reassigned after a tenant deletion
	// would write identities, grants and verifiers into the WRONG
	// schema while every authorization answer still read the right one.
	//
	// Comparing is one string equality away from structural, and the
	// error is ErrEnrollmentUnavailable — an operator/configuration
	// fault, not a user auth decision. It must NOT read as "not
	// allowed": a wrong-schema channel is a config fault to repair, and
	// collapsing it onto ErrEnrollmentDenied would tell a legitimate
	// tenant admin she may not enroll while the real cause sits in the
	// directory. It is equally not an outage of the directory, hence
	// not ErrTenancyUnavailable: resolution itself succeeded.
	//
	// The SYNTHETIC Independent scope is deliberately out of scope here.
	// Its schema (`ind_{provider_id}`, independentScopeSchemaPrefix) is
	// derived from a provider id and has NO directory row at all, and
	// that path never reaches this function: Enroll builds the
	// Independent channel from the scope descriptor itself, and
	// validateEnrollmentSlug above rejects "_" — so an `ind_…` slug can
	// never arrive as a tenant slug. The assertion is therefore about
	// the tenant-channel case only, and independent providers are
	// unaffected (TestResolveTenantChannelRejectsIndependentScopeSlug pins
	// the shape rejection; the Independent enrollment path keeps its own
	// pins).
	if want := ChannelSchemaName(trimmed); row.SchemaName != want {
		return TenantChannel{}, fmt.Errorf(
			"%w: tenant row schema does not match the channel naming rule (row %q, rule %q)",
			ErrEnrollmentUnavailable, row.SchemaName, want)
	}
	return TenantChannel{Slug: trimmed, TenantID: row.ID, Schema: row.SchemaName}, nil
}

// independentScopeSchemaPrefix marks the synthetic Independent scope
// schema (`ind_{provider_id}`, rbac-rls.md §3.4). It is the same
// prefix the IndependentScope descriptor builds (enrollment.go), and it
// is matched HERE rather than re-derived per call so the two agree
// on one constant.
const independentScopeSchemaPrefix = "ind_"

// ResolveTenantChannelByID is the TKT-191 id-keyed door: the wire
// channel (an opaque `tenants.id`) → a server-resolved TenantChannel.
//
// WHY THE ID, NOT THE SLUG. The transport carries the tenant id because
// the id is what the caller legitimately holds once a slug has been
// resolved, and because a slug is a client-presentable routing string
// whose use as a boundary F3 already proved unchecked. It is NOT the
// slug re-derivable into an answer either: the channel's Schema and Slug
// here are the DIRECTORY ROW's own values, so nothing on the returned
// channel is influenced by the request beyond WHICH row is opened — and
// the row still has to be active and still has to agree with the naming
// rule.
//
// SAME RULE, NOT A SECOND RULE. This mirrors ResolveTenantChannel step
// for step — the optional TenantIDDirectory seam, the generic denial, the
// F3 cross-check, the fail-closed misconfiguration error — so a channel
// that arrives by id and one that arrives by slug are the same channel
// by construction. Both are validated by the same predicate; a future
// rule that applies to one door and not the other is a bug this shape
// makes hard to write.
//
// A nil directory, a directory without the id-keyed capability, an
// unknown or inactive id, a malformed id, and a row whose schema
// disagrees with the naming rule all resolve to an error and NEVER to a
// zero channel: the caller must fail closed rather than proceed
// channel-less, because proceeding channel-less for a request that
// PRESENTED a channel is the cross-regime fallback ADR-025:111 bans (it
// would serve the request from the other regime's store).
func ResolveTenantChannelByID(ctx context.Context, tenants TenantDirectory, id uuid.UUID) (TenantChannel, error) {
	if id == uuid.Nil {
		// The absent-channel case never reaches the door (the caller
		// keeps the channel-less regime instead of calling this), so a
		// nil id here is a wiring bug, not a routing hint. Deny
		// generically rather than return a zero channel that a caller
		// might mistake for "no channel presented".
		return TenantChannel{}, ErrEnrollmentDenied
	}
	byID, ok := tenants.(TenantIDDirectory)
	if !ok || byID == nil {
		return TenantChannel{}, fmt.Errorf("%w: tenant directory cannot resolve a tenant id", ErrEnrollmentUnavailable)
	}
	row, err := byID.ResolveTenantByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrEnrollmentDenied) {
			return TenantChannel{}, ErrEnrollmentDenied
		}
		return TenantChannel{}, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
	}
	if row.ID != id {
		// Defence in depth against a seam that answers a different row:
		// a channel whose TenantID is not the one asked for would
		// authenticate in a tenant the request never named.
		return TenantChannel{}, fmt.Errorf("%w: tenant row does not match the requested id", ErrEnrollmentUnavailable)
	}
	// F3, the same assertion the slug door runs — see
	// ResolveTenantChannel for why the ROW's schema is the authority and
	// a disagreement is a configuration fault, not a user verdict. Here
	// both sides come from the row: the slug the row stores and the
	// schema the row stores, so a hand-edited schema_name is caught here
	// exactly as it is on the slug door.
	if want := ChannelSchemaName(row.Slug); row.SchemaName != want {
		return TenantChannel{}, fmt.Errorf(
			"%w: tenant row schema does not match the channel naming rule (row %q, rule %q)",
			ErrEnrollmentUnavailable, row.SchemaName, want)
	}
	return TenantChannel{Slug: row.Slug, TenantID: row.ID, Schema: row.SchemaName}, nil
}

// ChannelSchemaName returns the tenant schema a channel slug
// addresses: `tenant_{slug}` for a tenant channel, and the slug itself
// for a synthetic Independent scope (`ind_{provider_id}`).
//
// It mirrors models.SchemaName for the tenant case and reuses the
// Independent scope's own name for the `ind_` case. The authz package
// deliberately does not call models.SchemaName here: the resolver must
// stay dependency-free for the hermetic unit, and a test
// (TestChannelSchemaNameMatchesModels) pins this function to
// models.SchemaName so the two cannot drift.
func ChannelSchemaName(slug string) string {
	if strings.HasPrefix(slug, independentScopeSchemaPrefix) {
		return slug
	}
	return "tenant_" + slug
}
