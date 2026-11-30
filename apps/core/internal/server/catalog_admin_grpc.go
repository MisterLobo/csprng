package server

// TKT-316n Stage C-2a — CatalogAdminService on core :50051 (mesh-internal
// only; ADR-005 trust boundary, never on the external HTTP probe port).
//
// This is the WIRE half of the authoring Save (ADR-041f D4): the ops edge
// has resolved the caller and calls this RPC server-side; core resolves
// the tenant binding from the request slug itself — never from a
// client-presented tenant_id (there is NO tenant_id field on this wire,
// by decision) — and commits the authored override batch through
// internal/catalog.CommitOverrides (Stage C-1b, landed). This file
// re-implements none of the pipeline: floor check, shape check,
// transaction, outbox insert, rollback — all of that lives in
// internal/catalog behind CommitOverrides and is consumed as-is.
//
// Auth (no new auth — the established tenant-admin pattern extended):
// the ONLY credential this RPC admits is the ops-minted session-bound
// tenant-admin assertion on the `x-tenant-assertion` metadata key, the
// exact carrier the journey tenant-admin RPCs ride (ADR-041 D3; the
// ops edge mints it only for session-bound tenant-origin forwards).
// There is deliberately NO bootstrap-bearer fallback: the Save is a
// tenant-origin call, and an operator bearer is never an authoring
// credential. Present-but-invalid is UNAUTHENTICATED with the shared
// constant envelope (tenantAssertionUnauthenticatedEnvelope); missing is
// the same envelope (no oracle). Authorization is the shared gate
// (tenantAssertionGate — the journey gate, factored once): tid
// byte-compare against the directory row, slug ordinal compare, and the
// channel-scoped b2.org_admin membership read — denial is the single
// tenantAssertionDeniedEnvelope, store failures are Unavailable.
//
// Tenancy (the binding, pinned): the handler resolves slug → tenant
// binding through authz.ResolveTenantChannel over the tenant directory
// the composition root wires (BunTenantDirectory in production) — the
// SAME resolution the assertion gate performs, so the binding and the
// authorization see ONE row read with the schema cross-check pinned at
// the resolver (row.SchemaName must equal the naming rule for the slug,
// TKT-141 F3). The per-call tenant handle is opened with
// models.NewSchemaScopedDB(dsn, ch.Schema) — the pipeline never
// re-scopes; it pins nothing beyond what this caller bound, and the
// outbox INSERT travels the schema-qualified public.mint_outbox name.
//
// Refusal mapping (1:1, closed set, never raw SQL text):
//   - floor_escalation         ← per-item preset floor miss (FailureMarker "rung_key=<rung>")
//   - shape_check              ← snapshot not v4 / item shape miss / empty batch
//   - subject_rejected         ← slug outside the M-Namespace grammar / platform / ValidateTenantID
//   - override_insert_failed   ← transaction aborted on the override rows (rolled back)
//   - outbox_insert_failed     ← transaction aborted on the outbox row (rolled back)
//   - snapshot_mismatch        ← UNIQUE(snapshot_uuid) refused the re-commit (rolled back)
// failed_rung carries the failing rung key on per-item refusals, empty
// otherwise. gRPC status errors are reserved for the transport/authn/authz
// plane (Unauthenticated / PermissionDenied / Unavailable / InvalidArgument);
// domain verdicts are in-band (accepted=false + refusal_class), like every
// other refusal on this lane.
//
// idempotency_key (bytes): pass-through, never read, never logged, never
// interpreted. It is opaque header MATERIAL for the downstream hop when a
// caller attaches one (binary metadata travels as a raw -bin value, never
// folded through a string); the Save's own dedup backstop is the snapshot's
// UNIQUE(snapshot_uuid), and nothing at this layer consumes the key.

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	openbaoapi "github.com/openbao/openbao/api/v2"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/catalog"
	catalogadminv1 "github.com/csprng/core/internal/grpc/pb/csprng/catalog_admin/v1"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
)

// maxCatalogAdminSlug mirrors internal/catalog's maxMintSlug (byte-pinned
// copy; the pipeline re-enforces the same rule before any write).
const maxCatalogAdminSlug = 63

