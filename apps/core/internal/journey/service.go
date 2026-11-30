// Journey service (TKT-049 Slice A): the frozen HTTP/gRPC journey
// surface as domain operations.
//
// Coverage: every method resolves {slug} → tenants.id at the
// boundary (never joins by slug), enforces the AllowedTransitions
// state machine, applies the slug lock, honors Idempotency-Key
// replay on the four POSTs, projects token-free InvitationViews,
// and scopes wizard ops to the TKT-080 bootstrap credential's
// BoundTenantID. Provisioning itself is Slice B's (see
// provision_seam.go); Complete/Retry only flip state and call the
// seam.
package journey

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/audit"
	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/openbao"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/policy"
)

// DefaultReservationTTL is the frozen slug-reservation TTL (ADR-011
// §4): a wizard_in_progress row holds its slug for 24h before the
// cleanup reap moves it to abandoned. Configurable via Config.
const DefaultReservationTTL = 24 * time.Hour

// DefaultInviteTTL is the invite-token lifetime until product freezes
// the expiry default (TKT-049 recommends 7 days — this slice adopts
// it; confirm with product before launch).
const DefaultInviteTTL = 7 * 24 * time.Hour

// Config tunes the Service. Zero values select the documented
// defaults; tests pin short windows and deterministic fakes.
type Config struct {
	// ReservationTTL overrides DefaultReservationTTL.
	ReservationTTL time.Duration
	// InviteTTL overrides DefaultInviteTTL.
	InviteTTL time.Duration
	// Now overrides time.Now.
	Now func() time.Time
	// NewID mints tenant/invitation ids (default uuid.NewString).
	NewID func() string
	// NewToken mints 32-byte base64url invite tokens (default
	// crypto/rand — same shape as authz's invite tokens).
	NewToken func() (string, error)
	// InviteAppBaseURL is the origin the invite accept link is
	// built on (default CSPRNG_APP_BASE_URL, then
	// DefaultInviteAppBaseURL dev fallback — see email.go).
	InviteAppBaseURL string
	// TransitionPollTimeout bounds the request path's terminal poll. Zero
	// means the incoming request ctx supplies the bound; production sets it
	// explicitly with the real carrier's wiring (TKT-368a). No constant is
	// invented here — an unbounded wait is never performed by this package.
	TransitionPollTimeout time.Duration
}

func (c Config) reservationTTL() time.Duration {
	if c.ReservationTTL > 0 {
		return c.ReservationTTL
	}
	return DefaultReservationTTL
}

func (c Config) inviteTTL() time.Duration {
	if c.InviteTTL > 0 {
		return c.InviteTTL
	}
	return DefaultInviteTTL
}

func (c Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c Config) newID() string {
	if c.NewID != nil {
		return c.NewID()
	}
	return uuid.NewString()
}

func defaultToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

func (c Config) newToken() (string, error) {
	if c.NewToken != nil {
		return c.NewToken()
	}
	return defaultToken()
}

// Service is the journey domain service. Stores are interface ports
// (see store.go); Registry tracks bootstrap bindings; Provisioner is
// the Slice-B seam (nil-safe: defaults to NoopProvisionStarter); Exec
// is the optional live-projection source for GetStatus steps[] (TKT-081:
// workflow snapshot first, row-status fallback — nil-safe).
type Service struct {
	Tenants     TenantStore
	Invitations InvitationStore
	Idem        IdempotencyStore
	Registry    *authz.BootstrapRegistry
	Provisioner ProvisionStarter
	Exec        WorkflowExecutor
	// TerminalResults is the TKT-379 reconciliation read seam. Nil skips
	// reconciliation (no-infra dev/test mode); production wires the Temporal
	// executor, which reads the terminal provisioning result fail-closed.
	TerminalResults TerminalResultReader
	Cfg             Config
	// Mail is the invite-delivery sender (TKT-099). Nil-safe:
	// mailer() defaults to the env-gated noop. Tests inject a
	// fake (send-once / replay-skip assertions) or
	// SilentEmailSender (suite-output hygiene).
	Mail EmailSender
	// DecryptEmail is the SMTP-boundary decrypt seam (TKT-128 P1).
	// Nil selects production: OpenBao Transit `pii-email` decrypt
	// via decryptEmail's env-built client (fail-closed). Tests
	// inject a fake that reverses the memstore's `fake:` ciphertext
	// (see memstore.go); production constructors leave this nil.
	DecryptEmail func(ctx context.Context, ciphertext string) (string, error)
	// ApprovalSubmissions and ApprovalTokens are the ADR-040 D7
	// approval-send seams (TKT-331f). Nil on either fails
	// SendApprovalLink closed; production wires the tenant-scoped
	// Bun adapters, tests inject in-memory fakes. The interfaces
	// live in approval_send.go because that file owns the unit.
	ApprovalSubmissions ApprovalSubmissionStore
	ApprovalTokens      ApprovalTokenStore
	// approvalLog receives the token-stripped send event
	// (TKT-331f AC10); nil selects stderr. Tests capture it.
	approvalLog func(string)
	// PolicyClass is the caller's self-asserted permission class for
	// industry / requirement_list writes (doors 2-3). Interim rule: until
	// the grant procedure exists a relaxation is refused outright.
	PolicyClass policy.PermissionClass
	// PolicyAudit receives the tenancy-level audit records for policy
	// writes (in-memory seam; production persists to the audit log).
	PolicyAudit *TenancyAuditSink
	// PlanConfirm is the ADR-012a confirm-time sanity seam. nil selects
	// the fail-closed default (FailClosedPlanConfirmSeam) — every
	// confirm refuses; the composition root sets the ordinary SaaS
	// binding (OrdinarySaaSPlanConfirm) only when the platform sibling
	// ports were constructed through the wiring seam (TKT-316g); tests
	// inject a stub transport exercising the full D8 matrix.
	PlanConfirm PlanConfirmSeam
	// PlanAudit is the mask-only TenantPlanConfirmed(Failed) carrier.
	// It is emitted STRICTLY BEFORE the tenant-record write; an
	// audit-write failure refuses the confirm (ADR-012a D8). nil
	// refuses every plan confirm — fail-closed by construction.
	PlanAudit audit.AuditLogger
	// JourneyAudit carries the JourneyStepCompleted event carrier rows
	// (TKT-316m / ADR-041d D4). Unlike PlanAudit it is written
	// STRICTLY AFTER a committed tenant-record write (publish-after-
	// commit) — never inside the producing transaction, never at
	// attempt. nil disables the emit with a stderr warning (the push
	// is a UX signal; the HEAD audit rows are the record). Tests
	// inject a capturing logger; production wires deps.PlatformAudit.
	JourneyAudit audit.AuditLogger
	// Payment carries the credentialing surface for the first-admin
	// money gate (TKT-316g): get-or-create customer, SetupIntent, pm
	// attach. nil fails every payment RPC closed — the honest
	// backend-absent state at this altitude; production construction
	// of sibling ports rides the composition root's platform instance,
	// never this package.
	Payment payments.CredentialingPort
	// ConsumerCustomers carries the consumer-only customer seam for the
	// marketplace checkout RPCs (TKT-402). It is a separate port keyed by
	// both server-derived ids; the credentialing Payment seam above stays
	// tenant-anchored and untouched. nil fails the consumer path closed.
	ConsumerCustomers payments.ConsumerCustomerPort
	// Subscriptions carries the ordinary SaaS attach/swap surface
	// (TKT-316g): fired by the save leg against the plan cell read
	// back from the tenant record — never from the client. nil fails
	// the save leg closed (the pm is still stored; no charge fires).
	Subscriptions payments.SubscriptionPort
	// Carrier is the TKT-368g consumed lifecycle-carrier seam. A real
	// Temporal client adapter is wired here by TKT-368a; the suite injects
	// a fake. nil selects the Half-1 in-process fallback, which refuses to
	// boot in a production posture (no durability claim).
	Carrier LifecycleCarrier
	// TransitionReceipts is the D9 receipt sink for the in-process fallback.
	// A real carrier supplies its own through BunTransitionStore's signer.
	TransitionReceipts auditSink
	// TransitionAlerts is the fail-closed alert seam for the fallback.
	TransitionAlerts AlertSink
	// ClockNow overrides the workflow commit stamp (tests pin it).
	ClockNow func() time.Time
	// TemporalDeps are the process-local collaborators the TKT-368a
	// registered activities close over (slug/creator re-derivation, settle,
	// lifecycle apply). Built by the composition root; a nil value means no
	// worker is wired and the service keeps its dev/fake carrier posture.
	TemporalDeps ActivityDeps
}

