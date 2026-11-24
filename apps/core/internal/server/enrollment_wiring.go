package server

// TKT-104: enrollment wiring — the live C1 register path through Enroll.
//
// Call-site trace (evidence, 2026-09-15):
//   web register/page.tsx --POST /enroll--> gateway auth.controller (parseEnrollBody
//   forwards sub verbatim) --FinishRegistration--> Signal service.rs finish_registration
//   --put_record--> Core OpaqueRecordService.PutRecord (RecordGRPCServer.PutRecord,
//   record_grpc.go:235). The journey service is NOT on this path (tenant wizard only).
//   The wire shape PutRecordRequest{sub, record} carries no slug/audience/token, so
//   entry-channel resolution arrives via mesh-internal gRPC metadata (precedent:
//   journey_grpc.go authorization/x-request-id) plus a server-default slug, with NO
//   proto change: x-app-slug, x-invite-token, x-idempotency-key. (The
//   former x-enroll-audience header was removed by TKT-335: the
//   enrollment branch is derived server-side — a presented invite token
//   selects the org path, whose role binds from the invite row; no
//   token is the consumer register path. Roles never come from a
//   client-presented hint.)
//
// Why a wrapper, not an edit: RecordGRPCServer.PutRecord lives in record_grpc.go,
// which carries another slice's uncommitted hunks (peer-auth removal, tenancy
// derivation change — see git diff). Per the dirty-workspace rule and the TKT-101
// precedent (no touch of that file), this file ADDS methods/types in the same
// package instead: Go allows methods on RecordService-adjacent types from any file,
// and EnrollmentRecordServer wraps *RecordGRPCServer so the legacy path is a pure
// delegation with zero foreign hunks.
//
// Routing rule: only email-shaped subs ("@"-containing — the same discriminator
// TKT-100/TKT-102 use to bound the NormalizeEmail fold to the email-identity space)
// route through Enroll. UUID/B1 subs delegate to the legacy PutRecord byte-for-byte
// (DeriveTenancy binding untouched), so membership-first flows never see this path.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/availability"
	"github.com/csprng/core/internal/config"
	signalv1 "github.com/csprng/core/internal/grpc/pb/csprng/signal/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/policy"
	"github.com/csprng/core/internal/providerjourney"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Mesh-internal metadata keys carrying the entry channel the wire shape lacks.
// Web never dials Core directly (ADR-005); only gateway/Signal set these, and every
// value is treated as an untrusted hint — slug resolution and role binding stay
// server-side inside Enroll (slug outside / tid inside, roles never from client).
const (
	enrollMetaSlug    = "x-app-slug"
	enrollMetaInvite  = "x-invite-token"
	enrollMetaIdemKey = "x-idempotency-key"
)

// enrollmentDefaultSlug is the server-default consumer app slug for C1 register
// calls that carry no x-app-slug metadata (single-app deployments). Empty means
// "metadata only": consumer enrollments without a slug fail closed UNAVAILABLE
// (server misconfiguration — loud, operator-actionable) rather than denying as a
// client-shape error or, worse, minting a record-only orphan.
func enrollmentDefaultSlug() string {
	return strings.TrimSpace(config.GetEnv("CSPRNG_DEFAULT_APP_SLUG", ""))
}

// isProductionEnv reports whether this process targets production, using
// the repo's established convention (`cache.resolveEnv`): CSPRNG_ENV wins,
// then ENV, defaulting to development. Defaulting to development is what
// makes the dev guard below the SAFE direction — an unset ENV in a real
// production deployment would be a separate misconfiguration, and one that
// this function deliberately does not try to guess at.
func isProductionEnv() bool {
	env := strings.TrimSpace(config.GetEnv("CSPRNG_ENV", ""))
	if env == "" {
		env = config.GetEnv("ENV", "development")
	}
	return strings.EqualFold(env, "production")
}

// resolveAppSlug decides which tenant slug a request resolves against, and
// is the ONE place that rule lives. Three doors depend on it and must
// agree — the `putrecord` ceremony, the login verifier read, and the JWT
// mint — because a read that resolves a different tenant than the write
// is precisely the miss this whole change exists to kill.
//
// PRECEDENCE: `CSPRNG_DEFAULT_APP_SLUG` WINS when set. This is the
// opposite of the original order (metadata first, env as fallback) and the
// reversal is deliberate: a server-side constant must not be steerable by
// a peer. When the operator has told the process which tenant it serves,
// a `x-app-slug` header from a client is not a more specific instruction —
// it is untrusted input, and honouring it would let any caller choose the
// tenant its enrollment lands in. The env is the operator's decision; the
// header is the caller's.
//
// DEVELOPMENT ONLY: the constant is a single-app deployment convenience,
// and in production it is a misconfiguration that FAILS CLOSED. A
// production deployment is multi-tenant, so a process-wide default slug
// would be a claim that the whole fleet serves one tenant — and silently
// serving it would route real users' credentials into the wrong place
// while looking like a working deployment. Failing closed surfaces the
// misconfiguration at the door instead. Production must thread
// `x-app-slug` (the TKT-191/TKT-129 transport work) and leave this unset.
//
// A malformed/unknown slug in either position is the caller's problem and
// is resolved (or denied) by ResolveTenantChannel downstream — this
// function only decides WHICH slug, never whether it exists.
func resolveAppSlug(metaSlug, defaultSlug string) (string, error) {
	defaultSlug = strings.TrimSpace(defaultSlug)
	metaSlug = strings.TrimSpace(metaSlug)

	if defaultSlug != "" {
		if isProductionEnv() {
			return "", fmt.Errorf(
				"%w: CSPRNG_DEFAULT_APP_SLUG=%q is set in production; it is a single-app development convenience and is refused here rather than silently routing credentials into one tenant. Unset it and thread x-app-slug per request",
				errAppSlugNotAllowedInProduction, defaultSlug)
		}
		return defaultSlug, nil
	}
	return metaSlug, nil
}

// errAppSlugNotAllowedInProduction marks the production refusal so callers
// can distinguish "you configured this wrongly" (an operator-actionable
// outage) from "no tenant was named" (a shape the TKT-102 contract denies).
var errAppSlugNotAllowedInProduction = errors.New("CSPRNG_DEFAULT_APP_SLUG is not permitted in production")

