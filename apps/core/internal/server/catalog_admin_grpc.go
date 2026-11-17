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
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/catalog"
	catalogadminv1 "github.com/csprng/core/internal/grpc/pb/csprng/catalog_admin/v1"
	"github.com/csprng/core/internal/models"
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