// decryptEmail resolves ciphertext through the L3 `pii-email` Transit
// key at the SMTP boundary only. Plaintext is never cached or logged.
// When Service.DecryptEmail is set (tests), the seam is used instead
// of the production Transit client — same fail-closed contract at the
// call site (NULL skips before this runs; error here means no send,
// no plaintext fallback).
func (s *Service) decryptEmail(ctx context.Context, ciphertext string) (string, error) {
	if s != nil && s.DecryptEmail != nil {
		return s.DecryptEmail(ctx, ciphertext)
	}
	cfg := openbao.TransitClientConfig{
		Addr:       os.Getenv("OPENBAO_ADDR"),
		Token:      os.Getenv("OPENBAO_TOKEN"),
		CACertPath: os.Getenv("OPENBAO_CACERT"),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return "", fmt.Errorf("decryptEmail: build transit client: %w", err)
	}
	pt, err := client.DecryptEmail(ciphertext)
	if err != nil {
		return "", fmt.Errorf("decryptEmail: %w", err)
	}
	return string(pt), nil
}

func (s *Service) clock() time.Time { return s.Cfg.now() }

// planAuditMetadata builds the mask-only metadata tuple for the
// TenantPlanConfirmed(Failed) rows (ADR-012a D8): the human-meaningful
// slug + tenant_id (platform routing/attribution) + the opaque
// plan_key-or-unresolved + verdict (+ refusal_class on refusal rows).
// Never a Stripe subscription id, a Price id, an amount, an interval,
// card/PAN material, and never a freeform Metadata{kind:'saas'} bucket.
func planAuditMetadata(slug, tenantID, planKey, verdict, refusal string) map[string]interface{} {
	md := map[string]interface{}{
		"slug":      slug,
		"tenant_id": tenantID,
		"plan_key":  planKey,
		"verdict":   verdict,
	}
	if refusal != "" {
		md["refusal_class"] = refusal
	}
	return md
}