// EnrollmentWiring is the production Enroll dependency set: Bun-backed identity
// seams over the server DB handle plus the default entry channel. The invite seam
// is the in-memory directory AS-IS on purpose — TKT-103 owns the Bun invite wiring
// alongside the kind column, and a half-capability here would fork the table (see
// enrollment_bun.go header). Consequence, fail-closed and honest: the org_provider
// audience denies until TKT-103 lands (no entitlement source), while consumer and
// independent (both self-serve, no token) work today.
//
// BlindIndex is the TKT-127 Transit HMAC capability: non-nil enables the
// enrollment dual-write (email_lookup + user_id tags alongside plaintext —
// phase 3), and gates the phase-4 read switch (GetRecord resolves via the
// blind index only when the indexer AND CSPRNG_PII_READ_SWITCH=1 are both
// present — flag without capability fails closed loud, never silent
// plaintext). Nil selects the legacy plaintext-only behavior byte-for-byte.
type EnrollmentWiring struct {
	// Deps is the TKT-102 unit's contract. Adapted TO, never changed.
	Deps authz.EnrollmentDeps
	// DefaultAppSlug resolves consumer enrollments lacking x-app-slug metadata.
	DefaultAppSlug string
	// BlindIndex is the Transit HMAC seam (nil = dual-write off).
	BlindIndex authz.BlindIndexer
	// IntakeLimiter is the anonymous-intake edge rate gate (TKT-050a).
	// Non-nil means production Counter backends are wired (Sustained +
	// Burst over deps.Cache with the solo audit sink for denial
	// records): the gate binds per-source floods the per-sub legacy
	// buckets below cannot see. Nil means no Counter backend was
	// available at wiring — the legacy Global/SubLimiter gates below
	// remain the only rate defense (see newEnrollmentWiring for why a
	// fail-closed limiter cannot stand in here).
	IntakeLimiter *AnonymousIntakeLimiter
	// Audit is the structured audit logger (TKT-049b). Nil-safe:
	// if nil, audit calls are no-ops and the legacy ad-hoc log
	// lines remain as a fallback.
	Audit audit.AuditLogger
}

// newBlindIndexer builds the production Transit HMAC seam. A construction
// failure (OPENBAO_ADDR unset, bad CA, unreachable at dial) yields nil plus
// a LOUD warn — dual-write stays off and enrollment serves the legacy
// plaintext path (rollback-phase-3 posture: plaintext is the source of
// truth, so "no tags" is safe). This is startup capability detection, NOT
// the per-call fail-closed rule: once wired, a Transit HMAC failure
// mid-enrollment aborts the enrollment (Enroll returns Unavailable with
// nothing written). Split rationale: a missing Transit at boot is a
// deployment state (safe to serve legacy); a Transit that dies mid-write
// is an outage during a tagged write (must never land a row without its
// tag).
func newEmailEncryptor() authz.EmailEncryptor {
	cfg := openbao.TransitClientConfig{
		Addr:       strings.TrimSpace(config.GetEnv("OPENBAO_ADDR", "")),
		Token:      strings.TrimSpace(config.GetEnv("OPENBAO_TOKEN", "")),
		CACertPath: strings.TrimSpace(config.GetEnv("OPENBAO_CACERT", "")),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		authLogWarn("enrollment wiring: EmailEncryptor unavailable, encrypted_email dual-write OFF",
			zap.Error(err))
		return nil
	}
	return &emailEncryptorImpl{client: client}
}

type emailEncryptorImpl struct {
	client *openbao.TransitClient
}

func (e *emailEncryptorImpl) EncryptEmail(ctx context.Context, email string) (string, error) {
	return e.client.EncryptEmail([]byte(email))
}

func newBlindIndexer() authz.BlindIndexer {
	svc, err := openbao.NewBlindIndexService()
	if err != nil {
		authLogWarn("enrollment wiring: BlindIndexService unavailable, dual-write OFF (plaintext source of truth)",
			zap.Error(err))
		return nil
	}
	return svc
}

