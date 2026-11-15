package catalogprovision

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"time"
)

// PricePresent flip ordering is binding: verify → manifest persist →
// flip, per key, and (this build's pinned strengthening) ALL artefact
// verifies complete before ANY manifest row or flip is written, so any
// failure anywhere leaves every price_present row false.

// Provisioner is the one-shot deploy-time engine. It is never
// constructed per request, never at boot, never per replica.
type Provisioner struct {
	client   CatalogStripeClient
	plans    PlansReader
	manifest ManifestStore
	presence PresenceWriter
	audit    AuditSink
	now      func() time.Time
	traceID  TraceIDFunc
	// manifestTTL bounds the manifest row lifetime (365d owns the boot
	// gate's read semantics). 24h keeps the pin obvious until the
	// carrier lane pins it.
	manifestTTL time.Duration
}

// Deps bundles the seams the provisioner consumes.
type Deps struct {
	Client   CatalogStripeClient
	Plans    PlansReader
	Manifest ManifestStore
	Presence PresenceWriter
	Audit    AuditSink
	Mode     ConstructionMode // pins the construction-mode livemode class
	Now      func() time.Time // optional; defaults to time.Now
	TraceID  TraceIDFunc      // optional; defaults to a random hex trace id
}

// NewProvisioner builds the engine. Audit and Now/TraceID default to
// honest defaults (stderr sink + wall clock); a nil Client/Plans/
// Manifest/Presence is a construction refusal — never a partial port.
func NewProvisioner(d Deps) (*Provisioner, error) {
	if d.Client == nil {
		return nil, failClass(ClassUndecidable)
	}
	if d.Plans == nil {
		return nil, failClass(ClassPlansSourceUnbound)
	}
	if d.Manifest == nil || d.Presence == nil {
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
	return &Provisioner{
		client:      d.Client,
		plans:       d.Plans,
		manifest:    d.Manifest,
		presence:    d.Presence,
		audit:       audit,
		now:         now,
		traceID:     trace,
		manifestTTL: 24 * time.Hour,
	}, nil
}

func randomTraceID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "trace_unavailable"
	}
	return "trace_" + hex.EncodeToString(b[:])
}

// ArtefactReport is the class-only per-artefact outcome. It carries no
// ids and no amounts.
type ArtefactReport struct {
	PlanKey    string
	Created    bool   // true iff this run created the artefact
	Digest     string // hex digest of the verified artefact
	Verdict    string // VerdictSellable on success
	DriftClass string // "" on success
}

// Report is the class-only run summary.
type Report struct {
	Artefacts []ArtefactReport
}

// ensureProduct looks up the Product by handle and returns exactly one
// verified Product. Zero matches create; one verifies; more than one is
// a fail-closed duplicate refusal.
func (p *Provisioner) ensureProduct(ctx context.Context, handle, name string, livemode bool) (*ProductObject, bool, error) {
	matches, err := p.client.FindProductByHandle(ctx, handle)
	if err != nil {
		return nil, false, failClass(ClassUndecidable)
	}
	exp := ArtefactExpectation{
		Kind:         KindProduct,
		StableHandle: handle,
		Livemode:     livemode,
	}
	switch len(matches) {
	case 0:
		created, err := p.client.CreateProduct(ctx, CreateProductParams{
			Name:     name,
			Metadata: map[string]string{MetadataCatalogHandle: handle},
			Active:   true,
		})
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyProduct(exp, created); err != nil {
			p.emitMaskOnly(ctx, "", "refused", classOf(err))
			return nil, false, err
		}
		verified, err := p.client.GetProduct(ctx, created.ID)
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyProduct(exp, verified); err != nil {
			p.emitMaskOnly(ctx, "", "refused", classOf(err))
			return nil, false, err
		}
		return verified, true, nil
	case 1:
		verified, err := p.client.GetProduct(ctx, matches[0].ID)
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyProduct(exp, verified); err != nil {
			p.emitMaskOnly(ctx, "", "refused", classOf(err))
			return nil, false, err
		}
		return verified, false, nil
	default:
		p.emitMaskOnly(ctx, "", "refused", ClassDuplicateArtefact)
		return nil, false, failClass(ClassDuplicateArtefact)
	}
}