// admitPlanConfirm runs the confirm-time sanity rule BEFORE the
// tenant-record write, for any PatchTenant carrying a plan cell:
//
//   - shape-validation refusal (empty / >64 chars) ⇒ the frozen
//     validation_failed error (when its audit row commits) AND a
//     TenantPlanConfirmedFailed row with refusal_class=enum_unrecognized
//     (ADR-012a D8 — the D2-cap class at any write seam); record unwritten.
//     If that audit write fails, the response is the fail-closed 503
//     availability signal instead — never an unaudited 422.
//   - seam verdict ≠ accepted ⇒ TenantPlanConfirmedFailed row with the
//     verdict's D8 refusal class; record unwritten; the refusal response
//     is returned only when the row commits; if the audit write fails the
//     response is the fail-closed 503 availability signal (TKT-316h QA
//     bridge 2026-11-15) — never an unaudited silent refusal.
//   - seam verdict = accepted ⇒ TenantPlanConfirmed row strictly
//     BEFORE the record write; an audit-write failure REFUSES the
//     confirm (record unwritten) and attempts the class-named
//     TenantPlanConfirmedFailed row (sanity_undecidable) before the
//     response returns — exactly one refusal row attempted, never zero,
//     never two; if that attempt also fails the response is the
//     fail-closed 503 availability signal.
//   - nil PlanAudit ⇒ every plan confirm refused — an audit row cannot
//     be fabricated and an unaudited grant is forbidden (ADR-012a D8).
//   - unknown seam verdict ⇒ refuse, never guess (sanity_undecidable).
//
// Audit-write failure at ANY refusal site ⇒ fail-closed 503 (HTTPStatus),
// code plan_confirm_refused; no grant, no uncommitted 422. When the audit
// row commits, the refusal response returns normally (TKT-316h QA bridge
// 2026-11-15, user ruling: uniform fail-closed on audit-write failure).
func (s *Service) admitPlanConfirm(ctx context.Context, t *Tenant, sess *authz.BootstrapSession, plan string) error {
	planKey := planKeyForAudit(plan)
	actor := audit.Actor{Type: audit.ActorTypeUser}
	if sess != nil {
		actor.ID = sess.Subject
	}
	resource := audit.Resource{Type: "tenant", ID: t.ID}

	refuse := func(class string) error {
		md := planAuditMetadata(t.Slug, t.ID, planKey, "refused", class)
		if s.PlanAudit != nil {
			// Ordered before the response; an audit-write failure here
			// refuses the confirm — the record is never written. Truth at
			// HEAD: this boundary is best-effort with no allocations and
			// NO log statements — PlatformAuditLogger.Log returns errors
			// and emits nothing (internal/audit/platform_logger.go:64-127,
			// zero Print/log calls), so a dropped row is silent at the
			// logger. The failure is therefore propagated, never
			// discarded: the response is the fail-closed 503 availability
			// signal (availability, no oracle re: which class), never an
			// unaudited silent 422. Fix site: this branch — do not
			// re-pin the silence elsewhere.
			if err := s.PlanAudit.Log(ctx, audit.ActionTenantPlanConfirmedFailed, actor, resource,
				audit.WithOutcome("failure"), audit.WithFailureReason(class), audit.WithMetadata(md)); err != nil {
				return &JourneyError{Code: CodePlanConfirmRefused, Message: "the plan change could not be confirmed", HTTPStatus: 503}
			}
		}
		return &JourneyError{Code: CodePlanConfirmRefused, Message: "the plan change could not be confirmed", HTTPStatus: 422}
	}

	if err := ValidatePlan(plan); err != nil {
		if s.PlanAudit != nil {
			md := planAuditMetadata(t.Slug, t.ID, planKey, "refused", "enum_unrecognized")
			if aerr := s.PlanAudit.Log(ctx, audit.ActionTenantPlanConfirmedFailed, actor, resource,
				audit.WithOutcome("failure"), audit.WithFailureReason("enum_unrecognized"), audit.WithMetadata(md)); aerr != nil {
				// Audit row cannot commit ⇒ fail-closed 503 (uniform
				// ruling, TKT-316h QA bridge 2026-11-15); the frozen
				// validation_failed shape is preserved only when the row
				// commits.
				return &JourneyError{Code: CodePlanConfirmRefused, Message: "the plan change could not be confirmed", HTTPStatus: 503}
			}
		}
		return err // frozen validation_failed shape; wire unchanged
	}
	if err := s.mintStructuralShell(ctx, t, plan); err != nil {
		// The structural shell (email-less Customer + unactivated
		// Subscription + unpaid Invoice) must exist before the verdict:
		// ConfirmPlan reads the anchored ref from this row. A mint or
		// row-write failure refuses here, audit-first and fail-closed
		// (ADR-027b D1/D3/D11/D17) — no charge, no entitlement, no
		// half-written row. Port errors carry opaque refs only; the
		// refusal class is the catch-all undecidable class.
		return refuse("sanity_undecidable")
	}
	seam := s.PlanConfirm
	if seam == nil {
		seam = FailClosedPlanConfirmSeam{}
	}
	verdict := seam.ConfirmPlan(ctx, t.ID, plan)
	if verdict != PlanConfirmAccepted {
		class := refusalClass(verdict)
		if class == "" {
			class = "sanity_undecidable" // unknown verdict ⇒ refuse, never guess
		}
		return refuse(class)
	}
	if s.PlanAudit == nil {
		// No carrier for the allow-path row ⇒ the confirm refuses; an
		// unaudited grant is forbidden (ADR-012a D8).
		return refuse("sanity_undecidable")
	}
	md := planAuditMetadata(t.Slug, t.ID, planKey, "accepted", "")
	if err := s.PlanAudit.Log(ctx, audit.ActionTenantPlanConfirmed, actor, resource,
		audit.WithOutcome("success"), audit.WithMetadata(md)); err != nil {
		// The confirmed row did not commit ⇒ fail-closed refusal. Every
		// refusal at this seam emits exactly one class-named row — route
		// through the shared refusal path, which attempts the
		// TenantPlanConfirmedFailed row (sanity_undecidable) before the
		// response returns: attempt ≠ silence, never zero, never two. If
		// that attempt also fails, refuse() returns the fail-closed 503;
		// if it commits, the pinned refusal returns 422 with a committed
		// row behind it. Record unwritten either way.
		return refuse("sanity_undecidable")
	}
	return nil
}

func (s *Service) provisioner() ProvisionStarter {
	if s.Provisioner != nil {
		return s.Provisioner
	}
	return &NoopProvisionStarter{}
}

// ---------------------------------------------------------------------------
// Bootstrap guards
// ---------------------------------------------------------------------------

// authorizeCreate permits only unbound bootstrap sessions: one token
// yields at most one wizard row (the Registry enforces the binding;
// invited users skip bootstrap via the TKT-050 membership path,
// out of scope here).
func (s *Service) authorizeCreate(sess *authz.BootstrapSession) error {
	if sess == nil || sess.Subject == "" || sess.JTI == "" {
		return &JourneyError{Code: CodeUnauthorized, Message: "bootstrap credential required", HTTPStatus: 401}
	}
	if sess.BoundTenantID != "" {
		return &JourneyError{Code: CodeForbidden, Message: "credential already bound to a tenant", HTTPStatus: 403}
	}
	return nil
}

// authorizeRow scopes own-row wizard ops (reads and mutations) to the
// bound tenant: unbound sessions may only call create; bound sessions
// may only touch the bound row.
//
// TKT-088 subject-continuation: a session that is otherwise valid
// (validated upstream — signature, purpose, audience, issuer,
// expiry, and its own revocation are all enforced in
// ValidateBootstrapCredential before this runs) but carries a fresh
// unbound JTI may still operate the row when its subject equals the
// founder subject recorded for that tenant. This covers the
// restart-amnesia gap: the mint Track is memory-only, so a
// re-minted credential is a new unbound JTI that the JTI rule
// below would 403 on the subject's own previous rows while the
// stale row still locks the slug (409).
//
// The fallback itself never writes: reads stay on fallback
// authority every request. Mutating endpoints adopt the presenting
// JTI onto the row (see adoptContinuation) so continued credentials
// graduate to the fast bound path with JTI-granular audit.
func (s *Service) authorizeRow(sess *authz.BootstrapSession, tenantID string) error {
	if sess == nil || sess.Subject == "" || sess.JTI == "" {
		return &JourneyError{Code: CodeUnauthorized, Message: "bootstrap credential required", HTTPStatus: 401}
	}
	if sess.BoundTenantID != "" {
		if sess.BoundTenantID != tenantID {
			return &JourneyError{Code: CodeForbidden, Message: "not your wizard row", HTTPStatus: 403}
		}
		return nil
	}
	if s.Registry != nil {
		if founder, ok := s.Registry.SubjectForTenant(tenantID); ok && founder == sess.Subject {
			return nil
		}
	}
	return &JourneyError{Code: CodeForbidden, Message: "credential not bound to a tenant row", HTTPStatus: 403}
}

// bind records the exactly-once jti → tenants.id binding at first
// create success (nil-registry safe). A durable-write failure is an
// availability failure, not a caller fault: fail closed so a create
// never returns 201 with a founder whose binding never landed.
func (s *Service) bind(sess *authz.BootstrapSession, tenantID string) error {
	if s.Registry == nil {
		return nil
	}
	if err := s.Registry.BindTenant(sess.JTI, sess.Subject, tenantID); err != nil {
		if errors.Is(err, authz.ErrBootstrapBoundElsewhere) {
			return &JourneyError{Code: CodeForbidden, Message: "credential already bound to another tenant", HTTPStatus: 403}
		}
		// ErrBootstrapBindUnavailable (and any other non-bound-elsewhere
		// BindTenant failure) is our-side unavailability. Keep the DB
		// cause server-side; the wire message stays safe.
		return &JourneyError{Code: CodeBootstrapBindUnavailable, Message: "bootstrap credential binding unavailable", HTTPStatus: 503}
	}
	return nil
}

