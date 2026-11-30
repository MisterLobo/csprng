// Package catalog — TKT-316n Stage C-1b: the market-catalogue
// override-commit pipeline (ADR-041f D4, steps (2)+(3) of the Save: the
// all-at-once atomic Save is pg-first, publish-after-commit by
// construction, and NEVER calls Stripe in-request; the mint consumer —
// Stage B — is the only path from committed pg state to Stripe artefacts).
//
// What this is
//   - the server-side half of the authoring Save that lands an authored
//     override batch in one transaction: floor-bound, shape-bound,
//     schema-bound, and followed by exactly one pre-publish outbox row
//     (ADR-042 D4 shape; public.mint_outbox) in the SAME tx, so the mint
//     consumer's expected push (`marketplace.<slug>.mint`,
//     Nats-Msg-Id market.mint:<snapshot_uuid>) is committed atomically
//     with the authored state it publishes;
//   - an INSERT-ONLY pipeline. price_changes is append-only (ADR-041f
//     D4 / 000052 REVOKEs); the outbox row is INSERTed once per snapshot
//     (UNIQUE(snapshot_uuid)); there is no mutation path
//     (no update, no removal) anywhere in this package.
//
// What this deliberately is NOT
//   - not HTTP, not UI, not gRPC, not a wizard, not an admin route;
//   - not a router: the caller supplies the pg handle pre-bound to the
//     tenant schema (models.NewSchemaScopedDB(dsn, "tenant_<slug>") — the
//     startup-search_path pattern pinned in internal/models/tenant.go;
//     this package never re-scopes, never re-derives the tenant from
//     anything but the batch's validated slug, and never opens its own
//     connection);
//   - not a Stripe seam of any kind — no port, no client, no call;
//   - not a drain/relay — publishing the outbox is the relay lane's
//     act (Stage C-2); not a template mutation seam; not a retrieval.
//
// Binding note (pins binding once): the caller's handle carries the
// tenant search_path as a startup-message runtime parameter (the
// NewSchemaScopedDB pattern — pool-safe, no session-state races).
// The availability/bun_store.go `SET LOCAL search_path` variant was
// measured and deliberately NOT copied: an in-tx re-scope from the
// batch's slug would silently re-home a mismatched caller's writes into
// another tenant's ledger — the mismatch is a wiring defect and must
// refuse, not "succeed once re-bound". This pipeline therefore performs
// no re-scoping at all; it pins nothing beyond what the caller bound,
// and the outbox insert travels the schema-qualified `public.mint_outbox`
// name (the internal/graph doc.go discipline: the schema travels IN the
// statement, never via search_path).
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/cataloginfo"
	"github.com/csprng/core/internal/models"
)

// PolicyVersion is the policy/ADR literal stamped on every override row
// this lane writes. Byte-identical to the mint consumer's PolicyVersion
// (internal/mint/consumer.go) — the same literal the D13 rows and the
// receipt class bind.
const PolicyVersion = "auction_shape_v1"

// authoredVerdict is the Save-time verdict token for an authored
// override row. Mask-only, class-only; never a value.
const authoredVerdict = "authored"

// Refusal classes — the closed set. Anything outside this set is a
// defect in this file. Refusals never carry raw SQL driver text.
const (
	RefusalFloorEscalation    = "floor_escalation"
	RefusalShapeCheck         = "shape_check"
	RefusalSubjectRejected    = "subject_rejected"
	RefusalOverrideInsertFail = "override_insert_failed"
	RefusalOutboxInsertFail   = "outbox_insert_failed"
	RefusalSnapshotMismatch   = "snapshot_mismatch"
)

// Sentinel errors for wiring failures. They deliberately carry no SQL
// driver text — never return raw SQL errors to a caller.
var (
	errNilDB        = errors.New("catalog: nil db executor")
	errNilCtx       = errors.New("catalog: nil context")
	errBadBinding   = errors.New("catalog: executor is not bound to a tenant schema (internal wiring failure)")
	errTemplateRead = errors.New("catalog: market template lookup failed (internal failure; no override was committed)")
)

// OverrideItem is one authored override tuple: the rung key and the
// tenant's authored amount, as tenant business data (Option A,
// 2026-11-17). Currency is byte-exact ISO 4217 alpha-3; Interval ∈
// {month, year}; UnitAmountMinor is integer minor units.
type OverrideItem struct {
	RungKey         string
	UnitAmountMinor int64
	Currency        string
	Interval        string
}

