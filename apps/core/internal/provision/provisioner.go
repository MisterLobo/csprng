// Package provision is the service port for tenant provisioning (Seam 3).
//
// It exposes the Provisioner interface so future callers (notably TKT-049
// journey handlers) depend on the service, not on the provision-slug CLI
// binary. The DefaultProvisioner adapter holds all pgx/fasthttp client
// construction; the interface itself is transport-free.
//
// Per-tenant Org-Admin seed for the tenant creator (TKT-052 AC6 remainder)
// is represented as an explicit SeedOrgAdmin hook. Wiring is deferred until
// the TKT-048 upsert-vs-update drift is reconciled (canonical identity is
// public.tenants.id, while provision upserts by subdomain), so the default
// implementation returns ErrSeedDeferred rather than attaching a role to the
// wrong tenant row.
package provision

import (
	"bufio"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"go.temporal.io/api/serviceerror"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
	"github.com/csprng/core/internal/openbao"
	"github.com/valkey-io/valkey-go"
)

// TemporalNamespaceTimeout bounds the Describe/Register RPCs in
// provisionTemporal. The caller's ctx carries no deadline (journey
// executor: detached background; CLI: Background), and the SDK's own
// per-RPC retry expiry (~60s) would otherwise stall the whole journey
// ~6min per run on a dead frontend with zero log lines (TKT-087).
// 15s fails fast with an actionable error while tolerating a
// slow-but-live frontend.
const TemporalNamespaceTimeout = 15 * time.Second

// DefaultTemporalGRPCPort is the Temporal frontend namespace gRPC API
// port. Port 8443 is the temporal WEB UI (HTTPS) — it speaks no gRPC —
// so every TEMPORAL_ADDRESS value normalizes to this port (TKT-087).
const DefaultTemporalGRPCPort = "7233"

var slugRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$`)

// ErrSeedDeferred reports that the per-tenant Org-Admin seed hook is not yet
// wired. See the package doc: TKT-052 AC6 remainder, blocked on the TKT-048
// tenants-identity reconciliation.
var ErrSeedDeferred = errors.New("provision: per-tenant Org-Admin seed is deferred pending TKT-048 tenants-identity reconciliation (see TKT-052 AC6)")

// TenantSpec describes the tenant to provision. Slug is the tenant subdomain
// label; all derived resource names (schema, transit path, key prefix) are
// computed from it by the service.
type TenantSpec struct {
	Slug string
}

// Validate reports whether the spec's slug is a legal tenant label.
func (s TenantSpec) Validate() error {
	return ValidateSlug(s.Slug)
}

// ValidateSlug reports whether slug is a legal tenant label: 1-64 chars,
// lowercase alphanumeric with interior hyphens only.
func ValidateSlug(slug string) error {
	if slug == "" {
		return fmt.Errorf("slug cannot be empty")
	}
	if len(slug) < 1 || len(slug) > 64 {
		return fmt.Errorf("slug must be 1-64 characters")
	}
	if !slugRegex.MatchString(slug) {
		return fmt.Errorf("slug must be alphanumeric with hyphens, start/end with alphanumeric")
	}
	return nil
}

// ProvisionResult names the resources Provision ensured for the tenant.
type ProvisionResult struct {
	Slug         string
	Schema       string
	TransitPath  string
	ValkeyPrefix string
}

// SeedRequest identifies the tenant creator to grant Org-Admin on the new
// tenant. TenantID is the canonical public.tenants.id UUID (never the
// subdomain); UserID identifies the creator.
//
// AdminEmail is the wizard founder's contact address (TKT-125n): the
// seed derivation input. The unblocked SeedOrgAdmin implementation
// resolves the tenant user id from it (blind-index anchor chain +
// DeriveTenantUserID) and writes the subject→userID linkage keyed by
// UserID. Empty defers the seed visibly (the derivation has no input);
// it never enters ProvisionWorkflowInput (TKT-008 — the tenants row,
// read via the seeder's email lookup, is the rendezvous).
type SeedRequest struct {
	TenantID   string
	UserID     string
	AdminEmail string
}

// Provisioner is the service port for tenant provisioning.
type Provisioner interface {
	// Provision ensures all infrastructure resources for spec (idempotent).
	Provision(ctx context.Context, spec TenantSpec) (*ProvisionResult, error)
	// SeedOrgAdmin grants the tenant creator Org-Admin on the new tenant.
	// Currently deferred (returns ErrSeedDeferred); see package doc.
	SeedOrgAdmin(ctx context.Context, req SeedRequest) error
}

// BootstrapRevoker revokes bootstrap registration-session
// credentials for a user. Implemented by
// authz.BootstrapRegistry; kept as an interface here so this
// package does not import authz (the journey/seed wiring injects
// the concrete registry). TKT-080: the SeedOrgAdmin path calls
// NotifyOrgAdminSeeded when the grant lands so the creator's
// bootstrap window ends at provisioning completion.
type BootstrapRevoker interface {
	// RevokeSubject revokes every bootstrap session for sub.
	RevokeSubject(sub string)
}

// SchemaNameForSlug returns the Postgres schema name for a tenant slug.
func SchemaNameForSlug(slug string) string {
	return "tenant_" + slug
}

// ProvisionedKeyForSlug returns the Valkey marker key for a tenant slug.
func ProvisionedKeyForSlug(slug string) string {
	return slug + ":provisioned"
}

// ValkeySetPayload builds the RESP payload for SET <slug>:provisioned 1.
func ValkeySetPayload(slug string) []byte {
	setKey := ProvisionedKeyForSlug(slug)
	return []byte(fmt.Sprintf("*3\r\n$3\r\nSET\r\n$%d\r\n%s\r\n$1\r\n1\r\n", len(setKey), setKey))
}

// DefaultProvisioner is the adapter implementation of Provisioner. All
// client construction lives in its step functions, never in the
// interface. Step fields default to the real infrastructure implementations
// but are replaceable in tests, keeping Provision orchestration hermetic.
type DefaultProvisioner struct {
	dbURL        string
	openBaoAddr  string
	valkeyAddr   string
	temporalAddr string

	temporal func(ctx context.Context, temporalAddr, slug string) error
	postgres func(ctx context.Context, databaseURL, slug string) error
	openBao  func(addr, slug string) error
	valkey   func(addr, slug string) error
	tenants  func(ctx context.Context, databaseURL, slug string) error

	// openBaoClient, when non-nil, is used for TRK generation via the
	// official OpenBao SDK (TKT-124). When set, the openBao step uses
	// provisionOpenBaoTransitWithClient instead of the legacy HTTP-based
	// openBao function field. Tests that inject fake step functions
	// leave this nil and continue to use the openBao field.
	openBaoClient *openbao.TransitClient

	// BootstrapRevoker, when non-nil, receives the creator's
	// user id via NotifyOrgAdminSeeded after the SeedOrgAdmin
	// grant lands (TKT-080 revocation at provisioning
	// completion). Nil disables the hook. Wired by the
	// journey/seed caller that owns the authz registry — this
	// package never constructs the registry itself.
	BootstrapRevoker BootstrapRevoker
}

// NewDefaultProvisioner builds a Provisioner wired to the real infrastructure
// steps. All addresses are plain strings so the caller (CLI translator) owns
// config/env mapping; this package reads only OPENBAO_TOKEN at call time,
// matching prior CLI behaviour.
func NewDefaultProvisioner(databaseURL, openBaoAddr, valkeyAddr, temporalAddr string) *DefaultProvisioner {
	return &DefaultProvisioner{
		dbURL:        databaseURL,
		openBaoAddr:  openBaoAddr,
		valkeyAddr:   valkeyAddr,
		temporalAddr: temporalAddr,
		temporal:     provisionTemporal,
		postgres:     provisionPostgresSchema,
		openBao:      provisionOpenBaoTransit,
		valkey:       provisionValkeyPrefix,
		tenants:      updateTenantsSubdomain,
	}
}

// SetOpenBaoClient sets the OpenBao TransitClient used for TRK generation
// (TKT-124). When non-nil, the openBao step uses provisionOpenBaoTransitWithClient
// instead of the legacy HTTP-based openBao function field.
func (p *DefaultProvisioner) SetOpenBaoClient(client *openbao.TransitClient) {
	p.openBaoClient = client
}

// Provision ensures, in order: Temporal namespace, Postgres schema + tables,
// OpenBao transit path, Valkey prefix, tenants-table subdomain row. Every
// step is idempotent; re-running a successful Provision is safe.
func (p *DefaultProvisioner) Provision(ctx context.Context, spec TenantSpec) (*ProvisionResult, error) {
	if err := spec.Validate(); err != nil {
		return nil, fmt.Errorf("invalid slug: %w", err)
	}
	slug := spec.Slug

	if err := p.temporal(ctx, p.temporalAddr, slug); err != nil {
		return nil, fmt.Errorf("temporal: %w", err)
	}
	if err := p.postgres(ctx, p.dbURL, slug); err != nil {
		return nil, fmt.Errorf("postgres: %w", err)
	}
	if p.openBaoClient != nil {
		if err := provisionOpenBaoTransitWithClient(p.openBaoClient, p.openBaoAddr, slug); err != nil {
			return nil, fmt.Errorf("openbao: %w", err)
		}
	} else if err := p.openBao(p.openBaoAddr, slug); err != nil {
		return nil, fmt.Errorf("openbao: %w", err)
	}
	if err := p.valkey(p.valkeyAddr, slug); err != nil {
		return nil, fmt.Errorf("valkey: %w", err)
	}
	if err := p.tenants(ctx, p.dbURL, slug); err != nil {
		return nil, fmt.Errorf("tenants table: %w", err)
	}

	return &ProvisionResult{
		Slug:         slug,
		Schema:       SchemaNameForSlug(slug),
		TransitPath:  slug + "/transit/keys",
		ValkeyPrefix: slug + ":",
	}, nil
}

// SeedOrgAdmin is deferred: it records the TKT-052 AC6 remainder without
// writing a role grant that could attach to the wrong tenant row before the
// TKT-048 identity reconciliation lands.
func (p *DefaultProvisioner) SeedOrgAdmin(_ context.Context, _ SeedRequest) error {
	return ErrSeedDeferred
}

// NotifyOrgAdminSeeded ends the creator's bootstrap window after
// the SeedOrgAdmin grant lands (TKT-080): it revokes every
// bootstrap registration-session credential for req.UserID via
// the wired BootstrapRevoker. The unblocked SeedOrgAdmin
// implementation MUST call this after a successful grant — and
// ONLY after success, never on the deferred/error path (revoking
// without a membership would strand the creator with no
// credential at all). Nil-receiver and nil-revoker safe; empty
// user ids are ignored.
func (p *DefaultProvisioner) NotifyOrgAdminSeeded(_ context.Context, req SeedRequest) {
	if p == nil || p.BootstrapRevoker == nil {
		return
	}
	if strings.TrimSpace(req.UserID) == "" {
		return
	}
	p.BootstrapRevoker.RevokeSubject(req.UserID)
}

// ---------------------------------------------------------------------------
// Adapter step implementations (net/tls construction lives here)
// ---------------------------------------------------------------------------

// DeriveTemporalGRPCAddr normalizes any configured TEMPORAL_ADDRESS
// value to the host:port of the namespace gRPC API. The port always
// normalizes to DefaultTemporalGRPCPort (7233): any port carried in
// the input (8443 UI, or a copied OpenBao-style URL port) names the
// wrong service, never the namespace API.
//
// Accepted shapes: bare host ("localhost"), host:port, scheme-prefixed
// URLs ("https://host:8443", e.g. copied from env.example comments),
// bracketed IPv6 ("[::1]:8443"), bare IPv6 ("::1"), and in-cluster DNS
// ("temporal.csprng.svc.cluster.local:7233", passed through with the
// port normalized). Empty input maps to localhost:7233. net.JoinHostPort
// re-applies IPv6 brackets, so bare-IPv6 inputs stay dialable.
//
// Exported so the server readiness probe (health.go) derives the exact
// same address the provisioner dials — one parser, no drift.
func DeriveTemporalGRPCAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "localhost:" + DefaultTemporalGRPCPort
	}
	// Scheme-prefixed values: url.Parse handles host, port, userinfo,
	// and IPv6 brackets uniformly; Hostname() strips all three.
	if strings.Contains(addr, "://") {
		if u, err := url.Parse(addr); err == nil && u.Hostname() != "" {
			return net.JoinHostPort(u.Hostname(), DefaultTemporalGRPCPort)
		}
		// Unparseable scheme value: best-effort strip, then fall
		// through to host:port handling below.
		addr = addr[strings.Index(addr, "://")+3:]
	}
	// Strip any leftover userinfo (user@host).
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		addr = addr[i+1:]
	}
	// Strip an explicit port; a missing port (bare host) or an
	// unbracketed IPv6 literal both fail SplitHostPort and fall
	// through with the host intact.
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	addr = strings.TrimSuffix(strings.TrimPrefix(addr, "["), "]")
	if addr == "" {
		return "localhost:" + DefaultTemporalGRPCPort
	}
	return net.JoinHostPort(addr, DefaultTemporalGRPCPort)
}

// newTemporalNamespaceClient constructs the SDK namespace client for
// grpcAddr. A package var — not a direct SDK call — so unit tests can
// substitute a fake (timeout/taxonomy behavior) without a live
// Temporal cluster.
var newTemporalNamespaceClient = func(grpcAddr string) (client.NamespaceClient, error) {
	return client.NewNamespaceClient(client.Options{HostPort: grpcAddr})
}

func provisionTemporal(ctx context.Context, temporalAddr, slug string) error {
	grpcAddr := DeriveTemporalGRPCAddr(temporalAddr)

	nsClient, err := newTemporalNamespaceClient(grpcAddr)
	if err != nil {
		return fmt.Errorf("namespace client: %w", err)
	}
	defer nsClient.Close()

	// Bound the namespace step: 15s for Describe+Register combined
	// (see TemporalNamespaceTimeout). execute stays async — this
	// timeout only fails the step fast, it never blocks the caller.
	stepCtx, cancel := context.WithTimeout(ctx, TemporalNamespaceTimeout)
	defer cancel()

	// Check existence via Describe (SDK API per official docs). ONLY a
	// namespace-not-found taxonomy falls through to Register: any other
	// error (Unavailable, deadline, permission, …) returns immediately
	// so a dead frontend fails fast instead of doubling every attempt
	// with a doomed Register.
	_, describeErr := nsClient.Describe(stepCtx, slug)
	if describeErr == nil {
		return nil // exists — idempotent
	}
	if !isNamespaceNotFound(describeErr) {
		return fmt.Errorf("describe namespace %s (temporal %s): %w", slug, grpcAddr, describeErr)
	}

	registerReq := &workflowservice.RegisterNamespaceRequest{
		Namespace:                        slug,
		WorkflowExecutionRetentionPeriod: durationpb.New(72 * time.Hour),
	}
	if regErr := nsClient.Register(stepCtx, registerReq); regErr != nil {
		// Describe→Register race (or idempotent re-run): the namespace
		// now exists, which already satisfies this step.
		if isNamespaceAlreadyExists(regErr) {
			return nil
		}
		return fmt.Errorf("register namespace %s: %w", slug, regErr)
	}
	return nil
}

// isNamespaceNotFound matches the SDK's typed NamespaceNotFound (or a
// raw gRPC NotFound status, e.g. from intermediaries) — never
// any-error, so Unavailable/deadline failures cannot fall through to
// Register (TKT-087).
func isNamespaceNotFound(err error) bool {
	var notFound *serviceerror.NamespaceNotFound
	if errors.As(err, &notFound) {
		return true
	}
	return status.Code(err) == codes.NotFound
}

// isNamespaceAlreadyExists matches the SDK's typed
// NamespaceAlreadyExists (or a raw gRPC AlreadyExists status) so a
// concurrent Describe-404 → Register race reads as idempotent success
// instead of a spurious failure (TKT-087).
func isNamespaceAlreadyExists(err error) bool {
	var exists *serviceerror.NamespaceAlreadyExists
	if errors.As(err, &exists) {
		return true
	}
	return status.Code(err) == codes.AlreadyExists
}

func provisionPostgresSchema(ctx context.Context, databaseURL, slug string) error {
	if _, err := tenantSchemaName(slug); err != nil {
		return err
	}
	if err := ensurePostgresSchemaFunc(ctx, databaseURL, slug); err != nil {
		return err
	}
	if err := ensureTenantTablesFunc(ctx, databaseURL, slug); err != nil {
		return fmt.Errorf("create tenant tables: %w", err)
	}
	return nil
}

// tenantSchemaName resolves the Postgres schema for slug through BOTH
// namers — models.SchemaName (the EnsureTenantSchema path) and
// SchemaNameForSlug (the CREATE SCHEMA path) — and requires them to
// agree. TKT-090 identifier hazard: TKT-052 fixes canonical identity as
// UUID tenants.id, while the provision step only ever sees the slug; a
// UUID string passed where a slug belongs would mint tenant_<uuid>.
// The pin below makes that drift structurally impossible on this path:
// the SAME slug string feeds both namers, no tenants.id lookup occurs
// anywhere in the step, and any future divergence between the namers
// fails loudly here instead of creating a schema the registry row does
// not name.
func tenantSchemaName(slug string) (string, error) {
	schema, err := models.SchemaName(slug)
	if err != nil {
		return "", fmt.Errorf("invalid slug: %w", err)
	}
	if want := SchemaNameForSlug(slug); schema != want {
		return "", fmt.Errorf("tenant schema drift: models resolves %q, provision expects %q", schema, want)
	}
	return schema, nil
}

// ensurePostgresSchemaFunc and ensureTenantTablesFunc are the two halves
// of the postgres step: schema creation over pgx, table creation over
// Bun. Package vars — not DefaultProvisioner fields — so unit tests can
// substitute fakes for sequencing/error tests without a live database,
// mirroring the newTemporalNamespaceClient precedent. The p.postgres
// field seam (shared by Provision and RunStep) is unchanged.
var (
	ensurePostgresSchemaFunc = ensurePostgresSchema
	ensureTenantTablesFunc   = ensureTenantTables
)

// quoteSchemaIdent double-quotes a schema identifier for inline DDL,
// escaping embedded quotes. The schema arrives via tenantSchemaName
// (slug-shape validated, so a quote cannot occur), making this defense
// in depth — the same pattern as models.quoteIdent. Identifiers cannot
// ride bind params, so quoting at the single interpolation point is the
// whole injection story for this statement.
func quoteSchemaIdent(schema string) string {
	return `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`
}

// ensurePostgresSchema is the schema half of the postgres step: CREATE
// SCHEMA IF NOT EXISTS "tenant_{slug}" over pgx (idempotent). The schema
// name comes from tenantSchemaName, so the step validates the slug
// itself instead of relying solely on caller-side validation.
func ensurePostgresSchema(ctx context.Context, databaseURL, slug string) error {
	schema, err := tenantSchemaName(slug)
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	// CREATE SCHEMA IF NOT EXISTS is idempotent. The name is
	// double-quoted: legal slugs contain hyphens (e.g. `wired-stack`),
	// which parse as an operator when unquoted (SQLSTATE 42601).
	_, err = conn.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+quoteSchemaIdent(schema))
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
	}
	return nil
}

// ensureTenantTables is the tables half of the postgres step: it opens a
// Bun handle over the SAME databaseURL the pgx half just used and runs
// models.EnsureTenantSchema for slug. Pre-existing empty schemas converge
// (CREATE TABLE IF NOT EXISTS) and re-runs are no-ops.
//
// Handle choice (TKT-090): EnsureTenantSchema needs *bun.DB while the
// step dials pgx. We open Bun over the pgx stdlib driver
// (sql.Open("pgx", databaseURL)) — the journey_grpc.go openDB precedent
// — so the DSN needs zero translation: the exact string pgx.Connect
// accepted is handed to the same driver's database/sql adapter.
// Import-cycle safe: provision imports models, and models imports no
// csprng packages, so the edge is one-way.
func ensureTenantTables(ctx context.Context, databaseURL, slug string) error {
	if _, err := tenantSchemaName(slug); err != nil {
		return err
	}
	sqldb, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open bun handle: %w", err)
	}
	db := bun.NewDB(sqldb, pgdialect.New())
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	// Ensure required PostgreSQL extensions (btree_gist, vector) are installed
	// at the database level before EnsureTenantSchema runs inside a transaction.
	// Extensions installed here avoid "current transaction is aborted" errors
	// when EnsureTenantSchema later tries CREATE EXTENSION IF NOT EXISTS
	// inside its transaction wrapper.
	models.EnsureDatabaseExtensions(ctx, db)
	if err := models.EnsureTenantSchema(ctx, db, slug); err != nil {
		return fmt.Errorf("ensure tenant tables in %q: %w", SchemaNameForSlug(slug), err)
	}
	// Create the per-tenant Apache AGE named graph for relation enrichment (TKT-106k).
	// The graph is a projection of existing relational data; it is created empty
	// and populated by the graph sync service. Best-effort: if the age extension
	// is not available, the tenant is still provisioned (graceful degradation).
	// The graph name is graph_tenant_<slug> — DISTINCT from the relational
	// schema (tenant_<slug>). AGE creates a Postgres schema named after the
	// graph, so a shared name would collide with the tenant's own schema and
	// make create_graph() fail; with the names distinct the creation order
	// is immaterial (neither can block the other), and drop_graph(cascade)
	// can only ever reach AGE's own objects.
	if err := graph.CreateGraph(ctx, db, slug); err != nil {
		// Log but don't fail: the graph is optional (graceful degradation).
		// The tenant schema and tables are already created.
		fmt.Printf("provision: graph creation best-effort (skipped): %v\n", err)
	}
	return nil
}

// classifyOpenBaoFailure maps OpenBao transport/HTTP failures to the TKT-072
// failure taxonomy. Match order is significant: 403 (stale token) first, then
// sealed (body substring, case-insensitive, or 503), then uninitialized (body
// substring, case-insensitive, or 501); anything else keeps the pre-existing
// unexpected-response string (additive, not breaking).
func classifyOpenBaoFailure(statusCode int, body string) error {
	if statusCode == http.StatusForbidden {
		return fmt.Errorf("openbao token rejected (403): wait for Tilt resource 'openbao-token' or re-run setup-local.sh to refresh OPENBAO_TOKEN")
	}
	lower := strings.ToLower(body)
	if strings.Contains(lower, "sealed") || statusCode == http.StatusServiceUnavailable {
		return fmt.Errorf("openbao sealed: waiting on sidecar unseal, retry")
	}
	if strings.Contains(lower, "not initialized") || statusCode == http.StatusNotImplemented {
		return fmt.Errorf("openbao uninitialized: run/retry init ceremony, then re-run")
	}
	return fmt.Errorf("unexpected response checking transit path: HTTP %d", statusCode)
}

// provisionOpenBaoTransit ensures the per-slug transit mount, the TRK, and
// the per-purpose KEKs over the legacy HTTP path (no SDK client).
//
// TKT-124 close: this path is key-equivalent to
// provisionOpenBaoTransitWithClient — mount, TRK generate, then per-purpose
// keys for every purpose in openbao.AllPurposes. The TRK-exists (GET 200) branch
// MUST fall through to the purpose-key loop, never return early: otherwise
// an idempotent re-run (or a TRK created by another path) would onboard a
// tenant with no purpose keys. Any purpose-key failure aborts Provision
// before the tenants-row step, so no tenant onboards without purpose keys.
func provisionOpenBaoTransit(addr, slug string) error {
	if err := ValidateSlug(slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	openbaoToken := os.Getenv("OPENBAO_TOKEN")
	if openbaoToken == "" {
		return fmt.Errorf("OPENBAO_TOKEN environment variable not set")
	}

	// OPENBAO_CACERT (when set) trusts the dev CA; unset keeps system roots.
	client, err := config.OpenBaoHTTPClient(10 * time.Second)
	if err != nil {
		return err
	}

	// Mount-enable step: ensure the per-slug transit mount exists before
	// touching keys. Slug was already validated by the caller (ValidateSlug
	// via Provision); reuse it verbatim, never re-derive.
	mountURL := fmt.Sprintf("%s/v1/sys/mounts/%s", addr, slug)
	mountReq, err := http.NewRequest("POST", mountURL, strings.NewReader(`{"type":"transit"}`))
	if err != nil {
		return err
	}
	mountReq.Header.Set("X-Vault-Token", openbaoToken)
	mountReq.Header.Set("Content-Type", "application/json")

	mountResp, err := client.Do(mountReq)
	if err != nil {
		return fmt.Errorf("openbao unreachable: %w", err)
	}
	mountBody, _ := io.ReadAll(mountResp.Body)
	mountResp.Body.Close()
	switch mountResp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		// Mount created.
	case http.StatusBadRequest:
		if !strings.Contains(string(mountBody), "path is already in use") {
			return classifyOpenBaoFailure(mountResp.StatusCode, string(mountBody))
		}
		// Idempotent re-run: mount already present.
	default:
		return classifyOpenBaoFailure(mountResp.StatusCode, string(mountBody))
	}

	// TRK: empty payload preserves the historic create shape (no JSON
	// body). A 200 here falls through to purpose keys — never returns
	// early (see doc comment).
	if err := ensureLegacyTransitKey(client, openbaoToken, addr, slug, slug, ""); err != nil {
		return err
	}

	// Per-purpose KEKs: one Transit key per purpose at
	// /v1/<slug>/keys/<slug>-<purpose>, mirroring
	// TransitClient.EnsurePerPurposeKeys — the creation spec rides the
	// SAME named Purpose→spec map (PerPurposeKeySpec), so the two lanes
	// cannot drift which arm gets which type (market-pub is rsa-2048,
	// non-derived; every sibling keeps aes256-gcm96, derived=true).
	for _, purpose := range openbao.AllPurposes {
		keyName := openbao.PerPurposeKeyName(slug, purpose)
		spec, err := openbao.PerPurposeKeySpec(purpose)
		if err != nil {
			return fmt.Errorf("ensure purpose key %q: %w", string(purpose), err)
		}
		body, err := json.Marshal(spec)
		if err != nil {
			return fmt.Errorf("ensure purpose key %q: %w", string(purpose), err)
		}
		if err := ensureLegacyTransitKey(client, openbaoToken, addr, slug, keyName, string(body)); err != nil {
			return fmt.Errorf("ensure purpose key %q: %w", string(purpose), err)
		}
	}

	return nil
}

// ensureLegacyTransitKey ensures one Transit key exists at
// /v1/<slug>/keys/<keyName>: GET, create via POST on 404, classify
// anything else. An empty payload POSTs with no body (the historic TRK
// create shape); a non-empty payload is sent as the JSON create body
// (per-purpose KEK specs; market-pub rides rsa-2048, non-derived).
func ensureLegacyTransitKey(client *http.Client, token, addr, slug, keyName, payload string) error {
	// Check if transit path exists by trying to read the key. The mount
	// step above mounted the transit engine AT <slug>/, so the transit
	// API is /<mount>/keys/:name — there is no nested /transit/ segment
	// (TKT-089: the extra segment routed nowhere, so GET 404 was misread
	// as "key absent" and the create POST 404d next).
	checkURL := fmt.Sprintf("%s/v1/%s/keys/%s", addr, slug, keyName)
	req, err := http.NewRequest("GET", checkURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Vault-Token", token)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check transit path: %w", err)
	}
	checkBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	// If we get a 200, path exists — we're idempotent
	if resp.StatusCode == 200 {
		return nil
	}

	// If 404, we need to create it
	if resp.StatusCode != 404 {
		return classifyOpenBaoFailure(resp.StatusCode, string(checkBody))
	}

	// Create the transit key: same /<mount>/keys/:name shape as the
	// check (no nested /transit/ segment — see above).
	createURL := fmt.Sprintf("%s/v1/%s/keys/%s", addr, slug, keyName)
	var createReq *http.Request
	if payload == "" {
		createReq, err = http.NewRequest("POST", createURL, nil)
	} else {
		createReq, err = http.NewRequest("POST", createURL, strings.NewReader(payload))
	}
	if err != nil {
		return err
	}
	createReq.Header.Set("X-Vault-Token", token)
	if payload != "" {
		createReq.Header.Set("Content-Type", "application/json")
	}

	createResp, err := client.Do(createReq)
	if err != nil {
		return fmt.Errorf("create transit path: %w", err)
	}
	defer createResp.Body.Close()

	if createResp.StatusCode >= 400 {
		if createResp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("create transit key: mount %q not found (HTTP 404) — the transit engine is missing or unroutable; re-run setup and check sys/mounts/%s", slug, slug)
		}
		return fmt.Errorf("create transit path: HTTP %d", createResp.StatusCode)
	}

	return nil
}

// valkeyTLSInsecureSkipVerify is set by hermetic tests only (self-signed
// fake TLS server). Production must never enable it.
var valkeyTLSInsecureSkipVerify bool

// provisionValkeyPrefix connects to Valkey over TLS (port 6380 per TKT-091),
// sends RESP AUTH → PING → SET, and parses simple line responses (+OK / +PONG).
// NOTE: this is a minimal RESP parser — only simple-string prefixes are
// handled; array/integer responses or bulk-string multi-line replies are
// not parsed. If future commands need full RESP support, adopt a real
// RESP client (revisit license-first review at that time).
func provisionValkeyPrefix(addr, slug string) error {
	// Credential + trust inputs resolve via the shared helper
	// (internal/config, TKT-169): password precedence explicit →
	// URL-embedded → dev-default, CA fail-closed (unset → system
	// roots; set-but-bad → error). Transport stays raw/unpooled
	// per ADR-015 D4 — only the inputs are shared.
	caPool, err := config.LoadValkeyCACert()
	if err != nil {
		return fmt.Errorf("valkey tls ca: %w", err)
	}
	tlsConfig := &tls.Config{
		InsecureSkipVerify: valkeyTLSInsecureSkipVerify,
		ServerName:         "", // SNI not required for localhost/dev CA
	}
	if caPool != nil {
		tlsConfig.RootCAs = caPool
	}

	conn, err := tls.Dial("tcp", addr, tlsConfig)
	if err != nil {
		return fmt.Errorf("connect to valkey: %w", err)
	}
	defer conn.Close()

	reader := bufio.NewReader(conn)
	writer := conn

	// --- AUTH (first call only; idempotent re-run safe) ---
	pw := config.ValkeyPassword()
	authCmd := fmt.Sprintf("*3\r\n$4\r\nAUTH\r\n$7\r\ndefault\r\n$%d\r\n%s\r\n", len(pw), pw)
	if _, err := writer.Write([]byte(authCmd)); err != nil {
		return fmt.Errorf("valkey auth write: %w", err)
	}

	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("valkey auth response: %w", err)
	}
	line = strings.TrimSpace(line)
	if !(line == "+OK" || strings.HasPrefix(line, "+OK")) {
		return fmt.Errorf("valkey auth rejected: %s", line)
	}

	// --- PING (verify connectivity) ---
	if _, err := writer.Write([]byte("*1\r\n$4\r\nPING\r\n")); err != nil {
		return fmt.Errorf("valkey ping write: %w", err)
	}
	line, err = reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("valkey ping response: %w", err)
	}
	line = strings.TrimSpace(line)
	if !(line == "+PONG" || strings.HasPrefix(line, "+PONG")) {
		return fmt.Errorf("valkey ping unexpected: %s", line)
	}

	// --- SET <slug>:provisioned 1 ---
	setPayload := ValkeySetPayload(slug)
	if _, err := writer.Write(setPayload); err != nil {
		return fmt.Errorf("set prefix key: %w", err)
	}
	line, err = reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("valkey set response: %w", err)
	}
	line = strings.TrimSpace(line)
	if !(line == "+OK" || strings.HasPrefix(line, "+OK")) {
		return fmt.Errorf("valkey set unexpected: %s", line)
	}

	return nil
}

// MintPubKeyCacheKey is the well-known Valkey key under which Core
// caches its Core-credential mint public key for verifier provisioning
// (TKT-289a, no HTTP route). Platform-scoped by design: it is
// deliberately NOT a {slug}: key — ADR-011's offboard wipe boundary
// covers tenant slugs only, never the platform trust root.
const MintPubKeyCacheKey = "core:pubkey"

// MintBootstrapPubKeyCacheKey is the Valkey key under which Core caches
// the BOOTSTRAP-credential mint public key (TKT-289a). It is a separate
// entry because ADR-037 gives each credential class its own keypair, so
// each class has its own public key — one entry cannot hold both.
// Platform-scoped for the same reason as MintPubKeyCacheKey.
const MintBootstrapPubKeyCacheKey = "core:pubkey-bootstrap"

// mintPubKeyClientOption builds the shared valkey-go option set for
// the boot-time mint public-key cache. Credential + trust inputs
// resolve via the same helpers provisionValkeyPrefix uses
// (internal/config, TKT-169): explicit password precedence, CA
// fail-closed (unset → system roots; set-but-bad → error). The option
// kit mirrors the reviewed cache contract (ForceSingleClient,
// DisableCache, DisableRetry, Username "default" per TKT-163 scope)
// without binding a {slug}: key namespace: ADR-015 D4 keeps the
// provision plane transport-coarse and the cache plane op-set-closed.
func mintPubKeyClientOption(addr string) (valkey.ClientOption, error) {
	caPool, err := config.LoadValkeyCACert()
	if err != nil {
		return valkey.ClientOption{}, fmt.Errorf("valkey tls ca: %w", err)
	}
	tlsConfig := &tls.Config{
		InsecureSkipVerify: valkeyTLSInsecureSkipVerify,
		ServerName:         "", // SNI not required for localhost/dev CA
	}
	if caPool != nil {
		tlsConfig.RootCAs = caPool
	}
	return valkey.ClientOption{
		InitAddress:       []string{addr},
		Username:          "default",
		Password:          config.ValkeyPassword(),
		ClientName:        "csprng-mint-pubkey",
		TLSConfig:         tlsConfig,
		ForceSingleClient: true,
		DisableCache:      true,
		DisableRetry:      true,
		Dialer:            net.Dialer{Timeout: 3 * time.Second},
	}, nil
}

// ReadPubKeyFromValkey reads the cached mint public key at cacheKey from
// Valkey for verifier provisioning (TKT-289a). The entries live under the
// well-known platform keys MintPubKeyCacheKey (Core credential) and
// MintBootstrapPubKeyCacheKey (bootstrap credential), written by
// StorePubKeyInValkey on every Core boot — there is deliberately NO HTTP
// route.
//
// Fail-closed: a miss is the caller's error to surface, never a
// candidate key.
func ReadPubKeyFromValkey(ctx context.Context, addr, cacheKey string) ([]byte, error) {
	if strings.TrimSpace(cacheKey) == "" {
		return nil, fmt.Errorf("valkey GET: empty cache key")
	}
	opt, err := mintPubKeyClientOption(addr)
	if err != nil {
		return nil, fmt.Errorf("pubkey cache client options: %w", err)
	}
	conn, err := valkey.NewClient(opt)
	if err != nil {
		return nil, fmt.Errorf("dial valkey: %w", err)
	}
	defer conn.Close()

	res := conn.B().Get().Key(cacheKey).Build()
	result := conn.Do(ctx, res)
	if err := result.Error(); err != nil {
		return nil, fmt.Errorf("valkey GET %s: %w", cacheKey, err)
	}
	v, err := result.ToString()
	if err != nil {
		return nil, fmt.Errorf("valkey GET %s result: %w", cacheKey, err)
	}
	if strings.TrimSpace(v) == "" {
		return nil, fmt.Errorf("valkey GET %s: empty cached key", cacheKey)
	}
	return []byte(v), nil
}

// StorePubKeyInValkey caches the mint public key at cacheKey. Core calls it
// on every boot (and rotation, once a rotation path exists — the write shape
// is rotation-ready) so verifiers always have fresh trust material without an
// HTTP route. One entry per credential class: MintPubKeyCacheKey for the Core
// credential's key, MintBootstrapPubKeyCacheKey for the bootstrap
// credential's (ADR-037's per-credential-type keypairs).
//
// No expiry: a TTL could strand verifiers between rotation and the next
// boot with no key at all; overwriting on each boot keeps the cache
// fresh-by-construction, and a rotation write replaces the value
// wholesale.
//
// Fail-closed: an empty cache key, or an empty SPKI string, is refused
// before the wire — caching a null key would read as a verifier-visible
// "key present but useless" state instead of a "key absent" error.
func StorePubKeyInValkey(ctx context.Context, addr, cacheKey string, pubKey []byte) error {
	if strings.TrimSpace(cacheKey) == "" {
		return fmt.Errorf("valkey SET: empty cache key")
	}
	if len(strings.TrimSpace(string(pubKey))) == 0 {
		return fmt.Errorf("valkey SET %s: refusing to cache an empty public key", cacheKey)
	}
	opt, err := mintPubKeyClientOption(addr)
	if err != nil {
		return fmt.Errorf("pubkey cache client options: %w", err)
	}
	conn, err := valkey.NewClient(opt)
	if err != nil {
		return fmt.Errorf("dial valkey: %w", err)
	}
	defer conn.Close()

	res := conn.B().Set().Key(cacheKey).Value(string(pubKey)).Build()
	result := conn.Do(ctx, res)
	if err := result.Error(); err != nil {
		return fmt.Errorf("valkey SET %s: %w", cacheKey, err)
	}
	return nil
}

// tenantsSubdomainUpsertSQL is the tenants-registry INSERT used by the
// provisioner's create path. It is a package-level seam so the SQL can be
// asserted without a database: TKT-316z (/complete) failed with SQLSTATE
// 23502 because this INSERT omitted industry, which 000044 made NOT NULL
// with no DEFAULT. 'general' is the canonical fallback 000044 applies to
// unmappable values and satisfies its tenants_industry_check.
const tenantsSubdomainUpsertSQL = `
		INSERT INTO tenants (subdomain, slug, name, schema_name, industry)
		VALUES ($1, $2, $2, $3, 'general')
		ON CONFLICT (subdomain) DO UPDATE SET
			slug = EXCLUDED.slug,
			schema_name = EXCLUDED.schema_name,
			updated_at = NOW()
	`

// updateTenantsSubdomain ensures the tenants registry row for slug.
//
// This is the CREATE path of the TKT-052 reconciliation: the canonical
// identity of a tenant is public.tenants.id (UUID PK, server-generated),
// while this step keys on the subdomain. The INSERT ... ON CONFLICT
// (subdomain) shape is reserved for creating a NEW tenant row; updates
// to an EXISTING row go through UpdateTenantByID (WHERE id = $N) so
// role seeds and memberships, which reference tenants.id, can never
// attach to the wrong row after a subdomain change.
//
// The row writes subdomain and slug as SEPARATE columns (never
// collapsed): slug is the server-validated canonical identifier that
// names the Postgres schema tenant_{slug} (rbac-rls.md §3.4); subdomain
// is the user-chosen host label. Both are initialised to the CLI slug
// here and may diverge later (vanity hostnames); schema_name is derived
// from the slug via SchemaNameForSlug so the registry row stays
// consistent with the schema the postgres step just ensured.
//
// NOT NULL safety: the 000004 migration enforces slug NOT NULL (and
// 000001 already enforces schema_name NOT NULL), so the upsert always
// supplies both. The ALTER TABLE ... ADD COLUMN IF NOT EXISTS guards
// keep the step working against DBs that predate 000002 (table created
// by an older fallback without the slug column), and the greenfield
// fallback CREATE TABLE below carries the full post-000004 shape.
func updateTenantsSubdomain(ctx context.Context, databaseURL, slug string) error {
	if err := ValidateSlug(slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	// Ensure tenants table exists (greenfield fallback, before any
	// migration has run). The shape carries slug + schema_name so the
	// row written below satisfies the post-000004 NOT NULL constraints
	// even on a DB that has never applied a migration.
	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = 'tenants')").Scan(&exists)
	if err != nil {
		return fmt.Errorf("check tenants table: %w", err)
	}

	if !exists {
		_, err = conn.Exec(ctx, `
			CREATE TABLE IF NOT EXISTS tenants (
				id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
				subdomain TEXT UNIQUE NOT NULL,
				slug TEXT NOT NULL,
				name TEXT NOT NULL,
				schema_name TEXT NOT NULL,
				created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
			)
		`)
		if err != nil {
			return fmt.Errorf("create tenants table: %w", err)
		}
	}

	// Column guards for tables created by the pre-slug fallback (or a
	// DB sitting between 000001 and 000002), or by the greenfield
	// fallback above: the upsert below references slug/schema_name/
	// industry unconditionally. 000044 adds industry NOT NULL with no
	// default; the guard is a no-op on a migrated table and supplies
	// the column on a legacy/greenfield one (TKT-316z).
	for _, col := range []string{"slug", "schema_name", "industry"} {
		if _, err := conn.Exec(ctx, fmt.Sprintf("ALTER TABLE tenants ADD COLUMN IF NOT EXISTS %s TEXT", col)); err != nil {
			return fmt.Errorf("ensure tenants column %s: %w", col, err)
		}
	}

	// Create path: insert the registry row, keyed on the subdomain.
	// The CLI slug doubles as the initial host label AND the canonical
	// slug; the columns stay separate so they can diverge later. The
	// DO UPDATE branch only fires on an idempotent re-run (same slug):
	// re-asserting slug/schema_name from the just-provisioned infra
	// keeps the registry row consistent with the schema, transit path,
	// and Valkey prefix the earlier steps ensured.
	//
	// TKT-316z: the INSERT must supply 'general' for industry — the
	// canonical fallback 000044 uses for unmappable values — because
	// the column is NOT NULL with no default and is CHECK-constrained
	// to eight keys. Omitting it failed standalone creates with 23502
	// on /complete. When the journey row already exists the DO UPDATE
	// branch fires and leaves industry untouched.
	_, err = conn.Exec(ctx, tenantsSubdomainUpsertSQL, slug, slug, SchemaNameForSlug(slug))
	if err != nil {
		return fmt.Errorf("upsert subdomain: %w", err)
	}

	return nil
}

// UpdateTenantByID updates the mutable registry columns of an EXISTING
// tenant row identified by its canonical id.
//
// This is the UPDATE path of the TKT-052 reconciliation: canonical
// identity is public.tenants.id (UUID PK); subdomain and slug are
// mutable columns addressed via WHERE id. Journey handlers (TKT-049)
// and admin tooling must call this — never an upsert keyed on
// subdomain — when renaming or correcting a tenant, so membership rows
// (which reference tenants.id) stay attached to the right tenant.
// schema_name is re-derived from the slug so the registry row keeps
// naming the schema the slug identifies.
//
// The update is strict: a zero-rows-affected result returns an error so
// callers cannot mistake "no such tenant" for success.
func UpdateTenantByID(ctx context.Context, databaseURL, tenantID, subdomain, slug string) error {
	if _, err := uuid.Parse(tenantID); err != nil {
		return fmt.Errorf("invalid tenant id: %w", err)
	}
	if strings.TrimSpace(subdomain) == "" {
		return fmt.Errorf("subdomain cannot be empty")
	}
	if err := ValidateSlug(slug); err != nil {
		return fmt.Errorf("invalid slug: %w", err)
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	tag, err := conn.Exec(ctx, `
		UPDATE tenants
		SET subdomain = $1,
		    slug = $2,
		    schema_name = $3,
		    updated_at = NOW()
		WHERE id = $4
	`, subdomain, slug, SchemaNameForSlug(slug), tenantID)
	if err != nil {
		return fmt.Errorf("update tenant: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("tenant %q not found", tenantID)
	}
	return nil
}