// catalogAdminSlugPattern mirrors internal/catalog.subjectSlugPattern —
// the M-Namespace grammar, byte-identical to the mint consumer's
// mintSubjectPattern slug half: lowercase DNS-class, no leading/trailing
// hyphen. Pinned copy (unexported at the source); the pipeline refuses
// the same shapes before any write, so drift here fails safe.
var catalogAdminSlugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// validCatalogAdminSlug reports whether slug is inside the M-Namespace
// grammar and not the reserved `platform` subject, and passes the house
// tenant-id rule. Mirrors the pipeline's subject checks exactly.
func validCatalogAdminSlug(slug string) bool {
	if slug == "" || len(slug) > maxCatalogAdminSlug || !catalogAdminSlugPattern.MatchString(slug) {
		return false
	}
	if slug == "platform" {
		return false
	}
	return models.ValidateTenantID(slug) == nil
}

// CatalogAdminGRPCServer implements csprng.catalog_admin.v1.CatalogAdminService.
type CatalogAdminGRPCServer struct {
	catalogadminv1.UnimplementedCatalogAdminServiceServer

	// DSN is the platform database URL (cfg.DatabaseURL). Required in
	// production: the per-call tenant handle is opened through it. Empty
	// fails closed (Unavailable) on every call.
	DSN string

	// AssertionDirectory / AssertionIndexer / AssertionAnchors /
	// AssertionRoles are the tenant-admin assertion gate's seams —
	// the SAME four the journey server carries (the composed wiring in
	// RunWithDeps passes the same instances). Nil fails closed
	// (Unavailable) at the gate.
	AssertionDirectory authz.TenantDirectory
	AssertionIndexer   authz.BlindIndexer
	AssertionAnchors   authz.BlindIndexUserResolver
	AssertionRoles     authz.TenantRolesByUserIDStore

	// commit is the override-commit seam; nil selects the production
	// path, catalog.CommitOverrides. Tests inject a stub for the
	// refusal-mapping pins.
	commit func(ctx context.Context, db *bun.DB, batch catalog.OverrideBatch) (catalog.Outcome, error)

	// openTenantDB opens the per-call tenant-scoped handle; nil selects
	// models.NewSchemaScopedDB over s.DSN. Tests on the venue inject
	// nothing (the real opener is correct); hermetic tests inject a
	// stub or never reach this line.
	openTenantDB func(ctx context.Context, schema string) (*bun.DB, error)

	// marketKeysRead reads Transit's keys-metadata path and returns
	// version name -> public-key PEM. nil selects the production path
	// (env-built Transit client, read-only, one path). Hermetic tests
	// inject a fake; the handler never reaches Transit encrypt/decrypt.
	marketKeysRead func(ctx context.Context, keysPath string) (map[string]string, error)

	// storeMarketWrap upserts the opaque cell and returns the stored
	// (RETURNING) row. nil selects the production SQL path over the
	// tenant-scoped handle. Hermetic tests inject a fake; the injected
	// seam is called with a nil *bun.DB (no connection is ever opened).
	storeMarketWrap func(ctx context.Context, db *bun.DB, cell marketWrappedAPIKeyCell) (marketWrappedAPIKeyCell, error)
}

func (s *CatalogAdminGRPCServer) assertionDeps() tenantAssertionDeps {
	return tenantAssertionDeps{
		Directory: s.AssertionDirectory,
		Indexer:   s.AssertionIndexer,
		Anchors:   s.AssertionAnchors,
		Roles:     s.AssertionRoles,
	}
}

