// TKT-316m / ADR-041d D4 — the JourneyStepCompleted event carrier and the
// class-registry discipline for every row this build mints.
//
// The carrier rides the EXISTING platform audit lane
// (PlatformAuditLogger.Log → public.platform_audit_log +
// platform_audit_log_outbox in one transaction; TKT-126 relay publishes with
// Nats-Msg-Id = outbox.id, publish-side republish dedup only). No new gRPC
// message, no new RPC, no browser wire value, no proto type at this lane.
//
// Class discipline (ADR-041d D5): every row this build mints carries an
// action token from the EXISTING platform-audit founder-bucket registry at
// HEAD — zero net-new tokens anywhere on the path. The exact tokens are
// pinned here, chosen at the consuming pre-flight under HEAD (2026-11-15),
// from the tokens already in use:
//
//	transition into provisioning        → tenant.provisioning_started
//	transition into provisioning_failed → tenant.provisioning_failed
//	transition into complete            → tenant.provisioning_completed
//	transition into pending_accept      → tenant.provisioning_completed (Phase 1 terminal, TKT-380)
//	transition into waiting_for_payment → tenant.updated
//	transition into payment_failed      → tenant.updated
//	transition into past_due            → tenant.updated
//	transition into suspended|abandoned → tenant.updated
//	consumer announce marker row        → tenant.provisioning_retry
//
// The two-phase lifecycle to_stages above reuse existing tokens — no new
// class is minted (TKT-316m; ADR-041d D5). `pending`, `wizard_in_progress`
// and `complete` as a wire value stay unmapped (fail closed).
//
// (tenant.provisioning_retry is disjoint from every carrier mapping above —
// the read-through distinguishes the consumer's marker from the emitter's
// carrier rows by action token; the distinguishing rule named at the
// 2026-11-14 final-blocker fold. tenant.created would mislabel an applied
// event as a tenant creation and is deliberately not used.)
//
// `tenant.journey.*` does NOT exist at HEAD (verified 2026-11-15: zero hits
// in apps/, proto/, docs/ outside this ticket's own pins). Minting it here
// would mint a new class — forbidden without its own user ruling + ADR
// amendment. Never minted by this build.
package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// JourneyStepCompleted is the ADR-041d D4 event: { slug, from_stage,
// to_stage } plus envelope metadata { event_id, emitted_at }. It is carried
// as the platform outbox payload (relayed on audit.platform.>) — never a
// proto type, never a browser wire value.
type JourneyStepCompleted struct {
	Slug      string
	FromStage string
	ToStage   string
	EventID   string
	EmittedAt time.Time
}

// JourneyStepCompletedAnnounceAction is the action token pinned for the
// consumer's own marker row (the row persisted on a read-through MISS). It
// is an existing HEAD founder-bucket registry token, disjoint from every
// carrier mapping, and is the distinguishing key of the consumer-side
// dedup read-through.
const JourneyStepCompletedAnnounceAction = "tenant.provisioning_retry"

const (
	actionTenantProvisioningStarted   = "tenant.provisioning_started"
	actionTenantProvisioningFailed    = "tenant.provisioning_failed"
	actionTenantProvisioningCompleted = "tenant.provisioning_completed"
	actionTenantUpdated               = "tenant.updated"
)

// journeyStepCompletedActionByToStage maps the universal D2 to_stage onto
// the existing HEAD registry token. It is the one registry enumeration this
// build pins; the table is total over the stages this build can emit and
// refuses everything else (fail closed, never a guess). The two-phase
// lifecycle to_stages reuse existing tokens — zero net-new classes.
var journeyStepCompletedActionByToStage = map[string]string{
	"provisioning":        actionTenantProvisioningStarted,
	"provisioning_failed": actionTenantProvisioningFailed,
	"complete":            actionTenantProvisioningCompleted,
	"suspended":           actionTenantUpdated,
	"abandoned":           actionTenantUpdated,
	"pending_accept":      actionTenantProvisioningCompleted,
	"waiting_for_payment": actionTenantUpdated,
	"payment_failed":      actionTenantUpdated,
	"past_due":            actionTenantUpdated,
}

// JourneyStepCompletedActionForToStage returns the existing HEAD
// registry token for a universal to_stage, or false when unmapped
// (fail-closed; no row is minted for an unmapped stage).
func JourneyStepCompletedActionForToStage(toStage string) (string, bool) {
	action, ok := journeyStepCompletedActionByToStage[toStage]
	return action, ok
}

// JourneyStepCompletedRegistryActions enumerates every action token this
// build may write, in a stable order. Used by the tuple-conformance gate.
func JourneyStepCompletedRegistryActions() []string {
	return []string{
		actionTenantProvisioningStarted,
		actionTenantProvisioningFailed,
		actionTenantProvisioningCompleted,
		actionTenantUpdated,
		JourneyStepCompletedAnnounceAction,
	}
}

// IsJourneyStepCompletedRegistryAction reports whether action is one of the
// existing HEAD registry tokens this build may write.
func IsJourneyStepCompletedRegistryAction(action string) bool {
	switch action {
	case actionTenantProvisioningStarted,
		actionTenantProvisioningFailed,
		actionTenantProvisioningCompleted,
		actionTenantUpdated,
		JourneyStepCompletedAnnounceAction:
		return true
	}
	return false
}