// adoptContinuation binds a fallback-authorized JTI to the row it
// just continued (TKT-088 follow-up: the server re-binds the new
// credential so subsequent requests hit the fast bound path and
// per-JTI audit stays granular).
//
// Mutating row endpoints call it immediately after authorizeRow
// succeeds; reads never do and stay side-effect-free. No
// bootstrap.go change was needed: adopting a fresh JTI onto the
// same tenant is plain BindTenant record creation (verified, not
// duplicated).
//
//   - sess.BoundTenantID == tenantID: already on the bound path,
//     no-op (as today).
//   - sess.BoundTenantID == "": the fallback case — bind the
//     presenting (JTI, sub) to this tenant and record it on the
//     in-request session, matching what re-validation would
//     report. Old JTI records are untouched (multi-JTI → one row
//     for the same subject is permitted); subject-wide revocation
//     at completion still ends everything.
//   - sess.BoundTenantID != tenantID: unreachable (authorizeRow
//     denies first); fail-closed deny.
//   - Any BindTenant error denies with the frozen bind vocabulary
//     (fail-closed call, see the Decision log): a JTI already
//     bound elsewhere keeps one-token-one-row; revoked/mismatched
//     records are deny signals observed after authorization, and
//     proceeding on fallback authority would ignore them. This
//     matches the create-path bind() collapse, so no code or
//     message is added to the frozen set.
func (s *Service) adoptContinuation(sess *authz.BootstrapSession, tenantID string) error {
	if sess.BoundTenantID != "" {
		if sess.BoundTenantID != tenantID {
			return &JourneyError{Code: CodeForbidden, Message: "credential already bound to another tenant", HTTPStatus: 403}
		}
		return nil
	}
	if s.Registry == nil {
		return nil
	}
	if err := s.Registry.BindTenant(sess.JTI, sess.Subject, tenantID); err != nil {
		fmt.Printf("[DEBUG] adopt err: %v\n", err)
		return &JourneyError{Code: CodeForbidden, Message: "credential already bound to another tenant", HTTPStatus: 403}
	}
	sess.BoundTenantID = tenantID
	return nil
}

// ---------------------------------------------------------------------------
// Idempotency
// ---------------------------------------------------------------------------

// replay loads a stored POST outcome for (op, key). It returns
// (true, status, body) on a hit so the caller re-serves the original
// success body with HTTP 200 per the frozen contract.
func (s *Service) replay(ctx context.Context, op, key string, out any) (bool, int, error) {
	if s.Idem == nil || key == "" {
		return false, 0, nil
	}
	rec, err := s.Idem.Load(ctx, op, key)
	if err != nil || rec == nil {
		// DB errors (missing table, connection failure) or no record:
		// treat as "no replay" (first-time POST), never propagate
		// DB errors as INTERNAL to the gateway/gRPC caller.
		return false, 0, nil
	}
	if err := json.Unmarshal(rec.Body, out); err != nil {
		return false, 0, nil
	}
	return true, 200, nil
}

// storeOutcome saves a POST outcome for later replay
// (first-write-wins; no-op when key is empty or store is nil).
func (s *Service) storeOutcome(ctx context.Context, op, key string, status int, body any) {
	if s.Idem == nil || key == "" {
		return
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return
	}
	_ = s.Idem.Save(ctx, &IdempotentRecord{Op: op, Key: key, Status: status, Body: raw, CreatedAt: s.clock()})
}

// provisioningRunActive reports whether a live provisioning workflow is
// running for the tenant. It is the state guard for retry idempotency replay
// (TKT-376): a stored 202 is an accepted-start receipt, so it may only be
// replayed while that run is genuinely in flight. A terminal or absent run
// means the start was compensated — the receipt is stale and must not pin a
// provisioning_failed row to a no-op. No Exec seam (nil) fails closed to
// "not active": re-driving is safe because workflowID dedup (TKT-375,
// ADR-011 §6) is the exactly-once carrier.
func (s *Service) provisioningRunActive(tenantID string) bool {
	if s.Exec == nil {
		return false
	}
	snap, ok := s.Exec.Snapshot(WorkflowIDForTenant(tenantID))
	return ok && !snap.Terminal
}

// formatTTL renders the reservation TTL the way the frozen contract
// shows it ("24h"): whole hours without the Go String() zero units.
func formatTTL(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return d.String()
}

// SlugAvailable implements GET /v1/slugs/{slug}/available.
func (s *Service) SlugAvailable(ctx context.Context, slug string) (SlugAvailabilityResponse, error) {
	if err := ValidateSlug(slug); err != nil {
		return SlugAvailabilityResponse{}, err
	}
	ttl := s.Cfg.reservationTTL()
	resp := SlugAvailabilityResponse{Slug: slug, Available: true, ReservationTTL: formatTTL(ttl)}
	row, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return resp, nil // miss → available
	}
	resp.Available = false
	if row.Status == StatusWizardInProgress {
		until := row.CreatedAt.Add(ttl)
		resp.ReservedUntil = &until
	}
	return resp, nil
}

// ---------------------------------------------------------------------------
// Tenant CRUD
// ---------------------------------------------------------------------------