// ensurePrice is the price twin of ensureProduct.
func (p *Provisioner) ensurePrice(ctx context.Context, exp ArtefactExpectation) (*PriceObject, bool, error) {
	matches, err := p.client.FindPriceByLookupKey(ctx, exp.StableHandle)
	if err != nil {
		return nil, false, failClass(ClassUndecidable)
	}
	switch len(matches) {
	case 0:
		created, err := p.client.CreatePrice(ctx, CreatePriceParams{
			ProductRef:    exp.ProductRef,
			LookupKey:     exp.StableHandle,
			Currency:      exp.Currency,
			UnitAmount:    exp.UnitAmount,
			Interval:      exp.Interval,
			IntervalCount: exp.IntervalCount,
			Metadata: map[string]string{
				MetadataPlanKey:       exp.MetadataPlanKey,
				MetadataCatalogHandle: exp.StableHandle,
			},
		})
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyPrice(exp, created); err != nil {
			p.emitMaskOnly(ctx, exp.PlanKey, "refused", classOf(err))
			return nil, false, err
		}
		verified, err := p.client.GetPrice(ctx, created.ID)
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyPrice(exp, verified); err != nil {
			p.emitMaskOnly(ctx, exp.PlanKey, "refused", classOf(err))
			return nil, false, err
		}
		return verified, true, nil
	case 1:
		verified, err := p.client.GetPrice(ctx, matches[0].ID)
		if err != nil {
			return nil, false, failClass(ClassUndecidable)
		}
		if err := verifyPrice(exp, verified); err != nil {
			p.emitMaskOnly(ctx, exp.PlanKey, "refused", classOf(err))
			return nil, false, err
		}
		return verified, false, nil
	default:
		p.emitMaskOnly(ctx, exp.PlanKey, "refused", ClassDuplicateArtefact)
		return nil, false, failClass(ClassDuplicateArtefact)
	}
}

func (p *Provisioner) emitMaskOnly(ctx context.Context, planKey, verdict, driftClass string) {
	_ = p.audit.EmitMaskOnly(ctx, newMaskRow(planKey, verdict, driftClass, p.traceID(), p.now()))
}

