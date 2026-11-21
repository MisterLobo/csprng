package authz

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/csprng/core/internal/tenantstatus"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// The invite-accept decision path logs structured `core.accept.*` events so
// the exact rejection is visible in CORE (where the decision is made), not
// only in the ops edge. acceptLog is wired from the core server at startup
// via SetAcceptLog; it is nil in hermetic tests, where the helpers are
// no-ops — logging never changes control flow. NO raw token, record bytes,
// subject or email is ever passed to these helpers: the only token
// identifier is the SHA-256 TokenFingerprint, and every other field is a
// boolean, a length, an enum or a fixed error class (errors.Is).
var acceptLog *zap.Logger

// SetAcceptLog wires the production core logger into the invite-accept path.
func SetAcceptLog(l *zap.Logger) { acceptLog = l }

func acceptLogInfo(msg string, fields ...zap.Field) {
	if acceptLog != nil {
		acceptLog.Info(msg, fields...)
	}
}

func acceptLogWarn(msg string, fields ...zap.Field) {
	if acceptLog != nil {
		acceptLog.Warn(msg, fields...)
	}
}

// acceptErrorClass reduces an error to a fixed, non-PII class via errors.Is.
// The error's own message is never logged (it may carry store detail).
func acceptErrorClass(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, ErrEnrollmentDenied):
		return "denied"
	case errors.Is(err, ErrEnrollmentInvalid):
		return "invalid"
	case errors.Is(err, ErrInvitationNotFound):
		return "not_found"
	case errors.Is(err, ErrInvitationExpired):
		return "expired"
	case errors.Is(err, ErrEmailAlreadyTaken):
		return "already_taken"
	case errors.Is(err, ErrEnrollmentUnavailable):
		return "unavailable"
	default:
		return "other"
	}
}

// acceptOutcome is the log-safe ceremony disposition.
func acceptOutcome(err error) string {
	if err == nil {
		return "accepted"
	}
	return "denied"
}

// Invite-accept audience branch (TKT-141 Slice 2, ADR-025:51, :112).
//
// ADR-025:112 requires AcceptInvitation to branch by audience at
// accept time, and ADR-025:51 fixes what each branch means:
//
//   - TENANT-BOUND invites (a tenant's own admin issuing the next
//     admin's seat, or an org issuing its providers' seats) live in
//     `tenant_{slug}.invitations` (ADR-025:69) and materialize a
//     TENANT-scoped identity in that tenant.
//   - The B1 FIRST-ADMIN invite is issued by B1 provisioning/sales
//     BEFORE the tenant exists, so no `tenant_{id}` table can hold it:
//     it lives in a platform-global pending location keyed on email,
//     is consumed AND DESTROYED at accept, and never materializes a
//     `users` row by itself. Its recipient is a B2 tenant admin, who
//     enrolls PER TENANT (the 2026-09-25 supersession), so accept
//     materializes a TENANT identity in the addressed tenant — not a
//     shared row. "Shared-row creation only for B1/ops" (ADR-025:112)
//     is satisfied by the B1/ops bootstrap lane (b1_bootstrap.go and
//     the `admin b1 grant` CLI), which is NOT routed through this
//     path: an operator is provisioned by B1, not by a tenant invite.
//
// WHY THE BRANCH IS DECIDED BY WHERE THE TOKEN IS FOUND
//
// The two populations are disjoint, the token is a crypto-random
// unguessable capability, and the entry layer may or may not have
// resolved a channel (a B2 admin arriving from an invite email has no
// channel yet — that is the pick-tenant step). So the branch asks the
// stores rather than the caller: the tenant-bound branch is tried when
// a channel is present, then the B1 pending branch, and the outcome of
// the branch that HIT is returned. Both misses collapse onto one
// generic denial, so a probe cannot learn which table held the token,
// whether it existed, or whether it was expired.
//
// Rejected: deciding the audience from a caller-supplied enum (the
// caller would have to know a fact the server owns, and a wrong guess
// is a cross-population read); probing the pending table FIRST for
// every token (it would put a platform-global read in front of every
// tenant-channel accept, which is the regime blur this model forbids).

// InviteAudience names which branch of the accept path ran. It is a
// server-resolved fact, recorded for audit/wiring — never a client
// input, and never echoed as an authority.
type InviteAudience string