// CreateTenant implements POST /v1/tenants (201 first, 200 replay).
// The reservation IS the tenants row in wizard_in_progress holding
// the UNIQUE slug; subdomain and schema derive from the slug.
func (s *Service) CreateTenant(ctx context.Context, sess *authz.BootstrapSession, req CreateTenantRequest, idemKey string) (CreateTenantResponse, int, error) {
	var empty CreateTenantResponse
	if err := s.authorizeCreate(sess); err != nil {
		return empty, 0, err
	}
	const op = "create_tenant"
	var replayed CreateTenantResponse
	if hit, _, err := s.replay(ctx, op, idemKey, &replayed); err != nil {
		fmt.Printf("err: {%v}", err)
		return empty, 0, err
	} else if hit {
		return replayed, 200, nil
	}
	if err := ValidateSlug(req.Slug); err != nil {
		return empty, 0, err
	}
	if strings.TrimSpace(req.Name) == "" {
		return empty, 0, errValidationf("name must not be empty")
	}
	if err := ValidateEmail(req.AdminEmail); err != nil {
		return empty, 0, err
	}
	if _, err := s.Tenants.FindBySlug(ctx, req.Slug); err == nil {
		return empty, 0, &JourneyError{Code: CodeSlugTaken, Message: "slug is already taken", HTTPStatus: 409}
	}
	// Controlled industry (TKT-103g): canonicalise, never store an alias;
	// the empty value substitutes the platform default (FIRST declaration).
	canonIndustry, err := CanonicaliseIndustry(req.Industry)
	if err != nil {
		return empty, 0, errValidationf("invalid industry: %v", err)
	}
	now := s.clock()
	t := &Tenant{
		ID:         s.Cfg.newID(),
		Slug:       req.Slug,
		Subdomain:  req.Slug,
		Name:       strings.TrimSpace(req.Name),
		SchemaName: "tenant_" + req.Slug, // mirrors provision.SchemaNameForSlug
		// TKT-383 / ADR-011a D11: the mint sits at `pending` until the
		// first save / step-1 wizard dispatch commits D2 row 1. The
		// canonical transition is pending → wizard_in_progress, never a
		// direct write of wizard_in_progress at create.
		Status:   StatusPending,
		Plan:     "starter",
		Industry: canonIndustry,
		Timezone: req.Timezone,
		Currency: req.Currency,
		Website:  req.Website,
		// TKT-316f: a fresh tenant starts as a no-fee tenant; PATCH is
		// the only writer of the fee policy on this path.
		FeeApplication: defaultFeeApplication,
		FeeKind:        defaultFeeKind,
		FeeValue:       defaultFeeValue,
		// TKT-125n: persist the validated wizard admin email — the
		// seed derivation input the seed reads back at complete/retry
		// time. It never enters ProvisionWorkflowInput (TKT-008).
		AdminEmail: strings.TrimSpace(req.AdminEmail),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	// TKT-316z R11: persist the lane-scoped class admitted at create.
	// 0 means unset (legacy/out-of-lane row) and leaves the nullable
	// column NULL; F-DISPATCH-2 forbids a DB gate, so this is the sole
	// presence write. Admission itself stays at the upstream own-row
	// edge (ops byte-404), never widened here.
	if req.Class != 0 {
		t.Class = &req.Class
	}
	if err := s.Tenants.Insert(ctx, t); err != nil {
		if err == ErrSlugTaken {
			return empty, 0, &JourneyError{Code: CodeSlugTaken, Message: "slug is already taken", HTTPStatus: 409}
		}
		return empty, 0, err
	}
	fmt.Printf("New Tenant: %#v", t)
	if err := s.bind(sess, t.ID); err != nil {
		return empty, 0, err
	}
	out := CreateTenantResponse{ID: t.ID, Slug: t.Slug, Name: t.Name, Status: t.Status}
	s.storeOutcome(ctx, op, idemKey, 201, out)
	return out, 201, nil
}

// GetTenant implements GET /v1/tenants/{slug}.
func (s *Service) GetTenant(ctx context.Context, sess *authz.BootstrapSession, slug string) (TenantDetail, error) {
	var empty TenantDetail
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, err
	}
	return t.Detail(), nil
}

// PatchTenantInput is the service-level patch: the frozen
// PatchTenantRequest plus a boundary-translated slug-rename attempt.
// The frozen wire shape carries no slug field; the gateway maps an
// unknown `slug` body member onto Slug so the core guard stays
// authoritative (fail-fast 409 slug_locked lives at both layers).
type PatchTenantInput struct {
	PatchTenantRequest
	Slug *string
}

// validateFeePatch is the single fail-closed authority for the booking-fee
// fields (TKT-316f R5, pinned by ADR-012f D1/F1/F2). nil means absent —
// a partial patch leaves the stored value untouched; a present FeeValue
// is an int64 INTEGER MINOR-UNIT value (0 is a real value, not unset):
// fixed is currency minor units bounded 0..99999999999, percent is
// hundredths of a percent bounded 0..10000. The option sets are parsed
// through their closed typed carriers, never bare string literals.
// Every rejection is CodeValidationFailed at core, which the gRPC edge
// maps to InvalidArgument -> HTTP 400 with a generic client denial and
// no value echo.
func validateFeePatch(in PatchTenantRequest, current *Tenant) error {
	kind := orDefault(current.FeeKind, defaultFeeKind)
	if in.FeeApplication != nil {
		if _, ok := ParseFeeApplication(*in.FeeApplication); !ok {
			return errValidationf("fee_application must be commission or surcharge")
		}
	}
	if in.FeeKind != nil {
		parsed, ok := ParseFeeKind(*in.FeeKind)
		if !ok {
			return errValidationf("fee_kind must be percent or fixed")
		}
		kind = string(parsed)
	}
	if in.FeeValue != nil {
		v := *in.FeeValue
		if v < 0 {
			return errValidationf("fee_value must be non-negative integer minor units")
		}
		if kind == string(FeeKindPercent) {
			if v > maxFeeValuePercent {
				return errValidationf("fee_value must be at most 10000 when fee_kind is percent")
			}
		} else if v > maxFeeValueFixed {
			return errValidationf("fee_value must be at most 99999999999 when fee_kind is fixed")
		}
	}
	return nil
}

// PatchTenant implements PATCH /v1/tenants/{slug}. It NEVER triggers
// provisioning — only Complete does. Slug rename is allowed while
// status == wizard_in_progress (re-reservation with uniqueness
// check); afterwards it is 409 slug_locked.
func (s *Service) PatchTenant(ctx context.Context, sess *authz.BootstrapSession, slug string, in PatchTenantInput) (TenantDetail, error) {
	var empty TenantDetail
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, err
	}
	if err := s.adoptContinuation(sess, t.ID); err != nil {
		return empty, err
	}
	// TKT-383 / ADR-011a D11: a minted row sits at `pending`; the first
	// PATCH is the first save / step-1 wizard dispatch that opens the
	// wizard. Commit D2 row 1 IN-PROCESS before the slug-lock check below,
	// so step 1 can still rename the reserved slug (the lock applies only
	// once status != wizard_in_progress). Repeat saves are a no-op.
	if t.Status == StatusPending {
		if err := s.ApplyFirstSaveStatus(ctx, t.ID); err != nil {
			return empty, err
		}
		t, err = s.Tenants.FindBySlug(ctx, slug)
		if err != nil {
			return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
		}
	}
	if err := validateFeePatch(in.PatchTenantRequest, t); err != nil {
		return empty, err
	}
	if in.Slug != nil && *in.Slug != t.Slug {
		if t.Status != StatusWizardInProgress {
			return empty, &JourneyError{Code: CodeSlugLocked, Message: "slug is locked after wizard completion", HTTPStatus: 409}
		}
		if err := ValidateSlug(*in.Slug); err != nil {
			return empty, err
		}
		if _, err := s.Tenants.FindBySlug(ctx, *in.Slug); err == nil {
			return empty, &JourneyError{Code: CodeSlugTaken, Message: "slug is already taken", HTTPStatus: 409}
		}
		t.Slug = *in.Slug
		t.Subdomain = *in.Slug
		t.SchemaName = "tenant_" + *in.Slug
	}
	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" {
			return empty, errValidationf("name must not be empty")
		}
		t.Name = strings.TrimSpace(*in.Name)
	}
	if in.Industry != nil {
		canon, err := s.validateIndustryChange(t, *in.Industry)
		if err != nil {
			return empty, err
		}
		t.Industry = canon
	}
	if in.Timezone != nil {
		t.Timezone = *in.Timezone
	}
	if in.Currency != nil {
		t.Currency = *in.Currency
	}
	if in.Website != nil {
		t.Website = *in.Website
	}
	if in.FeeApplication != nil {
		t.FeeApplication = *in.FeeApplication
	}
	if in.FeeKind != nil {
		t.FeeKind = *in.FeeKind
	}
	if in.FeeValue != nil {
		t.FeeValue = *in.FeeValue
	}
	if in.Plan != nil {
		if err := s.admitPlanConfirm(ctx, t, sess, *in.Plan); err != nil {
			return empty, err
		}
		t.Plan = *in.Plan // admitted only by the confirm seam (ADR-012a D6)
	}
	t.UpdatedAt = s.clock()
	if err := s.Tenants.Update(ctx, t); err != nil {
		if err == ErrSlugTaken {
			return empty, &JourneyError{Code: CodeSlugTaken, Message: "slug is already taken", HTTPStatus: 409}
		}
		if err == ErrTenantNotFound {
			return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
		}
		return empty, err
	}
	return t.Detail(), nil
}

