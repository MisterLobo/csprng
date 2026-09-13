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
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/valyala/fasthttp"

	"github.com/csprng/core/internal/config"
)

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
type SeedRequest struct {
	TenantID string
	UserID   string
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
// pgx/fasthttp client construction lives in its step functions, never in the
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

// Provision ensures, in order: Temporal namespace, Postgres schema, OpenBao
// transit path, Valkey prefix, tenants-table subdomain row. Every step is
// idempotent; re-running a successful Provision is safe.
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
	if err := p.openBao(p.openBaoAddr, slug); err != nil {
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
// Adapter step implementations (pgx/fasthttp construction lives here)
// ---------------------------------------------------------------------------

func provisionTemporal(ctx context.Context, temporalAddr, slug string) error {
	// Check if namespace exists via HTTP API
	checkURL := fmt.Sprintf("http://%s/namespaces/%s", temporalAddr, slug)
	req, err := http.NewRequestWithContext(ctx, "GET", checkURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("check namespace: %w", err)
	}
	resp.Body.Close()

	// If we get 200, namespace exists - we're idempotent
	if resp.StatusCode == 200 {
		return nil
	}

	// If not 404, something unexpected happened
	if resp.StatusCode != 404 {
		return fmt.Errorf("unexpected response checking namespace: HTTP %d", resp.StatusCode)
	}

	// Create namespace via HTTP API
	createURL := fmt.Sprintf("http://%s/namespaces/%s", temporalAddr, slug)
	createReqBody := fmt.Sprintf(`{"name": "%s", "description": "Namespace for tenant %s"}`, slug, slug)
	createReq, err := http.NewRequestWithContext(ctx, "POST", createURL, strings.NewReader(createReqBody))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	createReq.Header.Set("Content-Type", "application/json")

	createResp, err := client.Do(createReq)
	if err != nil {
		return fmt.Errorf("create namespace: %w", err)
	}
	defer createResp.Body.Close()

	if createResp.StatusCode >= 400 && createResp.StatusCode != 409 {
		return fmt.Errorf("create namespace: HTTP %d", createResp.StatusCode)
	}
	// 409 Conflict means namespace already exists - that's fine for idempotency

	return nil
}

func provisionPostgresSchema(ctx context.Context, databaseURL, slug string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	schemaName := SchemaNameForSlug(slug)

	// CREATE SCHEMA IF NOT EXISTS is idempotent
	_, err = conn.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+schemaName)
	if err != nil {
		return fmt.Errorf("create schema: %w", err)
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

func provisionOpenBaoTransit(addr, slug string) error {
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

	// Check if transit path exists by trying to read the key
	checkURL := fmt.Sprintf("%s/v1/%s/transit/keys/%s", addr, slug, slug)
	req, err := http.NewRequest("GET", checkURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Vault-Token", openbaoToken)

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

	// Create the transit key path
	createURL := fmt.Sprintf("%s/v1/%s/transit/keys/%s", addr, slug, slug)
	createReq, err := http.NewRequest("POST", createURL, nil)
	if err != nil {
		return err
	}
	createReq.Header.Set("X-Vault-Token", openbaoToken)

	createResp, err := client.Do(createReq)
	if err != nil {
		return fmt.Errorf("create transit path: %w", err)
	}
	defer createResp.Body.Close()

	if createResp.StatusCode >= 400 {
		return fmt.Errorf("create transit path: HTTP %d", createResp.StatusCode)
	}

	return nil
}

func provisionValkeyPrefix(addr, slug string) error {
	// Use a connection test with PING and SET to verify Valkey connectivity
	mc := &fasthttp.HostClient{
		Addr:         addr,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
	}

	// Build a raw RESP command: PING
	// Valkey uses RESP protocol - we send PING to verify connectivity
	req := fasthttp.AcquireRequest()
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(req)
	defer fasthttp.ReleaseResponse(resp)

	req.Header.SetMethod("POST")
	req.Header.SetHost(addr)
	req.SetRequestURI("/")

	// RESP command: PING
	// *1\r\n$4\r\nPING\r\n
	req.SetBody([]byte("*1\r\n$4\r\nPING\r\n"))

	err := mc.Do(req, resp)
	if err != nil {
		return fmt.Errorf("connect to valkey: %w", err)
	}

	if resp.StatusCode() != 200 {
		return fmt.Errorf("valkey: HTTP %d", resp.StatusCode())
	}

	// Additionally, set a key with the prefix to mark provisioning
	// SET <slug>:provisioned 1
	setReq := fasthttp.AcquireRequest()
	setResp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(setReq)
	defer fasthttp.ReleaseResponse(setResp)

	setReq.Header.SetMethod("POST")
	setReq.Header.SetHost(addr)
	setReq.SetRequestURI("/")
	setReq.SetBody(ValkeySetPayload(slug))

	err = mc.Do(setReq, setResp)
	if err != nil {
		return fmt.Errorf("set prefix key: %w", err)
	}

	if setResp.StatusCode() != 200 {
		return fmt.Errorf("set prefix key: HTTP %d", setResp.StatusCode())
	}

	return nil
}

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
	// DB sitting between 000001 and 000002): the upsert below
	// references slug/schema_name unconditionally.
	for _, col := range []string{"slug", "schema_name"} {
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
	_, err = conn.Exec(ctx, `
		INSERT INTO tenants (subdomain, slug, name, schema_name)
		VALUES ($1, $2, $2, $3)
		ON CONFLICT (subdomain) DO UPDATE SET
			slug = EXCLUDED.slug,
			schema_name = EXCLUDED.schema_name,
			updated_at = NOW()
	`, slug, slug, SchemaNameForSlug(slug))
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
