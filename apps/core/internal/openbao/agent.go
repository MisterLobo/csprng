package openbao

import (
	"fmt"
	"strings"
)

// VaultAgent is the interface contract from module-subsystem.md §2.9.
// It is the port every runtime uses to interact with the OpenBao sidecar
// for L2 key management. Backed by TransitClient.
//
//	WrapDEK(plaintextDEK []byte, tenantID string) (wrappedDEK []byte, err error)
//	UnwrapDEK(wrappedDEK []byte, tenantID string) (plaintextDEK []byte, err error)
//
// The interface is runtime-agnostic — Go, Rust, Python, and TypeScript
// each provide a VaultAgent implementation that talks to the local agent.
type VaultAgent interface {
	// WrapDEK wraps a plaintext DEK under the tenant's TRK. The tenantID
	// is the slug (transit mount path). The returned wrapped DEK is stored
	// in the tenant's data envelope.
	WrapDEK(plaintextDEK []byte, tenantID string) ([]byte, error)
	// UnwrapDEK unwraps a DEK previously wrapped by WrapDEK. The caller
	// must NOT persist the result; per key-hierarchy-lifecycle.md §7,
	// unwrapped DEKs live in process memory only.
	UnwrapDEK(wrappedDEK []byte, tenantID string) ([]byte, error)
}

// agentVaultAdapter wraps TransitClient to satisfy VaultAgent. The
// TransitClient's per-purpose wrap/unwrap take a context-bounded kid as
// an explicit arg; the VaultAgent interface abstracts that away for
// cross-runtime use.
type agentVaultAdapter struct {
	client *TransitClient
}

// NewVaultAgent wraps a TransitClient into a VaultAgent.
func NewVaultAgent(client *TransitClient) VaultAgent {
	return &agentVaultAdapter{client: client}
}

// WrapDEK implements VaultAgent against the tenant TRK key
// (<slug>/wrap/<slug>) with NO context.
//
// TRK-level routing is intentional, not a bypass: the §2.9 VaultAgent
// signature carries only (payload, tenantID) — no org or purpose
// fields — so the adapter cannot construct a kid for context binding
// without breaking the cross-runtime contract shared by the Go, Rust,
// Python, and TypeScript ports. Per-purpose isolation is enforced on
// the purpose-bound path (TransitClient.WrapDEKForPurpose /
// PurposeBoundVaultAgent below), which keys wrap/unwrap to
// <slug>-<purpose> with the kid string as Transit context; a DEK
// wrapped for one (org, purpose) cannot be unwrapped for another.
// Callers that know (org, purpose) MUST prefer that path; this shim
// exists only for §2.9-compat callers that do not.
func (a *agentVaultAdapter) WrapDEK(plaintextDEK []byte, tenantID string) ([]byte, error) {
	return a.client.WrapDEK(tenantID, plaintextDEK, "")
}

// UnwrapDEK implements VaultAgent. See WrapDEK for why the TRK-level
// route with empty context is the intentional §2.9-compat behavior.
func (a *agentVaultAdapter) UnwrapDEK(wrappedDEK []byte, tenantID string) ([]byte, error) {
	return a.client.UnwrapDEK(tenantID, wrappedDEK, "")
}

// Ensure the adapter satisfies VaultAgent.
var _ VaultAgent = (*agentVaultAdapter)(nil)

// PurposeBoundVaultAgent is the purpose-scoped extension of VaultAgent
// for callers that know the full (tenant, org, purpose, version) scope.
// It routes through TransitClient.WrapDEKForPurpose /
// UnwrapDEKForPurpose: per-purpose Transit keys (<slug>-<purpose>) with
// the kid string bound as Transit context, so cross-(org, purpose)
// replay fails closed at the Transit layer.
type PurposeBoundVaultAgent interface {
	VaultAgent
	// WrapDEKForPurpose wraps plaintextDEK under the per-purpose KEK,
	// binding the kid as Transit context.
	WrapDEKForPurpose(plaintextDEK []byte, tenantID string, kid Kid) ([]byte, error)
	// UnwrapDEKForPurpose unwraps a DEK previously wrapped for the same
	// kid; a different kid fails even within the same tenant.
	UnwrapDEKForPurpose(wrappedDEK []byte, tenantID string, kid Kid) ([]byte, error)
}

