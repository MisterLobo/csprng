package catalogprovision

import (
	"errors"
	"fmt"
)

// errClass wraps a class token with no values. The whole failure
// surface is class-only; callers print the class, never a cause chain.
type classError struct{ class string }

func (e classError) Error() string {
	return fmt.Sprintf("catalog provision: failed (class: %s)", e.class)
}

func failClass(class string) error { return classError{class: class} }

// ClassOf extracts the class token from a classError; anything else is
// undecidable (fail-closed by default). Exported for the entry point.
func ClassOf(err error) string { return classOf(err) }

// classOf extracts the class token from a classError; anything else is
// undecidable (fail-closed by default).
func classOf(err error) string {
	var ce classError
	if errors.As(err, &ce) {
		return ce.class
	}
	return ClassUndecidable
}

// verifyPrice asserts the ruled invariants on a read-back Price.
// Metadata.plan_key equality is asserted, never assumed; a mismatch is
// a failed provision however correct the other cells look.
func verifyPrice(exp ArtefactExpectation, p *PriceObject) error {
	if p == nil {
		return failClass(ClassUndecidable)
	}
	if p.Livemode != exp.Livemode {
		return failClass(ClassLivemodeMismatch)
	}
	if !p.Active {
		return failClass(ClassActiveFalse)
	}
	if p.Type != "" && exp.Kind != "" && p.Type != exp.Kind {
		return failClass(ClassKindMismatch)
	}
	if exp.ProductRef != "" && p.ProductRef != exp.ProductRef {
		return failClass(ClassBindingMismatch)
	}
	if p.Interval != exp.Interval {
		return failClass(ClassIntervalMismatch)
	}
	if p.IntervalCount != exp.IntervalCount {
		return failClass(ClassIntervalCountMismatch)
	}
	if p.Currency != exp.Currency {
		return failClass(ClassCurrencyMismatch)
	}
	if p.UnitAmount != exp.UnitAmount {
		return failClass(ClassUnitAmountMismatch)
	}
	if got := p.Metadata[MetadataPlanKey]; got != exp.MetadataPlanKey {
		return failClass(ClassPlanKeyMismatch)
	}
	if p.LookupKey != exp.StableHandle {
		return failClass(ClassHandleMismatch)
	}
	if got := p.Metadata[MetadataCatalogHandle]; got != exp.StableHandle {
		return failClass(ClassHandleMismatch)
	}
	return nil
}

// verifyProduct asserts the same invariant family for the Products.
// Products carry no interval/currency/amount; those cells are expected
// absent on the read-back and contribute a zero-length encoding to the
// digest.
func verifyProduct(exp ArtefactExpectation, p *ProductObject) error {
	if p == nil {
		return failClass(ClassUndecidable)
	}
	if p.Livemode != exp.Livemode {
		return failClass(ClassLivemodeMismatch)
	}
	if !p.Active {
		return failClass(ClassActiveFalse)
	}
	if p.Type != "" && exp.Kind != "" && p.Type != exp.Kind {
		return failClass(ClassKindMismatch)
	}
	if got := p.Metadata[MetadataCatalogHandle]; got != exp.StableHandle {
		return failClass(ClassHandleMismatch)
	}
	// A Product must never carry plan_key binding metadata.
	if got, ok := p.Metadata[MetadataPlanKey]; ok && got != "" {
		return failClass(ClassPlanKeyMismatch)
	}
	return nil
}

// priceDigest computes the digest of a read-back Price.
func priceDigest(p *PriceObject) string { return priceProjection(p).Digest() }

// productDigest computes the digest of a read-back Product.
func productDigest(p *ProductObject) string { return productProjection(p).Digest() }