// ---------------------------------------------------------------------------
// Status / complete / retry
// ---------------------------------------------------------------------------

// provisionStepNames is the frozen T4 step vocabulary.
var provisionStepNames = []string{"temporal_namespace", "postgres_schema", "openbao_path", "valkey_prefix", "tenant_row"}

// stepsForStatus synthesizes the T4 polling steps from row status.
// PLACEHOLDER until Slice B lands the projection source (workflow
// query vs row columns): shape frozen, mechanism open. Recorded in
// the TKT-049 Decision log.
func stepsForStatus(status TenantStatus) []ProvisioningStep {
	step := func(name, state, errMsg string) ProvisioningStep {
		return ProvisioningStep{Name: name, Status: state, Error: errMsg}
	}
	steps := make([]ProvisioningStep, 0, len(provisionStepNames))
	switch status {
	case StatusWizardInProgress:
		for _, n := range provisionStepNames {
			steps = append(steps, step(n, "pending", ""))
		}
	case StatusProvisioning:
		for _, n := range provisionStepNames {
			if n == "tenant_row" {
				steps = append(steps, step(n, "done", ""))
			} else {
				steps = append(steps, step(n, "in_progress", ""))
			}
		}
	case StatusActive:
		for _, n := range provisionStepNames {
			steps = append(steps, step(n, "done", ""))
		}
	case StatusProvisioningFailed:
		for _, n := range provisionStepNames {
			if n == "tenant_row" {
				steps = append(steps, step(n, "done", ""))
			} else {
				steps = append(steps, step(n, "failed", "provisioning failed; retry available"))
			}
		}
	default:
		return nil
	}
	return steps
}

// GetStatus implements GET /v1/tenants/{slug}/status.
//
// Steps source (TKT-081, replaces the Slice-A placeholder): the live
// workflow snapshot first (LiveProvisioningSteps — settled records
// verbatim, frontier in_progress, unreached pending), falling back to
// the row-derived projection when no run exists yet (wizard rows, or
// an executor-less wiring). Shape frozen either way.
func (s *Service) GetStatus(ctx context.Context, sess *authz.BootstrapSession, slug string) (TenantStatusResponse, error) {
	var empty TenantStatusResponse
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, err
	}
	steps := stepsForStatus(t.Status)
	if s.Exec != nil {
		if live, ok := LiveProvisioningSteps(s.Exec, t.ID); ok {
			steps = live
		}
	}
	return TenantStatusResponse{ID: t.ID, Slug: t.Slug, Status: t.Status, Steps: steps, Class: t.Class}, nil
}