// NewPurposeBoundAgent wraps a TransitClient into a PurposeBoundVaultAgent.
func NewPurposeBoundAgent(client *TransitClient) PurposeBoundVaultAgent {
	return &agentVaultAdapter{client: client}
}

// WrapDEKForPurpose implements PurposeBoundVaultAgent.
func (a *agentVaultAdapter) WrapDEKForPurpose(plaintextDEK []byte, tenantID string, kid Kid) ([]byte, error) {
	return a.client.WrapDEKForPurpose(tenantID, kid, plaintextDEK)
}

// UnwrapDEKForPurpose implements PurposeBoundVaultAgent.
func (a *agentVaultAdapter) UnwrapDEKForPurpose(wrappedDEK []byte, tenantID string, kid Kid) ([]byte, error) {
	return a.client.UnwrapDEKForPurpose(tenantID, kid, wrappedDEK)
}

// Ensure the adapter satisfies PurposeBoundVaultAgent.
var _ PurposeBoundVaultAgent = (*agentVaultAdapter)(nil)

// PolicyTemplate renders a per-tenant Vault policy that scopes the tenant's
// capabilities to its own TRK + per-purpose KEKs. Per key-hierarchy-lifecycle.md §6.2.
//
// Path layout mirrors the real mount topology: each tenant gets a
// dedicated transit mount AT <slug>/ (see TransitPath / GenerateTRK),
// so policy paths are "<slug>/wrap/<slug>" — NOT "transit/wrap/<slug>".
// The legacy "transit/..." prefix assumed a single shared mount and
// matches nothing under per-tenant mounts.
//
// The policy grants:
//   - read + list on the tenant's TRK key (<slug>/keys/<slug>, for
//     existence checks) and on each per-purpose KEK key
//     (<slug>/keys/<slug>-<purpose>)
//   - update on the TRK wrap/unwrap endpoints (for the §2.9 VaultAgent
//     compat shim) and on each per-purpose wrap/unwrap endpoint (for
//     WrapDEKForPurpose / UnwrapDEKForPurpose)
//   - update on the TRK hmac/verify/encrypt/decrypt endpoints (blind
//     indexes and envelope crypto operate on the TRK-level key)
//   - read + list on the tenant's KV secrets
//
// It explicitly DENIES destructive operations (rotate, destroy) on the
// TRK and every per-purpose key — those require the admin policy under
// dual-control.
type PolicyTemplate struct {
	// Slug is the tenant slug (transit mount path).
	Slug string
}

