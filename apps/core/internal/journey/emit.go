// TKT-316m — the post-commit emit seam for JourneyStepCompleted
// (ADR-041d D4). publish-after-commit, never inside the producing
// transaction, never at attempt; exactly one carrier row per committed
// observable transition; `err != nil` paths emit nothing.
//
// The carrier row rides the platform audit lane
// (PlatformAuditLogger.Log → public.platform_audit_log +
// platform_audit_log_outbox in one transaction; the TKT-126 relay
// publishes with Nats-Msg-Id = outbox.id). The SaaS-socket consumption leg
// is the audit package's consumer (fail-closed until D-Sock pins the
// namespace); this file only mints the event.
package journey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/csprng/core/internal/audit"
)

// journeyStepTransition is exactly what a committed transition knows — no
// more. It never carries user input; the commit-time stamp is captured at
// the commit boundary.
type journeyStepTransition struct {
	tenantID    string
	slug        string
	from        TenantStatus
	to          TenantStatus
	committedAt time.Time
	actorType   audit.ActorType
	actorID     string
}

// journeyStepEventID derives the opaque, hash-only event_id at the
// row-write site — a pure function of the commit-time transition stamp
// (TKT-316m details 4 / AC5, verbatim):
//
//	event_id = SHA256("tenant:" + tenant_id + "|slug:" + slug + "|stage:" +
//	           to_stage + "|committed_at:" + <row-write clock>)
//
// where the row-write clock is the byte at persist time — the commit-time
// stamp captured at the commit boundary. Same replay ⇒ same digest. Never
// user input; never a function of the audit row's bytes; `updated_at` is
// not an input anywhere on this line. `to_stage` is the universal D2 name,
// never a wire literal.
func journeyStepEventID(tenantID, slug string, toStage Stage, committedAt time.Time) string {
	sum := sha256.Sum256([]byte("tenant:" + tenantID + "|slug:" + slug +
		"|stage:" + string(toStage) +
		"|committed_at:" + committedAt.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:])
}

// journeyRequestIDFromCtx is the journey-lane twin of the server's
// journeyRequestID (server/journey_grpc.go) — the journey package cannot
// import the server package, so the seam is duplicated, never forked:
// x-request-id from incoming gRPC metadata; empty when absent.
func journeyRequestIDFromCtx(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	if vals := md.Get("x-request-id"); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// journeyStepCompletedMetadata builds the minted metadata: the existing
// journey base envelope (slug, tenant_id, request_id? — the measured
// precedent at journey_grpc.go's journeyAuditMetadata) plus exactly
// `event_id`, and nothing else (ADR-041d D5; TKT-316m details 6).
func journeyStepCompletedMetadata(ctx context.Context, slug, tenantID, eventID string) map[string]interface{} {
	md := map[string]interface{}{
		"slug":      slug,
		"tenant_id": tenantID,
		"event_id":  eventID,
	}
	if rid := journeyRequestIDFromCtx(ctx); rid != "" {
		md["request_id"] = rid
	}
	return md
}

// emitJourneyStepCompleted writes exactly one JourneyStepCompleted carrier
// row for a committed transition. It MUST be called only after the persist
// call returned nil. Unmapped stages, unmapped registry tokens, or
// non-conformant minted rows fail closed with a stderr warning and no row —
// never a guessed carrier. A logger failure warns and never fails the
// domain path (the push is a signal to UX; the HEAD audit rows are the
// record).
func emitJourneyStepCompleted(ctx context.Context, logger audit.AuditLogger, tr journeyStepTransition) {
	to, ok := UniversalStageFor(tr.to)
	if !ok {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: no D2 mapping for wire status %q — emitting nothing (fail closed)\n", string(tr.to))
		return
	}
	from, ok := UniversalStageFor(tr.from)
	if !ok {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: no D2 mapping for wire status %q — emitting nothing (fail closed)\n", string(tr.from))
		return
	}
	action, ok := audit.JourneyStepCompletedActionForToStage(string(to))
	if !ok {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: no existing registry token for to_stage %q — emitting nothing (fail closed)\n", string(to))
		return
	}
	eventID := journeyStepEventID(tr.tenantID, tr.slug, to, tr.committedAt)
	md := journeyStepCompletedMetadata(ctx, tr.slug, tr.tenantID, eventID)
	if err := audit.ValidateJourneyEventRow(action, md); err != nil {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: minted row fails conformance: %v — emitting nothing\n", err)
		return
	}
	if logger == nil {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: no platform audit logger wired — JourneyStepCompleted not emitted for tenant %s\n", tr.tenantID)
		return
	}
	if err := logger.Log(ctx, action,
		audit.Actor{Type: tr.actorType, ID: tr.actorID},
		audit.Resource{Type: "tenant", ID: tr.tenantID},
		audit.WithOutcome("success"),
		audit.WithStage(string(to)),
		audit.WithOutboxPayloadFields(map[string]interface{}{
			"from_stage": string(from),
			"to_stage":   string(to),
		}),
		audit.WithMetadata(md),
	); err != nil {
		fmt.Fprintf(os.Stderr, "[journey] TKT-316m: JourneyStepCompleted carrier row failed: %v\n", err)
	}
}

// emitJourneyStepCompletedService is the Service-bound entry point (the
// Service wires the platform logger into JourneyAudit at composition).
func (s *Service) emitJourneyStepCompleted(ctx context.Context, tr journeyStepTransition) {
	emitJourneyStepCompleted(ctx, s.JourneyAudit, tr)
}