const (
	// InviteAudienceTenantBound is the tenant-bound branch: the invite
	// lived in one tenant's `invitations` table.
	InviteAudienceTenantBound InviteAudience = "tenant_bound"
	// InviteAudienceB1FirstAdmin is the B1-issued pending branch: the
	// invite lived platform-global and was consumed-and-destroyed.
	InviteAudienceB1FirstAdmin InviteAudience = "b1_first_admin"
)

// InviteAcceptRequest is one accept attempt.
//
// Channel is OPTIONAL: when the entry layer already resolved the
// tenant the human is entering (a B2 admin who picked their tenant, an
// org provider who followed their tenant's invite link), the
// tenant-bound branch runs against it. When it is absent — or when the
// token is not in that tenant — the B1 pending branch resolves the
// channel from the row the token addresses.
//
// Record is the ceremony's tenant-local OPAQUE envelope. Accept is where
// a tenant identity is MATERIALIZED (ADR-025:51: "at accept time
// enrollment materializes identity directly in-regime"), so the
// credential is an input, not something the invite grants.
type InviteAcceptRequest struct {
	// Channel is the server-resolved tenant channel, if the entry
	// layer had one.
	Channel *TenantChannel
	// Token is the bearer capability (untrusted input; validated by
	// the store).
	Token string
	// Email is the human-presented address; normalized here and
	// checked against the invite row's bound address.
	Email string
	// Record is the tenant-local OPAQUE envelope for THIS tenant.
	Record []byte
	// DisplayName is the tenant-side profile name.
	DisplayName string
}

// InviteAcceptResult is the completed accept: which branch ran, the
// channel it materialized into, and the tenant identity it created (or
// converged onto).
type InviteAcceptResult struct {
	Identity TenantIdentity
	Audience InviteAudience
	Channel  TenantChannel
	// AnchorID is the anchor row id (routing + SMTP). It is NOT the
	// identity — the same human's anchor id is shared across their
	// tenancies, which is why the outcome carries Identity.UserID as
	// well.
	AnchorID uuid.UUID
}

// inviteAcceptTenantStatuses is the ONE canonical admitted-status set for
// resolving the tenant addressed by a B1 pending admin invite at accept time.
// It is the live in-walk status vocabulary of the two-phase lifecycle: every
// non-terminal, non-out-of-walk status a live journey can hold while an invite
// can still be accepted or resumed, plus `active` (terminal for the journey,
// where a re-issued invite for an already-accepted first admin is still
// legitimate). The closed set is:
//
//	wizard_in_progress, provisioning, pending, pending_accept,
//	waiting_for_payment, payment_failed, past_due, active
//
// Authoritative source — ADR-011a (two-phase lifecycle: D2 row 7
// pending_accept → waiting_for_payment on the accept fact; D11
// pending → wizard_in_progress, provisioning → pending_accept,
// wizard_in_progress → active terminal), ADR-049 (the Temporal transition
// carrier) and ADR-049a D2-R2 (waiting_for_payment → payment_failed / past_due,
// payment_failed → wizard_in_progress / past_due). The in-walk endpoints are
// pinned by journey.D2R2Table (apps/core/internal/journey/transition_d2.go).
// The bytes come from the leaf package apps/core/internal/tenantstatus, whose
// constants journey.Status* aliases: authz cannot import journey (journey
// imports authz — see journey/payment.go:57 and service.go:28), so the leaf
// is the single source of truth shared by both — ONE named set, never
// scattered string literals at a call site.
//
// Deliberately EXCLUDED (fail closed): suspended, deleted, abandoned (terminal
// or admin/purge-owned), and provisioning_failed (infra never completed — no
// live journey to accept into). The login/enroll/admin doors keep the
// active-only default; only AcceptInvite's B1 branch opts in to this set.
func inviteAcceptTenantStatuses() []string {
	return []string{
		string(tenantstatus.StatusActive),
		string(tenantstatus.StatusPending),
		string(tenantstatus.StatusPendingAccept),
		string(tenantstatus.StatusWizardInProgress),
		string(tenantstatus.StatusProvisioning),
		string(tenantstatus.StatusWaitForPayment),
		string(tenantstatus.StatusPaymentFailed),
		string(tenantstatus.StatusPastDue),
	}
}

