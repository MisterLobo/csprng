package authz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TKT-368b — the invite-accept resolver must admit the ONE canonical
// in-walk status set (ADR-011a D2 row 7 / D11, ADR-049, ADR-049a D2-R2)
// and fail closed on every terminal / out-of-walk status. These pins drive
// AcceptInvite end to end so an ad-hoc call-site literal set cannot drift
// from the canonical definition.

// statusDirectory is a hermetic TenantDirectory that carries one row at an
// explicit stored status and applies the SAME no-oracle status filter the
// production resolver applies: the row is returned only when its status is
// in the caller's allowed set, otherwise every miss is ErrEnrollmentDenied.
type statusDirectory struct {
	slug   string
	id     uuid.UUID
	status string
}

func (d statusDirectory) ResolveTenant(_ context.Context, slug string, statuses ...string) (TenantResolution, error) {
	if slug != d.slug {
		return TenantResolution{}, ErrEnrollmentDenied
	}
	for _, s := range resolveTenantStatuses(statuses) {
		if s == d.status {
			return TenantResolution{ID: d.id, SchemaName: ChannelSchemaName(slug), Slug: slug}, nil
		}
	}
	return TenantResolution{}, ErrEnrollmentDenied
}

// TestInviteAcceptStatusesCanonicalSet pins the exact closed set at the
// single source of truth. Adding a terminal status here (or dropping an
// in-walk one) is a contract change that must be justified by an ADR, not
// an ad-hoc call-site edit.
func TestInviteAcceptStatusesCanonicalSet(t *testing.T) {
	want := map[string]bool{
		"wizard_in_progress":  true,
		"provisioning":        true,
		"pending":             true,
		"pending_accept":      true,
		"waiting_for_payment": true,
		"payment_failed":      true,
		"past_due":            true,
		"active":              true,
	}
	got := inviteAcceptTenantStatuses()
	if len(got) != len(want) {
		t.Fatalf("inviteAcceptTenantStatuses() = %v (%d), want %d distinct statuses", got, len(got), len(want))
	}
	seen := map[string]bool{}
	for _, s := range got {
		if seen[s] {
			t.Errorf("duplicate status %q in canonical set %v", s, got)
		}
		seen[s] = true
		if !want[s] {
			t.Errorf("canonical set admits out-of-walk status %q — suspended/deleted/abandoned/provisioning_failed must fail closed", s)
		}
	}
	for s := range want {
		if !seen[s] {
			t.Errorf("canonical set is missing in-walk status %q", s)
		}
	}
}

// TestAcceptInviteResolvesEveryAdmittedStatus drives the B1 accept branch
// for every status in the canonical set. waiting_for_payment is the exact
// status that produced the ops generic 404 (the user's P0) — it is covered
// explicitly, as are every other in-walk status and terminal `active`.
func TestAcceptInviteResolvesEveryAdmittedStatus(t *testing.T) {
	for _, status := range inviteAcceptTenantStatuses() {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			h := newEnrollHarness()
			tid := uuid.New()
			h.deps.Tenants = statusDirectory{slug: "walk-co", id: tid, status: status}

			token := "pending-" + uuid.NewString()
			if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
				TenantSlug: "walk-co", Email: "founder@example.com", Role: RoleOrgAdmin,
				Token: token, ExpiresAt: h.now.Add(time.Hour),
			}); err != nil {
				t.Fatalf("CreatePendingAdminInvite: %v", err)
			}

			res, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
				Token: token, Email: "founder@example.com", Record: testRecordBytes("founder"),
			})
			if err != nil {
				t.Fatalf("AcceptInvite at status %q: %v", status, err)
			}
			if res.Audience != InviteAudienceB1FirstAdmin {
				t.Errorf("Audience=%q, want b1_first_admin", res.Audience)
			}
			if res.Channel.Slug != "walk-co" || res.Channel.TenantID != tid {
				t.Errorf("channel=%+v, want walk-co/%s", res.Channel, tid)
			}
		})
	}
}

// TestAcceptInviteDeniesTerminalStatuses proves the gate still fails closed
// for every status deliberately excluded from the canonical set.
func TestAcceptInviteDeniesTerminalStatuses(t *testing.T) {
	for _, status := range []string{"suspended", "deleted", "abandoned", "provisioning_failed"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			h := newEnrollHarness()
			h.deps.Tenants = statusDirectory{slug: "terminal-co", id: uuid.New(), status: status}

			token := "pending-" + uuid.NewString()
			if _, err := h.ident.CreatePendingAdminInvite(ctx, PendingAdminInvite{
				TenantSlug: "terminal-co", Email: "founder@example.com", Role: RoleOrgAdmin,
				Token: token, ExpiresAt: h.now.Add(time.Hour),
			}); err != nil {
				t.Fatalf("CreatePendingAdminInvite: %v", err)
			}

			_, err := AcceptInvite(ctx, h.deps, InviteAcceptRequest{
				Token: token, Email: "founder@example.com", Record: testRecordBytes("founder"),
			})
			if !errors.Is(err, ErrEnrollmentDenied) {
				t.Fatalf("AcceptInvite at terminal status %q: err=%v, want ErrEnrollmentDenied", status, err)
			}
		})
	}
}
