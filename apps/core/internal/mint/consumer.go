// Package mint — TKT-316n Stage B: the market catalogue mint consumer
// (ADR-041f D5; carrier per ADR-042 D4/D5, accepted by the user
// 2026-11-17 `bd9a3442`).
//
// The consumer is the corpus's only path from a committed pg catalogue
// snapshot to tenant-bound Stripe artefacts. It rides the tenant lane's
// per-domain JetStream stream (`marketplace.>`), subscribes — this
// stage NEVER creates or refreshes a stream (EnsureStream is the
// Stage-C relay/outbox lane's act; publishing and draining are not
// built here) — and settles every message explicitly:
//
//   - VERDICT-REFUSED (deterministic): ack; refuse-all; one mask-only
//     D13(b) unminted marker row per terminal refusal (verdict
//     `mint_refused`, policy_version pinned) — never an UPDATE of any
//     existing row; refusal tuples recorded mask-only; operator alert.
//   - NO-VERDICT (transport/429/5xx after the adapter's in-request
//     backoff, or an open breaker): nak-with-delay ONLY (never
//     immediate); delay is config-set on this consumer (>= 1s initial,
//     <= 5s cap, exponential 1s -> 2s -> 5s by delivery count);
//     MaxDeliver 3 bounds the budget; exhaustion dead-letters via
//     Term() with the D13(b) marker and an operator alert.
//
// The payload carries snapshot identity ONLY: exactly one JSON key,
// `snapshot_uuid`, ever. Amounts, ids, key material and person
// identifiers in the payload are rejected fail-closed by a closed
// denylist key scan plus DisallowUnknownFields — belt and braces; the
// outbox's publish-side law pins one line and the consumer verifies it.
//
// Tenant routing is pinned by the introspected SUBJECT
// (`marketplace.<slug>.mint`) — never a caller string, never the
// payload — and the payload's snapshot is bound precisely to that slug
// through public.mint_outbox (subject's slug == outbox subject's slug,
// or snapshot_mismatch). The artefact rowset is re-derived from pg
// (tenant-schema price_changes joined to public.market_template); the
// payload is never trusted for anything past the snapshot identity.
//
// All-or-nothing discipline: every artifact tuple is digested (canonical
// JSON with fixed field order, length-prefixed frame; SHA-256) and
// pre-inserted into the tenant-schema mint_dedup_ledger BEFORE any
// Stripe call; a same-key/different-digest row refuses fail-closed with
// zero Stripe calls; same-digest replays are no-ops; artifacts are
// created Product-before-Price in one ordered sequence with
// abort-and-pin-refusal on the first failure — never compensate, never
// in-band delete, never overlap across snapshots (idempotency keys
// carry the snapshot_uuid and are distinct per snapshot).
package mint

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/uptrace/bun"

	"github.com/csprng/core/internal/cataloginfo"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/payments"
	"github.com/csprng/core/internal/tenantstatus"
)

// StreamName is the per-domain tenant stream (ADR-042 D5 discipline;
// M-Namespace ruling 2026-11-17: `marketplace.<slug>.mint` BOUND).
// The stream is refreshed by the Stage-C relay/outbox lane — this
// consumer never creates or updates it.
const StreamName = "MARKETPLACE"

// StreamSubjects is the stream's subject filter.
var StreamSubjects = []string{"marketplace.>"}

// ConsumerName is the durable consumer on the MARKETPLACE stream.
const ConsumerName = "market-mint-core"

// NatsMsgIDHeader is the JetStream dedup header name.
const NatsMsgIDHeader = "Nats-Msg-Id"

// EventType is the event token of the tenant-scoped mint subject.
const EventType = "mint"

// MsgID is the Nats-Msg-Id dedup value: market.mint:<snapshot_uuid>.
func MsgID(snapshotUUID uuid.UUID) string {
	return "market.mint:" + snapshotUUID.String()
}

// IdempotencyKeyPrefix is the pinned key grammar prefix
// (M-IdempotencyKey, 2026-11-17): market.mint/v1:<snapshot_uuid>:<kind>:<item_token>.
const IdempotencyKeyPrefix = "market.mint/v1"

// PolicyVersion names the policy/ADR literal stamped on every receipt
// and marker row this lane writes.
const PolicyVersion = "auction_shape_v1"

// RefusedRungKey is the synthetic rung_key cell of a D13(b) unminted
// marker row — never a seeded template key, unmistakable as a marker.
const RefusedRungKey = "_mint_refused_"

const (
	mintRefusedVerdict = "mint_refused"
	scopeTenantMarket  = "tenant_market"

	artefactKindProduct = "product"
	artefactKindPrice   = "price"
)

// Redelivery delay policy (config-set at build, not runtime-invented):
// initial 1s, cap 5s, exponential 1s -> 2s -> 4s (capped) by delivery count.
const (
	RedeliveryDelayInitial = 1 * time.Second
	RedeliveryDelayMax     = 5 * time.Second
	MaxDeliver             = 3
	ackWait                = 30 * time.Second
)

// redeliveryDelay renders the delivery-count-indexed delay: >= 1s
// initial, <= 5s cap, exponential (1s, 2s, 4s) — counts past the cap
// pin at the cap. A zero/invalid count renders the initial delay.
func redeliveryDelay(numDelivered uint64) time.Duration {
	if numDelivered <= 1 {
		return RedeliveryDelayInitial
	}
	d := RedeliveryDelayInitial << (numDelivered - 1)
	if d <= 0 || d > RedeliveryDelayMax {
		return RedeliveryDelayMax
	}
	return d
}

// Refusal classes — the closed set, snake_case, nothing invented
// beyond need. Any refusal outside this set is a defect in this file.
const (
	ClassSubjectRejected      = "subject_rejected"
	ClassPayloadRejected      = "payload_rejected"
	ClassSnapshotMismatch     = "snapshot_mismatch"
	ClassTemplateAbsent       = "template_absent"
	ClassDerivationDrift      = "derivation_drift"
	ClassFreeGuardian         = "free_guardian"
	ClassFreeOrg              = "free_org"
	ClassUnwrapRefused        = "unwrap_refused"
	ClassDedupMismatch        = "dedup_mismatch"
	ClassArtefactCreateFailed = "artefact_create_failed"
)