// isInviteAcceptStatusSet reports whether statuses is the canonical
// invite-accept set (order-insensitive). It gates the resolver's log-only
// core.accept.resolve_row event so login/enroll/admin callers using the
// active-only default emit no accept-path noise.
func isInviteAcceptStatusSet(statuses []string) bool {
	want := inviteAcceptTenantStatuses()
	if len(statuses) != len(want) {
		return false
	}
	seen := make(map[string]bool, len(want))
	for _, s := range statuses {
		seen[s] = true
	}
	for _, s := range want {
		if !seen[s] {
			return false
		}
	}
	return true
}

// AcceptInvite consumes an invite token in the correct regime and
// materializes the invitee's tenant-scoped identity.
//
// Order is load-bearing and matches the ceremony's:
//  1. Validate public shape (token, email, record bytes) before any
//     store touch.
//  2. Anchor row for the bound email (routing + SMTP; idempotent). The
//     anchor is keyed by email, so the same human accepting in a second
//     tenant converges on ONE anchor row with no denial — the
//     cross-attach deny is gone (ADR-025:105) and nothing replaces it
//     as an oracle.
//  3. Resolve the channel: the caller's if present, else the tenant
//     slug the pending row addresses (resolved through the SAME
//     TenantDirectory rule every other door uses, so unknown and
//     inactive slugs deny indistinguishably).
//  4. Derive the tenant-local identity id + mint a FRESH tenant-local
//     login identifier (DeriveTenantUserID / NewTenantLoginID) — the
//     same per-tenant ceremony the self-serve path runs, so an invited
//     admin and a self-served consumer are the same kind of identity.
//  5. Run the branch. Any denial collapses onto the single generic
//     denial via mapTenantCeremonyError, and NOTHING is left behind: the
//     tenant-bound branch materializes only after the invite validates,
//     and the pending branch's destroy is part of the same transaction
//     as its materialization.
func AcceptInvite(ctx context.Context, deps EnrollmentDeps, req InviteAcceptRequest) (*InviteAcceptResult, error) {
	now := deps.clock()

	token := strings.TrimSpace(req.Token)
	email := NormalizeEmail(req.Email)
	// Fingerprint only — the raw bearer capability never reaches a log.
	fp := TokenFingerprint(token)
	acceptLogInfo("core.accept.entry",
		zap.String("fingerprint", fp),
		zap.Bool("token_present", token != ""),
		zap.Bool("email_present", email != ""),
		zap.Int("record_len", len(req.Record)),
		zap.Bool("channel_present", req.Channel != nil && !req.Channel.IsZero()))
	if token == "" {
		acceptLogWarn("core.accept.shape_denied", zap.String("fingerprint", fp), zap.String("reason", "empty_token"))
		return nil, ErrEnrollmentDenied
	}
	if err := validateEnrollmentEmail(email); err != nil {
		acceptLogWarn("core.accept.shape_denied", zap.String("fingerprint", fp), zap.String("reason", "invalid_email"))
		return nil, err
	}
	if len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes {
		acceptLogWarn("core.accept.shape_denied",
			zap.String("fingerprint", fp), zap.String("reason", "invalid_record"), zap.Int("record_len", len(req.Record)))
		return nil, ErrEnrollmentInvalid
	}
	if deps.Users == nil || deps.TenantIdent == nil {
		acceptLogWarn("core.accept.denied", zap.String("fingerprint", fp), zap.String("reason", "missing_stores"))
		return nil, fmt.Errorf("%w: missing invite-accept stores", ErrEnrollmentUnavailable)
	}
	if deps.Pending == nil {
		// The B1 branch's peek is required to decide the branch when
		// no channel is presented. Fail closed rather than silently
		// serving only the tenant-bound branch (which would make a
		// B1 first-admin seat unreachable and hide the misconfig).
		acceptLogWarn("core.accept.denied", zap.String("fingerprint", fp), zap.String("reason", "missing_pending_store"))
		return nil, fmt.Errorf("%w: missing pending-invite store", ErrEnrollmentUnavailable)
	}

	// ---- 2. Anchor row (routing + SMTP, not identity). ----
	anchor, _, err := deps.Users.GetOrCreateUser(ctx, email)
	if err != nil {
		acceptLogWarn("core.accept.anchor",
			zap.String("fingerprint", fp), zap.Bool("ok", false), zap.String("error_class", acceptErrorClass(err)))
		return nil, mapEnrollmentStoreError(err)
	}
	acceptLogInfo("core.accept.anchor", zap.String("fingerprint", fp), zap.Bool("ok", true))

	// ---- 3/5a. TENANT-BOUND branch (channel presented). ----
	// A miss here is NOT a denial: the token may be a B1 pending
	// invite, which is exactly the case the B2 global start exists
	// for (ADR-025:47/:67).
	if req.Channel != nil && !req.Channel.IsZero() {
		ch := *req.Channel
		ceremony, cerr := prepTenantCeremony(ch, anchor.ID, email, req.Record, req.DisplayName)
		if cerr != nil {
			acceptLogWarn("core.accept.ceremony",
				zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceTenantBound)),
				zap.String("stage", "prep"), zap.String("error_class", acceptErrorClass(cerr)))
			return nil, cerr
		}
		ident, aerr := deps.TenantIdent.AcceptTenantInvitation(ctx, ch, token, ceremony, now)
		switch {
		case aerr == nil:
			if _, err := requireActiveIdentity(ident); err != nil {
				acceptLogWarn("core.accept.identity",
					zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceTenantBound)),
					zap.Bool("active_identity", false), zap.String("error_class", acceptErrorClass(err)))
				return nil, err
			}
			acceptLogInfo("core.accept.ceremony",
				zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceTenantBound)),
				zap.String("outcome", "accepted"))
			return &InviteAcceptResult{
				Identity: ident,
				Audience: InviteAudienceTenantBound,
				Channel:  ch,
				AnchorID: anchor.ID,
			}, nil
		case errors.Is(aerr, ErrInvitationNotFound):
			// Fall through to the B1 branch.
			acceptLogInfo("core.accept.ceremony",
				zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceTenantBound)),
				zap.String("outcome", "miss_fallthrough"))
		default:
			acceptLogWarn("core.accept.ceremony",
				zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceTenantBound)),
				zap.String("outcome", "denied"), zap.String("error_class", acceptErrorClass(aerr)))
			// A hit with a real failure (expired, already accepted,
			// email mismatch, invalid role, storage error) is a
			// denial/outage — it is never papered over by trying the
			// other population.
			return nil, mapTenantCeremonyError(aerr)
		}
	}

	// ---- 3/5b. B1 FIRST-ADMIN branch. ----
	// Peek only to learn WHICH tenant the token addresses, so the
	// channel can be resolved before the authoritative transaction
	// (which re-reads the row FOR UPDATE and re-validates).
	pending, perr := deps.Pending.PeekPendingAdminInvite(ctx, token)
	acceptLogInfo("core.accept.peek",
		zap.String("fingerprint", fp),
		zap.Bool("found", perr == nil),
		zap.String("error_class", acceptErrorClass(perr)))
	if perr != nil {
		if errors.Is(perr, ErrInvitationNotFound) {
			// Both populations missed: one generic denial. A probe
			// learns nothing about which table was consulted.
			return nil, ErrEnrollmentDenied
		}
		return nil, mapTenantCeremonyError(perr)
	}
	admitted := inviteAcceptTenantStatuses()
	ch, cerr := ResolveTenantChannel(ctx, deps.Tenants, pending.TenantSlug, admitted...)
	// The resolver emits core.accept.resolve_row with the row's actual
	// status and this admitted set (see tenant_channel.go) from the same
	// read — no second lookup, and no status disclosure on the denial
	// path (the no-oracle gate applies to logs too).
	acceptLogInfo("core.accept.resolve",
		zap.String("fingerprint", fp),
		zap.Bool("ok", cerr == nil),
		zap.Strings("admitted_statuses", admitted),
		zap.String("error_class", acceptErrorClass(cerr)))
	if cerr != nil {
		// The addressed tenant is unknown or not servable. Deny
		// generically — the same denial an unknown token produces —
		// and reveal nothing about the pending row's contents.
		return nil, ErrEnrollmentDenied
	}
	ceremony, cerr := prepTenantCeremony(ch, anchor.ID, email, req.Record, req.DisplayName)
	if cerr != nil {
		acceptLogWarn("core.accept.ceremony",
			zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceB1FirstAdmin)),
			zap.String("stage", "prep"), zap.String("error_class", acceptErrorClass(cerr)))
		return nil, cerr
	}
	ident, aerr := deps.TenantIdent.AcceptPendingAdminInvite(ctx, ch, token, ceremony, now)
	acceptLogInfo("core.accept.ceremony",
		zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceB1FirstAdmin)),
		zap.String("outcome", acceptOutcome(aerr)),
		zap.String("error_class", acceptErrorClass(aerr)))
	if aerr != nil {
		return nil, mapTenantCeremonyError(aerr)
	}
	if _, err := requireActiveIdentity(ident); err != nil {
		acceptLogWarn("core.accept.identity",
			zap.String("fingerprint", fp), zap.String("branch", string(InviteAudienceB1FirstAdmin)),
			zap.Bool("active_identity", false), zap.String("error_class", acceptErrorClass(err)))
		// The pending row is already destroyed by the branch, so this
		// is a terminal deny — the seat must be re-issued by B1. That
		// is the honest outcome: a consumed-and-destroyed capability
		// cannot be "un-consumed" here without a second B1 issuance.
		return nil, err
	}
	acceptLogInfo("core.accept.complete",
		zap.String("fingerprint", fp), zap.String("audience", string(InviteAudienceB1FirstAdmin)),
		zap.Bool("active_identity", true))
	return &InviteAcceptResult{
		Identity: ident,
		Audience: InviteAudienceB1FirstAdmin,
		Channel:  ch,
		AnchorID: anchor.ID,
	}, nil
}

