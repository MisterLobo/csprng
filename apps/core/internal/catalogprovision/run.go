package catalogprovision

import (
	"context"
	"os"
	"time"
)

// RunProvision is the pinned orchestration: parse the policy artefact
// → (prod only) verify the release/tag-pinned sha256 → run the engine.
// Every refusal on the pre-Stripe path emits a mask-only row and makes
// ZERO Stripe calls; the ordering is asserted by the suite (the fake
// client's call log must be empty on those paths).
func RunProvision(ctx context.Context, d Deps, source []byte, mode ConstructionMode, releaseSHA256 string) (*Report, error) {
	if d.Mode == "" {
		d.Mode = mode
	}
	if d.Mode == "" {
		return nil, failClass(ClassModeAmbiguous)
	}
	// Parse first: fail-closed before anything else.
	rows, err := ParsePolicyArtefact(source)
	if err != nil {
		emitMaskOnly(d, ctx, "", "refused", classOf(err))
		return nil, err
	}
	// Prod: the release/tag-pinned digest check refuses BEFORE any
	// Stripe call. The pin is an env NAME, never a value, and never
	// logged.
	if mode == ModeProd {
		if err := VerifyReleasePin(source, releaseSHA256); err != nil {
			emitMaskOnly(d, ctx, "", "refused", classOf(err))
			return nil, err
		}
	}
	p, err := NewProvisioner(d)
	if err != nil {
		emitMaskOnly(d, ctx, "", "refused", classOf(err))
		return nil, err
	}
	return p.Provision(ctx, rows, livemodeForMode(mode))
}

// emitMaskOnly is Deps-based emission for pre-engine refusals.
func emitMaskOnly(d Deps, ctx context.Context, planKey, verdict, driftClass string) {
	sink := d.Audit
	if sink == nil {
		sink = StderrAuditSink{W: os.Stderr}
	}
	trace := d.TraceID
	if trace == nil {
		trace = randomTraceID
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	_ = sink.EmitMaskOnly(ctx, newMaskRow(planKey, verdict, driftClass, trace(), now()))
}
