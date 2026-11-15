package catalogprovision

import (
	"context"
	"errors"
	"os"
	"time"
)

// ReconcileReport is the class-only per-key reconcile outcome.
type ReconcileReport struct {
	Verdicts []VerdictRecord
}

// Reconciler is the read-only integrity check (ADR-012d D5 as
// extended by ADR-012e D5): lookup by stable handle → re-read →
// recompute the canonical-projection digest → compare against the
// manifest. It never writes Stripe objects — the ReadOnlyCatalogClient
// interface makes that a compile-time property — and never
// auto-repairs. Repair is only by an explicit operator act plus a
// provisioner rerun.
type Reconciler struct {
	client   ReadOnlyCatalogClient
	manifest ManifestReader
	verdicts VerdictStore
	audit    AuditSink
	now      func() time.Time
	traceID  TraceIDFunc
	ttl      time.Duration
	livemode bool
}

// ReconcilerDeps bundles the read-only seams.
type ReconcilerDeps struct {
	Client   ReadOnlyCatalogClient // no write method exists on this interface
	Manifest ManifestReader
	Verdicts VerdictStore
	Audit    AuditSink
	Now      func() time.Time // optional; defaults to time.Now
	TraceID  TraceIDFunc      // optional; defaults to a random trace id
	TTL      time.Duration    // verdict TTL; required > 0
	Livemode bool             // construction-mode livemode pin
}

// NewReconciler builds the reconciler. A missing seam is a
// construction refusal.
func NewReconciler(d ReconcilerDeps) (*Reconciler, error) {
	if d.Client == nil {
		return nil, failClass(ClassUndecidable)
	}
	if d.Manifest == nil || d.Verdicts == nil {
		return nil, failClass(ClassUndecidable)
	}
	if d.TTL <= 0 {
		return nil, failClass(ClassUndecidable)
	}
	now := d.Now
	if now == nil {
		now = time.Now
	}
	trace := d.TraceID
	if trace == nil {
		trace = randomTraceID
	}
	audit := d.Audit
	if audit == nil {
		audit = StderrAuditSink{W: os.Stderr}
	}
	return &Reconciler{
		client:   d.Client,
		manifest: d.Manifest,
		verdicts: d.Verdicts,
		audit:    audit,
		now:      now,
		traceID:  trace,
		ttl:      d.TTL,
		livemode: d.Livemode,
	}, nil
}

func (r *Reconciler) emitMaskOnly(ctx context.Context, planKey, verdict, driftClass string) {
	_ = r.audit.EmitMaskOnly(ctx, newMaskRow(planKey, verdict, driftClass, r.traceID(), r.now()))
}

// priceExpectationFor reconstructs the price expectation for a key from
// the manifest digest flow. The reconciler does NOT carry the policy
// artefact; it recomputes the digest from the live read-back and
// compares against the manifest, which is the whole point: the manifest
// is the reference of truth, not the file.
func (r *Reconciler) priceHandleFor(key string) string {
	switch key {
	case PlanKeyPro:
		return HandlePricePro
	case PlanKeyScale:
		return HandlePriceScale
	case PlanKeyEnterpriseMonthly:
		return HandlePriceEnterpriseMonthly
	case PlanKeyEnterpriseAnnual:
		return HandlePriceEnterpriseAnnual
	default:
		return ""
	}
}

var expectedHandles = map[string]struct{}{
	HandleProductPro:             {},
	HandleProductScale:           {},
	HandleProductEnterprise:      {},
	HandlePricePro:               {},
	HandlePriceScale:             {},
	HandlePriceEnterpriseMonthly: {},
	HandlePriceEnterpriseAnnual:  {},
}

// Reconcile performs one read-only pass. Every miss writes an
// unsellable verdict with a drift class and a mask-only audit row.
// Existing subscriptions are unaffected by construction; nothing here
// can mutate Stripe.
func (r *Reconciler) Reconcile(ctx context.Context) (*ReconcileReport, error) {
	now := r.now()
	entries, listErr := r.manifest.ListManifest(ctx)
	manifestByKey := make(map[string]ManifestEntry, len(entries))
	for _, e := range entries {
		manifestByKey[e.PlanKey] = e
	}
	// Failure classes that taint the whole account sweep are tracked,
	// but verdicts are still written per key.
	out := make([]VerdictRecord, 0, len(orderedPlanKeys()))
	fail := func(key, class string) {
		rec := VerdictRecord{PlanKey: key, Verdict: VerdictUnsellable, DriftClass: class, CheckedAt: now, ExpiresAt: now.Add(r.ttl)}
		out = append(out, rec)
		r.emitMaskOnly(ctx, key, VerdictUnsellable, class)
	}

	// Account-context sweep: any artefact visible under the platform
	// ordinary account that is outside the closed enumeration is an
	// integrity failure — fail-closed, never tolerance.
	sweepFailed := false
	if prods, err := r.client.ListActiveProducts(ctx); err == nil {
		for _, p := range prods {
			if _, ok := expectedHandles[p.Metadata[MetadataCatalogHandle]]; !ok {
				sweepFailed = true
			}
		}
	} else {
		sweepFailed = true // indeterminate listing ⇒ fail-closed
	}
	if prices, err := r.client.ListActivePrices(ctx); err == nil {
		for _, p := range prices {
			if _, ok := expectedHandles[p.LookupKey]; !ok {
				sweepFailed = true
			}
		}
	} else {
		sweepFailed = true
	}

	for _, key := range orderedPlanKeys() {
		if sweepFailed {
			fail(key, ClassEnumerationViolation)
			continue
		}
		if listErr != nil {
			if errors.Is(listErr, ErrCarrierUnbound) {
				fail(key, ClassCarrierUnbound)
				continue
			}
			fail(key, ClassUndecidable) // unreadable manifest ⇒ undecidable ⇒ unsellable
			continue
		}
		me, ok := manifestByKey[key]
		if !ok {
			fail(key, ClassManifestAbsent)
			continue
		}
		matches, err := r.client.FindPriceByLookupKey(ctx, r.priceHandleFor(key))
		if err != nil {
			fail(key, ClassUndecidable)
			continue
		}
		switch len(matches) {
		case 0:
			fail(key, ClassAbsent)
			continue
		case 1:
		default:
			fail(key, ClassDuplicateArtefact)
			continue
		}
		price := matches[0]
		if price.Livemode != r.livemode {
			fail(key, ClassLivemodeMismatch)
			continue
		}
		if !price.Active {
			fail(key, ClassActiveFalse)
			continue
		}
		if price.Metadata[MetadataPlanKey] != key {
			fail(key, ClassPlanKeyMismatch)
			continue
		}
		if digestEqual(priceDigest(&price), me.Digest) {
			out = append(out, VerdictRecord{PlanKey: key, Verdict: VerdictSellable, DriftClass: "", CheckedAt: now, ExpiresAt: now.Add(r.ttl)})
			continue
		}
		fail(key, ClassDigestMismatch)
	}

	carrierUnbound := 0
	for _, rec := range out {
		if rec.DriftClass == ClassCarrierUnbound {
			carrierUnbound++
		}
	}
	for _, rec := range out {
		if err := r.verdicts.PutVerdict(ctx, rec); err != nil {
			if carrierUnbound == len(out) && errors.Is(err, ErrCarrierUnbound) {
				return nil, failClass(ClassCarrierUnbound)
			}
			return nil, failClass(ClassReconcileFailed)
		}
	}
	return &ReconcileReport{Verdicts: out}, nil
}