// CompleteTenant implements POST /v1/tenants/{slug}/complete — the edge
// that finalizes a wizard row. Two legs share this RPC (TKT-384) and the
// discriminator is the presenting credential's capability, not the HTTP
// path: a bootstrap/operator credential (b1.platform_admin) may provision
// and drives wizard_in_progress → provisioning; a first-admin tenant
// assertion (b2.org_admin) may complete the journey at active with no
// provisioning after the first-admin email match. Any other role denies
// by default. The replay/no-op envelope is unchanged.
func (s *Service) CompleteTenant(ctx context.Context, sess *authz.BootstrapSession, slug string, idemKey string) (CompleteTenantResponse, int, error) {
	var empty CompleteTenantResponse
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, 0, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, 0, err
	}
	if err := s.adoptContinuation(sess, t.ID); err != nil {
		return empty, 0, err
	}
	op := "complete:" + t.ID
	var replayed CompleteTenantResponse
	if hit, _, err := s.replay(ctx, op, idemKey, &replayed); err != nil {
		return empty, 0, err
	} else if hit {
		// TKT-384 reopen: a stored body is replayed only while the row still
		// reflects that outcome. The stale-binary defect stored a 202 `active`
		// body while the row never left wizard_in_progress; re-serving it
		// masked the missing status write. Re-read the row and compare before
		// replaying: a read error or a stale/mismatched row falls through to
		// re-run the transition (fail closed), while a genuine current record
		// is still served with 200 (idempotency unchanged).
		current, rerr := s.Tenants.FindByID(ctx, t.ID)
		if rerr == nil && completeReplayIsCurrent(current, replayed) {
			return replayed, 200, nil
		}
	}
	switch t.Status {
	case StatusActive:
		out := CompleteTenantResponse{ID: t.ID, Slug: t.Slug, Status: t.Status}
		s.storeOutcome(ctx, op, idemKey, 200, out)
		return out, 200, nil // no-op: already active
	case StatusProvisioning:
		out := CompleteTenantResponse{ID: t.ID, Slug: t.Slug, Status: t.Status}
		s.storeOutcome(ctx, op, idemKey, 202, out)
		return out, 202, nil
	case StatusProvisioningFailed:
		return empty, 0, &JourneyError{Code: CodeUseRetry, Message: "provisioning failed; use the retry endpoint", HTTPStatus: 409}
	case StatusWizardInProgress:
		// fall through to the transition below
	default:
		return empty, 0, &JourneyError{Code: CodeInvalidTransition, Message: "cannot complete from status " + string(t.Status), HTTPStatus: 409}
	}
	// TKT-384: read the capability from the validated credential's roles
	// through the closed authz matrix. Provision wins over completion if
	// a session carries both (it never does at the auth seam, but a
	// capability must not be silently dropped). No matching capability
	// refuses before any state write.
	canProvision, canComplete := false, false
	for _, r := range sess.Roles {
		if ok, _ := authz.Permission(r, authz.ActTenantProvision); ok {
			canProvision = true
		}
		if ok, _ := authz.Permission(r, authz.ActJourneyComplete); ok {
			canComplete = true
		}
	}
	target := StatusActive
	if canProvision {
		target = StatusProvisioning
	} else if canComplete {
		// User ruling (TKT-384): in the FA lane resolve the email from
		// the passport token and compare against admin_email; match
		// passes, mismatch refuses. The assertion `sub` is already
		// NormalizeEmail-folded at the verifier, and t.AdminEmail is
		// folded here for a case/whitespace-insensitive compare.
		if authz.NormalizeEmail(sess.Subject) != authz.NormalizeEmail(t.AdminEmail) {
			return empty, 0, &JourneyError{Code: CodeForbidden, Message: "first-admin email mismatch", HTTPStatus: 403}
		}
	} else {
		return empty, 0, &JourneyError{Code: CodeForbidden, Message: "credential cannot complete the journey", HTTPStatus: 403}
	}
	// ADR-049 D1: the request path never writes tenants.status directly.
	// The guarded edge is committed IN-PROCESS through the row-writing
	// lifecycle seam (TKT-384 reopen — see applyCompleteEdge), which applies
	// the CAS + audit seam and emits JourneyStepCompleted after commit.
	// TKT-384: the edge target is capability-driven — provisioning (D2 row 2)
	// for the bootstrap leg, active (D2 row 15, TKT-383) for the FA leg.
	spec := TransitionSpec{
		TenantID: t.ID,
		Slug:     t.Slug,
		From:     StatusWizardInProgress,
		To:       target,
		Class:    ClassWizardCompletion,
		Fact:     FactDecided, // the boundary's own D5(v) status switch decided this edge
	}
	// TKT-384 reopen: commit the wizard-completion edge IN-PROCESS and verify
	// the row actually reached target before reporting 202. routeTransition is
	// not used here: a completed `tenant-lifecycle-<id>` returns a burned
	// terminal-success without re-running the CAS (TKT-379), which left the row
	// at wizard_in_progress while core reported active.
	if je := s.applyCompleteEdge(ctx, spec, target); je != nil {
		return empty, 0, je
	}
	if target == StatusProvisioning {
		// D2 row 4 compensation: provisioning → provisioning_failed is a
		// guarded edge, never a second request-path status write. It rides the
		// same in-process seam (a burned lifecycle workflow would skip the CAS
		// here too); best-effort — the primary provision-start failure is the
		// error surfaced to the caller.
		if err := s.provisioner().StartProvisioning(ctx, TenantRef{ID: t.ID, Slug: t.Slug, SchemaName: t.SchemaName, CreatorUserID: sess.Subject, AdminEmail: t.AdminEmail}); err != nil {
			failSpec := TransitionSpec{
				TenantID: t.ID,
				Slug:     t.Slug,
				From:     StatusProvisioning,
				To:       StatusProvisioningFailed,
				Class:    ClassProvisionFailed,
				Fact:     FactDecided,
			}
			_ = s.applyCompleteEdge(ctx, failSpec, StatusProvisioningFailed)
			return empty, 0, &JourneyError{Code: CodeProvisionStartFailed, Message: "failed to start provisioning", HTTPStatus: 502}
		}
	}
	out := CompleteTenantResponse{ID: t.ID, Slug: t.Slug, Status: target}
	s.storeOutcome(ctx, op, idemKey, 202, out)
	return out, 202, nil
}

// RetryTenant implements POST /v1/tenants/{slug}/retry — valid ONLY
// from provisioning_failed (→ provisioning).
func (s *Service) RetryTenant(ctx context.Context, sess *authz.BootstrapSession, slug string, idemKey string) (RetryTenantResponse, int, error) {
	var empty RetryTenantResponse
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, 0, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, 0, err
	}
	if err := s.adoptContinuation(sess, t.ID); err != nil {
		return empty, 0, err
	}
	if t.Status != StatusProvisioningFailed {
		return empty, 0, &JourneyError{Code: CodeInvalidTransition, Message: "retry is only valid from provisioning_failed", HTTPStatus: 409}
	}
	// TKT-379: reconcile a stale provisioning_failed projection against the
	// terminal workflow result BEFORE replay or re-entry. All five infra steps
	// done ⇒ the row is a non-infra failure: apply the HEAD-frozen row-5 edge
	// and stop, with no infra re-run. Unreadable ⇒ visible refusal.
	op := "retry:" + t.ID
	if handled, je := s.reconcileSettledInfra(ctx, t.ID, t.Slug); je != nil {
		return empty, 0, je
	} else if handled {
		out := RetryTenantResponse{ID: t.ID, Slug: t.Slug, Status: StatusProvisioning}
		s.storeOutcome(ctx, op, idemKey, 202, out)
		return out, 202, nil
	}
	var replayed RetryTenantResponse
	if hit, _, err := s.replay(ctx, op, idemKey, &replayed); err != nil {
		return empty, 0, err
	} else if hit && s.provisioningRunActive(t.ID) {
		// Genuine in-flight double-submit: the first call already applied
		// the edge and started provisioning, so replay its cached body
		// (HTTP-layer exactly-once; Temporal workflowID dedup is the
		// underlying carrier, TKT-375).
		return replayed, 200, nil
	}
	// Replay miss, or a stale 202 whose provisioning run is gone/terminal
	// (TKT-376): fall through and re-drive. A stale accepted-start receipt
	// must never pin a provisioning_failed row to a no-op.
	// The retry edge re-enters the same workflowID (dedup) through the
	// carrier — no request-path status write.
	spec := TransitionSpec{
		TenantID: t.ID,
		Slug:     t.Slug,
		From:     StatusProvisioningFailed,
		To:       StatusProvisioning,
		Class:    ClassProvisionRetry,
		Fact:     FactDecided,
	}
	if _, je := s.routeTransition(ctx, spec); je != nil {
		return empty, 0, je
	}
	if err := s.provisioner().StartProvisioning(ctx, TenantRef{ID: t.ID, Slug: t.Slug, SchemaName: t.SchemaName, CreatorUserID: sess.Subject, AdminEmail: t.AdminEmail}); err != nil {
		failSpec := TransitionSpec{
			TenantID: t.ID,
			Slug:     t.Slug,
			From:     StatusProvisioning,
			To:       StatusProvisioningFailed,
			Class:    ClassProvisionFailed,
			Fact:     FactDecided,
		}
		_, _ = s.routeTransition(ctx, failSpec)
		return empty, 0, &JourneyError{Code: CodeProvisionStartFailed, Message: "failed to restart provisioning", HTTPStatus: 502}
	}
	out := RetryTenantResponse{ID: t.ID, Slug: t.Slug, Status: StatusProvisioning}
	s.storeOutcome(ctx, op, idemKey, 202, out)
	return out, 202, nil
}