// isSHA256Hex reports whether s is 64-char lowercase hex (the opaque
// SHA-256 event_id shape).
func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ValidateJourneyEventRow enforces the ADR-041d D5 class-mask and tuple
// ceiling for every row this build mints:
//
//   - action is one of the existing HEAD founder-bucket registry tokens
//     (this build mints no classes);
//   - metadata carries at most the journey base envelope plus event_id
//     (slug, tenant_id, request_id?, event_id) and nothing else — no
//     policy_version, no verdict_classes, no identity-class member, no PII;
//   - event_id is the 64-char lowercase hex opaque hash derived at the
//     row-write site;
//   - slug and tenant_id are present and non-empty.
//
// The tuple `(tenant_id, ids[], policy_version, verdict)` is a ceiling, not
// a floor — at HEAD the policy_version field is unused inside this lane and
// none is required. verdict ∈ {ok, refused} in the verdict vocabulary, but
// no verdict column exists at this carrier; outcome rides success/failure
// exactly as at HEAD.
func ValidateJourneyEventRow(action string, md map[string]interface{}) error {
	if !IsJourneyStepCompletedRegistryAction(action) {
		return fmt.Errorf("audit: journey event row: action %q is not an existing HEAD founder-bucket registry token — this build mints no classes", action)
	}
	for k := range md {
		switch k {
		case "slug", "tenant_id", "request_id", "event_id":
		default:
			return fmt.Errorf("audit: journey event row: metadata key %q is outside the journey base envelope + event_id (ADR-041d D5; TKT-316m details 6) — no policy_version, no verdict_classes, no identity-class member", k)
		}
	}
	slug, _ := md["slug"].(string)
	if slug == "" {
		return errors.New("audit: journey event row: metadata.slug missing or empty")
	}
	tenantID, _ := md["tenant_id"].(string)
	if tenantID == "" {
		return errors.New("audit: journey event row: metadata.tenant_id missing or empty")
	}
	eventID, _ := md["event_id"].(string)
	if !isSHA256Hex(eventID) {
		return errors.New("audit: journey event row: metadata.event_id missing or not 64-char lowercase hex (opaque hash, derived at the row-write site)")
	}
	return nil
}

// journeyOutboxPayload mirrors the transactional-outbox payload published to
// audit.platform.> (platform_logger.go insertRecord). The event rides it
// verbatim; event_id lives in metadata, from/to stage in the additive
// outbox fields (never in the signed row).
type journeyOutboxPayload struct {
	Action     string          `json:"action"`
	Stage      string          `json:"stage"`
	OccurredAt string          `json:"occurred_at"`
	Metadata   json.RawMessage `json:"metadata"`
	FromStage  string          `json:"from_stage"`
	ToStage    string          `json:"to_stage"`
}

// journeyEventMetadata is the minted metadata shape: the journey base
// envelope (slug, tenant_id, request_id?) plus event_id — nothing else.
type journeyEventMetadata struct {
	Slug      string `json:"slug"`
	TenantID  string `json:"tenant_id"`
	RequestID string `json:"request_id,omitempty"`
	EventID   string `json:"event_id"`
}

// journeyStepCompletedEnvelope is the parsed carrier: the event plus the
// tenant binding copied from the envelope metadata — the consumer never
// derives tenant identity from anywhere else.
type journeyStepCompletedEnvelope struct {
	Event    JourneyStepCompleted
	TenantID string
}

// journeyStepCompletedFromPayload parses and validates an outbox payload
// into the event + tenant binding. Malformed envelopes are refused (fail
// closed) — a consumer never applies an unidentifiable delivery.
func journeyStepCompletedFromPayload(payload []byte) (journeyStepCompletedEnvelope, error) {
	var p journeyOutboxPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return journeyStepCompletedEnvelope{}, fmt.Errorf("audit: journey event: parse payload: %w", err)
	}
	var md journeyEventMetadata
	if err := json.Unmarshal(p.Metadata, &md); err != nil {
		return journeyStepCompletedEnvelope{}, fmt.Errorf("audit: journey event: parse metadata: %w", err)
	}
	if md.Slug == "" || md.TenantID == "" {
		return journeyStepCompletedEnvelope{}, errors.New("audit: journey event: metadata missing slug or tenant_id — refusing to apply an unidentifiable envelope")
	}
	if !isSHA256Hex(md.EventID) {
		return journeyStepCompletedEnvelope{}, errors.New("audit: journey event: metadata.event_id missing or malformed — refusing to apply an unidentifiable envelope")
	}
	emittedAt, err := time.Parse(time.RFC3339Nano, p.OccurredAt)
	if err != nil {
		return journeyStepCompletedEnvelope{}, fmt.Errorf("audit: journey event: parse occurred_at: %w", err)
	}
	return journeyStepCompletedEnvelope{
		Event: JourneyStepCompleted{
			Slug:      md.Slug,
			FromStage: p.FromStage,
			ToStage:   p.ToStage,
			EventID:   md.EventID,
			EmittedAt: emittedAt,
		},
		TenantID: md.TenantID,
	}, nil
}