// RefusalTuple is the mask-only refusal record: (tenant_id, kind,
// artefact ref, policy_version, verdict, scope). It carries no amount,
// no key material, no person identifier, no free-form text.
type RefusalTuple struct {
	TenantID      string
	Kind          string // product | price | snapshot
	Artefact      string // opaque provider ref when one exists; "" otherwise
	PolicyVersion string
	Verdict       string // one of the Class* tokens (mint_refused for budget exhaustion)
	Scope         string // tenant_market
}

// RefusalSink records one mask-only tuple per refusal event. The
// default sink (slogRefusalSink) writes a structured log line; tests
// capture tuples. It is never a pg write — the D13(b) marker row is
// the durable carried record for terminal refusals.
type RefusalSink interface {
	RecordRefusal(ctx context.Context, tuple RefusalTuple) error
}

type slogRefusalSink struct{}

func (slogRefusalSink) RecordRefusal(_ context.Context, tuple RefusalTuple) error {
	slog.Error("market_mint_refusal",
		"tenant_id", tuple.TenantID,
		"kind", tuple.Kind,
		"artefact", tuple.Artefact,
		"policy_version", tuple.PolicyVersion,
		"verdict", tuple.Verdict,
		"scope", tuple.Scope)
	return nil
}

// TenantBinding is the pg-pinned tenancy of one mint message, resolved
// from the SUBJECT — never from the payload, never from the caller.
type TenantBinding struct {
	TenantID   string // opaque id (public.tenants.id) — the kid's {tid} segment
	Slug       string // the subject's slug — the tenant schema is tenant_<slug>
	SchemaName string // validated ^tenant_[a-z0-9-]+$
}

// OutboxBinding is the snapshot's pre-publish carrier row; the binding
// check is slug == slug(snapshot's outbox subject).
type OutboxBinding struct {
	Subject      string
	SnapshotUUID uuid.UUID
}

// PublicReader is the read-only seam over the platform registry: the
// tenant registry lookup (by subject slug) and the outbox binding
// (by snapshot_uuid). It never writes; it never opens custody.
type PublicReader interface {
	// LookupTenantBySlug resolves the subject's slug to a live tenant
	// binding. It admits the canonical in-walk status set
	// (mintLiveTenantStatuses), not just `active`: this is a routing /
	// liveness gate — authority is the public.mint_outbox binding — not an
	// admission / no-oracle door. Terminal statuses resolve to nil.
	LookupTenantBySlug(ctx context.Context, slug string) (*TenantBinding, error)
	LookupMintOutbox(ctx context.Context, snapshotUUID uuid.UUID) (*OutboxBinding, error)
}

// authoredChangeRow is one price_changes row as scanned from pg.
type authoredChangeRow struct {
	RungKey         string  `bun:"rung_key"`
	UnitAmountMinor *int64  `bun:"unit_amount_minor"`
	Currency        *string `bun:"currency"`
	Interval        *string `bun:"interval"`
}

// templateRow is one public.market_template row as scanned from pg.
type templateRow struct {
	Key       string `bun:"key"`
	Type      string `bun:"type"`
	Persona   string `bun:"persona"`
	Lifecycle string `bun:"lifecycle"`
}

// MintStore is the pg seam behind the derivation and the ledger — the
// only thing between the consumer and a tenant schema is this
// interface. The production implementation is pgMintStore (raw SQL over
// a schema-scoped handle); tests script it in memory; the venue fixture
// drives the real one against pgtest.
type MintStore interface {
	// AuthoredChanges returns every price_changes row of the snapshot.
	AuthoredChanges(ctx context.Context, snapshot uuid.UUID) ([]authoredChangeRow, error)
	// TemplateRows returns the market_template rows for the given keys.
	TemplateRows(ctx context.Context, keys []string) ([]templateRow, error)
	// PreInsertDedup claims every tuple's ledger key, computing each
	// digest AFTER derivation. An existing key with a different digest
	// refuses with errDedupMismatch.
	PreInsertDedup(ctx context.Context, snapshot uuid.UUID, tuples []artefactTuple) ([]int, error)
	// InsertUnmintedMarker appends the D13(b) unminted marker row
	// (verdict mint_refused, policy_version pinned). Never an UPDATE.
	InsertUnmintedMarker(ctx context.Context, snapshot uuid.UUID) error
}

var errDedupMismatch = errors.New("mint: dedup digest mismatch")

const (
	tupleStateNew  = 0
	tupleStateNoop = 1
)

type pgMintStore struct {
	db *bun.DB
}

// NewPGMintStoreOpener builds the production opener: a schema-pinned
// bun handle over dsn (startup-message search_path). The returned func
// closes the handle.
func NewPGMintStoreOpener(dsn string) func(ctx context.Context, binding TenantBinding) (MintStore, func(), error) {
	return func(ctx context.Context, binding TenantBinding) (MintStore, func(), error) {
		if err := validateTenantSchemaName(binding.SchemaName); err != nil {
			return nil, nil, err
		}
		handle, err := models.NewSchemaScopedDB(dsn, binding.SchemaName)
		if err != nil {
			return nil, nil, err
		}
		return &pgMintStore{db: handle}, func() { _ = handle.Close() }, nil
	}
}

var tenantSchemaNamePattern = regexp.MustCompile(`^tenant_[a-z0-9][a-z0-9-]{0,61}$`)

func validateTenantSchemaName(name string) error {
	if !tenantSchemaNamePattern.MatchString(name) {
		return fmt.Errorf("mint: tenant schema name %q outside the pinned shape", name)
	}
	return nil
}

