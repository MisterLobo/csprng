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
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/openbao"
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
	Cfg         Config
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
	// PolicyClass is the caller's self-asserted permission class for
	// industry / requirement_list writes (doors 2-3). Interim rule: until
	// the grant procedure exists a relaxation is refused outright.
	PolicyClass policy.PermissionClass
	// PolicyAudit receives the tenancy-level audit records for policy
	// writes (in-memory seam; production persists to the audit log).
	PolicyAudit *TenancyAuditSink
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
// create success (nil-registry safe).
func (s *Service) bind(sess *authz.BootstrapSession, tenantID string) error {
	if s.Registry == nil {
		return nil
	}
	if err := s.Registry.BindTenant(sess.JTI, sess.Subject, tenantID); err != nil {
		fmt.Printf("[DEBUG] bind err: %v\n", err)
		return &JourneyError{Code: CodeForbidden, Message: "credential already bound to another tenant", HTTPStatus: 403}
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
		Status:     StatusWizardInProgress,
		Plan:       "starter",
		Industry:   canonIndustry,
		Timezone:   req.Timezone,
		Currency:   req.Currency,
		Website:    req.Website,
		// TKT-125n: persist the validated wizard admin email — the
		// seed derivation input the seed reads back at complete/retry
		// time. It never enters ProvisionWorkflowInput (TKT-008).
		AdminEmail: strings.TrimSpace(req.AdminEmail),
		CreatedAt:  now,
		UpdatedAt:  now,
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
	if in.Plan != nil {
		if err := ValidatePlan(*in.Plan); err != nil {
			return empty, err
		}
		t.Plan = *in.Plan // selection only — no charge in scope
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
	return TenantStatusResponse{ID: t.ID, Slug: t.Slug, Status: t.Status, Steps: steps}, nil
}

// CompleteTenant implements POST /v1/tenants/{slug}/complete — the
// ONLY wizard_in_progress → provisioning edge. Returns 202 with the
// provisioning state; infra itself is Slice B's via the seam.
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
		return replayed, 200, nil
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
	t.Status = StatusProvisioning
	t.UpdatedAt = s.clock()
	if err := s.Tenants.Update(ctx, t); err != nil {
		return empty, 0, err
	}
	if err := s.provisioner().StartProvisioning(ctx, TenantRef{ID: t.ID, Slug: t.Slug, SchemaName: t.SchemaName, CreatorUserID: sess.Subject, AdminEmail: t.AdminEmail}); err != nil {
		t.Status = StatusProvisioningFailed
		t.UpdatedAt = s.clock()
		_ = s.Tenants.Update(ctx, t)
		return empty, 0, &JourneyError{Code: CodeProvisionStartFailed, Message: "failed to start provisioning", HTTPStatus: 502}
	}
	out := CompleteTenantResponse{ID: t.ID, Slug: t.Slug, Status: t.Status}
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
	op := "retry:" + t.ID
	var replayed RetryTenantResponse
	if hit, _, err := s.replay(ctx, op, idemKey, &replayed); err != nil {
		return empty, 0, err
	} else if hit {
		return replayed, 200, nil
	}
	t.Status = StatusProvisioning
	t.UpdatedAt = s.clock()
	if err := s.Tenants.Update(ctx, t); err != nil {
		return empty, 0, err
	}
	if err := s.provisioner().StartProvisioning(ctx, TenantRef{ID: t.ID, Slug: t.Slug, SchemaName: t.SchemaName, CreatorUserID: sess.Subject, AdminEmail: t.AdminEmail}); err != nil {
		t.Status = StatusProvisioningFailed
		t.UpdatedAt = s.clock()
		_ = s.Tenants.Update(ctx, t)
		return empty, 0, &JourneyError{Code: CodeProvisionStartFailed, Message: "failed to restart provisioning", HTTPStatus: 502}
	}
	out := RetryTenantResponse{ID: t.ID, Slug: t.Slug, Status: t.Status}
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
		t.Status = StatusAbandoned
		t.UpdatedAt = s.clock()
		if err := s.Tenants.Update(ctx, t); err != nil {
			return reaped, err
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
		if t.Industry == "" {
			return canon, nil
		}
		if t.Industry == canon {
			return canon, nil
		}
		// With no uuid tenancy to bind, refuse non-first changes while the
		// interim refusal is in force (fail-closed), else allow.
		if policy.InterimRefusalInForce {
			return "", &JourneyError{Code: CodeInvalidTransition, Message: "resolved list changes are refused until the sweep lands", HTTPStatus: 409}
		}
		return canon, nil
	}
	canon, derr := CheckIndustryChange(t.Industry, raw, "b2:"+tenantID.String(), s.PolicyClass, tenantID, s.PolicyAudit)
	if derr != nil {
		if derr == policy.ErrInterimRefusal {
			return "", &JourneyError{Code: CodeInvalidTransition, Message: "resolved list changes are refused until the sweep lands", HTTPStatus: 409}
		}
		return "", errValidationf("industry change refused: %v", derr)
	}
	return canon, nil
}