// newEnrollmentWiring builds the production wiring. Any nil store handle yields nil
// (caller serves the legacy path, which fails those calls closed per-call — the
// same posture as the record store's nil handling in RunWithDeps).
//
// TKT-050a production ports: soloSink carries the durable availability audit
// sink (the async sink buildAvailabilityServiceForEnv returns — nil when no
// durable sink exists) and intakeCounter carries the production Counter backend
// (deps.Cache, the pooled Valkey port — nil when unconfigured). Both are
// optional: absent ports degrade to the documented fail-safe postures below,
// never to silent unaudited/unlimited intake.
func newEnrollmentWiring(db *bun.DB, store authz.OpaqueRecordStore, repo authz.MembershipRepository, defaultSlug string, soloSink availability.AuditSink, intakeCounter availability.Counter, capabilityCodec authz.CapabilityCodec) *EnrollmentWiring {
	if db == nil || store == nil || repo == nil {
		return nil
	}
	// TKT-396: the capability single-use consume must run on a
	// tenant-scoped handle — provider_redemption_tokens is a TENANT-schema
	// table and its SQL is unqualified. Reuse the identity store's DSN
	// opener; a missing DSN leaves it nil so Consume fails closed.
	capabilityTenantOpener, openerErr := newProductionTenantOpener()
	if openerErr != nil {
		capabilityTenantOpener = nil
		log.Warn("server: capability redemption tenant opener unavailable; signed-capability path fails closed",
			zap.Error(openerErr))
	}
	blind := newBlindIndexer()
	encrypt := newEmailEncryptor()
	usersDir := authz.NewBunUserDirectory(db)
	usersDir.BlindIndex = blind
	usersDir.Encryptor = encrypt

	// TKT-141 S2: the per-tenant identity ceremony. Registration now
	// materializes the identity in the TENANT's own tables
	// (tenant.users / tenant.ident / tenant.memberships), so the
	// consumer path fails closed without this store — a missing seam
	// must never silently fall back to the shared model isolation
	// removes.
	var tenantIdent *authz.BunTenantIdentityStore
	tenantIdent, tenantErr := newTenantIdentityStore(db)
	if tenantErr != nil {
		tenantIdent = nil
		log.Warn("server: tenant identity store unavailable; enrollment will fail closed UNAVAILABLE",
			zap.Error(tenantErr))
	}
	if tenantIdent != nil {
		// TKT-318: field injection, the BunUserDirectory /
		// BunMembershipRepository precedent — the pending-invite
		// accept compares the bound email via this sealer. A nil
		// sealer (Transit unavailable) fails closed on tagged
		// rows; tag-less legacy rows keep the plaintext fallback.
		tenantIdent.BlindIndex = blind
	}
	if bunRepo, ok := repo.(*authz.BunMembershipRepository); ok {
		bunRepo.BlindIndex = blind
		// The channel-scoped exchange path (mint.go's
		// deriveTenancyInChannel) resolves the tenant capability off
		// the SAME repository object the auth service holds, so setting
		// it here covers the exchange as well as enrollment. Recorded
		// follow-up: construct the capability at repository
		// construction (server.go) instead of mutating the field from
		// the enrollment wiring.
		if tenantIdent != nil {
			bunRepo.TenantIdent = tenantIdent
		}
	}

	// TKT-050a F1: the solo routing record rides the production
	// availability audit port via SoloAuditAdapter (precedent:
	// DenialSinkAdapter in availability/audit.go) so the production
	// solo path records through AuditSink.Record with Action, Reason,
	// TenantID, and IPHash. A nil or non-durable sink (Nop, or an
	// adapter over one — see isUnavailableAvailabilityAudit) leaves
	// SoloAudit nil, and the unit fails the solo path closed
	// UNAVAILABLE rather than routing silently unaudited
	// (enrollment.go:1203-1204). There is no log-only fallback: an
	// operational emission without a durable row would overstate the
	// audit posture the AC2 bar pins.
	durableSink, soloAudit := soloSink, authz.SoloAuditSink(nil)
	if durableSink != nil && !isUnavailableAvailabilityAudit(durableSink) {
		soloAudit = availability.SoloAuditAdapter{Sink: durableSink}
	} else {
		durableSink = nil
		authLogWarn("enrollment wiring: no durable solo audit sink; solo self-join intake fails closed UNAVAILABLE (legacy consumer/org paths unaffected)")
	}

	// TKT-050a F2: the anonymous-intake edge gate rides the production
	// Counter backend when one is configured. It is ADDITIVE: the
	// legacy Global/SubLimiter mirrors in PutRecord stay regardless
	// (defense in depth — the edge gate binds per-source floods the
	// per-sub legacy buckets cannot see, and the legacy gates cover
	// the authenticated paths the edge gate never sees). With no
	// Counter backend there is nothing to charge against, so the
	// limiter stays nil and the legacy gates remain the only rate
	// defense: a fail-closed limiter here would deny EVERY email
	// enrollment (consumer self-serve included — the check at :886
	// runs pre-resolution, before the audience is known), converting
	// "no Valkey" into "no registration". Wiring activates with the
	// Cache, no code change. An explicitly injected fail-closed
	// backend (cache.DisabledCounter) is honored as-is: its errors
	// deny, which is what that injection asks for.
	var intakeLimiter *AnonymousIntakeLimiter
	if intakeCounter != nil {
		intakeLimiter = &AnonymousIntakeLimiter{Sustained: intakeCounter, Burst: intakeCounter, Audit: durableSink}
	}

	return &EnrollmentWiring{
		Deps: authz.EnrollmentDeps{
			Users:   usersDir,
			Members: repo,
			Records: store,
			Tenants: authz.NewBunTenantDirectory(db),
			// Tenant-bound invites + the platform-global pending
			// first-admin invite both live behind the tenant identity
			// store (ADR-025:51, :69, :112).
			TenantIdent: tenantIdent,
			Pending:     tenantIdent,
			// Invite seam as-is (TKT-103 owns production wiring for
			// the legacy global invites).
			Invites: authz.NewInMemoryInviteDirectory(),
			// TKT-103d §3 (ADR-038 Deferred item 7): production carries
			// the policy hook AND the tenancy-bound engine, so the
			// org path's vertical-aware seam is live — a non-nil
			// Policy alone never made the gate live (StatusHook nil
			// selected ActiveMembershipHook and every provider started
			// active). PolicyVerificationHook implements
			// VerticalAwareStatusHook; the Bun directory implements
			// industryReader, so ResolveVerticalForTenancy reads the
			// tenancy's stored industry server-side.
			StatusHook: authz.PolicyVerificationHook{},
			Policy:     policy.NewEngine(),
			// Idempotency nil
			// keeps natural replay (PutRecord carries no idempotency key on
			// the wire — metadata may supply one per-call when forwarded).
			// SoloAudit is the TKT-050a solo routing record, wired above:
			// the production availability adapter when a durable sink
			// exists, nil (unit fails closed) otherwise. The unit
			// requires it, so it is set here, not left for a later
			// injection point.
			SoloAudit:  soloAudit,
			BlindIndex: blind,
			Encryptor:  encrypt,
			// TKT-396: production capability verify + single-use. The
			// codec is the same instance the auto-release mint uses; the
			// consumer reuses the existing redemption-token consumed_at
			// marker keyed by the capability nonce. A nil codec (injected
			// wiring and tests that pass none) keeps the ceremony
			// byte-identical and fail closed: Enroll's gate needs both.
			EnrollmentCapability: capabilityCodec,
			CapabilityConsumer: authz.RedemptionCapabilityConsumer{
				Store: providerjourney.NewSchemaScopedRedemptionTokenStore(capabilityTenantOpener),
			},
		},
		DefaultAppSlug: defaultSlug,
		BlindIndex:     blind,
		IntakeLimiter:  intakeLimiter,
		Audit:          nil, // set by caller (RunWithDeps) via withEnrollment
	}
}

// newProductionTenantOpener builds the one DSN-based tenant-handle
// opener shared by the identity store (TKT-141) and the capability
// single-use store (TKT-396). A tenant-scoped handle must be born with
// the tenant's `search_path` (models.NewSchemaScopedDB): a shared pool
// cannot carry per-tenant session state. Bun exposes no DSN accessor on
// a handle, so the DSN comes from the same environment the server config
// reads (config.LoadConfig). A missing/empty DSN fails loudly — the
// enrollment path then fails closed UNAVAILABLE, never as a denial.
func newProductionTenantOpener() (func(schema string) (*bun.DB, error), error) {
	dsn := config.LoadConfig().DatabaseURL
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("server: DATABASE_URL is not set; tenant handles cannot be opened")
	}
	return func(schema string) (*bun.DB, error) {
		return models.NewSchemaScopedDB(dsn, schema)
	}, nil
}

// newTenantIdentityStore builds the production tenant-scoped identity
// store over the shared platform handle plus the tenant-handle opener.
func newTenantIdentityStore(db *bun.DB) (*authz.BunTenantIdentityStore, error) {
	opener, err := newProductionTenantOpener()
	if err != nil {
		return nil, err
	}
	return authz.NewBunTenantIdentityStore(db, opener), nil
}

// resolveEnrollmentRequest maps a PutRecord call onto the unit's contract.
// ok=false means "not an enrollable identity" (non-email sub): the caller must
// delegate to the legacy path, never deny — UUID/B1 flows predate enrollment and
// their tenancy binding is owned by DeriveTenancy, not by this slice.
func (w *EnrollmentWiring) resolveEnrollmentRequest(ctx context.Context, sub string, record []byte) (authz.EnrollmentRequest, bool, error) {
	if w == nil {
		return authz.EnrollmentRequest{}, false, nil
	}
	// TKT-141 F2: the email-shape discriminator is authz.EmailShapedSub, the
	// same predicate the allowlist gate above admits on — the two can never
	// disagree about which subs are email identities.
	if !authz.EmailShapedSub(sub) {
		return authz.EnrollmentRequest{}, false, nil
	}
	var md metadata.MD
	if incoming, ok := metadata.FromIncomingContext(ctx); ok {
		md = incoming
	}
	first := func(key string) string {
		if len(md) == 0 {
			return ""
		}
		if vs := md.Get(key); len(vs) > 0 {
			return strings.TrimSpace(vs[0])
		}
		return ""
	}
	// TKT-335: the audience is derived server-side, never trusted
	// from a client-presented hint (the former `x-enroll-audience`
	// header is removed — web send, gateway forwarding, and this
	// consumption are all deleted). A presented invite token selects
	// the org path, whose role binds from the invite row inside the
	// accept transaction (Enroll, enrollment.go:1421); no token is
	// the consumer register path, untouched. The Independent branch
	// stays unit-reachable (direct Enroll callers) but no wire path
	// selects it anymore — a provider's role arrives as a membership
	// row (invite accept), and login derives it from there.
	aud := authz.AudienceConsumer
	inviteToken := first(enrollMetaInvite)
	if strings.TrimSpace(inviteToken) != "" {
		aud = authz.AudienceOrgProvider
	}
	// TKT-202 + operator directive: the server-side default WINS over
	// `x-app-slug`, and is refused outright in production. One rule, three
	// doors (this ceremony, the login read, the JWT mint) — see
	// resolveAppSlug for why precedence is reversed from the original
	// metadata-first order.
	//
	// The production refusal PROPAGATES rather than degrading to ok=false.
	// ok=false means "not an enrollable identity", and the caller answers
	// that by delegating to the legacy path — which would write a shared
	// `public.opaque_records` row for a C-side email, i.e. exactly the
	// second authority ADR-025:111 bans. A misconfiguration must not be
	// able to reach the legacy writer.
	slug, slugErr := resolveAppSlug(first(enrollMetaSlug), w.DefaultAppSlug)
	if slugErr != nil {
		return authz.EnrollmentRequest{}, false, slugErr
	}
	return authz.EnrollmentRequest{
		Email:          sub, // Enroll applies NormalizeEmail; raw form is correct here.
		Audience:       aud,
		AppSlug:        slug,
		InviteToken:    inviteToken,
		Record:         record,
		IdempotencyKey: first(enrollMetaIdemKey),
	}, true, nil
}