// Render generates the HCL policy for the tenant.
func (p PolicyTemplate) Render() string {
	slug := p.Slug
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Per-tenant policy for %s (TKT-124)\n", slug))
	b.WriteString(fmt.Sprintf("path \"%s/keys/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"read\", \"list\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"%s/wrap/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"%s/unwrap/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	// Per-purpose KEK scoping: one stanza set per purpose so a token
	// minted for one purpose cannot wrap/unwrap another purpose's DEKs.
	for _, purpose := range AllPurposes {
		key := fmt.Sprintf("%s-%s", slug, purpose)
		b.WriteString(fmt.Sprintf("path \"%s/keys/%s\" {\n", slug, key))
		b.WriteString("  capabilities = [\"read\", \"list\"]\n")
		b.WriteString("}\n\n")
		b.WriteString(fmt.Sprintf("path \"%s/wrap/%s\" {\n", slug, key))
		b.WriteString("  capabilities = [\"update\"]\n")
		b.WriteString("}\n\n")
		b.WriteString(fmt.Sprintf("path \"%s/unwrap/%s\" {\n", slug, key))
		b.WriteString("  capabilities = [\"update\"]\n")
		b.WriteString("}\n\n")
	}
	b.WriteString(fmt.Sprintf("path \"%s/hmac/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"%s/verify/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"%s/encrypt/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"%s/decrypt/%s\" {\n", slug, slug))
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString(fmt.Sprintf("path \"secret/data/csprng/tenant/%s/*\" {\n", slug))
	b.WriteString("  capabilities = [\"read\", \"list\"]\n")
	b.WriteString("}\n\n")
	// Deny destructive ops on the TRK and every per-purpose key —
	// admin only (dual-control via AdminPolicyTemplate).
	deny := []string{
		fmt.Sprintf("%s/keys/%s/rotate", slug, slug),
		fmt.Sprintf("%s/keys/%s/destroy", slug, slug),
	}
	for _, purpose := range AllPurposes {
		key := fmt.Sprintf("%s-%s", slug, purpose)
		deny = append(deny,
			fmt.Sprintf("%s/keys/%s/rotate", slug, key),
			fmt.Sprintf("%s/keys/%s/destroy", slug, key),
		)
	}
	for _, path := range deny {
		b.WriteString(fmt.Sprintf("path \"%s\" {\n", path))
		b.WriteString("  capabilities = [\"deny\"]\n")
		b.WriteString("}\n\n")
	}
	return b.String()
}

// AdminPolicyTemplate renders the platform-admin policy for destructive
// operations (rotation, offboard). Requires dual-control (M-of-N).
//
// Tenant transit mounts live at per-slug prefixes (<slug>/...), so the
// admin stanzas wildcard the mount segment ("*/keys/*/rotate") instead
// of assuming a single shared "transit/" mount. sys/mounts stays
// unprefixed: mount management is a real Vault sys path independent of
// tenant mounts.
type AdminPolicyTemplate struct{}

// Render generates the HCL admin policy.
func (AdminPolicyTemplate) Render() string {
	var b strings.Builder
	b.WriteString("# Platform-admin policy for L2 key ceremonies (TKT-124)\n")
	b.WriteString("path \"*/keys/*/rotate\" {\n")
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString("path \"*/keys/*/destroy\" {\n")
	b.WriteString("  capabilities = [\"update\"]\n")
	b.WriteString("}\n\n")
	b.WriteString("path \"sys/mounts/*\" {\n")
	b.WriteString("  capabilities = [\"delete\"]\n")
	b.WriteString("}\n")
	return b.String()
}

// GetSecret reads a KV secret at path and returns its string fields. It
// uses the openbao/api SDK's Logical().Read. Path is the data path, e.g.
// "secret/csprng/tenant/t_9f3k/config".
//
// The map[string]string return type aligns with module-subsystem.md §2.9
// (GetSecret(path) (map[string]string, error)): tenant config secrets are
// string-valued, and any non-string field is a contract violation that
// fails closed instead of being silently stringified (only the offending
// key name is reported, never its value). A missing secret yields
// (nil, nil); KV v2 responses are unwrapped from their "data" envelope.
func (c *TransitClient) GetSecret(path string) (map[string]string, error) {
	secret, err := c.logical.Read(path)
	if err != nil {
		return nil, fmt.Errorf("get secret: %w", err)
	}
	if secret == nil || secret.Data == nil {
		return nil, nil
	}
	// KV v2 wraps data in a "data" sub-object.
	raw := secret.Data
	if data, ok := secret.Data["data"].(map[string]interface{}); ok {
		raw = data
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("get secret: field %q is not a string", k)
		}
		out[k] = s
	}
	return out, nil
}

// blindIndexToken builds a deterministic, log-safe blind-index token for a
// field value using Transit's HMAC endpoint. Per crypto-layers.md §4:
//
//	token = HMAC-SHA256(trk, "csprng|blind|" || field || "|" || purpose)
//
// The output is hex-encoded for safe storage and indexing.
func (c *TransitClient) BlindIndexToken(slug string, field string, purpose Purpose, value string) (string, error) {
	input := fmt.Sprintf("csprng|blind|%s|%s|%s", field, purpose, value)
	return c.HMAC(slug, []byte(input), "sha2-256")
}
