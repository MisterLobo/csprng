// TKT-331j — wave-2 provider-profile carrier.
//
// Thin handlers over the landed TKT-050b authz.ProfileStore: no
// profile semantics live here beyond tenant/subject derivation and
// the field-for-field wire mapping (avatar_url <-> Avatar, the one
// rename). The provider id is NEVER on the wire: the caller's
// provider row comes from the subject binding the service's
// authorize() already enforces (Deps.Subject.ResolveProviderBySubject
// over the TenantContext user id), and tenancy comes from the
// JWT-claims TenantContext — the same derivation every sibling RPC
// here uses. Deps.Profiles nil fails closed (UNAVAILABLE).

package providerjourney

import (
	"context"
	"fmt"
	"os"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// providerUUID parses the subject-bound provider row id into the
// store's uuid key. A non-uuid row id fails closed (UNAVAILABLE) —
// the carrier never invents a key.
func (s *Service) providerUUID(p *principal) (uuid.UUID, error) {
	id, err := uuid.Parse(p.provider.ID)
	if err != nil {
		return uuid.Nil, status.Error(codes.Unavailable, "provider resolution unavailable")
	}
	return id, nil
}

func profileToProto(profile authz.ProviderProfile) *providerv1.ProviderProfileResponse {
	return &providerv1.ProviderProfileResponse{
		DisplayName:       profile.DisplayName,
		Bio:               profile.Bio,
		AvatarUrl:         profile.Avatar,
		ServiceTypes:      append([]string(nil), profile.ServiceTypes...),
		Timezone:          profile.Timezone,
		SessionPriceMinor: profile.SessionPriceMinor,
	}
}

// GetProviderProfile returns the caller's own provider profile.
func (s *Service) GetProviderProfile(ctx context.Context, _ *providerv1.GetProviderProfileRequest) (*providerv1.ProviderProfileResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Profiles == nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	providerID, err := s.providerUUID(p)
	if err != nil {
		return nil, err
	}
	profile, err := s.deps.Profiles.Get(ctx, p.tc.TenantID, providerID)
	if err != nil {
		return nil, status.Error(codes.NotFound, "profile not found")
	}
	return profileToProto(profile), nil
}

// SaveProviderProfile upserts the caller's own provider profile. Any
// client-supplied tenant/provider id is ignored — the wire carries
// neither, and both are derived server-side above.
func (s *Service) SaveProviderProfile(ctx context.Context, req *providerv1.SaveProviderProfileRequest) (*providerv1.ProviderProfileResponse, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if s.deps.Profiles == nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	providerID, err := s.providerUUID(p)
	if err != nil {
		return nil, err
	}

	// TKT-293k — the session-price write contract (R3, R9):
	//   * a present price AND the clear flag is contradictory -> fail
	//     closed with INVALID_ARGUMENT;
	//   * a negative price is refused (no sentinel - negatives are not a
	//     valid price); the int32 wire type bounds the upper end;
	//   * ABSENT price AND absent flag = NO CHANGE: read the stored
	//     profile first and preserve its price (read-modify-write), so an
	//     old client that omits the field never clobbers a stored price;
	//   * the clear flag writes NULL (the pinned explicit-unset form,
	//     because proto3 optional scalars collapse JSON null at the
	//     gateway's proto-loader boundary).
	// The preserve read's not-found (or any read failure) preserves nil;
	// the Upsert below still owns missing-row handling - it is UPDATE-only
	// and never inserts (the landed five-field seam posture). The pair is
	// last-writer-wins and non-atomic by disclosure, not a transaction.
	var price *int32
	var clear bool
	if req != nil {
		price = req.SessionPriceMinor
		clear = req.GetUnsetSessionPrice()
	}
	if price != nil && clear {
		return nil, status.Error(codes.InvalidArgument,
			"session_price_minor and unset_session_price are mutually exclusive")
	}
	if price != nil && *price < 0 {
		return nil, status.Error(codes.InvalidArgument,
			"session_price_minor must not be negative")
	}
	if price == nil && clear {
		price = nil // explicit unset: write NULL
	} else if price == nil {
		if existing, getErr := s.deps.Profiles.Get(ctx, p.tc.TenantID, providerID); getErr == nil {
			price = existing.SessionPriceMinor
		}
	}

	profile := authz.ProviderProfile{
		ProviderID:        providerID,
		DisplayName:       req.GetDisplayName(),
		Bio:               req.GetBio(),
		Avatar:            req.GetAvatarUrl(),
		ServiceTypes:      append([]string(nil), req.GetServiceTypes()...),
		Timezone:          req.GetTimezone(),
		SessionPriceMinor: price,
	}
	if err := s.deps.Profiles.Upsert(ctx, p.tc.TenantID, profile); err != nil {
		return nil, status.Error(codes.Unavailable, "profile store unavailable")
	}
	// TKT-344: re-arm the activation sync so the embedding (and graph
	// vertex) are regenerated from the SAVED profile. The activation
	// sync embeds providers.display_name exactly once, at activation
	// time — when auto-release has just written 'pending' — and the
	// outbox's UNIQUE(provider_id) means the activation event can
	// never fire again. Without this re-arm the only embedding row
	// is the embedding of 'pending' and the provider is not
	// searchable under its real name. Best-effort BY CONSTRUCTION:
	// the profile write has already succeeded, and SyncProvider is
	// idempotent, so a failed re-arm degrades to today's posture
	// (logged, retried on the next save) — never to a failed save.
	//
	// The outbox tenant_id must be the tenant SLUG, never the
	// TenantContext UUID: the consumer opens
	// models.NewTenantDB(dsn, tenant_id) -> tenant_<slug>, so a UUID
	// resolves a nonexistent schema and the re-sync silently never
	// runs. The slug is recovered from the handle's own schema — the
	// same idiom auto_release.go's release transaction uses.
	if s.deps.OpenTenant != nil {
		if handle, openErr := s.deps.OpenTenant(p.tc.TenantID); openErr == nil {
			if slug, slugErr := tenantSlugFromHandle(ctx, handle); slugErr != nil {
				fmt.Fprintf(os.Stderr, "providerjourney: profile-save sync re-arm for provider %s failed (deferred): %v\n", providerID, slugErr)
			} else if rearmErr := rearmActivationOutbox(ctx, handle, slug, providerID); rearmErr != nil {
				fmt.Fprintf(os.Stderr, "providerjourney: profile-save sync re-arm for provider %s failed (deferred): %v\n", providerID, rearmErr)
			}
			_ = handle.Close()
		} else {
			fmt.Fprintf(os.Stderr, "providerjourney: profile-save sync re-arm for provider %s failed (deferred): %v\n", providerID, openErr)
		}
	}
	return profileToProto(profile), nil
}

// tenantSlugFromHandle resolves the tenant slug from a tenant-scoped
// handle's own schema: current_schema() on the handle is tenant_<slug>,
// and slugFromTenantSchema recovers the slug. The TenantContext carries
// the tenant UUID (DeriveTenancy -> ident.TenantID.String(), never the
// slug), while the outbox/consumer contract requires the slug — the
// same idiom auto_release.go's release transaction uses.
func tenantSlugFromHandle(ctx context.Context, handle *bun.DB) (string, error) {
	var schema string
	if err := handle.NewRaw(`SELECT current_schema()`).Scan(ctx, &schema); err != nil {
		return "", fmt.Errorf("providerjourney: re-arm tenant schema: %w", err)
	}
	return slugFromTenantSchema(schema)
}

// rearmActivationOutbox (re)creates the provider_activation_outbox row
// for one provider in the pending state, so the relay publishes a
// fresh provider.activated event and the providersync consumer
// re-runs SyncProvider against the current provider row. One
// statement, explicit columns, unqualified table on the tenant-scoped
// handle (the convention auto_release.go's raw SQL uses): the
// INSERT arm covers providers that never got an activation row (the
// consumer's active-gate keeps a non-active row a no-op); the
// ON CONFLICT arm resets a processed or dead-lettered row to pending.
// The payload is byte-identical to the auto-release producer's
// (activationOutboxPayload) — the relay publishes it verbatim.
// tenantID is the tenant SLUG, resolved by the caller from the
// handle's own schema (tenantSlugFromHandle) — never the
// TenantContext UUID, which the consumer would resolve to a
// nonexistent tenant_<uuid> schema.
func rearmActivationOutbox(ctx context.Context, handle *bun.DB, tenantID string, providerID uuid.UUID) error {
	if handle == nil {
		return fmt.Errorf("providerjourney: re-arm needs a tenant handle")
	}
	payload, err := activationOutboxPayload(providerID, tenantID)
	if err != nil {
		return err
	}
	_, err = handle.NewRaw(
		`INSERT INTO provider_activation_outbox (provider_id, tenant_id, payload) VALUES (?, ?, ?::jsonb)
ON CONFLICT (provider_id) DO UPDATE SET processed = false, attempts = 0, dead_letter = false, processed_at = NULL, last_error = NULL`,
		providerID, tenantID, string(payload)).Exec(ctx)
	if err != nil {
		return fmt.Errorf("providerjourney: re-arm activation outbox: %w", err)
	}
	return nil
}