// enrollmentGRPCError maps the unit's vocabulary onto the record surface without
// leaking cause: denials (unknown slug, conflicts, clobber) share Signal's generic
// UNAUTHENTICATED "Authentication failed" (no oracle); shape violations share the
// existing INVALID_ARGUMENT string; outages share UNAVAILABLE. Pending-approval is
// the interim TKT-103 mapping (FAILED_PRECONDITION, generic body) — TKT-103 owns
// the final wire mapping for that state. The cross-identity duplicate is the one
// named exception (TKT-331i user ruling): ErrEmailAlreadyTaken maps onto
// ALREADY_EXISTS "email is already taken" so the gateway can answer 409 — never
// the generic denial, never the invite NotFound miss.
func enrollmentGRPCError(err error) error {
	switch {
	case errors.Is(err, authz.ErrEmailAlreadyTaken):
		return status.Error(codes.AlreadyExists, "email is already taken")
	case errors.Is(err, authz.ErrEnrollmentInvalid):
		return recordInvalidRequest
	case errors.Is(err, authz.ErrEnrollmentDenied):
		return status.Error(codes.Unauthenticated, "Authentication failed")
	case errors.Is(err, authz.ErrEnrollmentPendingApproval):
		return status.Error(codes.FailedPrecondition, "Authentication failed")
	default:
		return recordUnavailable
	}
}

// enrollOutcomeName is the server-side audit outcome (logs only, never the wire).
func enrollOutcomeName(err error) string {
	switch {
	case err == nil:
		return "enrolled"
	case errors.Is(err, authz.ErrEmailAlreadyTaken):
		return "email_taken"
	case errors.Is(err, authz.ErrEnrollmentInvalid):
		return "invalid"
	case errors.Is(err, authz.ErrEnrollmentDenied):
		return "denied"
	case errors.Is(err, authz.ErrEnrollmentPendingApproval):
		return "pending_approval"
	default:
		return "unavailable"
	}
}

// enrollFailureReason shapes the audit failure_reason: the stable outcome
// code plus the (truncated, non-PII) cause for safe validation/denial
// codes. The unavailable branch carries the stable code ONLY: unavailable
// wraps store/Transit internals (connection state, wrapped driver detail)
// that must never land in an immutable signed row — full detail stays in
// the warn log at the call site.
// Truncation is by rune so multi-byte text never splits mid-character.
func enrollFailureReason(err error) string {
	code := enrollOutcomeName(err)
	if err == nil {
		return code
	}
	if code == "unavailable" {
		return code
	}
	msg := strings.TrimSpace(err.Error())
	if runes := []rune(msg); len(runes) > 200 {
		msg = string(runes[:200])
	}
	if msg == "" || msg == code {
		return code
	}
	return code + ": " + msg
}

// enrollmentServiceActor is the audit actor for the enrollment ceremony:
// the mesh-internal enroll service, never a user (pre-auth surface, no
// user identity exists yet).
func enrollmentServiceActor() audit.Actor {
	return audit.Actor{Type: audit.ActorTypeService, ID: "enroll"}
}

// enrollmentPeerActor maps the mTLS caller identity onto the audit actor
// for the enrollment read mirror: empty (plaintext hatch) becomes
// "unknown", never "". Own copy — record_grpc.go carries the sibling
// lane's twin, and the two must not be merged while that file has
// uncommitted hunks.
func enrollmentPeerActor(caller string) audit.Actor {
	if caller == "" {
		caller = "unknown"
	}
	return audit.Actor{Type: audit.ActorTypeService, ID: caller}
}

// enrollmentPeerName resolves the mTLS caller for read-path audit actors,
// mirroring getRecordBlindIndex's resolution (same rule, so the two cannot
// drift: listed identities pass, empty falls to the TLS extractor).
func enrollmentPeerName(ctx context.Context, svc *RecordService) string {
	if svc == nil {
		return ""
	}
	identity := svc.PeerIdentity
	if identity == nil {
		identity = peerIdentityFromTLS
	}
	return identity(ctx)
}

// enrollmentUnknownTenantMeta is the minimal audit metadata for branches
// where tenancy was never resolved: tenant_id "unknown" (never guessed;
// fp is already the resource ID so it is not duplicated here). Own copy
// for the same reason as enrollmentPeerActor.
func enrollmentUnknownTenantMeta() map[string]interface{} {
	return map[string]interface{}{"tenant_id": "unknown"}
}

// enrollmentStartedMeta builds the metadata for the enrollment.started
// row: entry-channel context (audience + app_slug when known) plus
// tenant_id "unknown" — tenancy is unresolved pre-Enroll and must never
// be guessed. Pure: unit-pinned (tenant_id key presence, no "tenant" key).
func enrollmentStartedMeta(audience, appSlug string) map[string]interface{} {
	meta := map[string]interface{}{"tenant_id": "unknown"}
	if a := strings.TrimSpace(audience); a != "" {
		meta["audience"] = a
	}
	if sl := strings.TrimSpace(appSlug); sl != "" {
		meta["app_slug"] = sl
	}
	return meta
}

// enrollmentFailureMeta builds the metadata for an enrollment.completed
// failure/denial row: the stable outcome code plus the same pre-tenancy
// keys as started. Pure: unit-pinned alongside enrollmentStartedMeta.
func enrollmentFailureMeta(code, audience, appSlug string) map[string]interface{} {
	meta := enrollmentStartedMeta(audience, appSlug)
	meta["code"] = code
	return meta
}

// enrollmentDenyKind names the pre-gate refusal a PutRecord denial row describes.
type enrollmentDenyKind string

const (
	enrollDenyAllowlist enrollmentDenyKind = "allowlist"
	enrollDenySlugFault enrollmentDenyKind = "slug-fault"
	enrollDenyNoSlug    enrollmentDenyKind = "no-slug"
)