// ReapAbandoned moves wizard_in_progress rows older than the
// reservation TTL to terminal abandoned. Callable function — cron
// scheduling is out of scope (separate ticket). provisioning_failed
// rows are NOT reaped here (7-day purge per ADR-011 §4, separate slice).
func (s *Service) ReapAbandoned(ctx context.Context) (int, error) {
	cutoff := s.clock().Add(-s.Cfg.reservationTTL())
	stale, err := s.Tenants.ListWizardStale(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	reaped := 0
	for _, t := range stale {
		if !CanTransition(t.Status, StatusAbandoned) {
			continue
		}
		// The reap is the entry surface for this terminal edge (ADR-049a
		// D2-R2 row 3); it still rides the carrier, never a direct write.
		spec := TransitionSpec{
			TenantID: t.ID,
			Slug:     t.Slug,
			From:     t.Status,
			To:       StatusAbandoned,
			Class:    ClassWizardAbandoned,
			Fact:     FactDecided, // TTL cutoff decided the reap
		}
		res, je := s.routeTransition(ctx, spec)
		if je != nil {
			return reaped, je
		}
		if res.Verdict != TerminalTransitioned {
			continue
		}
		reaped++
	}
	return reaped, nil
}

// ---------------------------------------------------------------------------
// Invitations (issue + list; accept is TKT-050's scope)
// ---------------------------------------------------------------------------

// CreateInvitation implements POST /v1/tenants/{slug}/invitations
// (201 first, 200 replay). The token is minted and stored but NEVER
// returned — delivery is via email/SMS link only.
func (s *Service) CreateInvitation(ctx context.Context, sess *authz.BootstrapSession, slug string, req CreateInvitationRequest, idemKey string) (CreateInvitationResponse, int, error) {
	var empty CreateInvitationResponse
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, 0, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, 0, err
	}
	if err := s.adoptContinuation(sess, t.ID); err != nil {
		return empty, 0, err
	}
	if !IsIssuableInviteRole(req.Role) {
		return empty, 0, &JourneyError{Code: CodeInvalidRole, Message: "role is not issuable from step 2", HTTPStatus: 400}
	}
	if err := ValidateEmail(req.Email); err != nil {
		return empty, 0, err
	}
	op := "invite:" + t.ID
	var replayed CreateInvitationResponse
	if hit, _, err := s.replay(ctx, op, idemKey, &replayed); err != nil {
		return empty, 0, err
	} else if hit {
		return replayed, 200, nil
	}
	token, err := s.Cfg.newToken()
	if err != nil {
		return empty, 0, err
	}
	now := s.clock()
	inv := &Invitation{
		ID:        s.Cfg.newID(),
		TenantID:  t.ID,
		Email:     strings.TrimSpace(req.Email),
		Role:      req.Role,
		Token:     token,
		ExpiresAt: now.Add(s.Cfg.inviteTTL()),
		CreatedAt: now,
	}
	if err := s.Invitations.Insert(ctx, inv); err != nil {
		return empty, 0, err
	}
	// TKT-099: exactly one delivery attempt per NEW invitation —
	// the replay path above returns before this point, so a
	// replayed key never re-sends. Best-effort: the invite row is
	// the source of truth, so a sender failure warns to stderr and
	// keeps the 201 (failing here would push the client to retry
	// into a duplicate row, since no idempotency outcome is stored
	// yet). Token travels server-side only — the response below
	// stays the token-free view.
	acceptURL := InviteAcceptURL(s.inviteAppBaseURL(), token)
	subject := "Invitation to join " + t.Slug
	body := "You have been invited to join " + t.Slug + " as " + inv.Role + ".\n\n" +
		"Accept your invitation:\n" + acceptURL + "\n\n" +
		"This link expires on " + inv.ExpiresAt.UTC().Format(time.RFC3339) + ".\n"

	// TKT-128 SMTP boundary: resolve recipient ONLY via encrypted_email
	// + DecryptEmail. Plaintext email must not be cached or logged.
	cipher, err := s.Invitations.FindEncryptedEmail(ctx, inv.ID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[invite-email] lookup encrypted_email failed (invite %s): %v\n", inv.ID, err)
	} else if len(cipher) == 0 {
		// Fail-closed: row not yet backfilled; do not send rather than
		// fall back to plaintext. The invitation row remains the source
		// of truth; delivery will converge once the backfill completes.
		fmt.Fprintf(os.Stderr, "[invite-email] skip send: encrypted_email NULL for invite %s (backfill pending)\n", inv.ID)
	} else {
		// Decrypt at the SMTP boundary only; no plaintext retention.
		decrypted, decErr := s.decryptEmail(ctx, string(cipher))
		if decErr != nil {
			fmt.Fprintf(os.Stderr, "[invite-email] decrypt failed (invite %s): %v\n", inv.ID, decErr)
		} else {
			if err := s.mailer().Send(ctx, decrypted, subject, body); err != nil {
				fmt.Fprintf(os.Stderr, "[invite-email] send failed (invite %s): %v\n", inv.ID, err)
			}
		}
	}
	out := CreateInvitationResponse{Invitation: inv.View(now)}
	s.storeOutcome(ctx, op, idemKey, 201, out)
	return out, 201, nil
}

// ListInvitations implements GET /v1/tenants/{slug}/invitations —
// token-free views only.
func (s *Service) ListInvitations(ctx context.Context, sess *authz.BootstrapSession, slug string) (ListInvitationsResponse, error) {
	var empty ListInvitationsResponse
	t, err := s.Tenants.FindBySlug(ctx, slug)
	if err != nil {
		return empty, &JourneyError{Code: CodeTenantNotFound, Message: "tenant not found", HTTPStatus: 404}
	}
	if err := s.authorizeRow(sess, t.ID); err != nil {
		return empty, err
	}
	rows, err := s.Invitations.ListByTenant(ctx, t.ID)
	if err != nil {
		return empty, err
	}
	now := s.clock()
	views := make([]InvitationView, 0, len(rows))
	for _, inv := range rows {
		views = append(views, inv.View(now))
	}
	return ListInvitationsResponse{Invitations: views}, nil
}

// validateIndustryChange applies door 3 (CheckIndustryChange) with the
// service's self-asserted class. The actor is the bound session's
// tenancy (authorizeRow has already bound it).
func (s *Service) validateIndustryChange(t *Tenant, raw string) (string, error) {
	tenantID, err := uuid.Parse(t.ID)
	if err != nil {
		// Non-UUID test tenants have no uuid tenancy; the canonicalisation
		// still applies (first-declaration permitted, changes pass through
		// the same tier rules once a uuid tenancy is bound).
		canon, cerr := CanonicaliseIndustry(raw)
		if cerr != nil {
			return "", errValidationf("invalid industry: %v", cerr)
		}
		return canon, nil
	}
	canon, derr := CheckIndustryChange(t.Industry, raw, "b2:"+tenantID.String(), s.PolicyClass, tenantID, s.PolicyAudit)
	if derr != nil {
		return "", errValidationf("industry change refused: %v", derr)
	}
	return canon, nil
}