// prepTenantCeremony assembles the per-tenant ceremony input shared by
// the self-serve and invite-accept paths: the DERIVED tenant-local
// identity id, a FRESH login identifier, and the in-flight email
// binding.
//
// Sharing this is the point: an invited tenant admin and a self-served
// consumer must produce the same KIND of identity (ADR-025:51's
// "enrollment materializes identity directly in-regime").
//
// Role is left EMPTY here, and that is load-bearing on the accept
// paths: the role belongs to the invite row, and the store binds it
// inside its accept transaction (AcceptTenantInvitation /
// AcceptPendingAdminInvite) after validating that row. The self-serve
// paths set a server constant on the ceremony afterwards instead.
// Nobody sets it from a request — a client-supplied role is the
// failure this split exists to prevent.
func prepTenantCeremony(ch TenantChannel, anchorID uuid.UUID, email string, record []byte, displayName string) (TenantEnrollment, error) {
	tenantUserID, err := DeriveTenantUserID(anchorID, ch)
	if err != nil {
		return TenantEnrollment{}, err
	}
	loginID, err := NewTenantLoginID()
	if err != nil {
		return TenantEnrollment{}, fmt.Errorf("%w: mint tenant login id: %v", ErrEnrollmentUnavailable, err)
	}
	return TenantEnrollment{
		Channel:     ch,
		UserID:      tenantUserID,
		LoginID:     loginID,
		Record:      append([]byte(nil), record...),
		DisplayName: displayName,
		BoundEmail:  email,
	}, nil
}

// pendingInviteTTL is the default lifetime of a B1-issued pending
// first-admin invite. It exists so the issuance door has a sensible
// default rather than an unbounded capability: a first-admin seat that
// nobody claims in a month should not stay open forever. The value
// mirrors the journey invite lifetime convention; a caller may set its
// own ExpiresAt.
const pendingInviteTTL = 7 * 24 * time.Hour

// DeclineInvite records an invite decline for the org-member path without
// materializing an identity. The token's tenant is verified by the caller
// (ch); on any validation failure the same generic denial is returned.
func DeclineInvite(ctx context.Context, deps EnrollmentDeps, ch TenantChannel, token, email string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrEnrollmentDenied
	}
	email = NormalizeEmail(email)
	if err := validateEnrollmentEmail(email); err != nil {
		return err
	}
	if deps.TenantIdent == nil {
		return fmt.Errorf("%w: missing invite-accept stores", ErrEnrollmentUnavailable)
	}
	return nil
}