// enrollmentDenyOutcome maps a pre-gate refusal kind onto the record-lane
// outcome vocabulary: client-shape refusals are "denied", operator-side
// faults are "failure". The failure_reason is the stable code in both
// cases (invalid for shape, unavailable for faults — sanitized, no wrapped
// detail). Pure: unit-pinned.
func enrollmentDenyOutcome(kind enrollmentDenyKind) (outcome, reason string) {
	if kind == enrollDenyAllowlist {
		return "denied", "invalid"
	}
	return "failure", "unavailable"
}

// enrollAuditLog is the single funnel for enrollment signed-audit
// emissions. Nil-safe (a nil logger is a no-op); an audit error warn-logs
// with the site + action and never fails the RPC (availability posture:
// audit must never deny an enrollment or a login read).
func (s *EnrollmentRecordServer) enrollAuditLog(ctx context.Context, site, action string, actor audit.Actor, fp string, opts ...audit.Option) {
	if s == nil || s.enroll == nil || s.enroll.Audit == nil {
		return
	}
	if auditErr := s.enroll.Audit.Log(ctx, action, actor, audit.Resource{Type: "record", ID: fp}, opts...); auditErr != nil {
		authLogWarn(site+": audit log failed", zap.Error(auditErr), zap.String("action", action))
	}
}

// EnrollmentRecordServer is the live OpaqueRecordService: GetRecord delegates
// to the legacy resolve by default and to the TKT-127 blind-index resolve
// when CSPRNG_PII_READ_SWITCH=1 with a wired BlindIndex (see GetRecord);
// PutRecord routes email-shaped subs through Enroll and delegates
// everything else to the legacy write. Register THIS (via withEnrollment), not
// *RecordGRPCServer directly, at the wiring point in server.go.
type EnrollmentRecordServer struct {
	signalv1.UnimplementedOpaqueRecordServiceServer

	inner  *RecordGRPCServer
	enroll *EnrollmentWiring
}

// withEnrollment returns the Enroll-routed server, or the legacy server unchanged
// when no wiring is configured (nil enroll = DB was unreachable at startup: the
// legacy handler's own nil-store guards fail those calls closed per-call).
func withEnrollment(inner *RecordGRPCServer, enroll *EnrollmentWiring) signalv1.OpaqueRecordServiceServer {
	if enroll == nil {
		return inner
	}
	return &EnrollmentRecordServer{inner: inner, enroll: enroll}
}

// withAudit returns the EnrollmentRecordServer with the audit logger set,
// or the legacy server unchanged when no wiring is configured.
// This is the post-construction injection point for the audit logger
// (TKT-049b): the enrollment wiring is built before the audit logger
// is available, so the audit field is set after construction.
func withAudit(s signalv1.OpaqueRecordServiceServer, audit audit.AuditLogger) signalv1.OpaqueRecordServiceServer {
	if audit == nil {
		return s
	}
	if e, ok := s.(*EnrollmentRecordServer); ok {
		e.enroll.Audit = audit
		return e
	}
	return s
}