// SaveOverrides commits one authored override batch. Every path fails
// closed; domain verdicts are in-band, transport/authz failures are
// gRPC status errors. See the file doc for the mapping.
func (s *CatalogAdminGRPCServer) SaveOverrides(ctx context.Context, req *catalogadminv1.SaveOverridesRequest) (*catalogadminv1.SaveOverridesResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	// (1) Authenticate FIRST — before any request field is read. The
	// tenant-admin assertion is the only credential this RPC admits;
	// present-but-invalid and absent both yield the one envelope (no
	// oracle, no bootstrap fallback).
	raw := journeyAssertionFromMetadata(ctx)
	if raw == "" {
		return nil, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
	}
	sess, err := authz.ValidateTenantSession(raw)
	if err != nil {
		if errors.Is(err, authz.ErrTenantSessionUnavailable) {
			authLogWarn("catalog admin grpc: tenant assertion verifier unavailable")
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		authLogWarn("catalog admin grpc: tenant assertion denied")
		return nil, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
	}
	// (2) A nil request after authentication is a client fault, generic
	// and value-free.
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	slug := strings.TrimSpace(req.GetTenantSlug())

	// (3) In-band subject validation (shape is public knowledge — the
	// grammar is documented on the wire). Refuses BEFORE any directory
	// read or write; the pipeline re-enforces the same rule.
	// Snapshot canonicalization happens in the same pass.
	snapshotStr := strings.TrimSpace(req.GetSnapshotId())
	snapshot, snapErr := uuid.Parse(snapshotStr)
	parsed := snapErr == nil
	snapshotOK := parsed && snapshot != uuid.Nil && snapshot.Version() == 4
	switch {
	case !validCatalogAdminSlug(slug):
		return catalogAdminRefusal(catalog.RefusalSubjectRejected, "", canonicalSnapshot(parsed, snapshot)), nil
	case !snapshotOK:
		return catalogAdminRefusal(catalog.RefusalShapeCheck, "", canonicalSnapshot(parsed, snapshot)), nil
	}

	// (4) Authorization: the shared tenant-admin gate (tid byte-compare +
	// slug ordinal compare + b2.org_admin membership). Denial is the one
	// envelope; store failures are Unavailable. The gate resolves the
	// tenant binding in the SAME read it authorizes — the returned
	// channel is the row the caller is bound to, never a second,
	// independent lookup.
	ch, err := tenantAssertionGate(ctx, s.assertionDeps(), sess, slug)
	if err != nil {
		return nil, err
	}

	// (5) Build the batch. Snapshot identity and items pass through
	// verbatim; the pipeline owns every closed-set check.
	items := req.GetItems()
	batch := catalog.OverrideBatch{
		TenantSlug:   slug,
		SnapshotUUID: snapshot,
		Items:        make([]catalog.OverrideItem, 0, len(items)),
	}
	for _, it := range items {
		batch.Items = append(batch.Items, catalog.OverrideItem{
			RungKey:         it.GetRungKey(),
			UnitAmountMinor: it.GetUnitAmountMinor(),
			Currency:        it.GetCurrency(),
			Interval:        it.GetInterval(),
		})
	}

	// (6) Open the tenant-scoped handle (per-call; the caller binds, the
	// pipeline never re-scopes). Close on return.
	open := s.openTenantDB
	if open == nil {
		if s.DSN == "" {
			authLogWarn("catalog admin grpc: DSN not configured — failing closed")
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		dsn := s.DSN
		open = func(ctx context.Context, schema string) (*bun.DB, error) {
			return models.NewSchemaScopedDB(dsn, schema)
		}
	}
	db, err := open(ctx, ch.Schema)
	if err != nil {
		authLogWarn("catalog admin grpc: tenant handle open failed", zap.String("schema", ch.Schema))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	defer func() { _ = db.Close() }()

	// (7) Commit through the landed pipeline seam — nothing re-implemented.
	commit := s.commit
	if commit == nil {
		commit = catalog.CommitOverrides
	}
	outcome, commitErr := commit(ctx, db, batch)
	if commitErr != nil {
		// The sentinels carry no SQL driver text; the outcome already
		// carries the class. Log class-only, respond class-only.
		slog.Error("catalog_admin_commit_failed",
			"refusal_class", outcome.RefusalClass,
			"snapshot_id", snapshot.String())
	}
	return outcomeToResponse(outcome, snapshot), nil
}

// catalogAdminRefusal shapes the in-band refusal for checks that run
// before the pipeline is reachable.
func catalogAdminRefusal(class, failedRung, snapshotID string) *catalogadminv1.SaveOverridesResponse {
	return &catalogadminv1.SaveOverridesResponse{
		Accepted:      false,
		SnapshotId:    snapshotID,
		RefusalClass:  class,
		FailedRung:    failedRung,
		PolicyVersion: catalog.PolicyVersion,
	}
}

// canonicalSnapshot returns the canonical string form when the snapshot
// parsed, else "". Parse-success (not v4-ness) decides the echo.
func canonicalSnapshot(parsed bool, snapshot uuid.UUID) string {
	if !parsed || snapshot == uuid.Nil {
		return ""
	}
	return snapshot.String()
}

// outcomeToResponse maps the pipeline's Outcome 1:1 onto the wire.
// FailureMarker ("rung_key=<rung>") de-masks to the bare rung key for
// failed_rung; every other class leaves failed_rung empty.
func outcomeToResponse(outcome catalog.Outcome, snapshot uuid.UUID) *catalogadminv1.SaveOverridesResponse {
	snapshotID := snapshot.String()
	failedRung := strings.TrimPrefix(outcome.FailureMarker, "rung_key=")
	if failedRung == outcome.FailureMarker {
		// The marker did not carry the pinned prefix — do not echo an
		// open-ended string; fail empty rather than leak.
		failedRung = ""
	}
	if outcome.Accepted {
		return &catalogadminv1.SaveOverridesResponse{
			Accepted:      true,
			SnapshotId:    snapshotID,
			RefusalClass:  "",
			FailedRung:    "",
			PolicyVersion: catalog.PolicyVersion,
		}
	}
	class := outcome.RefusalClass
	if class == "" {
		// Unclassified wiring failure — fail closed onto the closed set,
		// never onto an empty class.
		class = catalog.RefusalOverrideInsertFail
	}
	return &catalogadminv1.SaveOverridesResponse{
		Accepted:      false,
		SnapshotId:    snapshotID,
		RefusalClass:  class,
		FailedRung:    failedRung,
		PolicyVersion: catalog.PolicyVersion,
	}
}

// ---------------------------------------------------------------------------
// TKT-316r — the market-wrap wire (pubkey + opaque cell store)
// ---------------------------------------------------------------------------
//
// Two sibling handlers of the Save family: ExportMarketPubkey serves the
// PUBLIC half of the tenant's market KEK (`tenant/<tid>/kek/market/v{n}`),
// StoreMarketWrap upserts the browser-wrapped opaque cell by its
// caller-minted kid. Both carry the SAME tenantResolve precedent as
// SaveOverrides — assertion → session → shared gate (tid byte-compare +
// slug ordinal compare + b2.org_admin membership) → the row's own schema
// handle — and bind tenancy to the ROW, never to the wire payload.
//
// This wire NEVER touches Transit encrypt/decrypt. The pubkey read uses
// the keys-metadata path only (`transit/keys/<name>` — the one endpoint at
// HEAD that yields a public half without private-voiced material; Transit
// at this HEAD has no public-key-only export, and its `export/*` family
// returns PRIVATE material for RSA keys). The wrap absorber stores opaque
// bytes verbatim and never inspects them. The unwrap implementation is
// TKT-316n's landed bytes and is not referenced here.

// The market OAEP wrap wire reads the tenant's own per-TRK Transit
// mount, `<slug>`, at the wrap-only public sibling key
// `<slug>-market-pub` — the RSA-2048, non-derived asymmetric arm
// (TKT-316w, user ruling 2026-11-18 option (a)) — never the derived
// AEAD `<slug>-market` KEK (which carries the mint's context-bound
// unwrap path and exports no public material). The mount is the one
// the provisioner writes at `sys/mounts/<slug>`; the key is created by
// the same `EnsurePerPurposeKeys` ergonomic every sibling rides. AAD =
// full kid (`tenant/<tid>/kek/market/v{n}`, free-form label) — the kid
// is never a Transit locator, the key name is never derived from it. S2
// ruling (user, 2026-11-18, in-session: 'it should have been S2'); the
// mount-path rendition conforms to the TRK-1 hierarchy at HEAD; a
// different topology is a dispatch ruling, never a runtime derivation.
func marketWrapMarketKEKPath(slug string) string {
	return slug + "/keys/" + slug + "-market-pub"
}

// marketWrapKidPattern pins the full market kid grammar, tid segment a
// canonical UUID: `tenant/<tid>/kek/market/v{n}`, v{n} >= 1.
var marketWrapKidPattern = regexp.MustCompile(`^tenant/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})/kek/market/v([1-9][0-9]{0,6})$`)

// marketWrapScope is the ONLY scope value this wire stores. Never an
// enum until a dispatch ruling widens it; decided server-side.
const marketWrapScope = "tenant_market"

// marketWrapMaxCTBytes bounds the opaque ciphertext cell (64 KiB, the
// ops-edge bound; the boundary is enforced identically at both hops).
const marketWrapMaxCTBytes = 65536

// errMarketKekAbsent is the sentinel for "no usable public half": no
// keys map, no asymmetric entry, or no public_key cell. Mapped to
// codes.NotFound with the `market_kek_absent` class token.
var errMarketKekAbsent = errors.New("openbao: market kek absent or carries no public half")

// marketWrapUpsertSQL is the opaque-cell upsert. The backstop is the
// cell's PRIMARY KEY (tid, wrap_kid): a re-paste under the same intent
// reuses the kid and overwrites byte-for-byte (the ct is the direct
// RSA-OAEP-SHA256 wrap against the tenant Transit public half; OAEP is
// randomized — a re-paste never reproduces a ct). created_at rides
// `now()` on both insert and update. The scope literal is the server's
// constant, never a bound parameter. 000055 drops the retired `nonce`
// column from 000054's shape.
const marketWrapUpsertSQL = `
INSERT INTO market_wrapped_api_key (tid, wrap_kid, ct, scope, created_at)
VALUES (?, ?, ?, 'tenant_market', now())
ON CONFLICT (tid, wrap_kid) DO UPDATE
SET ct = EXCLUDED.ct, scope = EXCLUDED.scope, created_at = now()
RETURNING tid, wrap_kid, ct, scope, created_at`

// marketWrappedAPIKeyCell is one opaque cell. TID/WrapKid identify;
// CT is the browser-side RSA-OAEP-SHA256 wrap of the restricted-key
// plaintext against the tenant Transit public half — the server never
// decodes, verifies, or inspects it; Scope is the server constant.
type marketWrappedAPIKeyCell struct {
	TID       uuid.UUID
	WrapKid   string
	CT        []byte
	Scope     string
	CreatedAt time.Time
}

// marketWrapResolveTenant runs the shared tenant-admin preamble for the
// wrap wire (assertion → session → gate). Denials carry the shared
// envelopes; the returned channel is the row the gate just authorized.
func (s *CatalogAdminGRPCServer) marketWrapResolveTenant(ctx context.Context, slug string) (authz.TenantChannel, error) {
	raw := journeyAssertionFromMetadata(ctx)
	if raw == "" {
		return authz.TenantChannel{}, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
	}
	sess, err := authz.ValidateTenantSession(raw)
	if err != nil {
		if errors.Is(err, authz.ErrTenantSessionUnavailable) {
			authLogWarn("catalog admin grpc: tenant assertion verifier unavailable")
			return authz.TenantChannel{}, status.Error(codes.Unavailable, "internal error")
		}
		authLogWarn("catalog admin grpc: tenant assertion denied")
		return authz.TenantChannel{}, status.Error(codes.Unauthenticated, tenantAssertionUnauthenticatedEnvelope)
	}
	return tenantAssertionGate(ctx, s.assertionDeps(), sess, slug)
}

// marketWrapPubkeyStatus maps a keys-read failure onto the two shape
// codes this wire admits: NotFound (`market_kek_absent`) for the absent
// class, Unavailable otherwise. Never raw driver text.
func marketWrapPubkeyStatus(err error) error {
	var respErr *openbaoapi.ResponseError
	switch {
	case errors.As(err, &respErr) && respErr.StatusCode == 404:
		return status.Error(codes.NotFound, "market_kek_absent")
	case errors.Is(err, errMarketKekAbsent):
		return status.Error(codes.NotFound, "market_kek_absent")
	default:
		authLogWarn("catalog admin grpc: market pubkey read failed",
			zap.String("error_type", fmt.Sprintf("%T", err)))
		return status.Error(codes.Unavailable, "internal error")
	}
}

// marketWrapKeysReadFromEnv is the production keys-reader: env-built
// Transit client (fail-closed NewTransitClient), READ-only, one path.
// The response is flattened to version name → public-key PEM; anything
// else collapses onto errMarketKekAbsent (an absent/unusable public
// half is never a crash, never private material).
func marketWrapKeysReadFromEnv(ctx context.Context, keysPath string) (map[string]string, error) {
	cfg := openbao.TransitClientConfig{
		Addr:       strings.TrimSpace(os.Getenv("OPENBAO_ADDR")),
		Token:      os.Getenv("OPENBAO_TOKEN"),
		CACertPath: os.Getenv("OPENBAO_CACERT"),
		Timeout:    10 * time.Second,
	}
	client, err := openbao.NewTransitClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("market pubkey: build transit client: %w", err)
	}
	secret, err := client.Logical().Read(keysPath)
	if err != nil {
		return nil, err
	}
	if secret == nil || secret.Data == nil {
		return nil, errMarketKekAbsent
	}
	raw, ok := secret.Data["keys"]
	if !ok {
		return nil, errMarketKekAbsent
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return nil, errMarketKekAbsent
	}
	out := make(map[string]string, len(m))
	for version, value := range m {
		entry, ok := value.(map[string]interface{})
		if !ok {
			continue
		}
		pub, ok := entry["public_key"].(string)
		if !ok || pub == "" {
			continue
		}
		out[version] = pub
	}
	if len(out) == 0 {
		return nil, errMarketKekAbsent
	}
	return out, nil
}

// upsertMarketWrapCell is the production cell store: one raw INSERT …
// ON CONFLICT (tid, wrap_kid) over the caller-bound tenant-schema
// handle, RETURNING the stored row.
func upsertMarketWrapCell(ctx context.Context, db *bun.DB, cell marketWrappedAPIKeyCell) (marketWrappedAPIKeyCell, error) {
	var out marketWrappedAPIKeyCell
	err := db.NewRaw(marketWrapUpsertSQL, cell.TID, cell.WrapKid, cell.CT).
		Scan(ctx, &out.TID, &out.WrapKid, &out.CT, &out.Scope, &out.CreatedAt)
	if err != nil {
		return marketWrappedAPIKeyCell{}, fmt.Errorf("market wrap cell upsert: %w", err)
	}
	return out, nil
}

// ExportMarketPubkey serves the PUBLIC half of the tenant market KEK.
// Tenancy rides the row; the kid's version is the latest Transit knows
// (the request names no version — the server pins the current half and
// echoes the full kid). Private-voiced material never crosses this
// handler: only a PKIX `PUBLIC KEY` PEM is parsed, and only its DER
// bytes ride the response.
func (s *CatalogAdminGRPCServer) ExportMarketPubkey(ctx context.Context, req *catalogadminv1.ExportMarketPubkeyRequest) (*catalogadminv1.ExportMarketPubkeyResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	slug := strings.TrimSpace(req.GetTenantSlug())
	if !validCatalogAdminSlug(slug) {
		return nil, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	ch, err := s.marketWrapResolveTenant(ctx, slug)
	if err != nil {
		return nil, err
	}
	tid := ch.TenantID
	read := s.marketKeysRead
	if read == nil {
		read = marketWrapKeysReadFromEnv
	}
	keysPath := marketWrapMarketKEKPath(slug)
	keys, err := read(ctx, keysPath)
	if err != nil {
		return nil, marketWrapPubkeyStatus(err)
	}
	best := -1
	pubkeyPEM := ""
	for version, candidate := range keys {
		n, perr := strconv.Atoi(strings.TrimSpace(version))
		if perr != nil || n <= 0 {
			continue
		}
		if n > best {
			best = n
			pubkeyPEM = candidate
		}
	}
	if best < 0 || pubkeyPEM == "" {
		return nil, status.Error(codes.NotFound, "market_kek_absent")
	}
	block, _ := pem.Decode([]byte(pubkeyPEM))
	if block == nil || block.Type != "PUBLIC KEY" || len(block.Bytes) == 0 {
		// A non-public-KEY PEM (or none) is never echoed; fail closed.
		authLogWarn("catalog admin grpc: market pubkey is not a PUBLIC KEY PEM")
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	kid := fmt.Sprintf("tenant/%s/kek/market/v%d", tid.String(), best)
	return &catalogadminv1.ExportMarketPubkeyResponse{
		Kid:          kid,
		PublicKeyDer: block.Bytes,
	}, nil
}

// StoreMarketWrap upserts the opaque wrap cell by the caller-minted kid.
// Boundary validation is shape-only (non-empty ct bounded at 64 KiB, kid
// grammar + kid-tid bound to the ROW's tid); the server pins
// scope=tenant_market. The cell is never decoded, never logged, never
// returned. Re-paste overwrites byte-for-byte; the backstop is the
// (tid, wrap_kid) PRIMARY KEY — there is no idempotency key on this
// wire.
func (s *CatalogAdminGRPCServer) StoreMarketWrap(ctx context.Context, req *catalogadminv1.StoreMarketWrapRequest) (*catalogadminv1.StoreMarketWrapResponse, error) {
	if s == nil {
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	slug := strings.TrimSpace(req.GetTenantSlug())
	if !validCatalogAdminSlug(slug) {
		return nil, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	ch, err := s.marketWrapResolveTenant(ctx, slug)
	if err != nil {
		return nil, err
	}
	ct := req.GetCt()
	if len(ct) == 0 || len(ct) > marketWrapMaxCTBytes {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	kid := req.GetWrapKid()
	m := marketWrapKidPattern.FindStringSubmatch(kid)
	if m == nil {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	kidTID, perr := uuid.Parse(m[1])
	if perr != nil {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	if !bytes.Equal(kidTID[:], ch.TenantID[:]) {
		// The kid names a tenant other than the bound row's — the one
		// no-oracle envelope, never an echo of which atom mismatched.
		return nil, status.Error(codes.PermissionDenied, tenantAssertionDeniedEnvelope)
	}
	if scope := req.GetScope(); scope != "" && scope != marketWrapScope {
		return nil, status.Error(codes.InvalidArgument, "catalog admin: invalid request")
	}
	cell := marketWrappedAPIKeyCell{
		TID:     ch.TenantID,
		WrapKid: kid,
		CT:      ct,
		Scope:   marketWrapScope,
	}
	var db *bun.DB
	open := s.openTenantDB
	if s.storeMarketWrap == nil {
		if open == nil {
			if s.DSN == "" {
				authLogWarn("catalog admin grpc: DSN not configured — failing closed")
				return nil, status.Error(codes.Unavailable, "internal error")
			}
			dsn := s.DSN
			open = func(ctx context.Context, schema string) (*bun.DB, error) {
				return models.NewSchemaScopedDB(dsn, schema)
			}
		}
		var openErr error
		db, openErr = open(ctx, ch.Schema)
		if openErr != nil {
			authLogWarn("catalog admin grpc: tenant handle open failed", zap.String("schema", ch.Schema))
			return nil, status.Error(codes.Unavailable, "internal error")
		}
		defer func() { _ = db.Close() }()
	}
	store := s.storeMarketWrap
	if store == nil {
		store = upsertMarketWrapCell
	}
	stored, err := store(ctx, db, cell)
	if err != nil {
		// Class-only log: the kid is log-safe by contract (a value-free
		// identifier, never PII) and may appear at WARN-class traces; the
		// cell bytes never ride any log line.
		authLogWarn("catalog admin grpc: market wrap cell upsert failed",
			zap.String("error_type", fmt.Sprintf("%T", err)))
		return nil, status.Error(codes.Unavailable, "internal error")
	}
	kidOut := stored.WrapKid
	if kidOut == "" {
		kidOut = kid
	}
	return &catalogadminv1.StoreMarketWrapResponse{Stored: true, WrapKid: kidOut}, nil
}