// OverrideBatch is one Save snapshot: the tenant slug (the subject slug
// the outbox row carries), the caller-minted snapshot identity, and the
// authored overrides. SnapshotUUID must be a v4 UUID — the mint
// consumer's dedup key grammar already pins v4-shaped identities; the
// outbox UNIQUE(snapshot_uuid) is the pre-publish backstop.
type OverrideBatch struct {
	TenantSlug   string
	SnapshotUUID uuid.UUID
	Items        []OverrideItem
}

// Outcome is the structured result. Exactly one of the two shapes is
// valid: Accepted with SnapshotID set, or !Accepted with RefusalClass
// (and, for per-item refusals, FailureMarker) set. FailureMarker carries
// the failing item's oblique marker `rung_key=<item>` — never an amount,
// never a currency, nothing else.
type Outcome struct {
	Accepted      bool
	SnapshotID    uuid.UUID
	RefusalClass  string
	FailureMarker string
}

// subjectSlugPattern is the M-Namespace slug grammar, byte-identical to
// internal/mint/consumer.go's mintSubjectPattern slug half (D5/M-Namespace
// ruling 2026-11-17): marketplace.<slug>.mint with a lowercase DNS-class
// slug. Refusal "platform" and anything models.ValidateTenantID refuses.
var subjectSlugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// rungKeyPattern is the product packet's pinned key grammar:
// `<segment>-<rung>` lower kebab, ^[a-z][a-z0-9-]{1,19}$, closed set —
// byte-identical to the seed's (twelve ruled 2026-11-17 keys; `free`
// matches).
var rungKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,19}$`)

const maxMintSlug = 63

// mintSubject renders the pinned push subject for the validated slug.
func mintSubject(slug string) string { return "marketplace." + slug + ".mint" }

// snapshotPayload renders the outbox payload: snapshot identity and
// NOTHING else. AC5 / ADR-041f D4 step 3: no amounts, no artefact ids, no
// key material, no person identifiers. One JSON key, ever.
func snapshotPayload(snapshot uuid.UUID) ([]byte, error) {
	payload, err := json.Marshal(map[string]string{"snapshot_uuid": snapshot.String()})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// presetKeys reads the public template carrier for the requested keys.
// Read-only. A key present in the template is preset (floored); a key
// absent is a custom tier (floor-free, never refused for floor).
func presetKeys(ctx context.Context, db *bun.DB, keys []string) (map[string]struct{}, error) {
	if db == nil {
		return nil, errNilDB
	}
	if len(keys) == 0 {
		return map[string]struct{}{}, nil
	}
	unique := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		unique = append(unique, k)
	}
	var found []string
	if err := db.NewRaw(
		`SELECT key FROM public.market_template WHERE key IN (?)`, bun.List(unique)).
		Scan(ctx, &found); err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(found))
	for _, k := range found {
		out[k] = struct{}{}
	}
	return out, nil
}

// validateBatch pins every closed-set check that does not need pg. It
// returns a refusal or nil. All failures here refuse BEFORE any write.
func validateBatch(batch OverrideBatch) *Outcome {
	// Snapshot identity: non-nil, v4 (the mint consumer's dedup grammar).
	if batch.SnapshotUUID == uuid.Nil || batch.SnapshotUUID.Version() != 4 {
		return &Outcome{RefusalClass: RefusalShapeCheck}
	}
	// Tenant slug: the M-Namespace grammar, the `platform` refusal, and
	// the house tenant-id rule (byte-identical to the consumer's parse).
	if batch.TenantSlug == "" ||
		len(batch.TenantSlug) > maxMintSlug ||
		!subjectSlugPattern.MatchString(batch.TenantSlug) ||
		batch.TenantSlug == "platform" ||
		models.ValidateTenantID(batch.TenantSlug) != nil {
		return &Outcome{RefusalClass: RefusalSubjectRejected}
	}
	// An empty snapshot carries nothing to author and nothing to publish.
	if len(batch.Items) == 0 {
		return &Outcome{RefusalClass: RefusalShapeCheck}
	}
	// Per-item closed-set shape checks (no floor yet — floor needs the
	// preset/custom verdict from the template).
	for _, item := range batch.Items {
		if !rungKeyPattern.MatchString(item.RungKey) {
			return &Outcome{RefusalClass: RefusalShapeCheck, FailureMarker: "rung_key=" + item.RungKey}
		}
		if item.Interval != cataloginfo.IntervalMonth && item.Interval != cataloginfo.IntervalYear {
			return &Outcome{RefusalClass: RefusalShapeCheck, FailureMarker: "rung_key=" + item.RungKey}
		}
		// Byte-exact closed set: "usd" is not "USD" (ISO 4217 alpha-3).
		if item.Currency != cataloginfo.CurrencyUSD {
			return &Outcome{RefusalClass: RefusalShapeCheck, FailureMarker: "rung_key=" + item.RungKey}
		}
		// The authored amount must fit the price_changes INTEGER cell
		// (000053) and be non-negative; anything else refuses.
		if item.UnitAmountMinor < 0 || item.UnitAmountMinor > math.MaxInt32 {
			return &Outcome{RefusalClass: RefusalShapeCheck, FailureMarker: "rung_key=" + item.RungKey}
		}
	}
	return nil
}

// CommitOverrides implements D4 steps (2)+(3): floor-check the authored
// override batch, then — inside ONE transaction — persist the override
// rows (verbatim authored tuples, INSERT-only) and insert the single
// public.mint_outbox row the mint consumer drains. Publish-after-commit
// is by construction: the relay (Stage C-2) never sees an uncommitted
// row, and no Stripe call exists anywhere on this path.
//
// Zero-write discipline: every refusal that can be detected before the
// transaction is detected before it (floor/shape/subject/snapshot), so
// refusals commit nothing. A failure inside the transaction rolls the
// whole transaction back (bun RunInTx error path) — the override rows
// and the outbox row commit together or not at all.
//
// Refusal classes are the closed set in this file; internal wiring
// failures return (Outcome{Accepted:false}, error) with a sentinel error
// carrying no SQL driver text.
func CommitOverrides(ctx context.Context, dbExecutor *bun.DB, batch OverrideBatch) (Outcome, error) {
	if ctx == nil {
		return Outcome{Accepted: false}, errNilCtx
	}
	if dbExecutor == nil {
		return Outcome{Accepted: false}, errNilDB
	}

	// (1) Shape + subject + snapshot checks — no pg I/O yet, no writes.
	if refusal := validateBatch(batch); refusal != nil {
		return *refusal, nil
	}

	// (2) Binding sanity (fail-closed): refuse a caller that handed us
	// a PUBLIC-bound handle, which would land price_changes in the
	// public schema. We never re-scope (see the package doc); we only
	// verify the handle is bound to a tenant schema at all.
	var currentSchema string
	if err := dbExecutor.NewRaw(`SELECT current_schema()`).Scan(ctx, &currentSchema); err != nil {
		logRefusal("override_binding")
		return Outcome{Accepted: false}, errBadBinding
	}
	if currentSchema == "public" || !strings.HasPrefix(currentSchema, "tenant_") {
		logRefusal("override_binding")
		return Outcome{Accepted: false}, errBadBinding
	}

	// (3) Preset/custom verdict + floor check — BEFORE the transaction
	// opens, so a refusal commits nothing. Preset = key present in
	// public.market_template; custom = absent (floor-free by D3).
	keys := make([]string, 0, len(batch.Items))
	for _, item := range batch.Items {
		keys = append(keys, item.RungKey)
	}
	preset, err := presetKeys(ctx, dbExecutor, keys)
	if err != nil {
		slog.Error("market_catalogue_template_lookup_failed")
		return Outcome{Accepted: false}, errTemplateRead
	}
	for _, item := range batch.Items {
		if _, isPreset := preset[item.RungKey]; !isPreset {
			continue // custom tier: floor-free by absence (D3)
		}
		floor, ok := floorFor(item)
		if !ok {
			// Preset row absent from the ratified floor artefact: the
			// Save refuses rather than floor-passes (packet honesty
			// clause; 2026-11-17 M-ProductRows rows).
			logRefusal("floor_escalation")
			return Outcome{
				Accepted:      false,
				RefusalClass:  RefusalFloorEscalation,
				FailureMarker: "rung_key=" + item.RungKey,
			}, nil
		}
		if item.UnitAmountMinor < floor {
			logRefusal("floor_escalation")
			return Outcome{
				Accepted:      false,
				RefusalClass:  RefusalFloorEscalation,
				FailureMarker: "rung_key=" + item.RungKey,
			}, nil
		}
	}

	// (4) ONE transaction: override rows + the outbox row. INSERT-only.
	payload, err := snapshotPayload(batch.SnapshotUUID)
	if err != nil {
		return Outcome{Accepted: false}, fmt.Errorf("catalog: encode outbox payload: %w", err)
	}
	subject := mintSubject(batch.TenantSlug)
	txErr := dbExecutor.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for i := range batch.Items {
			item := batch.Items[i]
			amount := int32(item.UnitAmountMinor)
			currency := item.Currency
			interval := item.Interval
			row := &models.PriceChanges{
				SnapshotID:      batch.SnapshotUUID,
				RungKey:         item.RungKey,
				Verdict:         authoredVerdict,
				PolicyVersion:   PolicyVersion,
				UnitAmountMinor: &amount,
				Currency:        &currency,
				Interval:        &interval,
				CreatedAt:       time.Now().UTC(),
			}
			if _, err := tx.NewInsert().Model(row).Exec(ctx); err != nil {
				slog.Error("market_catalogue_override_insert_failed", "rung_key", item.RungKey)
				return errOverrideInsertFailed
			}
		}
		// The outbox payload must land as an actual JSONB object —
		// measured: bun's []byte argument into a jsonb column stores a
		// base64 STRING, not the object (the consumer decodes an object
		// with DisallowUnknownFields). Insert via explicit ::jsonb cast
		// instead of the model's Payload cell.
		if _, err := tx.NewRaw(
			`INSERT INTO public.mint_outbox (subject, payload, snapshot_uuid, created_at)
			 VALUES (?, ?::jsonb, ?, now())`,
			subject, string(payload), batch.SnapshotUUID).Exec(ctx); err != nil {
			if isUniqueViolation(err) {
				slog.Error("market_catalogue_snapshot_mismatch")
				return errSnapshotMismatch
			}
			slog.Error("market_catalogue_outbox_insert_failed")
			return errOutboxInsertFailed
		}
		return nil
	})
	if txErr != nil {
		if errors.Is(txErr, errOverrideInsertFailed) {
			return Outcome{Accepted: false, RefusalClass: RefusalOverrideInsertFail}, errOverrideInsertFailed
		}
		if errors.Is(txErr, errOutboxInsertFailed) {
			return Outcome{Accepted: false, RefusalClass: RefusalOutboxInsertFail}, errOutboxInsertFailed
		}
		if errors.Is(txErr, errSnapshotMismatch) {
			return Outcome{Accepted: false, RefusalClass: RefusalSnapshotMismatch}, errSnapshotMismatch
		}
		// bun/driver failure we did not classify: fail-closed, mask-only,
		// never leak the driver text to the caller.
		slog.Error("market_catalogue_transaction_failed")
		return Outcome{Accepted: false, RefusalClass: RefusalOverrideInsertFail}, errOverrideInsertFailed
	}

	return Outcome{Accepted: true, SnapshotID: batch.SnapshotUUID}, nil
}

// errOverrideInsertFailed / errOutboxInsertFailed / errSnapshotMismatch
// are sentinels; they never embed SQL driver text.
var (
	errOverrideInsertFailed = errors.New("catalog: override row insert failed (transaction rolled back)")
	errOutboxInsertFailed   = errors.New("catalog: outbox row insert failed (transaction rolled back)")
	errSnapshotMismatch     = errors.New("catalog: snapshot already committed (transaction rolled back)")
)

// floorFor resolves the applicable floor for one item: the monthly floor
// for IntervalMonth, the annual (10×) floor for IntervalYear. ok=false
// means the artefact has no floor for the key (callers using this helper
// must have already established the rung is preset).
func floorFor(item OverrideItem) (int64, bool) {
	switch item.Interval {
	case cataloginfo.IntervalMonth:
		amount, ok := cataloginfo.Floor(item.RungKey)
		return amount, ok
	case cataloginfo.IntervalYear:
		amount, _, ok := cataloginfo.AnnualFloorMinorUnits(item.RungKey)
		return amount, ok
	default:
		return 0, false
	}
}

// isUniqueViolation reports whether err is a pg unique_violation (SQLSTATE
// 23505). The driver path is pgx via the stdlib bridge (database/sql);
// errors.As against *pgconn.PgError is the precise seam, and the string
// fallback keeps the classification honest across driver flavours.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return strings.Contains(err.Error(), "duplicate key value violates unique constraint")
}

// logRefusal writes one mask-only line; never amounts, never item values,
// never the driver text. The refusal class is a closed enum token.
func logRefusal(class string) {
	slog.Error("market_catalogue_refusal",
		"refusal_class", class,
		"scope", "tenant_market",
		"policy_version", PolicyVersion)
}