// GetRecord is the login read: legacy delegation by default; the TKT-127
// phase-4 blind-index path when the operator flipped CSPRNG_PII_READ_SWITCH=1
// AND the Transit capability is wired. Non-email subs (UUID/B1) always take
// the legacy path — they carry no PII and have no blind-index row (see
// authz.ResolveRecordBlindIndex). Flag-set-but-no-capability fails closed
// UNAVAILABLE (loud): the flag declares reads must not touch plaintext, so
// silently serving plaintext would defeat the cutover and mask the outage —
// the operator reverts by unsetting the flag (no redeploy).
//
// TKT-191: a request that presents a TENANT CHANNEL never takes the
// blind-index path. That path is the shared regime's — email_lookup →
// user → memberships → the GLOBAL `public.opaque_records` row — and a
// channeled request must read the channel's own tables (or, until S3b
// lands the channel-scoped read, nothing at all). Delegating is the
// fail-closed direction: inner.GetRecord applies the channel, so the
// request lands in the channel regime with no fallback in either
// direction. Routing it here instead would make the transport's first
// expressible channel readable THROUGH the other regime's store — the
// dual-authority / cross-regime class ADR-025:111 bans, and reachable
// the moment a peer starts sending the field.
//
// TKT-202: a TENANT-LOCAL sub that presents NO channel no longer falls to
// the legacy channel-less path either. Peers send `tenant_id` empty (the
// gateway has no tenant to name pre-auth and sends `tenantId ?? ”`;
// Signal sends an explicit empty string), so the tenant-local read had no
// way to reach the channel-scoped verifier that holds its credential. It
// now DERIVES its channel server-side from the same tenant resolution
// putrecord used, so it lands in the channel regime by construction.
//
// The derivation is deliberately NOT extended to EMAIL-shaped subs. An
// email cannot be classified as C-side or B1 before the read — resolving
// which is precisely what the blind-index arm does — and that arm is the
// only thing serving a B1 operator's shared row. See the sub-shape
// classification in the body.
func (s *EnrollmentRecordServer) GetRecord(ctx context.Context, req *signalv1.GetRecordRequest) (*signalv1.GetRecordResponse, error) {
	if s == nil || s.inner == nil {
		logCoreExit("opaque.GetRecord", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, recordUnavailable
	}
	sub := ""
	channeled := false
	if req != nil {
		sub = req.GetSub()
		channeled = strings.TrimSpace(req.GetTenantId()) != ""
	}
	start := time.Now()
	svc := s.inner.Svc
	// SUB-SHAPE CLASSIFICATION, and it is load-bearing rather than
	// cosmetic. Three shapes reach this door and only ONE of them can be
	// told apart from the others BEFORE the read happens:
	//
	//   - EMAIL-shaped. Ambiguous by construction: a C-side identity and a
	//     B1/operator account are both reached by an email, and it is the
	//     blind-index arm that resolves the anchor and only then decides
	//     which. So emails STAY on that arm — it is how a positively
	//     established B1 subject's `tenant_id IS NULL` row is served
	//     (TKT-192 S3b), and rerouting them would strand every operator
	//     login. `TestChanneledRequestNeverTakesTheBlindIndexPath` pins
	//     that population and must keep passing.
	//   - CANONICAL UUID. The shared regime's operator subject shape:
	//     anchor-keyed, legitimately channel-less, never given a tenant
	//     channel.
	//   - NEITHER. A tenant-local login identifier — 43 base64url
	//     characters, no "@", not a UUID, stored in `tenant_{slug}.ident`.
	//     This is the only shape the channeled read can be entered for
	//     without guessing, and it is exactly the shape that shape exists
	//     to serve.
	emailShaped := authz.EmailShapedSub(sub)
	tenantLocal := !emailShaped && !authz.CanonicalUUIDSub(sub)
	if s.enroll == nil || !authz.PIIReadSwitchOn() || (!emailShaped && !tenantLocal) || channeled {
		return s.inner.GetRecord(ctx, req)
	}
	if s.enroll.BlindIndex == nil {
		authLogWarn("enrollment getrecord: read switch ON but no BlindIndex capability (Transit unwired) — failing closed; unset CSPRNG_PII_READ_SWITCH to revert",
			zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
			zap.String("outcome", "unavailable"))
		// TKT-049b: terminal operator fault — signed failure row (no arm below runs).
		s.enrollAuditLog(ctx, "enrollment getrecord", "record.accessed", enrollmentPeerActor(enrollmentPeerName(ctx, svc)), authz.TokenFingerprint(sub),
			audit.WithOutcome("failure"), audit.WithFailureReason("blind-index-unavailable"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
		return nil, recordUnavailable
	}
	if tenantLocal {
		// TKT-202: a tenant-local login read arrives with NO channel — the
		// gateway sends `tenantId ?? ''` and Signal sends an explicit
		// empty `tenant_id` — so it would fall through to the channel-LESS
		// path and read the SHARED table, which post-demotion holds B1
		// rows only and cannot hold this verifier. The defect is channel
		// DELIVERY, not the store layer: the channel-scoped reader is
		// landed and correct.
		//
		// A tenant-local sub can only be C-side, so there is no other
		// regime it could belong to and an unresolvable slug is a hard
		// fail-closed rather than a fall-through.
		ch, chErr := authz.ResolveTenantChannel(ctx, s.enroll.Deps.Tenants, s.enroll.DefaultAppSlug)
		if chErr != nil {
			authLogWarn("enrollment getrecord: no derivable tenant channel (CSPRNG_DEFAULT_APP_SLUG unset or unresolvable) — failing closed",
				zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
				zap.String("outcome", "unavailable"),
				zap.Error(chErr))
			// TKT-049b: terminal — no delegation happens below, so this arm
			// owns the row. Operator-side (no slug configured) → failure.
			s.enrollAuditLog(ctx, "enrollment getrecord", "record.accessed", enrollmentPeerActor(enrollmentPeerName(ctx, svc)), authz.TokenFingerprint(sub),
				audit.WithOutcome("failure"), audit.WithFailureReason("channel-unavailable"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
			return nil, recordUnavailable
		}
		return s.inner.GetRecord(authz.WithTenantChannel(ctx, ch), req)
	}
	if emailShaped {
		// TKT-202: an EMAIL is the C-side start point (ADR-025:47), and
		// it is ambiguous before the read — it may be a C-side identity or
		// a B1 operator. So the email is resolved in the tenant FIRST, and
		// only a miss falls through to the operator arm below.
		//
		// The fall-through is safe precisely because the channel here is
		// DERIVED, never presented: a peer that named its own tenant gets
		// no such second chance (that is `TestChanneledRequestNeverTakes
		// TheBlindIndexPath`). And the two arms serve disjoint
		// populations — a C-side verifier exists only in
		// `tenant_{slug}.ident`, a B1 one only as a `tenant_id IS NULL`
		// row — so at most one can produce a serve, and neither can
		// become a second authority for a credential.
		//
		// No slug configured means no channel to resolve in, and the
		// email goes straight to the operator arm: that is the state
		// today, and it is what keeps a B1 login working when the
		// deployment has no single-app slug.
		if ch, chErr := authz.ResolveTenantChannel(ctx, s.enroll.Deps.Tenants, s.enroll.DefaultAppSlug); chErr == nil {
			res, resErr := authz.ResolveRecordEmailInChannel(ctx, ch, sub, s.enroll.BlindIndex, svc.Repo)
			if resErr != nil {
				authLogWarn("enrollment getrecord (channel): tenant resolution unavailable",
					zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
					zap.String("outcome", "unavailable"),
					zap.Error(resErr))
				// TKT-049b: terminal outage — signed failure row. A channel
				// MISS is not terminal (it falls through to the blind-index
				// arm below, which owns that row), only an error returns here.
				s.enrollAuditLog(ctx, "enrollment getrecord (channel)", "record.accessed", enrollmentPeerActor(enrollmentPeerName(ctx, svc)), authz.TokenFingerprint(sub),
					audit.WithOutcome("failure"), audit.WithFailureReason("channel-unavailable"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
				return nil, recordUnavailable
			}
			if res.Found {
				authLogInfo("enrollment getrecord (channel)",
					zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
					zap.String("tenant", res.Tenant),
					zap.String("outcome", string(res.Outcome)),
					zap.Int64("latency_ms", time.Since(start).Milliseconds()))
				// TKT-049b: terminal serve — signed success row with the
				// serving tenant (fp stays the resource ID).
				tenant := res.Tenant
				if tenant == "" {
					tenant = "unknown"
				}
				s.enrollAuditLog(ctx, "enrollment getrecord (channel)", "record.accessed", enrollmentPeerActor(enrollmentPeerName(ctx, svc)), authz.TokenFingerprint(sub),
					audit.WithOutcome(string(res.Outcome)), audit.WithMetadata(map[string]interface{}{"tenant": tenant, "tenant_id": tenant, "found": res.Found, "latency_ms": time.Since(start).Milliseconds()}))
				return &signalv1.GetRecordResponse{Record: res.Record, Found: res.Found}, nil
			}
			// TKT-335: the default-slug channel missed. The human may
			// still hold an Independent enrollment — its grant lives in
			// the deterministic `ind_` scope, which no directory row
			// names and no login leg addressed before this fallback.
			// The channel here is DERIVED (never presented), so a
			// second deterministic derivation cannot re-point a
			// peer-named tenant; a miss here still falls through to
			// the operator arm below. A fallback-read failure is a
			// miss, not an outage: the B1 arm must keep working when
			// this read cannot. The served role is read from the
			// `ind_` scope's tenant-local membership row — never from
			// any client-presented hint.
			if indCh, ok := independentChannelForEmail(ctx, svc.Repo, s.enroll.BlindIndex, sub); ok {
				if indRes, indErr := authz.ResolveRecordEmailInChannel(ctx, indCh, sub, s.enroll.BlindIndex, svc.Repo); indErr == nil && indRes.Found {
					res = indRes
				}
			}
			if res.Found {
				authLogInfo("enrollment getrecord (channel)",
					zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
					zap.String("tenant", res.Tenant),
					zap.String("outcome", string(res.Outcome)),
					zap.Int64("latency_ms", time.Since(start).Milliseconds()))
				// TKT-049b: terminal serve — signed success row with the
				// serving tenant (fp stays the resource ID).
				tenant := res.Tenant
				if tenant == "" {
					tenant = "unknown"
				}
				s.enrollAuditLog(ctx, "enrollment getrecord (channel)", "record.accessed", enrollmentPeerActor(enrollmentPeerName(ctx, svc)), authz.TokenFingerprint(sub),
					audit.WithOutcome(string(res.Outcome)), audit.WithMetadata(map[string]interface{}{"tenant": tenant, "tenant_id": tenant, "found": res.Found, "latency_ms": time.Since(start).Milliseconds()}))
				return &signalv1.GetRecordResponse{Record: res.Record, Found: res.Found}, nil
			}
			// Not a C-side identity in either channel — fall through to the
			// operator arm, which positively establishes B1 and serves
			// only a tenant-less row.
		}
	}
	return s.getRecordBlindIndex(ctx, sub)
}

// getRecordBlindIndex serves the login read through the blind index
// (email_lookup → user; user_id → memberships → record). The peer,
// shape, and limiter gates are MIRRORED from RecordGRPCServer.GetRecord
// (same rule, same denials — the checks live inline in record_grpc.go,
// a file this slice does not own; if that gate changes, this mirror
// must follow — same follow-up convention as the PutRecord mirror
// above). Audit shape matches the legacy path (fingerprint + tenant +
// outcome + latency; record bytes never logged).
//
// STILL REACHABLE, and that is deliberate. TKT-202 routes the TENANT-LOCAL
// sub shape away from this arm (it derives a channel instead), but an
// EMAIL-shaped sub stays here: a C-side identity and a B1 operator are
// both reached by an email, and this arm is what resolves the anchor and
// then decides which — it is how a positively-established B1 subject's
// `tenant_id IS NULL` row is served after the TKT-192 S3b demotion.
// Narrowing this arm to tenant-local subs only is what keeps B1 operator
// login working; `TestChanneledRequestNeverTakesTheBlindIndexPath` is the
// pin that proves it.
func (s *EnrollmentRecordServer) getRecordBlindIndex(ctx context.Context, sub string) (*signalv1.GetRecordResponse, error) {
	start := time.Now()
	svc := s.inner.Svc
	if svc == nil {
		return nil, recordUnavailable
	}

	identity := svc.PeerIdentity
	if identity == nil {
		identity = peerIdentityFromTLS
	}
	caller := identity(ctx)
	if !svc.peerAllowed(caller) {
		authLogWarn("enrollment getrecord (blind index): peer denied")
		// TKT-049b: mirrors the legacy GetRecord peer-denied row (same
		// action, outcome, reason) — this arm never delegates, so it owns
		// its rows.
		s.enrollAuditLog(ctx, "enrollment getrecord (blind index)", "record.accessed", enrollmentPeerActor(caller), authz.TokenFingerprint(sub),
			audit.WithOutcome("denied"), audit.WithFailureReason("peer-denied"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
		return nil, recordAuthDenied
	}
	if caller == "" {
		authLogWarn("enrollment getrecord (blind index): plaintext call allowed (INTERIM dev-only)")
	}
	fp := authz.TokenFingerprint(sub)
	if sub == "" || len(sub) > authz.MaxSubLen {
		authLogWarn("enrollment getrecord (blind index): invalid sub",
			zap.String("outcome", "invalid"))
		// TKT-049b: same mirror as peer-denied above.
		s.enrollAuditLog(ctx, "enrollment getrecord (blind index)", "record.accessed", enrollmentPeerActor(caller), fp,
			audit.WithOutcome("denied"), audit.WithFailureReason("invalid-sub"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
		return nil, recordInvalidRequest
	}
	// TKT-049b scoped exception: NO signed rows on the two rate-limit
	// denials below (warn-log-only). Same amplification reason as the
	// PutRecord mirror and the record lane's own rate-limited branches.
	if svc.GlobalLimiter != nil && !svc.GlobalLimiter.Allow("global") {
		authLogWarn("enrollment getrecord (blind index): rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}
	if svc.SubLimiter != nil && !svc.SubLimiter.Allow("sub:"+fp) {
		authLogWarn("enrollment getrecord (blind index): rate limited",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "rate-limited"))
		return nil, recordRateDenied
	}

	res, err := authz.ResolveRecordBlindIndex(ctx, sub, s.enroll.BlindIndex, svc.Store, svc.Repo)
	if err != nil {
		authLogWarn("enrollment getrecord (blind index): store unavailable",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", "unavailable"))
		// TKT-049b: terminal outage — signed failure row.
		s.enrollAuditLog(ctx, "enrollment getrecord (blind index)", "record.accessed", enrollmentPeerActor(caller), fp,
			audit.WithOutcome("failure"), audit.WithFailureReason("store-unavailable"), audit.WithMetadata(enrollmentUnknownTenantMeta()))
		return nil, recordUnavailable
	}
	tenant := res.Tenant
	if tenant == "" {
		tenant = "unknown"
		if res.IsB1 {
			tenant = "b1"
		}
	}
	authLogInfo("enrollment getrecord (blind index)",
		zap.String("sub_fingerprint", fp),
		zap.String("tenant", tenant),
		zap.String("outcome", string(res.Outcome)),
		zap.Int64("latency_ms", time.Since(start).Milliseconds()))
	// TKT-049b: terminal serve (found or dummy miss) — signed success row
	// mirroring the legacy GetRecord success shape.
	s.enrollAuditLog(ctx, "enrollment getrecord (blind index)", "record.accessed", enrollmentPeerActor(caller), fp,
		audit.WithOutcome(string(res.Outcome)), audit.WithMetadata(map[string]interface{}{"tenant": tenant, "tenant_id": tenant, "found": res.Found, "latency_ms": time.Since(start).Milliseconds()}))
	return &signalv1.GetRecordResponse{
		Record: res.Record,
		Found:  res.Found,
	}, nil
}

// PutRecord is the C1 register write: email subs enroll (users + membership +
// record triple), non-email subs take the legacy path.
func (s *EnrollmentRecordServer) PutRecord(ctx context.Context, req *signalv1.PutRecordRequest) (*signalv1.PutRecordResponse, error) {
	if s == nil || s.inner == nil {
		logCoreExit("opaque.PutRecord", coreReasonBackendOutage, coreCauseStoreUnavailable, coreStatusUnavailable)
		return nil, recordUnavailable
	}
	sub := ""
	var record []byte
	if req != nil {
		sub, record = req.GetSub(), req.GetRecord()
	}
	// Public-shape gate, mirroring RecordGRPCServer.PutRecord's rule (same
	// function, so the two cannot drift; the shape is public knowledge, no
	// oracle either way). TKT-141 F2: the rule is a POSITIVE ALLOWLIST —
	// email-shaped or canonical UUID, the two shapes the shared record
	// authority can justify. A tenant-local 43-char base64url sub is neither,
	// and letting one through would have `s.inner.PutRecord` treat its
	// ErrNoTenancy as "B1 / tenant-less" and write the verifier into the
	// shared public.opaque_records (a second authority for a credential
	// tenant.ident owns — ADR-025:111). Fail closed, one generic error.
	if !authz.SharedRegimeSubAllowlisted(sub) {
		authLogWarn("enrollment putrecord: sub not in the shared-regime allowlist",
			zap.String("outcome", "invalid"))
		// TKT-049b: pre-gate denial — signed completed/denied row alongside
		// the operational warn above. No started row: the ceremony never
		// began. Tenancy unresolved → tenant_id "unknown", never guessed.
		outcome, reason := enrollmentDenyOutcome(enrollDenyAllowlist)
		s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.completed", enrollmentServiceActor(), authz.TokenFingerprint(sub),
			audit.WithOutcome(outcome), audit.WithFailureReason(reason), audit.WithMetadata(enrollmentFailureMeta(reason, "", "")))
		return nil, recordInvalidRequest
	}
	if s.enroll == nil {
		return s.inner.PutRecord(ctx, req)
	}
	// TKT-050a: anonymous-intake edge gate — IP-hash sustained/burst
	// tiers BEFORE channel resolution, so unauthenticated flood cannot
	// reach the directory/store seams. Fail-closed generic denial, the
	// same enumeration-free shape as the legacy rate paths below;
	// warn-log-only per the TKT-049b rate-limit posture (attacker-paced
	// denials mint no signed rows).
	if s.enroll.IntakeLimiter != nil {
		if limitErr := s.enroll.IntakeLimiter.Check(ctx, anonymousIntakeIPHash(ctx)); limitErr != nil {
			authLogWarn("enrollment putrecord: anonymous intake limited",
				zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
				zap.String("outcome", "rate-limited"))
			return nil, recordRateDenied
		}
	}
	ereq, ok, reqErr := s.enroll.resolveEnrollmentRequest(ctx, sub, record)
	if reqErr != nil {
		// The production refusal (or any slug-resolution fault) is an
		// operator misconfiguration, so it is UNAVAILABLE — loud and
		// operator-actionable — and never a client-shape denial that
		// invites an endless retry. Critically it does NOT fall through to
		// the legacy path below.
		authLogWarn("enrollment putrecord: tenant slug could not be resolved (CSPRNG_DEFAULT_APP_SLUG set in production?)",
			zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
			zap.String("outcome", "unavailable"),
			zap.Error(reqErr))
		// TKT-049b: operator-side fault — signed completed/failure row with
		// the STABLE code only (reqErr may carry env/config detail; it stays
		// in the warn above, never in the immutable row).
		outcome, reason := enrollmentDenyOutcome(enrollDenySlugFault)
		s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.completed", enrollmentServiceActor(), authz.TokenFingerprint(sub),
			audit.WithOutcome(outcome), audit.WithFailureReason(reason), audit.WithMetadata(enrollmentFailureMeta(reason, "", "")))
		return nil, recordUnavailable
	}
	if !ok {
		// Non-email identity (UUID/B1): legacy tenancy path, untouched. The
		// allowlist gate above already rejected every shape the shared
		// writer cannot justify, so the only subs that can arrive here are
		// the canonical-UUID ones. This re-assertion is the statement of
		// that invariant AT THE DELEGATION: the legacy path is the one that
		// can write the shared table, and it must never be reached with a
		// sub this package cannot justify — independently of how the gate
		// above evolves.
		if !authz.SharedRegimeSubAllowlisted(sub) {
			authLogWarn("enrollment putrecord: refusing legacy delegation for a sub outside the allowlist",
				zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
				zap.String("outcome", "invalid"))
			return nil, recordInvalidRequest
		}
		return s.inner.PutRecord(ctx, req)
	}
	if ereq.Audience == authz.AudienceConsumer && strings.TrimSpace(ereq.AppSlug) == "" {
		// Server misconfiguration (no default slug, no metadata slug): fail
		// closed LOUD as unavailable, never as a client-shape denial and never
		// as a record-only orphan write.
		authLogWarn("enrollment putrecord: no app slug (CSPRNG_DEFAULT_APP_SLUG unset, no x-app-slug metadata)",
			zap.String("sub_fingerprint", authz.TokenFingerprint(sub)),
			zap.String("outcome", "unavailable"))
		// TKT-049b: same operator-fault shape as the slug fault; the entry
		// channel is known from ereq, the tenant still is not.
		outcome, reason := enrollmentDenyOutcome(enrollDenyNoSlug)
		s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.completed", enrollmentServiceActor(), authz.TokenFingerprint(sub),
			audit.WithOutcome(outcome), audit.WithFailureReason(reason), audit.WithMetadata(enrollmentFailureMeta(reason, string(ereq.Audience), "")))
		return nil, recordUnavailable
	}
	// Rate limits ride the SAME limiter instances as the legacy path (same
	// thresholds, same generic denial) — mirrored checks, not shared code, because
	// the legacy checks live inline in a file this slice does not own. If that
	// file's gate changes, this mirror must follow (recorded follow-up).
	// TKT-049b scoped exception: NO signed row on rate-limit denials.
	// Rate-limit denials are attacker-paced (a probe can mint them at will);
	// the record lane keeps the same branches warn-log-only for the same
	// amplification reason. The warn logs above stay as the record.
	if svc := s.inner.Svc; svc != nil {
		fp := authz.TokenFingerprint(sub)
		if svc.GlobalLimiter != nil && !svc.GlobalLimiter.Allow("global") {
			authLogWarn("enrollment putrecord: rate limited",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "rate-limited"))
			return nil, recordRateDenied
		}
		if svc.SubLimiter != nil && !svc.SubLimiter.Allow("sub:"+fp) {
			authLogWarn("enrollment putrecord: rate limited",
				zap.String("sub_fingerprint", fp),
				zap.String("outcome", "rate-limited"))
			return nil, recordRateDenied
		}
	}

	fp := authz.TokenFingerprint(sub)
	// TKT-049b: enrollment.started marks the past-gate start (rate-limit
	// checks above passed), not the result. Tenant is unresolved
	// pre-Enroll, so metadata carries tenant_id "unknown" (never guessed);
	// app_slug + audience give the entry-channel context instead. Outcome
	// success: the start itself succeeded.
	s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.started", enrollmentServiceActor(), fp,
		audit.WithOutcome("success"), audit.WithMetadata(enrollmentStartedMeta(string(ereq.Audience), ereq.AppSlug)))

	out, err := authz.Enroll(ctx, s.enroll.Deps, ereq)
	if err != nil {
		authLogWarn("enrollment putrecord: not enrolled",
			zap.String("sub_fingerprint", fp),
			zap.String("outcome", enrollOutcomeName(err)),
			zap.Error(err))
		// Failure: tenant still unresolved — tenant_id "unknown", same
		// entry-channel context as started. The stable outcome code
		// travels in metadata["code"]; the sanitized detail in
		// failure_reason (unavailable carries the code only — see
		// enrollFailureReason). No metadata["outcome"]: the outcome already
		// travels in the record's outcome field + failure_reason.
		code := enrollOutcomeName(err)
		s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.completed", enrollmentServiceActor(), fp,
			audit.WithOutcome("failure"), audit.WithFailureReason(enrollFailureReason(err)), audit.WithMetadata(enrollmentFailureMeta(code, string(ereq.Audience), ereq.AppSlug)))
		return nil, enrollmentGRPCError(err)
	}
	// No legacy authLogInfo here: the signed enrollment.completed audit below
	// is the success record (operational warns above are kept).
	// Success: tenant resolved — tenant_id populates the platform
	// logger's tenant_id column (platform_logger.go keys it off
	// metadata["tenant_id"]); "tenant" is kept for existing readers.
	s.enrollAuditLog(ctx, "enrollment putrecord", "enrollment.completed", enrollmentServiceActor(), fp,
		audit.WithOutcome("success"), audit.WithMetadata(map[string]interface{}{"tenant": out.TenantID.String(), "tenant_id": out.TenantID.String(), "role": string(out.Role)}))
	return &signalv1.PutRecordResponse{}, nil
}