func (s *pgMintStore) AuthoredChanges(ctx context.Context, snapshot uuid.UUID) ([]authoredChangeRow, error) {
	var rows []authoredChangeRow
	if err := s.db.NewRaw(
		`SELECT rung_key, unit_amount_minor::bigint AS unit_amount_minor, currency, interval
		   FROM price_changes
		  WHERE snapshot_id = ?`, snapshot).
		Scan(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgMintStore) TemplateRows(ctx context.Context, keys []string) ([]templateRow, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var rows []templateRow
	if err := s.db.NewRaw(
		`SELECT key, type, persona, lifecycle FROM public.market_template WHERE key IN (?)`,
		bun.List(keys)).
		Scan(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgMintStore) PreInsertDedup(ctx context.Context, snapshot uuid.UUID, tuples []artefactTuple) ([]int, error) {
	states := make([]int, len(tuples))
	for i := range tuples {
		digest := artefactDigest(tuples[i])
		res, err := s.db.ExecContext(ctx,
			`INSERT INTO mint_dedup_ledger (snapshot_uuid, kind, item_token, digest)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT (snapshot_uuid, kind, item_token) DO NOTHING`,
			snapshot, tuples[i].Kind, tuples[i].ItemToken, digest)
		if err != nil {
			return nil, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected == 1 {
			states[i] = tupleStateNew
			continue
		}
		// Existing key: digest must match verbatim — never overwritten.
		var stored sql.NullString
		scanErr := s.db.NewRaw(
			`SELECT digest FROM mint_dedup_ledger WHERE snapshot_uuid = ? AND kind = ? AND item_token = ?`,
			snapshot, tuples[i].Kind, tuples[i].ItemToken).
			Scan(ctx, &stored)
		if scanErr != nil {
			return nil, scanErr
		}
		if !stored.Valid || stored.String != digest {
			return nil, errDedupMismatch
		}
		states[i] = tupleStateNoop
	}
	return states, nil
}

func (s *pgMintStore) InsertUnmintedMarker(ctx context.Context, snapshot uuid.UUID) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO price_changes (id, snapshot_id, rung_key, verdict, policy_version, created_at)
		 VALUES (gen_random_uuid(), ?, ?, ?, ?, now())`,
		snapshot, RefusedRungKey, mintRefusedVerdict, PolicyVersion)
	return err
}

// Message is the per-message seam the consumer acts on. Tests use a
// scripted fake; production adapts *nats.Msg. There is deliberately no
// Nak in this seam: every redelivery is delayed — immediate nak is a
// defect class this lane does not carry.
type Message interface {
	Data() []byte
	Header() nats.Header
	Subject() string
	Ack() error
	Term() error
	NakWithDelay(delay time.Duration) error
	Metadata() (*nats.MsgMetadata, error)
}

// natsMessage adapts *nats.Msg to Message.
type natsMessage struct{ m *nats.Msg }

func (a natsMessage) Data() []byte        { return a.m.Data }
func (a natsMessage) Header() nats.Header { return a.m.Header }
func (a natsMessage) Subject() string     { return a.m.Subject }
func (a natsMessage) Ack() error          { return a.m.Ack() }
func (a natsMessage) Term() error         { return a.m.Term() }
func (a natsMessage) NakWithDelay(delay time.Duration) error {
	return a.m.NakWithDelay(delay)
}
func (a natsMessage) Metadata() (*nats.MsgMetadata, error) {
	return a.m.Metadata()
}

// mintSubjectPattern pins the subject grammar exactly:
// marketplace.<slug>.mint with lowercase DNS-class slug.
var mintSubjectPattern = regexp.MustCompile(`^marketplace\.([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)\.mint$`)

// parseMintSubject parses the strictly-shaped subject. A subject
// outside the grammar — wrong domain, extra segments, uppercase,
// `platform`, empty — refuses fail-closed.
func parseMintSubject(subject string) (string, bool) {
	m := mintSubjectPattern.FindStringSubmatch(subject)
	if m == nil {
		return "", false
	}
	slug := m[1]
	if slug == "platform" {
		return "", false
	}
	if err := models.ValidateTenantID(slug); err != nil {
		return "", false
	}
	return slug, true
}

// payloadDeniedKeys is the closed denylist of value-class / id-class
// key names — belt-2 over DisallowUnknownFields (which already refuses
// unknown keys; this keeps the class closed and greppable).
var payloadDeniedKeys = map[string]struct{}{
	"unit_amount": {}, "unit_amount_minor": {}, "amount": {}, "amount_minor": {},
	"price_id": {}, "product_id": {}, "price": {}, "price_present": {},
	"currency": {}, "interval": {}, "cadence": {}, "interval_count": {},
	"plan_key": {}, "rung_key": {}, "floor": {}, "floor_value": {},
	"sku": {}, "tier": {}, "name": {}, "metadata": {}, "ids": {}, "id": {},
	"tenant_id": {}, "key": {}, "kid": {}, "token": {}, "wrapped": {},
	"plaintext": {}, "api_key": {}, "secret": {}, "price_cents": {},
	"amount_cents": {}, "stripe_id": {}, "customer": {}, "subscription": {},
	"invoice": {}, "plan": {}, "product": {},
}

const maxMintPayloadBytes = 1024

type mintPayload struct {
	SnapshotUUID string `json:"snapshot_uuid"`
}

var errPayloadRejected = errors.New("mint: payload rejected")

// strictDecodeMintPayload decodes the snapshot identity and ONLY the
// snapshot identity. The payload must be a flat one-key JSON object
// carrying snapshot_uuid as a uuid; any other key — denied or merely
// unknown — refuses fail-closed.
func strictDecodeMintPayload(raw []byte) (uuid.UUID, error) {
	if len(raw) == 0 || len(raw) > maxMintPayloadBytes {
		return uuid.Nil, errPayloadRejected
	}
	// Belt 1: closed structure — flat object, exactly one known key.
	var probe map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&probe); err != nil {
		return uuid.Nil, errPayloadRejected
	}
	if dec.More() { // a second top-level JSON value
		return uuid.Nil, errPayloadRejected
	}
	if len(probe) != 1 {
		return uuid.Nil, errPayloadRejected
	}
	for k := range probe {
		if k != "snapshot_uuid" {
			return uuid.Nil, errPayloadRejected
		}
		if _, denied := payloadDeniedKeys[strings.ToLower(k)]; denied {
			return uuid.Nil, errPayloadRejected
		}
	}
	// Belt 2: the pinned strict decode — unknown fields refused by the
	// decoder itself, never by inspection order.
	sdec := json.NewDecoder(bytes.NewReader(raw))
	sdec.DisallowUnknownFields()
	var p mintPayload
	if err := sdec.Decode(&p); err != nil {
		return uuid.Nil, errPayloadRejected
	}
	if sdec.More() {
		return uuid.Nil, errPayloadRejected
	}
	snapshotUUID, err := uuid.Parse(strings.TrimSpace(p.SnapshotUUID))
	if err != nil {
		return uuid.Nil, errPayloadRejected
	}
	return snapshotUUID, nil
}

// artefactTuple is one artefact to (pre-)mint: the product tuple for a
// rung, or one price tuple per (rung, currency, interval). Amount is 0
// for products and for the consumer-segment Free price; Currency and
// Interval are empty on products. Currency rides the wire byte-exact as
// authored (`USD` at launch — ISO 4217 alpha-3, the C-1 seam's closed
// set); the lowercase tokenized form (`usd`) appears ONLY inside
// ItemToken and the ledger/idempotency grammar. ItemToken is the
// ledger/idempotency token — see idempotencyKey.
type artefactTuple struct {
	Kind            string
	ItemToken       string
	RungKey         string
	Persona         string
	UnitAmountMinor int64
	Currency        string
	Interval        string
}

// idempotencyKey renders market.mint/v1:<snapshot>:<kind>:<item_token>.
// Printable ASCII; total length is bounded by rung-key length and is
// asserted at pre-insert.
func idempotencyKey(snapshot uuid.UUID, kind, itemToken string) string {
	return IdempotencyKeyPrefix + ":" + snapshot.String() + ":" + kind + ":" + itemToken
}

// canonicalDigestJSON is the digest preimage's JSON shape: fixed field
// order (Go struct order), compact separators — canonical by
// construction. The hash input frames it length-prefixed.
type canonicalDigestJSON struct {
	Kind            string `json:"kind"`
	ItemToken       string `json:"item_token"`
	RungKey         string `json:"rung_key"`
	Persona         string `json:"persona"`
	UnitAmountMinor int64  `json:"unit_amount_minor"`
	Currency        string `json:"currency"`
	Interval        string `json:"interval"`
}

// artefactDigest digests the canonical tuple: canonical JSON with the
// fixed field order above, wrapped in a length-prefixed frame
// (<len>:<json>), hashed with SHA-256. Computed AFTER tuple derivation
// and BEFORE the pre-insert.
func artefactDigest(t artefactTuple) string {
	b, err := json.Marshal(canonicalDigestJSON{
		Kind:            t.Kind,
		ItemToken:       t.ItemToken,
		RungKey:         t.RungKey,
		Persona:         t.Persona,
		UnitAmountMinor: t.UnitAmountMinor,
		Currency:        t.Currency,
		Interval:        t.Interval,
	})
	if err != nil {
		panic(fmt.Sprintf("mint: digest marshal cannot fail: %v", err))
	}
	frame := make([]byte, 0, len(b)+12)
	frame = append(frame, strconv.Itoa(len(b))...)
	frame = append(frame, ':')
	frame = append(frame, b...)
	sum := sha256.Sum256(frame)
	return hex.EncodeToString(sum[:])
}

// deriveArtefactRowset re-derives the artefact rowset from the store.
// Paid tuples ride rows with ALL THREE cells non-NULL; rows missing any
// cell carry no artefact and are skipped (legacy and verdict-only rows
// forever); rows with rung_key='free' are the Free branch and mint at
// $0 or refuse by persona. Tuples are deterministic: rung_key ASC,
// product before price, interval ASC, currency ASC; products dedupe per
// rung. Any contradiction — missing template row, non-plan type,
// non-active lifecycle, out-of-enum currency/interval/amount/duplicate
// (rung, currency, interval) — refuses with a class, never asserts
// either side.
func deriveArtefactRowset(ctx context.Context, store MintStore, snapshot uuid.UUID) ([]artefactTuple, string, error) {
	rows, err := store.AuthoredChanges(ctx, snapshot)
	if err != nil {
		return nil, "", err
	}
	if len(rows) == 0 {
		return nil, "", nil
	}
	keys := make([]string, 0, len(rows))
	seen := map[string]struct{}{}
	for _, r := range rows {
		if _, ok := seen[r.RungKey]; ok {
			continue
		}
		seen[r.RungKey] = struct{}{}
		keys = append(keys, r.RungKey)
	}
	sort.Strings(keys)
	tmpl, err := store.TemplateRows(ctx, keys)
	if err != nil {
		return nil, "", err
	}
	tmplByKey := make(map[string]templateRow, len(tmpl))
	for _, t := range tmpl {
		tmplByKey[t.Key] = t
	}
	for _, k := range keys {
		t, ok := tmplByKey[k]
		if !ok {
			return nil, ClassTemplateAbsent, nil
		}
		if t.Type != "plan" {
			logLine("market mint: refusing snapshot — template row for rung %q is not type='plan'", k)
			return nil, ClassDerivationDrift, nil
		}
		if t.Lifecycle != "active" {
			logLine("market mint: refusing snapshot — template row for rung %q is not lifecycle='active'", k)
			return nil, ClassDerivationDrift, nil
		}
	}
	paid := make([]authoredChangeRow, 0, len(rows))
	freeRows := 0
	for _, r := range rows {
		if r.RungKey == "free" {
			freeRows++
			continue
		}
		if r.UnitAmountMinor == nil || r.Currency == nil || r.Interval == nil {
			continue
		}
		paid = append(paid, r)
	}
	// Multi-tuple detection among paid rows: two (or more) authored
	// rows sharing (rung, currency, interval) is the controversial
	// case — never assert either, refuse and log.
	type cadenceKey struct{ rung, currency, interval string }
	seenCadence := map[cadenceKey]bool{}
	for _, r := range paid {
		// Byte-exact closed set: the authored currency must BE "USD"
		// (the C-1 seam's pin, cataloginfo.CurrencyUSD). Anything else —
		// lowercase, mixed case, padded, any other ISO 4217 code —
		// refuses as derivation_drift; never silently down-cased.
		currency := *r.Currency
		interval := strings.ToLower(strings.TrimSpace(*r.Interval))
		if currency != cataloginfo.CurrencyUSD {
			logLine("market mint: refusing snapshot — authored row carries an inadmissible currency on rung %q", r.RungKey)
			return nil, ClassDerivationDrift, nil
		}
		if interval != "month" && interval != "year" {
			logLine("market mint: refusing snapshot — authored row carries an inadmissible interval on rung %q", r.RungKey)
			return nil, ClassDerivationDrift, nil
		}
		if *r.UnitAmountMinor < 0 {
			logLine("market mint: refusing snapshot — authored row carries a negative amount on rung %q", r.RungKey)
			return nil, ClassDerivationDrift, nil
		}
		ck := cadenceKey{rung: r.RungKey, currency: currency, interval: interval}
		if seenCadence[ck] {
			logLine("market mint: refusing snapshot — multi-tuple for rung %q (interval %q, currency %q)", r.RungKey, interval, currency)
			return nil, ClassDerivationDrift, nil
		}
		seenCadence[ck] = true
	}
	tuples := make([]artefactTuple, 0, len(paid)*2+2)
	{
		seenProduct := map[string]struct{}{}
		for _, r := range paid {
			rung := strings.ToLower(strings.TrimSpace(r.RungKey))
			persona := tmplByKey[r.RungKey].Persona
			if _, ok := seenProduct[rung]; !ok {
				seenProduct[rung] = struct{}{}
				tuples = append(tuples, artefactTuple{Kind: artefactKindProduct, ItemToken: rung, RungKey: rung, Persona: persona})
			}
			// Wire currency stays byte-exact (`USD`); the tokenized form
			// in ItemToken is lowercase by derivation rule (tokens stay lowercase).
			currency := *r.Currency
			interval := strings.ToLower(strings.TrimSpace(*r.Interval))
			tuples = append(tuples, artefactTuple{
				Kind:            artefactKindPrice,
				ItemToken:       rung + "." + interval + "." + strings.ToLower(currency),
				RungKey:         rung,
				Persona:         persona,
				UnitAmountMinor: *r.UnitAmountMinor,
				Currency:        currency,
				Interval:        interval,
			})
		}
	}
	if freeRows > 0 {
		free := tmplByKey["free"]
		switch free.Persona {
		case "consumer", "universal":
			// Consumer-family swimlane (user ruling 2026-11-17): the
			// seeded free row is persona='universal'; both personas map
			// to the same $0 zero-price free artefact (one Product +
			// one recurring Price with unit_amount = 0).
			tuples = append(tuples,
				artefactTuple{Kind: artefactKindProduct, ItemToken: "free", RungKey: "free", Persona: "consumer"},
				artefactTuple{
					Kind:            artefactKindPrice,
					ItemToken:       "free.month.usd",
					RungKey:         "free",
					Persona:         "consumer",
					UnitAmountMinor: 0,
					Currency:        cataloginfo.CurrencyUSD,
					Interval:        "month",
				})
		case "guardian":
			return nil, ClassFreeGuardian, nil
		case "org":
			return nil, ClassFreeOrg, nil
		default:
			logLine("market mint: refusing snapshot — free rung present with inadmissible persona %q", free.Persona)
			return nil, ClassDerivationDrift, nil
		}
	}
	sort.SliceStable(tuples, func(i, j int) bool {
		a, b := tuples[i], tuples[j]
		if a.RungKey != b.RungKey {
			return a.RungKey < b.RungKey
		}
		if a.Kind != b.Kind {
			return a.Kind == artefactKindProduct
		}
		if a.Interval != b.Interval {
			return a.Interval < b.Interval
		}
		return a.Currency < b.Currency
	})
	return tuples, "", nil
}
func logLine(format string, args ...any) {
	slog.Info("market_mint: " + fmt.Sprintf(format, args...))
}

// createdRef is one artefact a refusal must name for the operator
// disposal path — the opaque provider ref and its kind, never a value.
type createdRef struct {
	Kind string
	Ref  string
}

// Deps is the dependency set for one message. Market MUST be supplied
// by the wiring seam (it builds the per-call-unwrap port for the bound
// tenant). OpenStore MUST return a store; a nil store fails closed.
type Deps struct {
	Public    PublicReader
	OpenStore func(ctx context.Context, binding TenantBinding) (MintStore, func(), error)
	Refusals  RefusalSink                   // nil → slogRefusalSink{}
	Alert     func(format string, a ...any) // nil → slog.Error line
	Market    func(ctx context.Context, binding TenantBinding) (ArtefactPort, error)
}

func (d Deps) refusals() RefusalSink {
	if d.Refusals != nil {
		return d.Refusals
	}
	return slogRefusalSink{}
}

func (d Deps) alert(format string, a ...any) {
	if d.Alert != nil {
		d.Alert(format, a...)
		return
	}
	slog.Error("market_mint_operator_alert: " + fmt.Sprintf(format, a...))
}

// ArtefactPort is the create seam the consumer drives (Product first,
// Price second). *payments.MarketCataloguePort satisfies it; tests
// inject scripted fakes. Implementations unwrap per call at the call
// site — the consumer never touches key material.
type ArtefactPort interface {
	CreateProduct(ctx context.Context, req payments.MarketProductRequest) (payments.MarketArtefactRef, error)
	CreatePrice(ctx context.Context, req payments.MarketPriceRequest) (payments.MarketArtefactRef, error)
}

// writeRefusalRecords records the refusal in both carrier lanes: the
// mask-only RefusalSink tuples (one snapshot-scope tuple, plus one per
// created artefact) and the D13(b) unminted marker — a NEW price_changes
// row, never an UPDATE of any existing row.
func writeRefusalRecords(ctx context.Context, store MintStore, deps Deps, tenantID string, snapshot uuid.UUID, class string, createdRefs []createdRef) error {
	sink := deps.refusals()
	_ = sink.RecordRefusal(ctx, RefusalTuple{
		TenantID:      tenantID,
		Kind:          "snapshot",
		Artefact:      "",
		PolicyVersion: PolicyVersion,
		Verdict:       class,
		Scope:         scopeTenantMarket,
	})
	for _, cr := range createdRefs {
		_ = sink.RecordRefusal(ctx, RefusalTuple{
			TenantID:      tenantID,
			Kind:          cr.Kind,
			Artefact:      cr.Ref,
			PolicyVersion: PolicyVersion,
			Verdict:       class,
			Scope:         scopeTenantMarket,
		})
	}
	if store == nil {
		// Pre-open failure: no tenant handle — the refusal tuples and
		// the operator alert still carry the event.
		return nil
	}
	return store.InsertUnmintedMarker(ctx, snapshot)
}

// deliverRefusal settles a deterministic refusal: records mask-only
// tuples, writes the D13(b) marker, alerts the operator, acks.
func deliverRefusal(ctx context.Context, store MintStore, deps Deps, msg Message, tenantID string, snapshot uuid.UUID, class string, createdRefs []createdRef) error {
	markerErr := writeRefusalRecords(ctx, store, deps, tenantID, snapshot, class, createdRefs)
	deps.alert("market mint refused (%s) for snapshot %s — unminted marker recorded (marker_err=%v)", class, snapshot, markerErr != nil)
	if markerErr != nil {
		slog.Error("market_mint_marker_write_failed", "snapshot", snapshot, "class", class)
	}
	return msg.Ack()
}

// deliverExhaustion settles delivery-budget exhaustion: D13(b) marker,
// operator alert, terminal dead-letter (Term) — never ack, never nak.
func deliverExhaustion(ctx context.Context, store MintStore, deps Deps, msg Message, tenantID string, snapshot uuid.UUID) error {
	var markerErr error
	if store == nil {
		slog.Error("market_mint: delivery budget exhausted without a tenant store — D13(b) marker cannot be written in-band; operator disposal owed", "snapshot", snapshot)
	} else {
		markerErr = writeRefusalRecords(ctx, store, deps, tenantID, snapshot, mintRefusedVerdict, nil)
	}
	deps.alert("market mint delivery budget exhausted for snapshot %s — unminted marker recorded (marker_err=%v); operator disposal owed", snapshot, markerErr != nil)
	return msg.Term()
}

// noverdict handles the NO-VERDICT path: delivery budget bounded by
// MaxDeliver; below the ceiling the consumer nak-with-delay only; at
// the ceiling the message is dead-lettered (Term) with the D13(b)
// marker and an operator alert.
func noverdict(ctx context.Context, store MintStore, deps Deps, msg Message, tenantID string, snapshot uuid.UUID) error {
	delivered := uint64(1)
	if md, err := msg.Metadata(); err == nil && md != nil && md.NumDelivered > 0 {
		delivered = md.NumDelivered
	}
	if delivered >= MaxDeliver {
		return deliverExhaustion(ctx, store, deps, msg, tenantID, snapshot)
	}
	delay := redeliveryDelay(delivered)
	slog.Info("market_mint: artefact attempts unresolved (no-verdict); nak-with-delay",
		"delivered", delivered, "delay", delay)
	return msg.NakWithDelay(delay)
}

// isDeterministicArtefactError reports whether the error is a
// verdict-refused-class outcome: a deterministic Stripe 4xx
// (ArtefactErrorDeny) or a deterministic unwrap refusal
// (ErrMarketUnwrapRefused). Everything else is no-verdict.
func isDeterministicArtefactError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, payments.ErrMarketUnwrapRefused) {
		return true
	}
	var aerr *payments.ArtefactCreateError
	if errors.As(err, &aerr) {
		return aerr.Class == payments.ArtefactErrorDeny
	}
	return false
}

// artefactFailClass picks the refusal class for a deterministic
// failure: unwrap refusals land unwrap_refused; everything else lands
// artefact_create_failed.
func artefactFailClass(err error, fallback, unwrapClass string) string {
	if errors.Is(err, payments.ErrMarketUnwrapRefused) {
		return unwrapClass
	}
	return fallback
}

// HandleMint runs one message through the mint and settles it
// explicitly. Every terminal outcome is settled inside; the returned
// error is reserved for infrastructure misuse (nil message) and for
// settle failures the caller must log.
func HandleMint(ctx context.Context, deps Deps, msg Message) error {
	if msg == nil {
		return errors.New("mint: message is nil")
	}
	// 1) subject parse — the tenancy router; never a caller string.
	slug, ok := parseMintSubject(msg.Subject())
	if !ok {
		slog.Error("market_mint: refused message — subject outside the pinned grammar", "subject", msg.Subject())
		return msg.Ack() // deterministic; never redelivered
	}
	// 2) tenant binding by SUBJECT slug — pg-pinned lookup (admits the
	// canonical in-walk statuses; see mintLiveTenantStatuses).
	binding, err := deps.Public.LookupTenantBySlug(ctx, slug)
	if err != nil {
		slog.Error("market_mint: tenant lookup failed (transient)", "err", err)
		return msg.NakWithDelay(RedeliveryDelayInitial) // pg blip; budget bounds redelivery
	}
	if binding == nil {
		slog.Error("market_mint: refused message — subject names no live tenant", "slug", slug)
		return msg.Ack()
	}
	// 3) strict payload decode — snapshot identity only.
	snapshot, err := strictDecodeMintPayload(msg.Data())
	if err != nil {
		slog.Error("market_mint: refused message — payload rejected", "slug", slug)
		return msg.Ack()
	}
	// 4) tenant store — schema-pinned; the schema is the boundary.
	var store MintStore
	cleanup := func() {}
	if deps.OpenStore != nil {
		var storeErr error
		store, cleanup, storeErr = deps.OpenStore(ctx, *binding)
		if storeErr != nil {
			slog.Error("market_mint: tenant store open failed (transient)", "schema", binding.SchemaName, "err", storeErr)
			return noverdict(ctx, nil, deps, msg, binding.TenantID, snapshot)
		}
	}
	defer cleanup()
	// 5) outbox binding — the payload's bound tenancy IS the outbox.
	outbox, err := deps.Public.LookupMintOutbox(ctx, snapshot)
	if err != nil {
		slog.Error("market_mint: outbox lookup failed (transient)", "snapshot", snapshot, "err", err)
		return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
	}
	if outbox == nil {
		slog.Error("market_mint: refused message — no outbox row carries this snapshot", "snapshot", snapshot)
		return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, ClassSnapshotMismatch, nil)
	}
	outboxSlug, ok := parseMintSubject(outbox.Subject)
	if !ok || outboxSlug != slug {
		slog.Error("market_mint: refused message — snapshot is bound to a different tenancy", "snapshot", snapshot, "slug", slug)
		return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, ClassSnapshotMismatch, nil)
	}
	// 6) re-derive the artefact rowset from pg — never from the payload.
	tuples, refuseClass, err := deriveArtefactRowset(ctx, store, snapshot)
	if err != nil {
		slog.Error("market_mint: rowset derivation failed (transient)", "snapshot", snapshot, "err", err)
		return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
	}
	if refuseClass != "" {
		return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, refuseClass, nil)
	}
	if len(tuples) == 0 {
		// No authored rows for this snapshot: nothing to mint — a
		// legitimate empty outcome (e.g. chargeability-only snapshots).
		slog.Info("market_mint: snapshot carries no artefact tuples (empty derivation)", "snapshot", snapshot)
		return msg.Ack()
	}
	// 7) pre-insert every tuple's dedup key BEFORE any Stripe call.
	states, err := store.PreInsertDedup(ctx, snapshot, tuples)
	if err != nil {
		if errors.Is(err, errDedupMismatch) {
			logLine("market mint: refusing snapshot — dedup digest mismatch on a pre-inserted key (snapshot %s)", snapshot)
			return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, ClassDedupMismatch, nil)
		}
		slog.Error("market_mint: dedup pre-insert failed (transient)", "snapshot", snapshot, "err", err)
		return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
	}
	allNoop := true
	for _, s := range states {
		if s != tupleStateNoop {
			allNoop = false
			break
		}
	}
	if allNoop {
		slog.Info("market_mint: snapshot already minted — no-op ack", "snapshot", snapshot)
		return msg.Ack()
	}
	// 8) mint — Product first, Price second per rung; deterministic
	// order; abort-and-pin-refusal on the first deterministic failure.
	if deps.Market == nil {
		slog.Error("market_mint: market port builder absent (wiring defect)", "snapshot", snapshot)
		return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, ClassArtefactCreateFailed, nil)
	}
	port, err := deps.Market(ctx, *binding)
	if err != nil {
		slog.Error("market_mint: market port build failed (transient)", "snapshot", snapshot, "err", err)
		return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
	}
	newPriceNeedsProduct := map[string]bool{}
	for i, t := range tuples {
		if t.Kind == artefactKindPrice && states[i] == tupleStateNew {
			newPriceNeedsProduct[t.RungKey] = true
		}
	}
	created := make([]createdRef, 0, len(tuples))
	productRefByRung := map[string]string{}
	for i := range tuples {
		t := &tuples[i]
		switch t.Kind {
		case artefactKindProduct:
			if states[i] == tupleStateNoop && !newPriceNeedsProduct[t.RungKey] {
				continue // already minted; nothing to fetch
			}
			// Converge path (product already pre-inserted, digest
			// matched): the product exists but this invocation needs its
			// id for a real Price — Stripe idempotent replay returns the
			// original object; no duplicate artefact is created.
			ref, callErr := port.CreateProduct(ctx, payments.MarketProductRequest{
				Name:           t.ItemToken,
				IdempotencyKey: idempotencyKeyFor(*t, snapshot),
			})
			if callErr != nil {
				if isDeterministicArtefactError(callErr) {
					return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, artefactFailClass(callErr, ClassArtefactCreateFailed, ClassUnwrapRefused), created)
				}
				return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
			}
			productRefByRung[t.RungKey] = ref.Ref
			if states[i] == tupleStateNew {
				created = append(created, createdRef{Kind: artefactKindProduct, Ref: ref.Ref})
			}
		case artefactKindPrice:
			if states[i] == tupleStateNoop {
				continue
			}
			productRef := productRefByRung[t.RungKey]
			if productRef == "" {
				// A real price tuple lost its product — unreachable by
				// construction (the converge path replays the product);
				// fail closed.
				slog.Error("market_mint: price tuple has no product ref (derivation defect)", "snapshot", snapshot)
				return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, ClassDerivationDrift, created)
			}
			ref, callErr := port.CreatePrice(ctx, payments.MarketPriceRequest{
				ProductRef:      productRef,
				UnitAmountMinor: t.UnitAmountMinor,
				Currency:        t.Currency,
				Interval:        t.Interval,
				IdempotencyKey:  idempotencyKeyFor(*t, snapshot),
				Metadata: map[string]string{
					"rung_key":    t.RungKey,
					"snapshot_id": snapshot.String(),
				},
			})
			if callErr != nil {
				if isDeterministicArtefactError(callErr) {
					return deliverRefusal(ctx, store, deps, msg, binding.TenantID, snapshot, artefactFailClass(callErr, ClassArtefactCreateFailed, ClassUnwrapRefused), created)
				}
				return noverdict(ctx, store, deps, msg, binding.TenantID, snapshot)
			}
			created = append(created, createdRef{Kind: artefactKindPrice, Ref: ref.Ref})
		}
	}
	slog.Info("market_mint: snapshot minted", "snapshot", snapshot, "artifacts", len(created))
	return msg.Ack()
}

// idempotencyKeyFor binds the tuple to the pinned key grammar.
func idempotencyKeyFor(t artefactTuple, snapshot uuid.UUID) string {
	return idempotencyKey(snapshot, t.Kind, t.ItemToken)
}

// NewSQLPublicReader builds the production reader over a platform
// handle (public schema search_path; caller owns the handle).
func NewSQLPublicReader(db *bun.DB) PublicReader { return sqlPublicReader{db: db} }

// sqlPublicReader is the raw-SQL production PublicReader over the
// platform database (read-only): the tenant registry lookup by subject
// slug, and the outbox binding by snapshot_uuid. It never opens custody.
type sqlPublicReader struct {
	db *bun.DB
}

var _ PublicReader = sqlPublicReader{}

// mintLiveTenantStatuses is the canonical in-walk status set admitted by
// the subject-slug lookup. It is built from the tenantstatus leaf package
// and mirrors the journey assertion set at
// internal/server/journey_grpc.go:450 (which also carries
// provisioning_failed) — retry-affordance rows must be mintable. Reaching
// the mint is a routing / liveness decision (the subject is introspected
// from NATS and authority is the public.mint_outbox binding), NOT an
// admission / no-oracle door, so admitting in-walk tenants is safe.
// Terminal statuses (suspended, deleted, abandoned) are deliberately
// absent and continue to resolve to nil. No caller supplies this set.
var mintLiveTenantStatuses = []string{
	string(tenantstatus.StatusActive),
	string(tenantstatus.StatusWizardInProgress),
	string(tenantstatus.StatusProvisioning),
	string(tenantstatus.StatusPending),
	string(tenantstatus.StatusPendingAccept),
	string(tenantstatus.StatusProvisioningFailed),
	string(tenantstatus.StatusWaitForPayment),
	string(tenantstatus.StatusPastDue),
	string(tenantstatus.StatusPaymentFailed),
}

// tenantBySlugSQL binds the in-walk vocabulary as a parameter (bun.List
// expands the second placeholder into a comma-separated quoted list);
// no status literal appears in the SQL text. bun.List is used rather than
// the deprecated bun.In (SA1019). deleted_at IS NULL is retained
// byte-for-byte.
const tenantBySlugSQL = `SELECT id::text AS id, slug, schema_name
		   FROM public.tenants
		  WHERE slug = ? AND status IN (?) AND deleted_at IS NULL`

// tenantBySlugArgs pins the argument order the predicate depends on.
func tenantBySlugArgs(slug string) []any {
	return []any{slug, bun.List(mintLiveTenantStatuses)}
}

func (r sqlPublicReader) LookupTenantBySlug(ctx context.Context, slug string) (*TenantBinding, error) {
	if err := models.ValidateTenantID(slug); err != nil {
		return nil, fmt.Errorf("mint: slug %q refused (shape)", slug)
	}
	var row struct {
		ID         string `bun:"id"`
		Slug       string `bun:"slug"`
		SchemaName string `bun:"schema_name"`
	}
	err := r.db.NewRaw(tenantBySlugSQL, tenantBySlugArgs(slug)...).
		Scan(ctx, &row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if err := validateTenantSchemaName(row.SchemaName); err != nil {
		return nil, err
	}
	return &TenantBinding{TenantID: row.ID, Slug: row.Slug, SchemaName: row.SchemaName}, nil
}

func (r sqlPublicReader) LookupMintOutbox(ctx context.Context, snapshotUUID uuid.UUID) (*OutboxBinding, error) {
	var row struct {
		Subject      string    `bun:"subject"`
		SnapshotUUID uuid.UUID `bun:"snapshot_uuid"`
	}
	err := r.db.NewRaw(
		`SELECT subject, snapshot_uuid FROM public.mint_outbox WHERE snapshot_uuid = ?`, snapshotUUID).
		Scan(ctx, &row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &OutboxBinding{Subject: row.Subject, SnapshotUUID: row.SnapshotUUID}, nil
}

// ConsumerConfig returns the durable consumer configuration — the
// providersync/audit-relay precedent with the redelivery posture this
// lane pins: explicit ack, MaxDeliver 3, AckWait 30s (≫ the adapter's
// 1s MaxInterval and Stripe rate windows), DeliverAllPolicy. The
// redelivery DELAY carries on the nak (RedeliveryDelayInitial..Max),
// bounds pinned at build — never at runtime.
func ConsumerConfig() *nats.ConsumerConfig {
	return &nats.ConsumerConfig{
		Durable:       ConsumerName,
		Description:   "market catalogue mint consumer (TKT-316n)",
		AckPolicy:     nats.AckExplicitPolicy,
		MaxDeliver:    MaxDeliver,
		AckWait:       ackWait,
		DeliverPolicy: nats.DeliverAllPolicy,
		ReplayPolicy:  nats.ReplayInstantPolicy,
	}
}

// StreamConfig mirrors providersync's shape for observability parity;
// it is never applied here (the Stage-C lane owns the stream).
func StreamConfig() *nats.StreamConfig {
	return &nats.StreamConfig{
		Name:       StreamName,
		Subjects:   StreamSubjects,
		Storage:    nats.FileStorage,
		Retention:  nats.LimitsPolicy,
		MaxAge:     7 * 24 * time.Hour,
		MaxBytes:   5 * 1024 * 1024 * 1024,
		MaxMsgSize: 8 * 1024 * 1024,
		Discard:    nats.DiscardOld,
		Duplicates: 2 * time.Minute,
		Replicas:   1,
	}
}

// consumerJS is the minimal JetStream surface RunConsumer needs. It
// deliberately carries NO AddStream — this lane never creates or
// refreshes a stream; the Stage-C relay/outbox lane owns that.
type consumerJS interface {
	AddConsumer(stream string, cfg *nats.ConsumerConfig, opts ...nats.JSOpt) (*nats.ConsumerInfo, error)
	UpdateConsumer(stream string, cfg *nats.ConsumerConfig, opts ...nats.JSOpt) (*nats.ConsumerInfo, error)
	PullSubscribe(subj, durable string, opts ...nats.SubOpt) (*nats.Subscription, error)
}

type pullSubscription interface {
	Fetch(batch int, opts ...nats.PullOpt) ([]*nats.Msg, error)
	Drain() error
}

func runPullLoop(ctx context.Context, sub pullSubscription, handle func(*nats.Msg)) error {
	for {
		select {
		case <-ctx.Done():
			if err := sub.Drain(); err != nil {
				slog.Info("market_mint consumer drain", "err", err)
			}
			return nil
		default:
		}
		msgs, err := sub.Fetch(1, nats.MaxWait(1*time.Second))
		if err != nil {
			if errors.Is(err, nats.ErrTimeout) {
				continue
			}
			return fmt.Errorf("mint: fetch %q: %w", ConsumerName, err)
		}
		for _, m := range msgs {
			handle(m)
		}
	}
}

// RunConsumer ensures the durable consumer on the existing MARKETPLACE
// stream (created by the Stage-C lane — never here), binds it as a
// pull subscription, and fetches each message into HandleMint. newDeps
// builds the per-message dependency set from the subject's slug
// (best-effort pre-parse; HandleMint does the pinned parse strictly).
func RunConsumer(ctx context.Context, js consumerJS, newDeps func(ctx context.Context, slug string) (Deps, func(), error)) error {
	if js == nil {
		return errors.New("mint: jetstream context is nil")
	}
	if newDeps == nil {
		return errors.New("mint: deps builder is nil")
	}
	cfg := ConsumerConfig()
	if _, err := js.AddConsumer(StreamName, cfg); err != nil {
		if _, updateErr := js.UpdateConsumer(StreamName, cfg); updateErr != nil {
			return fmt.Errorf("mint: ensure consumer %q: %w", ConsumerName, updateErr)
		}
	}
	sub, err := js.PullSubscribe(StreamSubjects[0], ConsumerName, nats.BindStream(StreamName))
	if err != nil {
		return fmt.Errorf("mint: subscribe %q: %w", ConsumerName, err)
	}
	return runPullLoop(ctx, sub, func(m *nats.Msg) {
		slug, _ := parseMintSubject(m.Subject)
		deps, cleanup, depsErr := newDeps(ctx, slug)
		if depsErr != nil {
			slog.Error("market_mint deps build failed", "slug", slug, "err", depsErr)
			_ = m.NakWithDelay(RedeliveryDelayInitial)
			return
		}
		_ = HandleMint(ctx, deps, natsMessage{m: m})
		cleanup()
	})
}
