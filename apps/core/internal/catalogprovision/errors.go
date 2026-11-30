package catalogprovision

// Failure classes are stable, greppable, class-only tokens. They never
// carry a value, an id, an amount, or a host. Every fail-closed refusal
// and every verify failure reports exactly one of these.
const (
	// parse classes (pre-Stripe; exit non-zero before any Stripe call)
	ClassParseUTF8         = "parse_utf8"
	ClassParseSchema       = "parse_schema"
	ClassParseEnum         = "parse_enum"
	ClassParseKeyUnknown   = "parse_key_unknown"
	ClassParseUnitAmount   = "parse_unit_amount"
	ClassParseCurrency     = "parse_currency"
	ClassParseInterval     = "parse_interval"
	ClassParseIntervalCnt  = "parse_interval_count"
	ClassParseRowCount     = "parse_row_count"
	ClassParseDuplicateKey = "parse_duplicate_key"

	// mode/custody classes (pre-Stripe; before custody construction)
	ClassModeAmbiguous   = "mode_ambiguous"
	ClassModeMissing     = "mode_unambiguously_missing"
	ClassDevOptInMissing = "dev_optin_missing"
	ClassDevVenueMissing = "dev_venue_missing"

	// release-pin classes (prod; before any Stripe call)
	ClassReleasePinAbsent   = "release_pin_absent"
	ClassReleasePinMismatch = "release_pin_mismatch"

	// custody construction classes (class-only; never a value)
	ClassTransitClient         = "transit_client"
	ClassTransitRead           = "transit_read"
	ClassTransitSecretShape    = "transit_secret_shape"
	ClassCiphertextAtPlaintext = "ciphertext_at_plaintext_seam"

	// plans seam class (before 365b binds by reference)
	ClassPlansSourceUnbound = "plans_source_unbound"
	ClassPlansUndecidable   = "plans_undecidable"

	// artefact classes (lookup/verify/duplicate)
	ClassKindMismatch          = "kind_mismatch"
	ClassLivemodeMismatch      = "livemode_mismatch"
	ClassActiveFalse           = "active_false"
	ClassBindingMismatch       = "binding_mismatch"
	ClassIntervalMismatch      = "interval_mismatch"
	ClassIntervalCountMismatch = "interval_count_mismatch"
	ClassCurrencyMismatch      = "currency_mismatch"
	ClassUnitAmountMismatch    = "unit_amount_mismatch"
	ClassPlanKeyMismatch       = "plan_key_mismatch"
	ClassHandleMismatch        = "handle_mismatch"
	ClassDuplicateArtefact     = "duplicate_artifact"
	ClassUndecidable           = "undecidable"
	ClassEnumerationViolation  = "enumeration_violation"
	ClassAbsent                = "absent"
	ClassDigestMismatch        = "digest_mismatch"
	ClassManifestAbsent        = "manifest_absent"
	ClassManifestMismatch      = "manifest_mismatch"
	ClassManifestWrite         = "manifest_write"
	ClassFlipWrite             = "flip_write"
	ClassReconcileFailed       = "reconcile_failed"
	ClassCarrierUnbound        = "carrier_unbound"
)

// ErrPlansUnbound is the plans seam's unbound-at-HEAD refusal sentinel
// (TKT-365b pending). ClassOf maps it to ClassPlansSourceUnbound.
var ErrPlansUnbound = classError{ClassPlansSourceUnbound}

// ErrCarrierUnbound is the manifest-carrier/verdict-store seam's
// unbound-at-HEAD refusal sentinel (365b/365d pending).
var ErrCarrierUnbound = classError{ClassCarrierUnbound}