// Provision runs the deploy-time provision. rows must be the four
// pinned artefacts in pinned order (as produced by ParsePolicyArtefact).
// livemode pins the construction-mode expectation (prod: true; dev:
// false). On any failure the function returns a class-only error and no
// manifest row or price_present flip has been written.
func (p *Provisioner) Provision(ctx context.Context, rows []PolicyRow, livemode bool) (*Report, error) {
	if len(rows) != len(orderedPlanKeys()) {
		return nil, failClass(ClassParseRowCount)
	}
	// Registry rows drive the pass (skip retired; closed enum exactly
	// four). A missing row is undecidable — fail closed.
	planRows, err := p.plans.ListSellableKeys(ctx)
	if err != nil {
		// Preserve a seam-pinned class (the unbound-at-HEAD binding
		// names plans_source_unbound); anything else is undecidable.
		class := classOf(err)
		if class == ClassUndecidable {
			class = ClassPlansUndecidable
		}
		p.emitMaskOnly(ctx, "", "refused", class)
		return nil, classError{class: class}
	}
	statusByKey := make(map[string]string, len(planRows))
	for _, r := range planRows {
		if !isClosedEnumKey(r.PlanKey) {
			// Registry drift: an off-enum row is an integrity failure.
			p.emitMaskOnly(ctx, "", "refused", ClassEnumerationViolation)
			return nil, failClass(ClassEnumerationViolation)
		}
		statusByKey[r.PlanKey] = r.Status
	}
	byKey := make(map[string]PolicyRow, len(rows))
	for _, r := range rows {
		byKey[r.PlanKey] = r
	}

	// Pre-scan: resolve every handle for the KEYS THIS RUN will
	// process; any handle matching more than one artefact is a
	// fail-closed duplicate refusal BEFORE this run creates anything.
	// Retired keys are not probed at all.
	// Validate EVERY registry cell before any Stripe contact: a
	// missing key or an unrecognised lifecycle cell is undecidable —
	// fail closed with zero Stripe calls.
	processedKeys := []string{}
	for _, key := range orderedPlanKeys() {
		st, ok := statusByKey[key]
		if !ok {
			p.emitMaskOnly(ctx, key, "refused", ClassPlansUndecidable)
			return nil, failClass(ClassPlansUndecidable)
		}
		switch strings.ToLower(strings.TrimSpace(st)) {
		case planStatusRetired:
		case "active":
			processedKeys = append(processedKeys, key)
		default:
			// An unrecognised lifecycle cell is undecidable — never a guess.
			p.emitMaskOnly(ctx, key, "refused", ClassPlansUndecidable)
			return nil, failClass(ClassPlansUndecidable)
		}
	}
	prodHandleSet := map[string]struct{}{}
	for _, key := range processedKeys {
		prodHandleSet[map[string]string{
			PlanKeyPro:               HandleProductPro,
			PlanKeyScale:             HandleProductScale,
			PlanKeyEnterpriseMonthly: HandleProductEnterprise,
			PlanKeyEnterpriseAnnual:  HandleProductEnterprise,
		}[key]] = struct{}{}
	}
	for h := range prodHandleSet {
		matches, err := p.client.FindProductByHandle(ctx, h)
		if err != nil {
			p.emitMaskOnly(ctx, "", "refused", ClassUndecidable)
			return nil, failClass(ClassUndecidable)
		}
		if len(matches) > 1 {
			p.emitMaskOnly(ctx, "", "refused", ClassDuplicateArtefact)
			return nil, failClass(ClassDuplicateArtefact)
		}
	}
	priceHandleSet := map[string]struct{}{}
	for _, key := range processedKeys {
		priceHandleSet[map[string]string{
			PlanKeyPro:               HandlePricePro,
			PlanKeyScale:             HandlePriceScale,
			PlanKeyEnterpriseMonthly: HandlePriceEnterpriseMonthly,
			PlanKeyEnterpriseAnnual:  HandlePriceEnterpriseAnnual,
		}[key]] = struct{}{}
	}
	for h := range priceHandleSet {
		matches, err := p.client.FindPriceByLookupKey(ctx, h)
		if err != nil {
			p.emitMaskOnly(ctx, "", "refused", ClassUndecidable)
			return nil, failClass(ClassUndecidable)
		}
		if len(matches) > 1 {
			p.emitMaskOnly(ctx, "", "refused", ClassDuplicateArtefact)
			return nil, failClass(ClassDuplicateArtefact)
		}
	}

	// Phase 1 — verify/create everything. No manifest, no flips yet.
	var verifiedProducts = map[string]*ProductObject{}
	reports := make([]ArtefactReport, 0, 7)

	ensureByKey := map[string]string{ // plan key → product handle + name
		PlanKeyPro:               HandleProductPro,
		PlanKeyScale:             HandleProductScale,
		PlanKeyEnterpriseMonthly: HandleProductEnterprise,
		PlanKeyEnterpriseAnnual:  HandleProductEnterprise,
	}
	productNames := map[string]string{
		HandleProductPro:        "csprng Pro Plan",
		HandleProductScale:      "csprng Scale Plan",
		HandleProductEnterprise: "csprng Enterprise Plan",
	}

	for _, key := range processedKeys {
		row := byKey[key]
		prodHandle := ensureByKey[key]
		// Ensure the owning Product exactly once per run (the
		// Enterprise Product is shared by both Enterprise keys).
		if _, ok := verifiedProducts[prodHandle]; !ok {
			prod, _, err := p.ensureProduct(ctx, prodHandle, productNames[prodHandle], livemode)
			if err != nil {
				return nil, err
			}
			verifiedProducts[prodHandle] = prod
		}
		prod := verifiedProducts[prodHandle]
		priceHandle := map[string]string{
			PlanKeyPro:               HandlePricePro,
			PlanKeyScale:             HandlePriceScale,
			PlanKeyEnterpriseMonthly: HandlePriceEnterpriseMonthly,
			PlanKeyEnterpriseAnnual:  HandlePriceEnterpriseAnnual,
		}[key]
		priceExp := ArtefactExpectation{
			PlanKey:         key,
			Kind:            KindPrice,
			Interval:        row.Interval,
			IntervalCount:   row.IntervalCount,
			Currency:        row.Currency,
			UnitAmount:      row.UnitAmount,
			ProductRef:      prod.ID,
			MetadataPlanKey: key,
			StableHandle:    priceHandle,
			Livemode:        livemode,
		}
		price, created, err := p.ensurePrice(ctx, priceExp)
		if err != nil {
			return nil, err
		}
		reports = append(reports, ArtefactReport{PlanKey: key, Created: created, Digest: priceDigest(price), Verdict: VerdictSellable})
	}

	// Retired keys are skipped for this run but are still part of the
	// closed enumeration; they never flip true.
	now := p.now()

	// Phase 2 — persist manifest rows in pinned order. A failure here
	// still writes zero flips.
	for _, rep := range reports {
		entry := ManifestEntry{
			PlanKey:   rep.PlanKey,
			Digest:    rep.Digest,
			Status:    ManifestStatusVerified,
			CheckedAt: now,
			ExpiresAt: now.Add(p.manifestTTL),
		}
		if err := p.manifest.PutManifest(ctx, entry); err != nil {
			p.emitMaskOnly(ctx, rep.PlanKey, "refused", ClassManifestWrite)
			return nil, failClass(ClassManifestWrite)
		}
	}

	// Phase 3 — flip price_present per verified key, in the same order.
	for _, rep := range reports {
		if err := p.presence.SetPricePresent(ctx, rep.PlanKey, true); err != nil {
			p.emitMaskOnly(ctx, rep.PlanKey, "refused", ClassFlipWrite)
			return nil, failClass(ClassFlipWrite)
		}
	}

	for _, rep := range reports {
		p.emitMaskOnly(ctx, rep.PlanKey, VerdictSellable, "")
	}
	return &Report{Artefacts: reports}, nil
}
